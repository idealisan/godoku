// Package site holds the unified site configuration shared by cmd, adapters
// and the individual layers. It replaces the scattered hard-coded values in
// the original cmd/godoku/main.go (audit #5/#6/#7).
//
// This package intentionally has no dependencies on storage/parser/web/auth
// so it compiles independently while those layers are being updated. The
// conversion to layer-specific configs lives in internal/adapters.
package site

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// Config is the single source of truth for site-wide settings. Defaults match
// conf/dokuwiki.php in the PHP reference.
type Config struct {
	// DataDir contains the DokuWiki data/ subdirectories.
	DataDir string
	// AssetsDir is the root of lib/ assets; empty uses embedded assets.
	AssetsDir string
	// PluginDir is the path to lib/plugins, used by the ~~INFO:syntaxplugins~~
	// macro to list installed plugins. Empty derives <root>/lib/plugins from
	// AssetsDir via PluginDirPath.
	PluginDir string
	// BaseURL is DOKU_BASE, the URL prefix of the wiki (default "/").
	BaseURL string
	// SiteURL is DOKU_URL, the absolute URL of the wiki.
	SiteURL string
	// Title is $conf['title'].
	Title string
	// Version is reported by wiki.getVersion.
	Version string
	// License is $conf['license']; passed through to the web template.
	License string
	// Lang is $conf['lang'].
	Lang string
	// Direction is the HTML text direction ("ltr" or "rtl").
	Direction string
	// Template is $conf['template'].
	Template string
	// StartPage is $conf['start'].
	StartPage string
	// TOC thresholds: $conf['toptoclevel'], ['maxtoclevel'], ['tocminheads'].
	TOPTocLevel int
	MaxTocLevel int
	TocMinHeads int
	// MaxSectionLevel is $conf['maxseclevel'].
	MaxSectionLevel int
	// FNEncode, UseSlash and Deaccent drive storage.IDConfig.
	FNEncode string
	UseSlash bool
	// Deaccent uses DokuWiki's sentinel convention: -1 = keep (deaccent=0),
	// 0 = PHP default (deaccent=1), 1 = deaccent, 2 = romanize.
	Deaccent int
	// SecuritySalt is $conf['securitysalt'] (used for media tokens). When
	// empty, EffectiveSecuritySalt reads data/meta/_htcookiesalt2 (PHP's
	// auth_cookiesalt()); the empty default lets that file win.
	SecuritySalt string
	// RememberMe mirrors $conf['rememberme']. The login form's "r" checkbox
	// still decides whether a particular login is sticky; this flag only
	// supplies PHP's configuration default.
	RememberMe bool
	// MetaDir is the DokuWiki data/meta directory. Passing it to the auth
	// layer makes cookie encryption byte-compatible with PHP by reading
	// _htcookiesalt2 from the real data directory.
	MetaDir string
	// Remote enables the XML-RPC / JSON-RPC endpoints. PHP's default is 0
	// ($conf['remote']); callers must opt in with -remote.
	Remote bool
	// RemoteUser is $conf['remoteuser'] (comma separated user/group list;
	// PHP's default "!!not set!!" disables remote access).
	RemoteUser string
	// ACLFile is the path to conf/acl.auth.php.
	ACLFile string
	// UsersFile is the path to conf/users.auth.php.
	UsersFile string
	// ConfDir is the path to the DokuWiki conf/ directory (style.ini
	// overrides, plugin enable/disable state).
	ConfDir string
	// Mail transport settings for account mails.
	SMTPServer   string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPTLS      bool
	Sendmail     string
	MailFrom     string
	// UseACL enables ACL checks.
	UseACL bool
	// Superuser / Manager are comma separated user/group rules.
	Superuser string
	Manager   string
	// DisableActions mirrors $conf['disableactions']: a comma separated
	// list of actions the wiki refuses to run (e.g. "register").
	DisableActions string
	// CaseSensitive controls the auth backend's username matching.
	CaseSensitive bool
	// Passcrypt mirrors $conf['passcrypt'] (bcrypt by default).
	Passcrypt string
	// DefaultGroup mirrors $conf['defaultgroup'] (user by default).
	DefaultGroup string
	// Users is the parsed conf/users.auth.php database (login -> profile).
	Users map[string]UserInfo
	// Tagline and Sidebar are template settings.
	Tagline string
	Sidebar string
	// RelNofollow mirrors $conf['relnofollow'].
	RelNofollow bool
	// Recent mirrors $conf['recent']: number of recent changes shown by the
	// web UI and returned by the API's recent methods (PHP default 20).
	Recent int
	// UseHeading mirrors $conf['useheading']: use a page's first heading as
	// its display name (PHP default 0).
	UseHeading bool
	// Sitemap mirrors $conf['sitemap']: generation interval in days for a
	// Google sitemap (PHP default 0 = disabled). When 0 the sitemap action's
	// link omits rel="nofollow" on the start page, matching PHP.
	Sitemap int
	// FeedType mirrors $conf['rss_type'] (PHP default "rss1").
	FeedType string
	// TCSSeed / TJQuerySeed override the CSS/JS cache seeds in templates.
	// Empty means derived from the assets (PHP default).
	TCSSeed     string
	TJQuerySeed string
	// Now makes volatile template fields deterministic in tests.
	Now func() time.Time
}

