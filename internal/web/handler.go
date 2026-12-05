package web

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// Handler serves DokuWiki-compatible HTTP pages and actions.
type Handler struct {
	cfg     Config
	baseURL string // absolute base URL used for this request
	siteURL string // absolute wiki root URL used for this request
	// responseWriter is the current request's writer, passed to auth's
	// HTTP-aware login helper so it can set the encrypted cookie.
	responseWriter http.ResponseWriter
}

// NewHandler creates a web handler. cfg.Store and cfg.Renderer are required.
func NewHandler(cfg Config) (*Handler, error) {
	if cfg.Store == nil {
		return nil, fmt.Errorf("web: Store is required")
	}
	if cfg.Renderer == nil {
		return nil, fmt.Errorf("web: Renderer is required")
	}
	if cfg.Title == "" {
		cfg.Title = "DokuWiki"
	}
	if cfg.Lang == "" {
		cfg.Lang = "en"
	}
	if cfg.Direction == "" {
		cfg.Direction = "ltr"
	}
	if cfg.Template == "" {
		cfg.Template = "dokuwiki"
	}
	if cfg.StartPage == "" {
		cfg.StartPage = "start"
	}
	if cfg.Sidebar == "" {
		cfg.Sidebar = "sidebar"
	}
	if cfg.ThemeColor == "" {
		cfg.ThemeColor = "#008800"
	}
	if cfg.License == "" {
		cfg.License = "cc-by-nc-sa"
	}
	if cfg.IndexDelay <= 0 {
		cfg.IndexDelay = 5 * 24 * time.Hour
	}
	if cfg.CSSDataURI == 0 {
		cfg.CSSDataURI = 512
	}
	// PHP's $conf['compress'] defaults to 1. The booleans default to true in
	// Config via UncompressedAssets when callers need raw bytes.
	if !cfg.UncompressedAssets {
		cfg.CompressCSS = true
		cfg.CompressJS = true
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Handler{cfg: cfg}, nil
}

// ServeHTTP implements http.Handler. It supports:
//
//   - /doku.php?id=<page>[&do=<action>] — the standard DokuWiki dispatcher
//   - /feed.php — RSS feed (text/xml)
//   - /<namespace>/<page> — clean URLs, parsed like PHP's index.php router
//   - /lib/... — static assets and the php-style asset generators
//
// Only GET and HEAD are accepted for read-only actions; write actions must be
// POST (as PHP's edit form does).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Work on a shallow copy so per-request derived URLs never leak between
	// requests: Handler is shared by all clients.
	hh := *h
	hh.baseURL = h.cfg.BaseURL
	hh.siteURL = h.cfg.SiteURL
	hh.responseWriter = w
	if hh.baseURL == "" {
		hh.baseURL = requestURL(r, h.basePath())
	}
	if hh.siteURL == "" {
		hh.siteURL = hh.baseURL
	}
	hh.baseURL = withTrailingSlash(hh.baseURL)
	hh.siteURL = withTrailingSlash(hh.siteURL)

	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/lib/exe/fetch.php"):
		hh.serveFetch(w, r)
	case strings.HasPrefix(path, "/lib/exe/detail.php"):
		hh.serveDetail(w, r)
	case strings.HasPrefix(path, "/lib/exe/ajax.php"):
		hh.serveAjax(w, r)
	case strings.HasPrefix(path, "/data/dont-panic-if-you-see-this-in-your-logs-it-means-your-directory-permissions-are-correct.png"):
		hh.serveDontPanic(w, r)
	case strings.HasPrefix(path, "/install.php"):
		hh.serveInstall(w, r)
	case strings.HasPrefix(path, "/lib/exe/css.php"),
		strings.HasPrefix(path, "/lib/exe/js.php"),
		strings.HasPrefix(path, "/lib/exe/jquery.php"),
		strings.HasPrefix(path, "/lib/exe/manifest.php"),
		strings.HasPrefix(path, "/lib/exe/opensearch.php"),
		strings.HasPrefix(path, "/lib/exe/taskrunner.php"),
		strings.HasPrefix(path, "/feed.php"):
		hh.serveGenerated(w, r)
	case strings.HasPrefix(path, "/lib/"):
		hh.serveAsset(w, r)
	case path == "/doku.php" || path == "/index.php":
		hh.servePage(w, r)
	case strings.HasPrefix(path, "/"):
		hh.serveCleanPage(w, r)
	default:
		hh.servePage(w, r)
	}
}

