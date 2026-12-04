// Package parser implements a DokuWiki markup renderer in Go that is
// byte-compatible with the PHP reference implementation (inc/parser/xhtml.php).
package parser

// Config pins the environment-dependent parts of the rendered output so that
// golden fixtures generated from the PHP implementation are reproducible.
//
// The defaults match the fixture generator in testdata/generate.php.
type Config struct {
	// BaseURL is DOKU_BASE, e.g. "/wiki/".
	BaseURL string
	// SiteURL is DOKU_URL, e.g. "https://wiki.example.com/wiki/".
	SiteURL string
	// PageID is the ID of the page being rendered ($ID).
	PageID string
	// MediaSalt is the salt used for media resize tokens (auth_cookiesalt()).
	MediaSalt string
	// Interwiki maps shortcuts to URL templates containing "{NAME}".
	Interwiki map[string]string
	// Smileys maps smiley markup to image file names.
	Smileys map[string]string
	// Entities maps text replacements (e.g. "(c)") to HTML.
	Entities map[string]string
	// Acronyms maps uppercase words to their descriptions.
	Acronyms map[string]string
	// MaxSectionLevel is $conf['maxseclevel']; headings above this level do
	// not get section edit markers.
	MaxSectionLevel int
	// PageExists resolves internal links against the store.
	PageExists func(string) bool
	// ExistingMedia lists media IDs that exist in the reference data dir.
	ExistingMedia map[string]bool
	// RelNofollow is $conf['relnofollow'].
	RelNofollow bool
	// TargetExtern is $conf['target']['extern'].
	TargetExtern string
	// TargetWiki is $conf['target']['wiki'].
	TargetWiki string
	// TargetInterwiki is $conf['target']['interwiki'].
	TargetInterwiki string
	// UseSlash is $conf['useslash'].
	UseSlash bool
}

// DefaultConfig returns the configuration used to generate the golden
// fixtures in testdata/.
func DefaultConfig() Config {
	return Config{
		BaseURL:         "/wiki/",
		SiteURL:         "https://wiki.example.com/wiki/",
		PageID:          "test:page",
		MediaSalt:       "test",
		Interwiki:       defaultInterwiki(),
		Acronyms:        defaultAcronyms(),
		MaxSectionLevel: 3,
		RelNofollow:     true,
		ExistingMedia: map[string]bool{
			"wiki:dokuwiki-128.png": true,
		},
	}
}

func defaultInterwiki() map[string]string {
	return map[string]string{
		"doku":       "https://www.dokuwiki.org/",
		"wiki":       "https://en.wikipedia.org/wiki/{NAME}",
		"this":       "{NAME}",
		"php":        "https://www.php.net/{NAME}",
		"google":     "https://www.google.com/search?q={NAME}",
		"bug":        "https://bugs.dokuwiki.org/index.php?do=details&task_id={NAME}",
		"rfc":        "https://www.rfc-editor.org/rfc/rfc{NAME}.html",
		"wp":         "https://en.wikipedia.org/wiki/{NAME}",
		"github":     "https://github.com/{NAME}",
		"amazon":     "https://www.amazon.com/s?k={NAME}",
		"sb":         "https://www.splitbrain.org/go/{NAME}",
		"metawiki":   "https://meta.wikimedia.org/wiki/{NAME}",
		"wiktionary": "https://en.wiktionary.org/wiki/{NAME}",
	}
}

// defaultAcronyms mirrors conf/acronyms.conf entries used by the bundled
// wiki pages.
func defaultAcronyms() map[string]string {
	return map[string]string{
		"HTML": "HyperText Markup Language",
		"URL":  "Uniform Resource Locator",
		"URI":  "Uniform Resource Identifier",
		"API":  "Application Programming Interface",
		"CSS":  "Cascading Style Sheets",
		"FAQ":  "Frequently Asked Questions",
		"RFC":  "Request for Comments",
		"TOC":  "Table of Contents",
		"ACL":  "Access Control List",
		"GUI":  "Graphical User Interface",
		"OS":   "Operating System",
	}
}
