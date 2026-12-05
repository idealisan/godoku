package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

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
}

var _ wiki.Renderer = (*ParserRenderer)(nil)

// SetSectionRevision is retained for callers that still probe for the
// setter. The revision used in section-edit buttons is derived from the store
// inside Render instead, so concurrent requests cannot overwrite each
// other's value through shared mutable renderer state.
func (r *ParserRenderer) SetSectionRevision(int64) {}

// Render implements wiki.Renderer.
func (r *ParserRenderer) Render(ctx context.Context, rc wiki.RenderContext, text string) (wiki.RenderedPage, error) {
	// The parser now owns TOC assembly, section-edit buttons and all
	// per-request rendering. Delegate directly so the adapter does not
	// double-process the body.
	filled := rc
	if rc.PageExists != nil {
		filled.PageExists = rc.PageExists
	} else if r.Store != nil {
		store := r.Store
		filled.PageExists = func(id wiki.PageID) bool {
			ok, err := store.PageExists(ctx, id, 0)
			return err == nil && ok
		}
	}
	base := r.Parser
	if base == nil {
		base = parser.New(ParserConfig(r.Site, filled))
	}
	// Each request gets its own Parser instance so per-render state (footnote
	// counters, section ids) cannot leak across requests. Pin the first
	// footnote ID to 1 for every request, matching PHP's per-request static
	// counter in p_wiki_xhtml(), rather than relying on a process-wide counter.
	cfg := base.Config()
	if cfg.PluginDir == "" {
		// ParserConfig derives PluginDir from site.Config, but callers that
		// inject their own Parser may not. Ensure production always passes
		// the configured plugin directory to the ~~INFO:...~~ macro.
		if dir := r.Site.PluginDirPath(); dir != "" {
			cfg.PluginDir = dir
		}
	}
	base = parser.New(cfg)
	base.SetFootnoteStart(1)
	if r.Store != nil {
		store := r.Store
		// Production media resolver: the parser's hardcoded media table is
		// only a golden-fixture fallback and must never override a real
		// resolver. A single MediaInfo lookup feeds both existence and size;
		// injecting both also disables the hardcoded size fallback.
		mediaInfo := func(id string) (wiki.MediaInfo, bool) {
			info, err := store.MediaInfo(ctx, id, 0)
			return info, err == nil && info.Exists
		}
		base.SetMediaExists(func(id string) bool {
			_, ok := mediaInfo(id)
			return ok
		})
		base.SetMediaSize(func(id string) (int64, bool) {
			info, ok := mediaInfo(id)
			return info.Size, ok
		})
	}
	page, err := base.Render(ctx, filled, text)
	if err != nil {
		return wiki.RenderedPage{}, err
	}
	if !r.WithTOC {
		// Caller opted out of the TOC wrapper; strip the leading TOC block.
		if i := strings.Index(page.Body, "<!-- TOC END -->"); i >= 0 {
			page.Body = page.Body[i+len("<!-- TOC END -->"):]
			page.Body = strings.TrimPrefix(page.Body, "\n")
		}
	} else if page.TOC != "" && strings.HasPrefix(page.Body, "<!-- TOC START -->") {
		// PHP's tpl_content() emits this exact indentation between the
		// "wikipage start" marker and the TOC wrapper.
		page.Body = "\n                    " + page.Body
	}
	// PHP's section-edit rev is $INFO['lastmod'], i.e. the current page's
	// mtime. Resolve it from the store for this request instead of keeping a
	// shared field that concurrent renders would overwrite.
	sectionRev := int64(0)
	if r.Store != nil && filled.PageID != "" {
		if info, err := r.Store.PageInfo(ctx, filled.PageID); err == nil && info.Exists {
			sectionRev = info.ModTime
			if sectionRev == 0 {
				now := r.Site.Now
				if now == nil {
					now = time.Now
				}
				sectionRev = now().Unix()
			}
		}
	}
	page.Body = r.expandSectionEdits(page.Body, filled, sectionRev)
	return page, nil
}

// APIRenderer adapts ParserRenderer to api.Renderer's
// Render(ctx, id, text) (string, error) signature. It is kept for callers that
// have not yet migrated to wiki.Renderer.
type APIRenderer struct{ Renderer *ParserRenderer }

func (r *APIRenderer) Render(ctx context.Context, _ wiki.PageID, text string) (string, error) {
	if r.Renderer == nil {
		return "", fmt.Errorf("adapters: APIRenderer.Renderer is nil")
	}
	page, err := r.Renderer.Render(ctx, wiki.DefaultRenderContext(), text)
	return page.Body, err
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
func (r *ParserRenderer) expandSectionEdits(body string, rc wiki.RenderContext, rev int64) string {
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
		body = body[:start] + r.sectionEditButton(edit, rc, rev) + body[end:]
	}
	return body
}

func (r *ParserRenderer) sectionEditButton(edit sectionEdit, rc wiki.RenderContext, rev int64) string {
	// PHP html_secedit_get_button() suppresses buttons with an empty name
	// (e.g. table pseudo-sections) while still emitting the EDIT comment.
	if edit.Name == "" || edit.Hid == "" {
		return ""
	}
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
	b.WriteString(strconv.FormatInt(rev, 10))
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
