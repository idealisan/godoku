// Package web implements DokuWiki's HTTP page view with the default
// "dokuwiki" template. The HTML emitted here is designed to be byte-for-byte
// compatible with the PHP reference (see internal/web/testdata/*.html).
package web

import (
	"net/http"
	"time"

	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// Config configures a Handler.
type Config struct {
	// Store loads and stores wiki pages. Required. The full wiki.Store is used
	// so all actions (recent, revisions, search, edit, …) can share one
	// implementation; callers that only need page views can wrap a partial
	// implementation with an adapter.
	Store wiki.Store
	// Renderer renders wiki markup into XHTML. Required.
	Renderer wiki.Renderer

	// AssetsDir is the root of a DokuWiki installation (containing lib/).
	// When empty, the complete lib/ tree embedded in the package is used.
	// It must contain lib/tpl/dokuwiki, lib/scripts and lib/images.
	AssetsDir string

	// BasePath is the URL prefix of the wiki, e.g. "/" (default) or "/wiki/".
	BasePath string
	// BaseURL is the absolute URL corresponding to BasePath. When empty it is
	// derived from the incoming request (scheme/host + BasePath).
	BaseURL string
	// SiteURL is the absolute URL of the wiki root, used for canonical URLs
	// on the start page. When empty it equals BaseURL.
	SiteURL string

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
	// License is the DokuWiki license id (default "cc-by-nc-sa").
	License string
	// UseHeading: 0 = page ids in navigation/titles, 1 = first page heading.
	UseHeading int
	// IndexDelay is the minimum age of a page before robots are allowed to
	// index it. Default is five days, as in conf/dokuwiki.php.
	IndexDelay time.Duration
	// TCSSeed, TJQuerySeed override the MD5 cache keys used in CSS/JS URLs.
	// When empty they are computed from the file mtimes of the active assets
	// (matching PHP's tpl_metaheaders()). Tests can set them explicitly.
	TCSSeed     string
	TJQuerySeed string

	// JSInfo holds extra fields injected into the JSINFO object.
	JSInfo map[string]any

	// IDConfig mirrors $conf['sepchar'], ['useslash'], ['deaccent'] and
	// ['fnencode'] for cleanID() and file path resolution.
	IDConfig storage.IDConfig

	// Now is used for volatile fields (taskrunner timestamp and date
	// formatting); tests override it to make output deterministic.
	Now func() time.Time

	// HandlerError is called on internal errors. Optional.
	HandlerError func(http.ResponseWriter, *http.Request, error)
}
