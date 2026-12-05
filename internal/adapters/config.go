package adapters

import (
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/wiki"
)

// ParserConfig derives a parser.Config from the site config and a per-request
// wiki.RenderContext. Zero values in site.Config keep the parser defaults so
// callers that construct a ParserRenderer without a full SiteConfig still get
// PHP-compatible output.
func ParserConfig(cfg site.Config, rc wiki.RenderContext) parser.Config {
	p := parser.DefaultConfig()
	if cfg.BaseURL != "" {
		p.BaseURL = cfg.BaseURL
	}
	if cfg.SiteURL != "" {
		p.SiteURL = cfg.SiteURL
	}
	if salt := cfg.EffectiveSecuritySalt(); salt != "" {
		p.MediaSalt = salt
	}
	if cfg.MaxSectionLevel > 0 {
		p.MaxSectionLevel = cfg.MaxSectionLevel
	}
	if cfg.RelNofollow {
		p.RelNofollow = true
	}
	if cfg.UseSlash {
		p.UseSlash = true
	}
	// The ~~INFO:…~~ macro reads plugin metadata from lib/plugins at render
	// time. Derive it from AssetsDir unless explicitly configured.
	if dir := cfg.PluginDirPath(); dir != "" {
		p.PluginDir = dir
	}
	if rc.PageID != "" {
		p.PageID = string(rc.PageID)
	}
	// Explicit per-request overrides win over site defaults.
	if rc.BaseURL != "" {
		p.BaseURL = rc.BaseURL
	}
	if rc.SiteURL != "" {
		p.SiteURL = rc.SiteURL
	}
	if rc.MediaSalt != "" {
		p.MediaSalt = rc.MediaSalt
	}
	return p
}
