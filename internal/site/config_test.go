package site

import (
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