// requestPrincipal resolves the current user the same way PHP does: the
// request context (REMOTE_USER / auth middleware) wins, then the encrypted
// session cookie. This keeps the outer template's loggedIn class and user
// tools in sync with the authenticated principal.
func (h *Handler) requestPrincipal(r *http.Request) wiki.Principal {
	if h.cfg.Auth == nil {
		return wiki.Principal{}
	}
	p := h.cfg.Auth.WhoAmI(r.Context())
	if p.User == "" {
		if ra, ok := h.cfg.Auth.(interface {
			RestorePrincipalFromRequest(*http.Request) wiki.Principal
		}); ok {
			p = ra.RestorePrincipalFromRequest(r)
		}
	}
	if p.User == "" && r.Header.Get("REMOTE_USER") != "" {
		p.User = r.Header.Get("REMOTE_USER")
	}
	return p
}

// requestURL derives an absolute URL from the request, following PHP's
// inc/template.php: X-Forwarded-Proto wins over TLS, and the last value of a
// repeated X-Forwarded-Host header wins.
func requestURL(r *http.Request, path string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		scheme = p
		if i := strings.IndexByte(scheme, ','); i >= 0 {
			scheme = strings.TrimSpace(scheme[:i])
		}
	}
	host := r.Host
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
		parts := strings.Split(forwarded, ",")
		host = strings.TrimSpace(parts[len(parts)-1])
	}
	return scheme + "://" + host + path
}

func withTrailingSlash(s string) string {
	if strings.HasSuffix(s, "/") {
		return s
	}
	return s + "/"
}

func (h *Handler) servePage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := h.cleanID(q.Get("id"))
	if id == "" {
		id = h.cfg.StartPage
	}
	act, id := h.action(r, q, id)
	if act == "show" && q.Get("idx") != "" {
		act = "index"
	}
	h.dispatch(w, r, act, id, q)
}

// action implements act_clean() (inc/actions.php) plus the request-level
// overrides PHP honours before the ActionRouter runs. PHP reads the action
// from $_REQUEST, which includes POST fields; a form button named do[save]
// (extracted by Input::extract()) must therefore be honoured too (D#5).
func (h *Handler) action(r *http.Request, q url.Values, id string) (string, string) {
	act := q.Get("do")
	if act == "" {
		// ParseForm is cheap for GET and populates r.PostForm for POST. PHP's
		// Input object reads $_POST before the router extracts do[...] keys.
		if err := r.ParseForm(); err == nil {
			act = postAction(r.PostForm)
		}
	}
	if act == "" {
		act = r.Header.Get("X-DokuWiki-Do")
	}
	if act == "" {
		act = "show"
	}
	act = actClean(act)
	return act, id
}

// postAction extracts the "do" action from POST fields the way PHP's
// Input::extract('do') does: a plain do=value, or the first key of do[...]
// (e.g. a submit button named do[save]).
func postAction(form url.Values) string {
	if v := form.Get("do"); v != "" {
		return v
	}
	for key := range form {
		if strings.HasPrefix(key, "do[") && strings.HasSuffix(key, "]") {
			name := key[len("do[") : len(key)-1]
			if name == "0" {
				return form.Get(key)
			}
			return name
		}
	}
	return ""
}

// actClean is exported for tests and mirrors PHP's act_clean() exactly.
func actClean(act string) string {
	var b strings.Builder
	s := strings.ToLower(act)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '1' && c <= '9') || (c >= 'a' && c <= 'z') || c == '_' {
			b.WriteByte(c)
		}
	}
	s = b.String()
	if s == "export_html" {
		return "export_xhtml"
	}
	if s == "export_htmlbody" {
		return "export_xhtmlbody"
	}
	if s == "" {
		return "show"
	}
	return s
}