// UserInfo is the subset of a user record needed by the auth layer. It is
// declared here so site has no dependency on internal/auth.
type UserInfo struct {
	Name   string
	Mail   string
	Groups []string
}

// buildVersion is computed once at init so it is stable within a process.
var buildVersion = computeBuildVersion()

// BuildVersion returns the DokuWiki-style version string derived from Go's
// build information. It mirrors getVersionData(): when built from a VCS
// checkout, use the revision and commit date; for a tagged module build use
// the module version; otherwise fall back to the build date so the value is
// never the opaque "Git unknown" (PHP's getVersionData() reports that only
// when it cannot run git and cannot read .git/HEAD either).
func BuildVersion() string { return buildVersion }

func computeBuildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if ok {
		vcsRev, vcsTime := "", ""
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				vcsRev = s.Value
			case "vcs.time":
				vcsTime = s.Value
			}
		}
		if vcsRev != "" {
			rev := vcsRev
			if len(rev) > 7 {
				rev = rev[:7]
			}
			date := vcsTime
			if len(date) > 10 {
				date = date[:10]
			}
			if date != "" {
				return "Git " + date + " (" + rev + ")"
			}
			return "Git (" + rev + ")"
		}
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			return "Release " + info.Main.Version
		}
	}
	// No VCS stamping (e.g. go run, or the Go tool did not embed VCS info).
	// Report the build date, matching PHP's "Git YYYY-MM-DD" shape.
	return "Git " + time.Now().UTC().Format("2006-01-02")
}

// Default returns a Config populated with DokuWiki's default values.
func Default() Config {
	return Config{
		BaseURL:         "/",
		SiteURL:         "http://localhost:8080/",
		Title:           "DokuWiki",
		Version:         BuildVersion(),
		License:         "cc-by-nc-sa",
		Lang:            "en",
		Direction:       "ltr",
		Template:        "dokuwiki",
		StartPage:       "start",
		TOPTocLevel:     1,
		MaxTocLevel:     3,
		TocMinHeads:     3,
		MaxSectionLevel: 3,
		FNEncode:        "url",
		Deaccent:        0,
		// SecuritySalt is deliberately empty so the secure cookie salt file
		// is used once DataDir/MetaDir are known (see EffectiveSecuritySalt).
		SecuritySalt: "",
		RememberMe:   false,
		Remote:       false,
		RemoteUser:   "!!not set!!",
		Superuser:    "!!not set!!",
		Manager:      "!!not set!!",
		Passcrypt:    "bcrypt",
		DefaultGroup: "user",
		Sidebar:      "sidebar",
		RelNofollow:  true,
		Recent:       20,
		UseHeading:   false,
		Sitemap:      0,
		FeedType:     "rss1",
	}
}

