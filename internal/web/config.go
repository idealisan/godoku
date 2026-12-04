// Package web implements DokuWiki's HTTP page view with the default
// "dokuwiki" template. The HTML emitted here is designed to be byte-for-byte
// compatible with the PHP reference (see internal/web/testdata/*.html).
package web

import (
	"net/http"
	"time"
)

// Config configures a Handler.
type Config struct {
	// Store loads and checks wiki pages. Required.
	Store PageStore
	// Renderer renders wiki markup into XHTML. Required.
	Renderer PageRenderer

	// AssetsDir is the root of the static assets served under /lib/. When
	// empty, assets are served from the "assets" directory embedded in the
	// package (or from testdata/assets during tests). It must contain the
	// usual DokuWiki layout: lib/tpl/dokuwiki, lib/scripts, lib/images.
	AssetsDir string

	// BasePath is the URL prefix of the wiki, e.g. "/" (default) or "/wiki/".
	BasePath string

	// Site config values. Defaults match conf/dokuwiki.php of the reference.
	Title     string // default "DokuWiki"
	Lang      string // default "en"
	Direction string // default "ltr"
	Template  string // default "dokuwiki"
	StartPage string // default "start"
	Tagline   string
	Sidebar   string // default "sidebar"
	// ThemeColor is emitted in the theme-color meta tag. Default "#008800".
	ThemeColor string
	// TCSSeed, TJQuerySeed are the tseed values used in CSS/JS URLs. If
	// empty, deterministic placeholders are used; see KNOWN_GAPS.md.
	TCSSeed     string
	TJQuerySeed string

	// CSSVersion is used in the inline script that replaces the no-js class.
	// Leave empty to use a fixed default.
	JSInfo map[string]any

	// Now is used for volatile fields (taskrunner timestamp and date
	// formatting); tests override it to make output deterministic.
	Now func() time.Time

	// HandlerError is called on internal errors. Optional.
	HandlerError func(http.ResponseWriter, *http.Request, error)
}

// PageStore is the subset of wiki.Store needed by the web handler. Defining
// it locally avoids a hard dependency on internal/storage.
type PageStore interface {
	ReadPage(pageID string) (text string, modTime time.Time, found bool, err error)
	PageExists(pageID string) (bool, error)
}

// PageRenderer converts wiki markup to the XHTML fragment that DokuWiki's
// tpl_content() emits. The returned PageHTML can include a TOC and section
// edit buttons; see ParsePageHTML.
type PageRenderer interface {
	RenderPage(pageID, text string, modTime time.Time) (PageHTML, error)
}

// PageHTML is the rendered body of a wiki page, split into the pieces the
// template needs to place into the page.
type PageHTML struct {
	// TOC is the nested list of headings (already rendered <ul class="toc">…).
	TOC string
	// Body is the XHTML between the section headers and the section edit
	// buttons, exactly as rendered by DokuWiki's xhtml renderer.
	Body string
}