// serveCleanPage maps a clean URL to an action and page id. PHP's index.php
// router treats the path after SCRIPT_NAME as the ID: with slash-separated
// URLs, '/wiki/welcome' is the id 'wiki/welcome' and cleanID() turns it into
// 'wiki_welcome'; '/wiki:syntax' stays 'wiki:syntax'.
func (h *Handler) serveCleanPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	path := r.URL.Path
	if base := strings.TrimSuffix(h.basePath(), "/"); base != "" && strings.HasPrefix(path, base) {
		path = strings.TrimPrefix(path, base)
	}
	path = strings.TrimPrefix(path, "/")
	// PHP's index.php router treats PATH_INFO after SCRIPT_NAME as the page
	// id: /doku.php/wiki:welcome and /index.php/wiki:syntax are equivalent
	// to /wiki:welcome and /wiki:syntax.
	for _, script := range []string{"doku.php/", "index.php/"} {
		if strings.HasPrefix(path, script) {
			path = strings.TrimPrefix(path, script)
			break
		}
	}
	act := ""
	for _, candidate := range []string{q.Get("do"), r.Header.Get("X-DokuWiki-Do")} {
		if candidate != "" {
			act = candidate
			break
		}
	}
	if act == "" {
		if err := r.ParseForm(); err == nil {
			act = postAction(r.PostForm)
		}
	}
	if act == "" {
		act = "show"
	}
	act = actClean(act)
	if path == "" {
		path = h.cfg.StartPage
	}
	if act == "show" && q.Get("idx") != "" {
		act = "index"
	}
	id := h.cleanID(path)
	h.dispatch(w, r, act, id, q)
}

// dispatch routes a cleaned action to its implementation. Every action in
// PHP's ActionRouter is handled; unrecognised actions produce PHP's
// "Action unknown" message and a normal page (never a 501).
func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	// PHP's ActionRouter requires POST for the state-changing actions.
	writeActions := map[string]bool{
		"save": true, "draftdel": true, "revert": true, "profile_delete": true,
	}
	if writeActions[act] && r.Method != http.MethodPost {
		h.renderPage(w, r, id, "show")
		return
	}
	// PHP's AbstractAclAction (and its AbstractUserAction children) throws
	// ActionAclRequiredException when useacl is off or no auth backend is
	// installed; the router falls back to the plain show action.
	aclActions := map[string]bool{
		"login": true, "logout": true, "register": true, "resendpwd": true,
		"profile": true, "profile_delete": true, "subscribe": true,
		"authtoken": true, "admin": true,
	}
	if aclActions[act] && (!h.cfg.UseACL || h.cfg.Auth == nil) {
		h.renderPage(w, r, id, "show")
		return
	}
	// PHP's ActionRouter throws ActionDisabledException for any action in
	// $conf['disableactions'], reports it and falls back to show.
	if !h.cfg.actionOK(act) {
		h.renderDisabledAction(w, r, id, act)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "web: method not allowed", http.StatusMethodNotAllowed)
		return
	}

	switch act {
	case "show", "redirect":
		h.renderPage(w, r, id, "show")
	case "source", "edit", "preview", "save", "cancel", "draftdel", "draft", "recover", "revert", "conflict", "locked", "check":
		h.renderEditAction(w, r, act, id)
	case "revisions", "diff", "backlink":
		h.renderHistoryAction(w, r, act, id, q)
	case "index", "recent", "sitemap":
		h.renderSiteAction(w, r, act, id, q)
	case "export_xhtml", "export_xhtmlbody", "export_raw", "export_odt", "export_pdf":
		h.renderExport(w, r, act, id, q)
	case "login", "logout", "register", "resendpwd", "profile", "profile_delete", "subscribe", "authtoken", "admin":
		h.renderUserAction(w, r, act, id)
	case "media":
		h.renderMediaAction(w, r, act, id, q)
	case "plugin":
		h.renderPluginAction(w, r, act, id)
	case "denied":
		h.renderDenied(w, r, id)
	case "search":
		h.renderSearch(w, r, id, q)
	default:
		// ActionRouter: NoActionException -> msg('Action unknown') + show.
		h.renderUnknownAction(w, r, id, act)
	}
}