// Validate checks the config before the server starts. Unlike the original
// code, invalid URLs, empty data dirs and missing data directories are
// reported clearly at startup instead of failing on the first request.
func (c Config) Validate() error {
	if strings.TrimSpace(c.DataDir) == "" {
		return fmt.Errorf("site: data directory is required (-data)")
	}
	if abs, err := filepath.Abs(c.DataDir); err == nil {
		if info, statErr := os.Stat(abs); statErr != nil || !info.IsDir() {
			return fmt.Errorf("site: data directory %q does not exist", abs)
		}
	}
	if c.BaseURL == "" {
		return fmt.Errorf("site: base URL must not be empty")
	}
	if !strings.HasPrefix(c.BaseURL, "/") {
		return fmt.Errorf("site: base URL %q must start with '/'", c.BaseURL)
	}
	if !strings.HasSuffix(c.BaseURL, "/") {
		return fmt.Errorf("site: base URL %q must end with '/'", c.BaseURL)
	}
	u, err := url.Parse(c.SiteURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("site: invalid site URL %q (need scheme://host/)", c.SiteURL)
	}
	if c.StartPage == "" {
		return fmt.Errorf("site: start page must not be empty")
	}
	if c.Title == "" {
		return fmt.Errorf("site: title must not be empty")
	}
	if c.Lang == "" {
		return fmt.Errorf("site: language must not be empty")
	}
	if c.Direction != "ltr" && c.Direction != "rtl" {
		return fmt.Errorf("site: direction must be 'ltr' or 'rtl', got %q", c.Direction)
	}
	if c.TOPTocLevel < 1 || c.TOPTocLevel > 5 {
		return fmt.Errorf("site: toptoclevel must be between 1 and 5, got %d", c.TOPTocLevel)
	}
	if c.MaxTocLevel < c.TOPTocLevel || c.MaxTocLevel > 5 {
		return fmt.Errorf("site: maxtoclevel must be between toptoclevel and 5, got %d", c.MaxTocLevel)
	}
	if c.TocMinHeads < 0 {
		return fmt.Errorf("site: tocminheads must not be negative")
	}
	switch c.FNEncode {
	case "url", "safe", "utf-8", "":
	default:
		return fmt.Errorf("site: fnencode must be 'url', 'safe' or 'utf-8', got %q", c.FNEncode)
	}
	switch c.Deaccent {
	case -1, 0, 1, 2:
	default:
		return fmt.Errorf("site: deaccent must be 0, 1 or 2, got %d", c.Deaccent)
	}
	if c.Recent < 0 {
		return fmt.Errorf("site: recent must not be negative")
	}
	if c.Sitemap < 0 {
		return fmt.Errorf("site: sitemap must not be negative")
	}
	return nil
}

// MetaDirPath returns the configured meta directory, defaulting to <DataDir>/meta.
func (c Config) MetaDirPath() string {
	if c.MetaDir != "" {
		return c.MetaDir
	}
	return filepath.Join(c.DataDir, "meta")
}

// EffectiveSecuritySalt returns the salt DokuWiki uses for media resize
// tokens and cookie encryption. An explicit -salt wins; otherwise the value
// comes from <meta>/_htcookiesalt2, exactly like PHP's auth_cookiesalt().
//
// The file is created when absent so that auth, web and parser observe the
// same value in a single process. This mirrors the auth layer's own loader:
// the first caller creates the salt, every later caller reuses it.
func (c Config) EffectiveSecuritySalt() string {
	if strings.TrimSpace(c.SecuritySalt) != "" {
		return c.SecuritySalt
	}
	dir := c.MetaDirPath()
	if dir == "" || (c.DataDir == "" && c.MetaDir == "") {
		// No data directory yet (e.g. site.Default() before flags are
		// parsed): keep the empty value so callers retain their own fallback.
		return ""
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return ""
	}
	path := filepath.Join(dir, "_htcookiesalt2")
	if b, err := os.ReadFile(path); err == nil {
		if salt := strings.TrimSpace(string(b)); salt != "" {
			return salt
		}
	}
	buf := make([]byte, 64)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	salt := hex.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(salt), 0644); err != nil {
		return ""
	}
	return salt
}

// PluginDirPath returns the configured plugin directory. When PluginDir is
// empty it derives <root>/lib/plugins from AssetsDir. AssetsDir may point at
// either <root>/lib (the documented flag value) or at <root> itself (the
// layout used by a stock DokuWiki checkout passed to -assets); both must
// resolve to the real plugin tree so ~~INFO:syntaxplugins~~ works without an
// explicit -plugins flag. An empty AssetsDir leaves the result empty so the
// parser can fall back to "no info about …".
func (c Config) PluginDirPath() string {
	if c.PluginDir != "" {
		return c.PluginDir
	}
	if c.AssetsDir == "" {
		return ""
	}
	root := c.AssetsDir
	if filepath.Base(filepath.Clean(root)) != "lib" {
		root = filepath.Join(root, "lib")
	}
	return filepath.Join(root, "plugins")
}
