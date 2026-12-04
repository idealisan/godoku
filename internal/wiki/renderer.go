package wiki

import "context"

// RenderContext pins the environment-dependent parts of rendering for one
// request. It replaces the old global parser.Config so PageID, base URLs,
// salt and language follow the current page instead of a process-wide default.
type RenderContext struct {
	PageID    PageID
	BaseURL   string
	SiteURL   string
	MediaSalt string
	Lang      string
	Direction string
	// PageExists lets the renderer mark internal links to existing pages.
	PageExists PageExistsFunc
	// TOC thresholds (conf: toptoclevel, maxtoclevel, tocminheads).
	TOPTocLevel int
	MaxTocLevel int
	TocMinHeads int
}

// DefaultRenderContext returns DokuWiki's default configuration values.
func DefaultRenderContext() RenderContext {
	return RenderContext{
		BaseURL:     "/",
		SiteURL:     "http://localhost/",
		Lang:        "en",
		Direction:   "ltr",
		TOPTocLevel: 1,
		MaxTocLevel: 3,
		TocMinHeads: 3,
	}
}

// RenderedPage is the result of rendering one page.
type RenderedPage struct {
	// Body is the full XHTML fragment that PHP tpl_content() emits, including
	// the TOC wrapper when applicable.
	Body string
	// TOC is the nested toc list only (kept separate for callers that place it
	// themselves via tpl_toc()).
	TOC string
	// SectionEditButtons is the rendered <div class="secedit …"> markup keyed
	// by section id.
	SectionEditButtons map[string]string
}

// Renderer converts DokuWiki markup to output with per-request context.
type Renderer interface {
	Render(ctx context.Context, rc RenderContext, text string) (RenderedPage, error)
}

// PageExistsFunc lets a renderer resolve internal links against the store.
type PageExistsFunc func(id PageID) bool
