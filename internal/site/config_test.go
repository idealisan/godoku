package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultValidate(t *testing.T) {
	cfg := Default()
	cfg.DataDir = t.TempDir()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Default().Validate() = %v", err)
	}
}

func TestDefaultMatchesPHPDefaults(t *testing.T) {
	cfg := Default()
	// PHP conf/dokuwiki.php: remote=0, remoteuser='!!not set!!', recent=20,
	// useheading=0, sitemap=0. SecuritySalt is empty so the auth layer reads
	// data/meta/_htcookiesalt2 (PHP's auth_cookiesalt).
	if cfg.Remote {
		t.Error("Default().Remote = true, want false (PHP default)")
	}
	if cfg.RemoteUser != "!!not set!!" {
		t.Errorf("Default().RemoteUser = %q, want %q", cfg.RemoteUser, "!!not set!!")
	}
	if cfg.SecuritySalt != "" {
		t.Errorf("Default().SecuritySalt = %q, want empty (use _htcookiesalt2)", cfg.SecuritySalt)
	}
	if cfg.Recent != 20 {
		t.Errorf("Default().Recent = %d, want 20", cfg.Recent)
	}
	if cfg.UseHeading {
		t.Error("Default().UseHeading = true, want false (PHP default)")
	}
	if cfg.Sitemap != 0 {
		t.Errorf("Default().Sitemap = %d, want 0", cfg.Sitemap)
	}
	if cfg.Version == "" {
		t.Error("Default().Version is empty, want build-derived version")
	}
}

func TestBuildVersion(t *testing.T) {
	v := BuildVersion()
	if v == "" {
		t.Fatal("BuildVersion() is empty")
	}
	// Must never report a bare "Git unknown" when built from a VCS checkout,
	// but "Git unknown" is the documented PHP fallback when no info exists.
	if strings.TrimSpace(v) != v {
		t.Errorf("BuildVersion() = %q has surrounding whitespace", v)
	}
}

func TestMetaDirPath(t *testing.T) {
	cfg := Default()
	cfg.DataDir = "/tmp/godoku-data"
	if got, want := cfg.MetaDirPath(), "/tmp/godoku-data/meta"; got != want {
		t.Errorf("MetaDirPath() = %q, want %q", got, want)
	}
	cfg.MetaDir = "/custom/meta"
	if got, want := cfg.MetaDirPath(), "/custom/meta"; got != want {
		t.Errorf("MetaDirPath() with override = %q, want %q", got, want)
	}
}

func TestPluginDirPath(t *testing.T) {
	cfg := Default()
	if got := cfg.PluginDirPath(); got != "" {
		t.Errorf("PluginDirPath() with no assets = %q, want empty", got)
	}
	// The E2E default startup passes -assets <root>/lib? No: it passes the
	// DokuWiki root. Both must resolve to <root>/lib/plugins.
	cfg.AssetsDir = filepath.Join("some", "dokuwiki")
	if got, want := cfg.PluginDirPath(), filepath.Join("some", "dokuwiki", "lib", "plugins"); got != want {
		t.Errorf("PluginDirPath() with root assets = %q, want %q", got, want)
	}
	cfg.AssetsDir = filepath.Join("some", "dokuwiki", "lib")
	if got, want := cfg.PluginDirPath(), filepath.Join("some", "dokuwiki", "lib", "plugins"); got != want {
		t.Errorf("PluginDirPath() with lib assets = %q, want %q", got, want)
	}
	cfg.PluginDir = filepath.Join("custom", "plugins")
	if got, want := cfg.PluginDirPath(), filepath.Join("custom", "plugins"); got != want {
		t.Errorf("PluginDirPath() with override = %q, want %q", got, want)
	}
}

func TestEffectiveSecuritySalt(t *testing.T) {
	dir := t.TempDir()
	cfg := Default()
	cfg.DataDir = dir
	salt := cfg.EffectiveSecuritySalt()
	if salt == "" {
		t.Fatal("EffectiveSecuritySalt() is empty")
	}
	path := filepath.Join(dir, "meta", "_htcookiesalt2")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(b)) != salt {
		t.Errorf("stored salt = %q, want %q", strings.TrimSpace(string(b)), salt)
	}
	// A second config over the same data directory must reuse the salt.
	cfg2 := Default()
	cfg2.DataDir = dir
	if got := cfg2.EffectiveSecuritySalt(); got != salt {
		t.Errorf("second read = %q, want %q", got, salt)
	}
	// An explicit -salt still wins.
	cfg3 := Default()
	cfg3.DataDir = dir
	cfg3.SecuritySalt = "explicit"
	if got := cfg3.EffectiveSecuritySalt(); got != "explicit" {
		t.Errorf("explicit salt = %q, want explicit", got)
	}
	// With no data directory there is nowhere to read from.
	if got := (Default()).EffectiveSecuritySalt(); got != "" {
		t.Errorf("no-data salt = %q, want empty", got)
	}
}

func TestValidateRejectsBadConfig(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{"no data dir", func(c *Config) { c.DataDir = "" }, "data directory is required"},
		{"missing data dir", func(c *Config) { c.DataDir = "/nonexistent-godoku-dir" }, "does not exist"},
		{"bad base url", func(c *Config) { c.BaseURL = "wiki/" }, "must start with '/'"},
		{"bad site url", func(c *Config) { c.SiteURL = "localhost" }, "invalid site URL"},
		{"bad direction", func(c *Config) { c.Direction = "sideway" }, "direction"},
		{"bad toc level", func(c *Config) { c.TOPTocLevel = 0 }, "toptoclevel"},
		{"bad fnencode", func(c *Config) { c.FNEncode = "raw" }, "fnencode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			cfg.DataDir = t.TempDir()
			tc.mutate(&cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate() = %v, want error containing %q", err, tc.want)
			}
		})
	}
}