// renderPage renders one page with the default template. It is the common
// path for show, redirect, and most user/action fallback pages.
func (h *Handler) renderPage(w http.ResponseWriter, r *http.Request, id, act string) {
	ctx := r.Context()
	if h.cfg.Auth != nil {
		p := h.cfg.Auth.WhoAmI(ctx)
		if h.cfg.Auth.CheckAccess(ctx, wiki.PageID(id), p) < 1 {
			h.renderDenied(w, r, id)
			return
		}
	}
	text, modTime, found, err := h.readPage(ctx, id, 0)
	if err != nil {
		h.handlerError(w, r, err)
		return
	}
	title := id
	var body string
	if found {
		if sr, ok := h.cfg.Renderer.(interface{ SetSectionRevision(int64) }); ok {
			sr.SetSectionRevision(modTime.Unix())
		}
		page, err := h.cfg.Renderer.Render(ctx, h.renderContext(id), text)
		if err != nil {
			h.handlerError(w, r, err)
			return
		}
		body = page.Body
		if h.cfg.UseHeading != 0 {
			if heading := firstHeading(page.Body); heading != "" {
				title = heading
			}
		}
	} else {
		body = missingPageBody(id)
	}
	editor, filePath, lockedBy := h.pageInfo(ctx, id, found, modTime)
	crumbs := h.breadcrumbs(r, id, found, title)
	sidebarID := h.sidebarExists(ctx, id)
	hasSidebar := sidebarID != ""
	var sidebarBody string
	if hasSidebar {
		if sideText, _, sideFound, err := h.readPage(ctx, sidebarID, 0); err == nil && sideFound {
			if side, err := h.cfg.Renderer.Render(ctx, h.renderContext(sidebarID), sideText); err == nil {
				sidebarBody = side.Body
			}
		}
	}
	principal := h.requestPrincipal(r)
	model := templateModel{
		cfg:         h.cfg,
		baseURL:     h.baseURL,
		siteURL:     h.siteURL,
		act:         act,
		rev:         r.URL.Query().Get("rev"),
		loggedIn:    principal.User != "",
		principal:   principal,
		sectok:      h.securityToken(r),
		hasSidebar:  hasSidebar,
		showSidebar: hasSidebar && act == "show",
		sidebarBody: sidebarBody,
		pageID:      id,
		title:       title,
		body:        body,
		exists:      found,
		isHome:      id == h.cfg.StartPage,
		modified:    modTime,
		editor:      editor,
		filePath:    filePath,
		lockedBy:    lockedBy,
		crumbs:      crumbs,
		now:         h.cfg.Now(),
		cssSeed:     h.cssSeed(),
		jqSeed:      h.jquerySeed(),
	}
	h.writeTemplate(w, r, model)
}

// sidebarExists mirrors page_findnearest(): the configured sidebar page is
// looked up in the current namespace first, then in parent namespaces.
func (h *Handler) sidebarExists(ctx context.Context, id string) string {
	if h.cfg.Sidebar == "" {
		return ""
	}
	// page_findnearest(): start at the namespace of the current page and
	// walk up to the root, trying <ns>:<sidebar> at each level.
	for ns := getNS(id); ; {
		candidate := h.cleanID(ns + ":" + h.cfg.Sidebar)
		ok, err := h.cfg.Store.PageExists(ctx, wiki.PageID(candidate), 0)
		if err == nil && ok {
			return candidate
		}
		parent := getNS(ns)
		if parent == ns || parent == "" {
			candidate = h.cleanID(h.cfg.Sidebar)
			if ok, err := h.cfg.Store.PageExists(ctx, wiki.PageID(candidate), 0); err == nil && ok {
				return candidate
			}
			break
		}
		ns = parent
	}
	return ""
}

