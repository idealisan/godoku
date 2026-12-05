// Package parser implements a DokuWiki markup renderer in Go that is
// byte-compatible with the PHP reference implementation (inc/parser/xhtml.php).
package parser

import "github.com/idealisan/godoku/internal/wiki"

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
	// Lang is the interface language ($conf['lang']).
	Lang string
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
	// KeepDeaccent disables the PHP default Latin deaccenting in cleanID.
	KeepDeaccent bool
	// PageExists resolves internal link existence. Nil treats all pages as
	// missing (the golden-fixture default).
	PageExists wiki.PageExistsFunc
	// MediaExists resolves media ID existence for non-image media links.
	MediaExists func(string) bool
	// MediaSize resolves a media file's size in bytes. A zero size with
	// exists=false means "unknown". When set, mediaSize() uses this value
	// instead of the hardcoded golden-fixture fallback, so production renders
	// can show the same " (7.7 KB)" title suffix as PHP for linkonly media.
	MediaSize func(id string) (size int64, exists bool)
	// FootnoteStart pins the first footnote ID. Render numbers footnotes from
	// 1 per request unless this is set to a positive value. RenderText (the
	// golden-fixture path) uses the process-wide PHP static counter instead.
	FootnoteStart int
	// FeedFetch overrides the live feed fetcher. It receives the feed URL and
	// returns the raw feed bytes. Nil uses the default live HTTP fetch.
	// Golden tests use this to feed deterministic local fixtures.
	FeedFetch func(url string) ([]byte, error)
	// PluginDir points at DokuWiki's lib/plugins directory. It is used by the
	// ~~INFO:…~~ syntax plugin to list installed plugins from their
	// plugin.info.txt files. Nil/empty means no plugin data is available and
	// PHP's "no info about …" fallback is emitted. Production callers must
	// inject this path: it is not derivable from wiki.RenderContext. Render
	// inherits the configured value automatically.
	PluginDir string
	// TOPTocLevel/MaxTocLevel/TocMinHeads mirror the PHP TOC thresholds.
	TOPTocLevel int
	MaxTocLevel int
	TocMinHeads int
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
		Entities:        map[string]string{},
		Smileys:         defaultSmileys(),
		MaxSectionLevel: 3,
		RelNofollow:     true,
		TOPTocLevel:     1,
		MaxTocLevel:     3,
		TocMinHeads:     3,
		ExistingMedia: map[string]bool{
			"wiki:dokuwiki-128.png": true,
		},
		// Pages present in the PHP reference data dir at golden-generation
		// time. page_exists() is injected through Config so golden tests and
		// production both resolve existence consistently.
		PageExists: func(id wiki.PageID) bool {
			switch string(id) {
			case "wiki:dokuwiki", "wiki:syntax":
				return true
			}
			return false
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

// defaultAcronyms mirrors conf/acronyms.conf exactly. The PHP lexer uses this
// table to decide which words become <abbr> elements, so extra entries (for
// example PHP, JSON or SQL, which are not in the reference configuration)
// would produce abbr markup the reference renderer never emits. Keep the
// table in sync with the reference file; see TestDefaultAcronymsMatchReference.
func defaultAcronyms() map[string]string {
	return map[string]string{
		"ACL": "Access Control List", "AFAICS": "As far as I can see",
		"AFAIK": "As far as I know", "AFAIR": "As far as I remember",
		"API": "Application Programming Interface", "ASAP": "As soon as possible",
		"ASCII": "American Standard Code for Information Interchange",
		"BTW":   "By the way", "CMS": "Content Management System",
		"CSS": "Cascading Style Sheets", "DNS": "Domain Name System",
		"EOF": "End of file", "EOL": "End of line", "EOM": "End of message",
		"EOT": "End of text", "FAQ": "Frequently Asked Questions",
		"FTP": "File Transfer Protocol", "FOSS": "Free & Open-Source Software",
		"FLOSS": "Free/Libre and Open Source Software", "FUD": "Fear, Uncertainty, and Doubt",
		"FYI": "For your information", "GB": "Gigabyte", "GHz": "Gigahertz",
		"GPL": "GNU General Public License", "GUI": "Graphical User Interface",
		"HTML": "HyperText Markup Language", "IANAL": "I am not a lawyer (but)",
		"IE": "Internet Explorer", "IIRC": "If I remember correctly",
		"IMHO": "In my humble opinion", "IMO": "In my opinion",
		"IOW": "In other words", "IRC": "Internet Relay Chat",
		"IRL": "In real life", "KISS": "Keep it simple stupid",
		"LAN": "Local Area Network", "LGPL": "GNU Lesser General Public License",
		"LOL": "Laughing out loud", "MathML": "Mathematical Markup Language",
		"MB": "Megabyte", "MHz": "Megahertz",
		"MSIE": "Microsoft Internet Explorer", "OMG": "Oh my God",
		"OS": "Operating System", "OSS": "Open Source Software",
		"OTOH": "On the other hand", "PITA": "Pain in the Ass",
		"RFC": "Request for Comments", "ROTFL": "Rolling on the floor laughing",
		"RTFM": "Read The Fine Manual", "spec": "specification",
		"TIA": "Thanks in advance", "TL;DR": "Too long; didn't read",
		"TOC": "Table of Contents", "URI": "Uniform Resource Identifier",
		"URL": "Uniform Resource Locator", "W3C": "World Wide Web Consortium",
		"WTF?": "What the f***", "WYSIWYG": "What You See Is What You Get",
		"YMMV": "Your mileage may vary",
	}
}

// defaultEntities mirrors conf/entities.conf. Order is significant.
var defaultEntities = [][2]string{
	{"<->", "↔"}, {"->", "→"}, {"<-", "←"}, {"<=>", "⇔"}, {"=>", "⇒"}, {"<=", "⇐"},
	{">>", "»"}, {"<<", "«"}, {"---", "—"}, {"--", "–"}, {"(c)", "©"}, {"(tm)", "™"},
	{"(r)", "®"}, {"...", "…"},
}

// defaultSmileys mirrors conf/smileys.conf.
func defaultSmileys() map[string]string {
	return map[string]string{
		"8-)": "cool.svg", "8-O": "eek.svg", "8-o": "eek.svg", ":-(": "sad.svg",
		":-)": "smile.svg", "=)": "smile2.svg", ":-/": "doubt.svg", ":-\\": "doubt2.svg",
		":-?": "confused.svg", ":-D": "biggrin.svg", ":-P": "razz.svg", ":-o": "surprised.svg",
		":-O": "surprised.svg", ":-x": "silenced.svg", ":-X": "silenced.svg",
		":-|": "neutral.svg", ";-)": "wink.svg", "m(": "facepalm.svg", "^_^": "fun.svg",
		":?:": "question.svg", ":!:": "exclaim.svg", "LOL": "lol.svg",
		"FIXME": "fixme.svg", "DELETEME": "deleteme.svg",
	}
}
