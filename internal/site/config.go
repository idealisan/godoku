// Package site holds the unified site configuration shared by cmd, adapters
// and the individual layers. It replaces the scattered hard-coded values in
// the original cmd/godoku/main.go (audit #5/#6/#7).
//
// This package intentionally has no dependencies on storage/parser/web/auth
// so it compiles independently while those layers are being updated. The
// conversion to layer-specific configs lives in internal/adapters.
package site

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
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
	// BaseURL is DOKU_BASE, the URL prefix of the wiki (default "/").
	BaseURL string
	// SiteURL is DOKU_URL, the absolute URL of the wiki.
	SiteURL string
	// Title is $conf['title'].
	Title string
	// Version is reported by wiki.getVersion.
	Version string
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
	// SecuritySalt is $conf['securitysalt'] (used for media tokens).
	SecuritySalt string
	// Remote enables the XML-RPC / JSON-RPC endpoints.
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

// Default returns a Config populated with DokuWiki's default values.
func Default() Config {
	return Config{
		BaseURL:         "/",
		SiteURL:         "http://localhost:8080/",
		Title:           "DokuWiki",
		Version:         "Git unknown",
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
		SecuritySalt:    "godoku",
		Remote:          true,
		RemoteUser:      "!!not set!!",
		Superuser:       "!!not set!!",
		Manager:         "!!not set!!",
		Passcrypt:       "bcrypt",
		DefaultGroup:    "user",
		Sidebar:         "sidebar",
		RelNofollow:     true,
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
	return nil
}