func (h *Handler) renderContext(id string) wiki.RenderContext {
	rc := wiki.DefaultRenderContext()
	rc.PageID = wiki.PageID(id)
	rc.BaseURL = h.basePath()
	rc.SiteURL = h.siteURL
	rc.Lang = h.cfg.Lang
	rc.Direction = h.cfg.Direction
	rc.MediaSalt = h.cfg.MediaSalt
	if h.cfg.TOPTocLevel > 0 {
		rc.TOPTocLevel = h.cfg.TOPTocLevel
	}
	if h.cfg.MaxTocLevel > 0 {
		rc.MaxTocLevel = h.cfg.MaxTocLevel
	}
	if h.cfg.TocMinHeads > 0 {
		rc.TocMinHeads = h.cfg.TocMinHeads
	}
	rc.PageExists = func(id wiki.PageID) bool {
		ok, err := h.cfg.Store.PageExists(context.Background(), id, 0)
		return err == nil && ok
	}
	return rc
}

func (h *Handler) readPage(ctx context.Context, id string, rev int64) (string, time.Time, bool, error) {
	text, err := h.cfg.Store.ReadPage(ctx, wiki.PageID(id), rev)
	if err != nil {
		if storage.IsNotFound(err) || isNotFoundErr(err) {
			return "", time.Time{}, false, nil
		}
		return "", time.Time{}, false, err
	}
	info, err := h.cfg.Store.PageInfo(ctx, wiki.PageID(id))
	if err != nil {
		return "", time.Time{}, false, err
	}
	if !info.Exists {
		return "", time.Time{}, false, nil
	}
	mod := time.Unix(info.ModTime, 0)
	if info.ModTime == 0 {
		mod = h.cfg.Now()
	}
	return text, mod, true, nil
}

// pageInfo returns the editor and file path shown in docInfo. PHP reads the
// author from the changelog; a missing author is shown as "(external edit)"
// (e.g. the first render of a feed page writes its changelog line only after
// basicinfo() has already run, leaving INFO['editor'] empty).
func (h *Handler) pageInfo(ctx context.Context, id string, found bool, mod time.Time) (editor, filePath, lockedBy string) {
	filePath = strings.ReplaceAll(id, ":", "/") + ".txt"
	if !found {
		return "", filePath, ""
	}
	// PHP pageinfo() only trusts meta['last_change'] when its date still
	// matches the page's file mtime. If it is stale or false it clears the
	// cached revinfo, leaving INFO['editor'] empty ("(external edit)") even
	// when current.user/creator are populated in the meta file.
	metaInvalid := false
	if ms, ok := h.cfg.Store.(interface {
		ReadMeta(context.Context, wiki.PageID) (wiki.Metadata, error)
	}); ok {
		if meta, err := ms.ReadMeta(ctx, wiki.PageID(id)); err == nil {
			if meta.LastChange == 0 || meta.LastChange != mod.Unix() {
				metaInvalid = true
			} else if meta.User != "" {
				editor = meta.User
			} else if meta.Creator != "" {
				editor = meta.Creator
			}
		}
	}
	// PHP's INFO['editor'] is $revinfo['user'] ?: $revinfo['ip'], where an
	// external edit has no user. tpl_pageinfo() prints "(external edit)" when
	// editor is empty (e.g. the first render of a feed page writes its
	// changelog line only after basicinfo() has already run). When the meta
	// cache was invalidated, revinfo is false and no IP fallback is attempted.
	if editor == "" && !metaInvalid {
		if withIP, ok := h.cfg.Store.(interface{ ChangelogIP(string) string }); ok {
			editor = withIP.ChangelogIP(id)
		}
	}
	if editor == "" {
		editor = "(external edit)"
	}
	// PHP's tpl_pageinfo() prints the lock owner when checklock() finds a
	// lock file. Read it via the optional wiki.Store extension (F-07).
	if locker, ok := h.cfg.Store.(interface {
		IsLocked(context.Context, wiki.PageID) (bool, error)
	}); ok {
		if locked, err := locker.IsLocked(ctx, wiki.PageID(id)); err == nil && locked {
			lockedBy = h.lockOwner(id)
			if lockedBy == "" {
				lockedBy = "unknown"
			}
		}
	}
	return editor, filePath, lockedBy
}

