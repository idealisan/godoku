package site

import "github.com/idealisan/godoku/internal/wiki"

// RenderContext returns a wiki.RenderContext for the given page. The PageID
// is per-request, so internal links and section edit IDs follow the page
// being rendered instead of a process-wide start page.
func (c Config) RenderContext(pageID wiki.PageID) wiki.RenderContext {
	rc := wiki.DefaultRenderContext()
	rc.PageID = pageID
	rc.BaseURL = c.BaseURL
	rc.SiteURL = c.SiteURL
	rc.MediaSalt = c.EffectiveSecuritySalt()
	rc.Lang = c.Lang
	rc.Direction = c.Direction
	rc.TOPTocLevel = c.TOPTocLevel
	rc.MaxTocLevel = c.MaxTocLevel
	rc.TocMinHeads = c.TocMinHeads
	return rc
}
