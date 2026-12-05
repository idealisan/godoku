package server

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/idealisan/godoku/internal/adapters"
	"github.com/idealisan/godoku/internal/api"
	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/web"
	"github.com/idealisan/godoku/internal/wiki"
)

// reloadHandler is the stable top-level handler handed to http.ListenAndServe.
// Requests always go to the currently installed handler, so a reload
// (e.g. right after install.php writes conf/local.php) needs no server
// restart and no change of the listener.
type reloadHandler struct {
	current atomic.Pointer[http.Handler]
}

func (rh *reloadHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := rh.current.Load()
	if h == nil || *h == nil {
		http.Error(w, "server: handler not initialized", http.StatusServiceUnavailable)
		return
	}
	(*h).ServeHTTP(w, r)
}

// Server bundles the assembled HTTP handler with its collaborators so tests
// can inspect and exercise individual layers.
type Server struct {
	Handler  http.Handler
	Store    wiki.Store
	Auth     wiki.Auth
	Renderer wiki.Renderer
	Web      http.Handler
	API      http.Handler
	Site     site.Config

	reloader *reloadHandler
	mu       sync.RWMutex // guards the collaborator snapshots below
	// baseCfg is the process-level configuration supplied at startup. Every
	// reload starts from it and overlays conf/local.php, so settings that are
	// not in the PHP config file (data dir, salt, clock, flags) survive.
	baseCfg site.Config
}

// builtComponents is one complete, immutable generation of the service.
type builtComponents struct {
	handler  http.Handler
	store    wiki.Store
	auth     wiki.Auth
	renderer wiki.Renderer
	web      http.Handler
	api      http.Handler
	cfg      site.Config
}

// NewServer assembles the full DokuWiki-compatible HTTP service from a single
// SiteConfig. cmd/godoku and the end-to-end tests both use this function, so
// the tested mux is exactly the one the binary serves.
func NewServer(cfg site.Config) (*Server, error) {
	reloader := &reloadHandler{}
	s := &Server{
		Handler:  reloader,
		reloader: reloader,
		baseCfg:  cfg,
	}
	if err := s.buildAndSwap(cfg); err != nil {
		return nil, err
	}
	return s, nil
}

// buildAndSwap constructs a new generation and publishes it. The atomic
// handler switch is the commit point; the collaborator fields are updated
// immediately after so s.Site and friends describe the same generation.
func (s *Server) buildAndSwap(cfg site.Config) error {
	built, err := build(cfg, s.onInstalled)
	if err != nil {
		return err
	}
	handler := built.handler
	s.reloader.current.Store(&handler)

	s.mu.Lock()
	s.Store = built.store
	s.Auth = built.auth
	s.Renderer = built.renderer
	s.Web = built.web
	s.API = built.api
	s.Site = built.cfg
	s.mu.Unlock()
	return nil
}

// onInstalled is the web layer's synchronous callback after a successful
// install. A rebuild failure must not turn a successful installation into a
// failed HTTP response, so it is only logged.
func (s *Server) onInstalled() {
	if err := s.Reload(); err != nil {
		log.Printf("godoku: reload after install failed: %v", err)
	}
}

// Reload re-reads conf/local.php (and the auth files it references) and
// atomically replaces the running handler. It is called by install.php as
// soon as the configuration files are written, matching PHP's behaviour of
// including local.php afresh on every request. A missing local.php is a
// no-op: there is nothing to overlay yet.
func (s *Server) Reload() error {
	s.mu.RLock()
	base := s.baseCfg
	s.mu.RUnlock()

	confDir := base.ConfDir
	if confDir == "" && base.AssetsDir != "" {
		confDir = filepath.Join(base.AssetsDir, "conf")
	}
	if confDir == "" {
		return nil
	}
	localPath := filepath.Join(confDir, "local.php")
	if _, err := os.Stat(localPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("server: stat %s: %w", localPath, err)
	}

	cfg := base
	if err := cfg.LoadLocalPHP(localPath); err != nil {
		return err
	}
	// Point the auth layer at whatever user/ACL files the installer actually
	// created, and drop stale users from the startup configuration.
	usersPath := filepath.Join(confDir, "users.auth.php")
	aclPath := filepath.Join(confDir, "acl.auth.php")
	if regularFileExists(usersPath) {
		cfg.UsersFile = usersPath
		if err := cfg.LoadUsers(); err != nil {
			return err
		}
	} else {
		cfg.UsersFile = ""
		cfg.Users = nil
	}
	if regularFileExists(aclPath) {
		cfg.ACLFile = aclPath
	} else {
		cfg.ACLFile = ""
	}

	return s.buildAndSwap(cfg)
}

func regularFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// build constructs one complete generation of the service. It must never
// call Reload or NewServer: the install callback is installed by the caller.
func build(cfg site.Config, onInstalled func()) (*builtComponents, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	// Resolve the media/cookie salt once. auth, web and parser must all use
	// the same value; PHP's media tokens and auth cookies share
	// data/meta/_htcookiesalt2.
	if salt := cfg.EffectiveSecuritySalt(); salt != "" {
		cfg.SecuritySalt = salt
	}
	idCfg := storage.IDConfig{
		UseSlash:    cfg.UseSlash,
		Deaccent:    cfg.Deaccent,
		DeaccentSet: true,
		FNEncode:    cfg.FNEncode,
	}
	store, err := storage.NewStoreWithConfig(cfg.DataDir, idCfg)
	if err != nil {
		return nil, fmt.Errorf("adapters: open store: %w", err)
	}

	a, err := auth.New(auth.Config{
		UseACL:        cfg.UseACL,
		Superuser:     cfg.Superuser,
		Manager:       cfg.Manager,
		CaseSensitive: cfg.CaseSensitive,
		IDConfig: auth.IDConfig{
			SepChar:  '_',
			UseSlash: cfg.UseSlash,
			Deaccent: cfg.Deaccent,
		},
		ACLFile:      cfg.ACLFile,
		UsersFile:    cfg.UsersFile,
		Passcrypt:    cfg.Passcrypt,
		DefaultGroup: cfg.DefaultGroup,
		// PHP uses $conf['rememberme'] only as a default; the login action's
		// "r" checkbox decides stickiness per login (handled in the auth layer).
		RememberMe:          cfg.RememberMe,
		CookieSalt:          cfg.SecuritySalt,
		MetaDir:             cfg.MetaDirPath(),
		BasePath:            cfg.BaseURL,
		AuthSecurityTimeout: 900,
		Users:               toAuthUsers(cfg.Users),
	})
	if err != nil {
		return nil, fmt.Errorf("adapters: auth: %w", err)
	}

	renderer := &adapters.ParserRenderer{Site: cfg, Store: store, WithTOC: true}
	webHandler, err := web.NewHandler(web.Config{
		Store:       store,
		Renderer:    renderer,
		Auth:        a,
		AssetsDir:   cfg.AssetsDir,
		BasePath:    cfg.BaseURL,
		BaseURL:     cfg.SiteURL,
		SiteURL:     cfg.SiteURL,
		IDConfig:    idCfg,
		Title:       cfg.Title,
		Lang:        cfg.Lang,
		Direction:   cfg.Direction,
		Template:    cfg.Template,
		StartPage:   cfg.StartPage,
		MediaSalt:   cfg.SecuritySalt,
		TOPTocLevel: cfg.TOPTocLevel,
		MaxTocLevel: cfg.MaxTocLevel,
		TocMinHeads: cfg.TocMinHeads,
		Tagline:     cfg.Tagline,
		Sidebar:     cfg.Sidebar,
		License:     cfg.License,
		ConfDir:     cfg.ConfDir,
		Mail: web.MailConfig{
			SMTP: cfg.SMTPServer, SMTPPort: cfg.SMTPPort,
			SMTPUser: cfg.SMTPUser, SMTPPassword: cfg.SMTPPassword,
			SMTPTLS: cfg.SMTPTLS, Sendmail: cfg.Sendmail, From: cfg.MailFrom,
		},
		FeedRecent:     cfg.Recent,
		FeedType:       cfg.FeedType,
		UseHeading:     boolToInt(cfg.UseHeading),
		Sitemap:        cfg.Sitemap,
		UseACL:         cfg.UseACL,
		DisableActions: cfg.DisableActions,
		OnInstalled:    onInstalled,
		TCSSeed:        cfg.TCSSeed,
		TJQuerySeed:    cfg.TJQuerySeed,
		Now:            cfg.Now,
	})
	if err != nil {
		return nil, fmt.Errorf("adapters: web handler: %w", err)
	}
	apiConfig := api.DefaultConfig()
	apiConfig.Title = cfg.Title
	apiConfig.Version = cfg.Version
	apiConfig.Remote = cfg.Remote
	apiConfig.RemoteUser = cfg.RemoteUser
	apiConfig.UseACL = cfg.UseACL
	apiConfig.BaseURL = cfg.BaseURL
	apiConfig.SiteURL = cfg.SiteURL
	apiConfig.MediaSalt = cfg.SecuritySalt
	apiConfig.Superuser = cfg.Superuser
	apiConfig.ACLFile = cfg.ACLFile
	apiConfig.Recent = cfg.Recent
	apiConfig.UseHeading = cfg.UseHeading
	// The admin gate is evaluated per request by api.isAdmin() via
	// wiki.Auth.IsAdmin; Config.IsAdmin is the static fallback used when no
	// auth backend is present. With a real backend the superuser rule above
	// is authoritative.
	apiConfig.IsAdmin = false
	apiServer := &api.Server{
		Config:   apiConfig,
		Store:    store,
		Auth:     a,
		Renderer: renderer,
	}

	// The API server handles /lib/exe/{xmlrpc,jsonrpc}.php; everything else
	// falls through to the web handler (page views and /lib/ static assets).
	mux := http.NewServeMux()
	mux.Handle("/lib/exe/xmlrpc.php", apiServer)
	mux.Handle("/lib/exe/jsonrpc.php", apiServer)
	// PHP reads PATH_INFO for simplified JSON-RPC calls, e.g.
	// POST /lib/exe/jsonrpc.php/core.getWikiTitle. ServeMux's exact path
	// registration does not reach those URLs, so add the subtree as well.
	mux.Handle("/lib/exe/jsonrpc.php/", apiServer)
	mux.Handle("/feed.php", webHandler)
	mux.Handle("/", webHandler)

	// Attach the authenticated principal to every request context so both
	// web and API layers can use wiki.Auth.WhoAmI / CheckAccess.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Restore the principal from the DokuWiki auth cookie or REMOTE_USER
		// header, then publish it on the context for both web and API layers.
		princ := a.RestorePrincipalFromRequest(r)
		r = r.WithContext(auth.WithPrincipal(r.Context(), princ))
		mux.ServeHTTP(w, r)
	})

	return &builtComponents{
		handler:  handler,
		store:    store,
		auth:     a,
		renderer: renderer,
		web:      webHandler,
		api:      apiServer,
		cfg:      cfg,
	}, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func toAuthUsers(users map[string]site.UserInfo) map[string]auth.UserInfo {
	out := make(map[string]auth.UserInfo, len(users))
	for k, v := range users {
		out[k] = auth.UserInfo{Name: v.Name, Mail: v.Mail, Groups: v.Groups}
	}
	return out
}

// NewParser creates a parser configured for a single page from SiteConfig.
// Exposed for tests that render golden fixtures without a full server.
func NewParser(cfg site.Config, pageID wiki.PageID) *parser.Parser {
	return parser.New(adapters.ParserConfig(cfg, cfg.RenderContext(pageID)))
}