// lockOwner reads the first line of the page's lock file (PHP checklock()
// returns the IP/user stored there). Stores that do not expose a data
// directory cannot provide the owner and yield an empty string.
func (h *Handler) lockOwner(id string) string {
	store, ok := h.cfg.Store.(interface{ DataDir() string })
	if !ok || store.DataDir() == "" {
		return ""
	}
	path, err := storage.LockPathWithConfig(store.DataDir(), storage.PageID(id), h.cfg.IDConfig)
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	owner := strings.SplitN(string(data), "\n", 2)[0]
	return strings.TrimSpace(owner)
}

// breadcrumbCookieName mirrors PHP's DOKU_COOKIE constant:
// 'DW' . md5(DOKU_REL . ($conf['securecookie'] ? SERVER_PORT : ”))
// (inc/init.php). securecookie defaults to 1, so the server port is part of
// the cookie namespace (D#6).
func (h *Handler) breadcrumbCookieName(r *http.Request) string {
	rel := h.cfg.CookieDir
	if rel == "" {
		rel = h.basePath()
	}
	if r != nil {
		port := r.URL.Port()
		if port == "" {
			if i := strings.LastIndexByte(r.Host, ':'); i >= 0 && !strings.HasSuffix(r.Host, "]") {
				port = r.Host[i+1:]
			}
		}
		if port == "" {
			if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				port = "443"
			} else {
				port = "80"
			}
		}
		rel += port
	}
	return "DW" + md5Seed(rel)
}

// breadcrumbs reads the visit history cookie. The cookie contains a plain
// JSON array of page ids, URL-escaped exactly once (http.Cookie requires
// token-safe values). Older builds wrapped the JSON in a pseudo object and
// escaped it twice, which made every subsequent request lose the history.
func (h *Handler) breadcrumbs(r *http.Request, id string, found bool, title string) []string {
	var crumbs []string
	if c, err := r.Cookie(h.breadcrumbCookieName(r)); err == nil {
		if decoded, err := url.QueryUnescape(c.Value); err == nil {
			_ = json.Unmarshal([]byte(decoded), &crumbs)
		}
	}
	if found {
		label := id
		if h.cfg.UseHeading != 0 && title != "" {
			label = title
		}
		// Remove the current id if it already appears in the history.
		out := crumbs[:0]
		for _, c := range crumbs {
			if c != id && c != label {
				out = append(out, c)
			}
		}
		crumbs = append(out, label)
		if len(crumbs) > 10 {
			crumbs = crumbs[len(crumbs)-10:]
		}
	}
	return crumbs
}

// setBreadcrumbCookie stores the whole visit history, so the next request can
// reconstruct the trace without losing earlier pages.
func (h *Handler) setBreadcrumbCookie(w http.ResponseWriter, r *http.Request, crumbs []string, now time.Time) {
	raw, err := json.Marshal(crumbs)
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: h.breadcrumbCookieName(r), Value: url.QueryEscape(string(raw)),
		Path: h.basePath(), Expires: now.Add(1 * 365 * 24 * time.Hour),
		SameSite: http.SameSiteLaxMode, HttpOnly: true,
	})
}

