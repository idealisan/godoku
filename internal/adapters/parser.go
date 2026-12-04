package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/wiki"
)

// ParserRenderer adapts *parser.Parser to wiki.Renderer with the unified site
// configuration. It keeps the per-request PageID in wiki.RenderContext, so
// internal links and section edit IDs follow the page being rendered rather
// than a process-wide start page (integration audit #2).
//
// DokuWiki's tpl_content() emits the TOC wrapper followed by the body as one
// string, so RenderedPage.Body concatenates them while RenderedPage.TOC keeps
// just the nested list for callers that place it themselves via tpl_toc().
type ParserRenderer struct {
	Parser *parser.Parser
	Site   site.Config
	// Store resolves internal link existence for each render.
	Store wiki.Store

	TOCLabel string
	WithTOC  bool

	// SectionRevision is the page mtime used in section edit forms. The web
	// handler sets it per request; zero means PHP's rev="0".
	SectionRevision int64
}

var _ wiki.Renderer = (*ParserRenderer)(nil)

// SetSectionRevision sets the revision used in section-edit buttons.
func (r *ParserRenderer) SetSectionRevision(rev int64) { r.SectionRevision = rev }

// Render implements wiki.Renderer.
func (r *ParserRenderer) Render(ctx context.Context, rc wiki.RenderContext, text string) (wiki.RenderedPage, error) {
	filled := r.Site.RenderContext(rc.PageID)
	if rc.PageExists != nil {
		filled.PageExists = rc.PageExists
	}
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

	cfg := ParserConfig(r.Site, filled)
	// PHP's default install does not load conf/acronyms.conf; keep the
	// golden-fixture behaviour of not expanding acronyms.
	cfg.Acronyms = nil
	if filled.PageExists != nil {
		fn := filled.PageExists
		cfg.PageExists = func(id string) bool { return fn(wiki.PageID(id)) }
	}
	// Inherit any explicitly configured environment from the supplied Parser
	// (interwiki tables, smileys, section level) without mutating it: a
	// fresh parser is used for each render.
	if r.Parser != nil {
		base := r.Parser.Config()
		if base.Interwiki != nil {
			cfg.Interwiki = base.Interwiki
		}
		if base.Smileys != nil {
			cfg.Smileys = base.Smileys
		}
		if base.Entities != nil {
			cfg.Entities = base.Entities
		}
		if base.MaxSectionLevel > 0 {
			cfg.MaxSectionLevel = base.MaxSectionLevel
		}
		if base.ExistingMedia != nil {
			cfg.ExistingMedia = base.ExistingMedia
		}
		if base.TargetExtern != "" {
			cfg.TargetExtern = base.TargetExtern
		}
		if base.TargetWiki != "" {
			cfg.TargetWiki = base.TargetWiki
		}
		if base.TargetInterwiki != "" {
			cfg.TargetInterwiki = base.TargetInterwiki
		}
		if base.PageExists != nil {
			cfg.PageExists = base.PageExists
		}
	}
	body, info := parser.New(cfg).Render(text)
	page := wiki.RenderedPage{Body: body, SectionEditButtons: map[string]string{}}
	if r.WithTOC && len(info.TOC) > 0 {
		toc := buildTOC(info.TOC, r.tocLabel())
		page.TOC = toc
		// PHP's tpl_content() emits the TOC with this exact indentation
		// after the "wikipage start" marker.
		page.Body = "\n                    " + toc + body
	}
	page.Body = r.expandSectionEdits(page.Body, filled)
	return page, nil
}

// APIRenderer adapts ParserRenderer to api.Renderer's
// Render(ctx, id, text) (string, error) signature. It is kept for callers that
// have not yet migrated to wiki.Renderer.
type APIRenderer struct{ Renderer *ParserRenderer }

func (r *APIRenderer) Render(_ context.Context, _ wiki.PageID, text string) (string, error) {
	if r.Renderer == nil {
		return "", fmt.Errorf("adapters: APIRenderer.Renderer is nil")
	}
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

// expandSectionEdits replaces <!-- EDIT{...} --> comments with the PHP
// section-edit button markup.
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
		payload := html.UnescapeString(body[start+len(prefix) : end-len(suffix)])
		var edit sectionEdit
		if err := json.Unmarshal([]byte(payload), &edit); err != nil {
			break
		}
		body = body[:start] + r.sectionEditButton(edit, rc) + body[end:]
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
	b.WriteString(html.EscapeString(label))
	b.WriteString("</h3>\n")
	b.WriteString("<div>\n")
	b.WriteString(buildTOCList(items))
	b.WriteString("</div>\n</div>\n")
	b.WriteString("<!-- TOC END -->\n")
	return b.String()
}

func buildTOCList(items []parser.TOCItem) string {
	if len(items) == 0 {
		return ""
	}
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
