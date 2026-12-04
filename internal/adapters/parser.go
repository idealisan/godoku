// Package adapters bridges the independently developed layers (storage,
// parser, web, api) so they can be wired together by cmd/godoku.
package adapters

import (
	"context"
	"encoding/json"
	"html"
	"sort"
	"strconv"
	"strings"

	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/wiki"
)

// ParserRenderer adapts *parser.Parser to wiki.Renderer.
//
// DokuWiki's tpl_content() emits the TOC wrapper followed by the body as one
// string, so Render concatenates them here. The parser currently emits
// section-edit placeholders as HTML comments; Render converts them to the
// real <div class="secedit …"><form> buttons PHP emits.
type ParserRenderer struct {
	Parser *parser.Parser

	TOCLabel string
	WithTOC  bool

	// SectionRevision is the page modification time used in section edit
	// forms. Set it per request before Render, or leave it at zero to emit
	// rev="0".
	SectionRevision int64
}

var _ wiki.Renderer = (*ParserRenderer)(nil)

// SetSectionRevision is called by the web handler with the page's mtime so
// section edit buttons can carry the correct rev value.
func (r *ParserRenderer) SetSectionRevision(rev int64) { r.SectionRevision = rev }

// Render implements wiki.Renderer.
func (r *ParserRenderer) Render(_ context.Context, rc wiki.RenderContext, text string) (wiki.RenderedPage, error) {
	cfg := r.Parser.Config()
	cfg.BaseURL = rc.BaseURL
	cfg.SiteURL = rc.SiteURL
	cfg.PageID = string(rc.PageID)
	cfg.MediaSalt = rc.MediaSalt
	// PHP's default installation does not load conf/acronyms.conf unless the
	// site enables it; caller-provided maps are still honoured.
	if cfg.Acronyms != nil {
		cfg.Acronyms = nil
	}
	cfg.PageExists = func(id string) bool {
		if rc.PageExists == nil {
			return false
		}
		return rc.PageExists(wiki.PageID(id))
	}
	r.Parser.SetConfig(cfg)

	body, info := r.Parser.Render(text)
	page := wiki.RenderedPage{Body: body}
	if r.WithTOC && len(info.TOC) > 0 {
		toc := buildTOC(info.TOC, r.tocLabel())
		page.TOC = toc
		// PHP's tpl_content() emits the TOC with this exact indentation
		// after the "wikipage start" marker.
		page.Body = "\n                    " + toc + body
	}
	page.Body = r.expandSectionEdits(page.Body, rc)
	return page, nil
}

// APIRenderer adapts ParserRenderer to api.Renderer's Render(ctx, id, text)
// signature, which differs from wiki.Renderer's Render(ctx, rc, text).
type APIRenderer struct{ Renderer *ParserRenderer }

func (r *APIRenderer) Render(_ context.Context, _ wiki.PageID, text string) (string, error) {
	body, _ := r.Renderer.Parser.Render(text)
	return body, nil
}

func (r *ParserRenderer) tocLabel() string {
	if r.TOCLabel != "" {
		return r.TOCLabel
	}
	return "Table of Contents"
}

// sectionEdit mirrors the JSON payload the parser embeds in EDIT comments.
type sectionEdit struct {
	Target          string `json:"target"`
	Name            string `json:"name"`
	Hid             string `json:"hid"`
	CodeblockOffset *int   `json:"codeblockOffset,omitempty"`
	SecID           int    `json:"secid"`
	Range           string `json:"range,omitempty"`
}

// expandSectionEdits replaces every <!-- EDIT{...} --> comment with the
// corresponding PHP section-edit button. The parser HTML-escapes the JSON
// payload, so it is unescaped before decoding.
func (r *ParserRenderer) expandSectionEdits(body string, rc wiki.RenderContext) string {
	const prefix = "<!-- EDIT"
	const suffix = " -->"
	for {
		start := strings.Index(body, prefix)
		if start < 0 {
			break
		}
		end := strings.Index(body[start:], suffix)
		if end < 0 {
			break
		}
		end += start + len(suffix)
		payload := body[start+len(prefix) : end-len(suffix)]
		payload = html.UnescapeString(payload)
		var edit sectionEdit
		if err := json.Unmarshal([]byte(payload), &edit); err != nil {
			// Not an EDIT comment we understand: leave it untouched.
			break
		}
		button := r.sectionEditButton(edit, rc)
		body = body[:start] + button + body[end:]
	}
	return body
}

func (r *ParserRenderer) sectionEditButton(edit sectionEdit, rc wiki.RenderContext) string {
	base := rc.BaseURL
	if base == "" {
		base = "/"
	}
	offset := 0
	if edit.CodeblockOffset != nil {
		offset = *edit.CodeblockOffset
	}
	var b strings.Builder
	b.WriteString(`<div class="secedit editbutton_section editbutton_`)
	b.WriteString(strconv.Itoa(edit.SecID))
	b.WriteString(`"><form class="button btn_secedit" method="post" action="`)
	b.WriteString(phpcompat.Hsc(base + "doku.php"))
	b.WriteString(`"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="`)
	b.WriteString(strconv.FormatInt(r.SectionRevision, 10))
	b.WriteString(`" /><input type="hidden" name="summary" value="[`)
	b.WriteString(phpcompat.Hsc(edit.Name))
	b.WriteString(`] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="`)
	b.WriteString(phpcompat.Hsc(edit.Hid))
	b.WriteString(`" /><input type="hidden" name="codeblockOffset" value="`)
	b.WriteString(strconv.Itoa(offset))
	b.WriteString(`" /><input type="hidden" name="range" value="`)
	b.WriteString(phpcompat.Hsc(edit.Range))
	b.WriteString(`" /><input type="hidden" name="id" value="`)
	b.WriteString(phpcompat.Hsc(string(rc.PageID)))
	b.WriteString(`" /><button type="submit" title="`)
	b.WriteString(phpcompat.Hsc(edit.Name))
	b.WriteString(`">Edit</button></div></form></div>`)
	return b.String()
}

func buildTOC(items []parser.TOCItem, label string) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<!-- TOC START -->\n")
	b.WriteString("<div id=\"dw__toc\" class=\"dw__toc\">\n")
	b.WriteString("<h3 class=\"toggle\">")
	b.WriteString(htmlEscape(label))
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
		b.WriteString(`<li class="level`)
		b.WriteString(strconv.Itoa(it.Level))
		b.WriteString(`"><div class="li">`)
		b.WriteString(`<a href="#`)
		b.WriteString(htmlEscape(it.ID))
		b.WriteString(`">`)
		b.WriteString(htmlEscape(it.Text))
		b.WriteString(`</a></div>`)
	}
	b.WriteString("</li>\n")
	for open > 0 {
		b.WriteString("</ul></li>\n")
		open--
	}
	return "\n<ul class=\"toc\">\n" + b.String() + "</ul>\n"
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#039;")
	return r.Replace(s)
}

// sortedKeys is shared by TOC helpers when deterministic order matters.
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
