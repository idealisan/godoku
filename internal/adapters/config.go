package adapters

import (
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/wiki"
)

// parserConfig derives a parser.Config from the site config and a per-request
// wiki.RenderContext. It is the single place where the previously scattered
// hard-coded BaseURL/SiteURL/PageID values are combined.
func parserConfig(cfg site.Config, rc wiki.RenderContext) parser.Config {
	p := parser.DefaultConfig()
	p.BaseURL = cfg.BaseURL
	p.SiteURL = cfg.SiteURL
	p.PageID = string(rc.PageID)
	p.MediaSalt = cfg.SecuritySalt
	p.MaxSectionLevel = cfg.MaxSectionLevel
	p.RelNofollow = cfg.RelNofollow
	p.UseSlash = cfg.UseSlash
	// Explicit per-request overrides (used by golden tests).
	if rc.BaseURL != "" {
		p.BaseURL = rc.BaseURL
	}
	if rc.SiteURL != "" {
		p.SiteURL = rc.SiteURL
	}
	if rc.MediaSalt != "" {
		p.MediaSalt = rc.MediaSalt
	}
	if rc.PageID != "" {
		p.PageID = string(rc.PageID)
	}
	return p
}
