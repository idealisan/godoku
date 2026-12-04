package adapters

import (
	"context"
	"strings"

	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/wiki"
)

// ParserRenderer adapts *parser.Parser to wiki.Renderer with the unified site
// configuration. It keeps the per-request PageID in wiki.RenderContext, so
// internal links and section edit IDs follow the page being rendered rather
// than a process-wide start page (integration audit #2).
//
// The underlying parser already assembles DokuWiki's TOC wrapper into
// RenderedPage.Body (matching tpl_content()); RenderedPage.TOC keeps the
// nested list for callers that place it themselves via tpl_toc().
type ParserRenderer struct {
	Parser *parser.Parser
	Site   site.Config
	// Store is used to resolve internal link existence for each render.
	Store wiki.Store

	// WithTOC controls whether Render leaves the TOC wrapper in Body. When
	// false, the TOC prefix is removed (used by getPageHTML golden fixtures
	// that expect only the body fragment).
	WithTOC bool
}

var _ wiki.Renderer = (*ParserRenderer)(nil)

// Render implements wiki.Renderer.
func (r *ParserRenderer) Render(ctx context.Context, rc wiki.RenderContext, text string) (wiki.RenderedPage, error) {
	if r.Parser == nil {
		r.Parser = parser.New(parserConfig(r.Site, rc))
	}
	// A fresh RenderContext is built by callers from site.Config for each
	// request; honour it verbatim, only filling values the caller left empty.
	filled := r.Site.RenderContext(rc.PageID)
	if rc.BaseURL != "" {
		filled.BaseURL = rc.BaseURL
	}
	if rc.SiteURL != "" {
		filled.SiteURL = rc.SiteURL
	}
	if rc.MediaSalt != "" {
		filled.MediaSalt = rc.MediaSalt
	}
	if rc.Lang != "" {
		filled.Lang = rc.Lang
	}
	if rc.Direction != "" {
		filled.Direction = rc.Direction
	}
	if rc.TOPTocLevel > 0 {
		filled.TOPTocLevel = rc.TOPTocLevel
	}
	if rc.MaxTocLevel > 0 {
		filled.MaxTocLevel = rc.MaxTocLevel
	}
	if rc.TocMinHeads > 0 {
		filled.TocMinHeads = rc.TocMinHeads
	}
	if filled.PageExists == nil && r.Store != nil {
		store := r.Store
		filled.PageExists = func(id wiki.PageID) bool {
			ok, err := store.PageExists(ctx, id, 0)
			return err == nil && ok
		}
	}

	page, err := r.Parser.Render(ctx, filled, text)
	if err != nil {
		return wiki.RenderedPage{}, err
	}
	if !r.WithTOC && page.TOC != "" {
		page.Body = strings.TrimPrefix(page.Body, page.TOC)
	}
	return page, nil
}