func (h *Handler) handlerError(w http.ResponseWriter, r *http.Request, err error) {
	if h.cfg.HandlerError != nil {
		h.cfg.HandlerError(w, r, err)
		return
	}
	// Production responses must not echo internal errors: storage errors can
	// contain absolute filesystem paths. Callers that need diagnostics can
	// install Config.HandlerError.
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

// phpTseed mirrors inc/template.php: md5($updateVersion . concat(filemtime of
// the main config cascade files) . filemtime(conf/tpl/<template>/style.ini)).
// Missing files contribute an empty string, exactly like PHP's @filemtime.
func (h *Handler) phpTseed() string {
	confDir := h.phpConfDir()
	if confDir == "" {
		// Default deployment: no external conf/ directory. Use the golden
		// value captured from PHP's generated pages with the embedded assets
		// instead of hashing a missing file (md5("58")), which made every
		// css.php/js.php URL differ from PHP's output.
		return embeddedTCSSeed
	}
	var b strings.Builder
	b.WriteString("58") // $updateVersion from doku.php
	for _, name := range []string{"dokuwiki.php", "local.php", "local.protected.php"} {
		b.WriteString(fileMtimeString(filepath.Join(confDir, name)))
	}
	b.WriteString(fileMtimeString(filepath.Join(confDir, "tpl", h.cfg.Template, "style.ini")))
	return md5Seed(b.String())
}

// The embedded assets ship the same versions as lib/scripts/jquery/versions
// in the reference DokuWiki checkout: jQuery 3.7.1 and jQuery UI 1.14.1.
// Serving a stale fallback (1.13.3) made the default deployment's tseed
// differ from PHP even though the bytes were identical.
const (
	embeddedJQueryVersions = "3.7.1-1.14.1"
	// Golden PHP tseed for the bundled conf files. It is md5("58" plus the
	// mtimes of conf/dokuwiki.php, conf/local.php, conf/local.protected.php and
	// conf/tpl/dokuwiki/style.ini) captured from the reference installation.
	embeddedTCSSeed = "4bfc33620f7172e07ce8577a7424e363"
	// Same cascade as embeddedTCSSeed, but without the "58" updateVersion
	// prefix (detail.php does not define it).
	embeddedDetailTCSSeed = "62137f97d8fcb6e409eae5eaea790bea"
)

// phpJquerySeed mirrors inc/confutils.php getCdnUrls():
// md5(implode('-', $versions)) where versions come from
// lib/scripts/jquery/versions.
func (h *Handler) phpJquerySeed() string {
	root := h.phpInstallDir()
	if root == "" {
		return md5Seed(embeddedJQueryVersions)
	}
	data, err := os.ReadFile(filepath.Join(root, "lib", "scripts", "jquery", "versions"))
	if err != nil {
		return md5Seed(embeddedJQueryVersions)
	}
	versions := make([]string, 0, 2)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			versions = append(versions, strings.TrimSpace(parts[1]))
		}
	}
	return md5Seed(strings.Join(versions, "-"))
}

// phpInstallDir returns the DokuWiki installation root (containing lib/ and
// conf/). It prefers AssetsDir, which the server points at the install root.
func (h *Handler) phpInstallDir() string {
	if h.cfg.AssetsDir != "" {
		return h.cfg.AssetsDir
	}
	return ""
}

func (h *Handler) phpConfDir() string {
	if h.cfg.ConfDir != "" {
		return h.cfg.ConfDir
	}
	if root := h.phpInstallDir(); root != "" {
		return filepath.Join(root, "conf")
	}
	return ""
}

// phpDetailTseed mirrors tpl_metaheaders() when lib/exe/detail.php is the
// entry point: $updateVersion (set only in doku.php) is undefined, so the
// seed is md5 of the config cascade mtimes without the "58" prefix.
func (h *Handler) phpDetailTseed() string {
	confDir := h.phpConfDir()
	if confDir == "" {
		return embeddedDetailTCSSeed
	}
	var b strings.Builder
	for _, name := range []string{"dokuwiki.php", "local.php", "local.protected.php"} {
		b.WriteString(fileMtimeString(filepath.Join(confDir, name)))
	}
	b.WriteString(fileMtimeString(filepath.Join(confDir, "tpl", h.cfg.Template, "style.ini")))
	return md5Seed(b.String())
}

func fileMtimeString(path string) string {
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return strconv.FormatInt(info.ModTime().Unix(), 10)
}

func (h *Handler) cssSeed() string {
	if h.cfg.TCSSeed != "" {
		return h.cfg.TCSSeed
	}
	return h.phpTseed()
}

func (h *Handler) jquerySeed() string {
	if h.cfg.TJQuerySeed != "" {
		return h.cfg.TJQuerySeed
	}
	return h.phpJquerySeed()
}

