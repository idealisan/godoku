package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Handler serves DokuWiki-compatible page views.
type Handler struct {
	cfg Config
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
	if cfg.TCSSeed == "" {
		cfg.TCSSeed = defaultCSSSeed
	}
	if cfg.TJQuerySeed == "" {
		cfg.TJQuerySeed = defaultJQSeed
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Handler{cfg: cfg}, nil
}

// ServeHTTP implements http.Handler. It supports:
//
//   - /doku.php?id=<page>[&do=show]  — the standard page view
//   - /<namespace>/<page>            — clean URLs, mapped to <namespace>:<page>
//   - /lib/...                       — static assets
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/lib/") {
		h.serveAsset(w, r)
		return
	}
	if path == "/doku.php" || path == "/index.php" {
		h.servePage(w, r)
		return
	}
	if strings.HasPrefix(path, "/") && path != "/" {
		h.serveCleanPage(w, r)
		return
	}
	h.servePage(w, r)
}

func (h *Handler) servePage(w http.ResponseWriter, r *http.Request) {
	id := cleanID(r.URL.Query().Get("id"))
	if id == "" {
		id = h.cfg.StartPage
	}
	do := r.URL.Query().Get("do")
	// Only do=show (and the default empty action) is implemented. Other
	// actions are deliberately documented as gaps rather than faked.
	if do != "" && do != "show" {
		http.Error(w, "web: action "+do+" not implemented", http.StatusNotImplemented)
		return
	}
	h.renderPage(w, r, id)
}

func (h *Handler) serveCleanPage(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, h.basePath())
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		h.renderPage(w, r, h.cfg.StartPage)
		return
	}
	// DokuWiki's clean URLs use '/' between namespaces. PHP's built-in
	// server router (index.php) uses the raw SCRIPT_NAME as the ID, which
	// keeps the slash; the conventional .htaccess rewrite turns it into ':'.
	id := cleanID(strings.ReplaceAll(path, "/", ":"))
	h.renderPage(w, r, id)
}

func (h *Handler) renderPage(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	_ = ctx
	text, modTime, found, err := h.cfg.Store.ReadPage(id)
	if err != nil {
		if h.cfg.HandlerError != nil {
			h.cfg.HandlerError(w, r, err)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	title := id
	var body, toc string
	if found {
		page, err := h.cfg.Renderer.RenderPage(id, text, modTime)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		body = page.Body
		toc = page.TOC
	} else {
		body = missingPageBody(id)
	}
	editor := ""
	filePath := strings.ReplaceAll(id, ":", "/") + ".txt"
	if found {
		editor = "127.0.0.1" // DokuWiki's external-edit default for file-based pages
	}
	model := templateModel{
		cfg:      h.cfg,
		pageID:   id,
		title:    title,
		body:     body,
		toc:      toc,
		exists:   found,
		modified: modTime,
		editor:   editor,
		filePath: filePath,
		crumbs:   []string{id},
		now:      h.cfg.Now(),
		cssSeed:  h.cfg.TCSSeed,
		jqSeed:   h.cfg.TJQuerySeed,
	}
	if !found {
		model.crumbs = nil
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "Cookie")
	_, _ = w.Write(h.render(model))
}

// missingPageBody returns the XHTML DokuWiki renders for a page that does not
// exist yet (inc/lang/en/newpage.txt rendered by the xhtml renderer).
func missingPageBody(_ string) string {
	return "\n                    \n<h1 class=\"sectionedit1\" id=\"this_topic_does_not_exist_yet\">This topic does not exist yet</h1>\n" +
		"<div class=\"level1\">\n\n" +
		"<p>\n" +
		"You&#039;ve followed a link to a topic that doesn&#039;t exist yet. If permissions allow, you may create it by clicking on <strong>Create this page</strong>.\n" +
		"</p>\n\n" +
		"</div>\n"
}
