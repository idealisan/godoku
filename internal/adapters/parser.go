package adapters

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/web"
	"github.com/idealisan/godoku/internal/wiki"
)

// ParserRenderer adapts a *parser.Parser to the renderer hooks consumed by
// both internal/web (PageRenderer) and internal/api (Renderer).
//
// The parser emits the wiki body XHTML and the TOC as metadata. DokuWiki's
// tpl_content() emits the TOC wrapper followed by the body as one string, so
// RenderPage concatenates them here. The TOC markup mirrors inc/html.php's
// html_TOC()/html_buildlist() byte-for-byte.
type ParserRenderer struct {
	Parser *parser.Parser

	// TOCLabel is the <h3 class="toggle"> text. Defaults to "Table of Contents".
	TOCLabel string

	// WithTOC controls whether RenderPage prepends the TOC wrapper. When false
	// the raw parser body is returned (useful for API getPageHTML, which PHP
	// returns without the outer TOC wrapper).
	WithTOC bool
}

var (
	_ web.PageRenderer = (*ParserRenderer)(nil)
	_ wiki.Renderer    = (*ParserRenderer)(nil)
)

// Render implements wiki.Renderer for the remote API. The parser config is
// pinned to the per-request RenderContext so internal links, section edit
// markers and media URLs match the PHP renderer for the current page.
func (r *ParserRenderer) Render(_ context.Context, rc wiki.RenderContext, text string) (wiki.RenderedPage, error) {
	cfg := r.Parser.Config()
	cfg.PageID = string(rc.PageID)
	cfg.BaseURL = rc.BaseURL
	cfg.SiteURL = rc.SiteURL
	cfg.MediaSalt = rc.MediaSalt
	body, _ := parser.New(cfg).Render(text)
	return wiki.RenderedPage{Body: body}, nil
}

// RenderPage implements web.PageRenderer.
func (r *ParserRenderer) RenderPage(_ string, text string, _ time.Time) (web.PageHTML, error) {
	body, info := r.Parser.Render(text)
	if !r.WithTOC || len(info.TOC) == 0 {
		return web.PageHTML{Body: body}, nil
	}
	toc := buildTOC(info.TOC, r.tocLabel())
	return web.PageHTML{TOC: toc, Body: toc + body}, nil
}

func (r *ParserRenderer) tocLabel() string {
	if r.TOCLabel != "" {
		return r.TOCLabel
	}
	return "Table of Contents"
}

// buildTOC mirrors html_TOC() in inc/html.php, including the nested list
// algorithm of html_buildlist() (forcewrapper=true, start level 1).
func buildTOC(items []parser.TOCItem, label string) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<!-- TOC START -->\n")
	b.WriteString("<div id=\"dw__toc\" class=\"dw__toc\">\n")
	b.WriteString("<h3 class=\"toggle\">")
	b.WriteString(html.EscapeString(label))
	b.WriteString("</h3>\n")
	b.WriteString("<div>\n")
	b.WriteString(buildTOCList(items))
	b.WriteString("</div>\n</div>\n")
	b.WriteString("<!-- TOC END -->\n")
	return b.String()
}

func buildTOCList(items []parser.TOCItem) string {
	start := items[0].Level
	level := start
	var b strings.Builder
	open := 0
	for _, it := range items {
		switch {
		case it.Level > level:
			for i := 0; i < it.Level-level; i++ {
				if i > 0 {
					b.WriteString(`<li class="clear">`)
				}
				b.WriteString("\n<ul class=\"toc\">\n")
				open++
			}
			level = it.Level
		case it.Level < level:
			b.WriteString("</li>\n")
			for level > it.Level && open > 0 {
				b.WriteString("</ul>\n</li>\n")
				level--
				open--
			}
		case b.Len() > 0:
			b.WriteString("</li>\n")
		}
		fmt.Fprintf(&b, "<li class=\"level%d\"><div class=\"li\">", it.Level)
		fmt.Fprintf(&b, "<a href=\"#%s\">%s</a>", html.EscapeString(it.ID), html.EscapeString(it.Text))
		b.WriteString("</div>")
	}
	b.WriteString("</li>\n")
	for open > 0 {
		b.WriteString("</ul></li>\n")
		open--
	}
	return "\n<ul class=\"toc\">\n" + b.String() + "</ul>\n"
}