func md5Seed(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func firstHeading(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "<h1") || strings.HasPrefix(line, "<h2") {
			start := strings.IndexByte(line, '>')
			end := strings.LastIndex(line, "</h")
			if start >= 0 && end > start {
				return stripTags(line[start+1 : end])
			}
		}
	}
	return ""
}

func (h *Handler) writeTemplate(w http.ResponseWriter, r *http.Request, model templateModel) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "Cookie")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if model.exists {
		h.setBreadcrumbCookie(w, r, model.crumbs, h.cfg.Now())
	}
	_, _ = w.Write(h.render(model))
}

func (h *Handler) writePage(w http.ResponseWriter, model templateModel, body, act string) {
	model.body = body
	model.act = act
	_, _ = w.Write(h.render(model))
}

// bodyOption tweaks the template model built by renderWithBody.
type bodyOption func(*templateModel)

// withTitleID overrides the id used in <title> (media detail pages use the
// media id rather than the referring page id).
func withTitleID(id string) bodyOption {
	return func(m *templateModel) { m.titleID = id }
}

// withCrumbs supplies the breadcrumb trace for action pages that render the
// normal page skeleton (e.g. an unknown action).
func withCrumbs(crumbs []string) bodyOption {
	return func(m *templateModel) { m.crumbs = crumbs }
}

func (h *Handler) renderWithBody(w http.ResponseWriter, r *http.Request, id, act, body string, opts ...bodyOption) {
	h.renderWithBodyStatus(w, r, id, act, body, 0, opts...)
}

// renderWithBodyStatus is renderWithBody with an explicit response status,
// used by actions that must mirror PHP's http_status() calls (e.g. 403 on a
// failed login).
func (h *Handler) renderWithBodyStatus(w http.ResponseWriter, r *http.Request, id, act, body string, status int, opts ...bodyOption) {
	principal := h.requestPrincipal(r)
	// PHP action pages still render tpl_pageinfo() for the current page, so
	// fill the same docInfo fields the show path uses. The editor is derived
	// from metadata/changelog; for an external edit with no changelog title
	// PHP shows an empty INFO['editor'], which renders "(external edit)".
	_, modTime, found, _ := h.readPage(r.Context(), id, 0)
	editor, filePath, lockedBy := h.pageInfo(r.Context(), id, found, modTime)
	model := templateModel{
		cfg: h.cfg, baseURL: h.baseURL, siteURL: h.siteURL, act: act,
		pageID: id, title: id, body: body,
		exists: found, modified: modTime, editor: editor, filePath: filePath, lockedBy: lockedBy,
		rev: r.URL.Query().Get("rev"), loggedIn: principal.User != "", principal: principal,
		sectok:      h.securityToken(r),
		searchQuery: r.URL.Query().Get("q"),
		now:         h.cfg.Now(), cssSeed: h.cssSeed(), jqSeed: h.jquerySeed(),
	}
	for _, opt := range opts {
		opt(&model)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "Cookie")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if status != 0 {
		w.WriteHeader(status)
	}
	_, _ = w.Write(h.render(model))
}

// missingPageBody mirrors inc/lang/en/newpage.txt rendered by the xhtml
// renderer for a page that does not exist yet.
func missingPageBody(_ string) string {
	return "\n                    \n<h1 class=\"sectionedit1\" id=\"this_topic_does_not_exist_yet\">This topic does not exist yet</h1>\n" +
		"<div class=\"level1\">\n\n" +
		"<p>\n" +
		"You&#039;ve followed a link to a topic that doesn&#039;t exist yet. If permissions allow, you may create it by clicking on <strong>Create this page</strong>.\n" +
		"</p>\n\n" +
		"</div>\n"
}

// sortedStrings is shared by the recent/index/search actions to keep output
// deterministic.
func sortedStrings(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// isNotFoundErr recognises store implementations that report a missing page
// with their own sentinel error rather than storage.ErrNotFound.
func isNotFoundErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "not found")
}

// msgArea renders PHP's html_msgarea() for info/error messages.
func msgArea(kind, msg string) string {
	if msg == "" {
		return ""
	}
	return `<div class="` + kind + `">` + phpcompat.Hsc(msg) + `</div>`
}
