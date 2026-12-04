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
	_ apiRenderer      = (*ParserRenderer)(nil)
)

// apiRenderer is a local copy of api.Renderer's method set, used for the
// compile-time assertion above without importing internal/api (which would
// create an adapters -> api dependency; the real assignment happens in cmd).
type apiRenderer interface {
	Render(ctx context.Context, id wiki.PageID, text string) (string, error)
}

// Render implements api.Renderer: return the parser body for the API's
// dokuwiki.getPageHTML method.
func (r *ParserRenderer) Render(_ context.Context, _ wiki.PageID, text string) (string, error) {
	body, _ := r.Parser.Render(text)
	return body, nil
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
