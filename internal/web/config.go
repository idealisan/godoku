// Package web implements DokuWiki's HTTP page view with the default
// "dokuwiki" template. The HTML emitted here is designed to be byte-for-byte
// compatible with the PHP reference (see internal/web/testdata/*.html).
package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// MailConfig configures the transport used for account mails.
type MailConfig struct {
	SMTP         string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPTLS      bool
	Sendmail     string
	From         string
}

// Config configures a Handler.
type Config struct {
	// Store loads and stores wiki pages. Required. The full wiki.Store is used
	// so all actions (recent, revisions, search, edit, …) can share one
	// implementation; callers that only need page views can wrap a partial
	// implementation with an adapter.
	Store wiki.Store
	// Renderer renders wiki markup into XHTML. Required.
	Renderer wiki.Renderer
	// Auth resolves users and ACLs. Optional; when nil the PHP default
	// (no auth backend) forms and "not available" notices are shown.
	Auth wiki.Auth
	// Mail configures outgoing mail for register/resendpwd/profile_delete.
	Mail MailConfig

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
	// MediaSalt is $conf['securitysalt']; used for media resize tokens.
	MediaSalt string
	// TOC thresholds (conf: toptoclevel, maxtoclevel, tocminheads).
	TOPTocLevel int
	MaxTocLevel int
	TocMinHeads int
	Tagline     string
	Sidebar     string // default "sidebar"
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

	// ConfDir points at a DokuWiki conf/ directory. When set, style.ini
	// overrides, plugin enable/disable state, users and ACLs are read from it.
	ConfDir string
	// CookieDir mirrors $conf['cookiedir'] (defaults to DOKU_REL).
	CookieDir string
	// UncompressedAssets disables the PHP default $conf['compress']=1 for
	// css.php/js.php (useful for debugging).
	UncompressedAssets bool
	// CompressCSS / CompressJS mirror $conf['compress'] for the byte-compat
	// compressed output; NewHandler sets both true unless UncompressedAssets
	// is set.
	CompressCSS bool
	CompressJS  bool
	// CSSDataURI mirrors $conf['cssdatauri'] (default 512): maximum byte size
	// of images embedded as data: URIs in generated CSS.
	CSSDataURI int
	// CSSFeed is true when generating the feed stylesheet (s=feed).
	CSSFeed bool
	// JSLang is the $lang['js'] array embedded by js.php.
	JSLang map[string]any
	// FeedRecent mirrors $conf['recent']; default 20 in the reference conf.
	FeedRecent int
	// FeedType mirrors $conf['rss_type'] (rss1 by default).
	FeedType string
	// Sitemap mirrors $conf['sitemap'] (days; 0 disables generation). The
	// Sitemap menu link omits rel=nofollow on the start page only when a
	// sitemap is actually produced.
	Sitemap int
	// UseACL mirrors $conf['useacl']. It controls whether the user-tools
	// menu is rendered at all.
	UseACL bool
	// DisableActions mirrors $conf['disableactions'] (comma separated).
	// Disabled actions fall back to "show" and lose their menu entries.
	DisableActions string
	// OnInstalled is called synchronously and exactly once after install.php
	// has written a complete configuration. The server uses it to rebuild
	// its handler in-process so the next request already sees the new
	// settings, matching PHP's per-request include of conf/local.php.
	OnInstalled func()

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

// actionOK mirrors PHP's actionOK(): a comma separated disableactions list
// disables exactly the named actions.
func (c Config) actionOK(action string) bool {
	if c.DisableActions == "" {
		return true
	}
	for _, disabled := range strings.Split(c.DisableActions, ",") {
		if strings.TrimSpace(disabled) == action {
			return false
		}
	}
	return true
}
