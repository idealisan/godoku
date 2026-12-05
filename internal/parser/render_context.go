package parser

import (
	"context"
	"strconv"
	"strings"

	"github.com/idealisan/godoku/internal/wiki"
)

// pageExistsStore is the subset of wiki.Store needed by pageExistsFromStore.
type pageExistsStore interface {
	PageExists(ctx context.Context, id wiki.PageID) (bool, error)
}

// renderContext holds the per-render environment derived from wiki.RenderContext.
// It supersedes the process-wide Config constants for everything that varies
// per page (page ID, URLs, salt, language, TOC thresholds).
type renderContext struct {
	rc wiki.RenderContext

	// pageExists resolves internal link existence. A nil function means all
	// pages are treated as non-existing (the historical golden-fixture default).
	pageExists wiki.PageExistsFunc

	// mediaExists resolves media existence for link-only/direct media.
	mediaExists func(string) bool
}

// contextFromWiki maps the shared wiki render context onto parser settings.
func contextFromWiki(rc wiki.RenderContext) Config {
	cfg := DefaultConfig()
	if rc.PageID != "" {
		cfg.PageID = string(rc.PageID)
	}
	if rc.BaseURL != "" {
		cfg.BaseURL = rc.BaseURL
	}
	if rc.SiteURL != "" {
		cfg.SiteURL = rc.SiteURL
	}
	if rc.MediaSalt != "" {
		cfg.MediaSalt = rc.MediaSalt
	}
	if rc.Lang != "" {
		cfg.Lang = rc.Lang
	}
	// Per-request page existence wins over DefaultConfig's golden-fixture
	// snapshot. Production callers must provide rc.PageExists; the hardcoded
	// default exists only so golden fixtures remain reproducible offline.
	cfg.PageExists = rc.PageExists
	cfg.TOPTocLevel = rc.TOPTocLevel
	cfg.MaxTocLevel = rc.MaxTocLevel
	cfg.TocMinHeads = rc.TocMinHeads
	return cfg
}

// Render implements wiki.Renderer. It renders text using the per-request
// context rc. The returned Body is the complete XHTML fragment emitted by
// PHP's tpl_content(), including the TOC wrapper when applicable.
func (p *Parser) Render(ctx context.Context, rc wiki.RenderContext, text string) (wiki.RenderedPage, error) {
	cfg := contextFromWiki(rc)
	// Inherit the explicitly configured environment from New(cfg) for fields
	// the shared RenderContext does not carry (interwiki, smileys, entities,
	// section level, link targets). Per-request values from rc win.
	if p.cfg.PageID != "" && rc.PageID == "" {
		cfg.PageID = p.cfg.PageID
	}
	if p.cfg.BaseURL != "" && rc.BaseURL == "" {
		cfg.BaseURL = p.cfg.BaseURL
	}
	if p.cfg.SiteURL != "" && rc.SiteURL == "" {
		cfg.SiteURL = p.cfg.SiteURL
	}
	if p.cfg.MediaSalt != "" && rc.MediaSalt == "" {
		cfg.MediaSalt = p.cfg.MediaSalt
	}
	if p.cfg.Lang != "" && rc.Lang == "" {
		cfg.Lang = p.cfg.Lang
	}
	if p.cfg.Interwiki != nil {
		cfg.Interwiki = p.cfg.Interwiki
	}
	if p.cfg.Entities != nil {
		cfg.Entities = p.cfg.Entities
	}
	if p.cfg.Smileys != nil {
		cfg.Smileys = p.cfg.Smileys
	}
	if p.cfg.Acronyms != nil {
		cfg.Acronyms = p.cfg.Acronyms
	}
	if p.cfg.MaxSectionLevel != 0 {
		cfg.MaxSectionLevel = p.cfg.MaxSectionLevel
	}
	if p.cfg.RelNofollow {
		cfg.RelNofollow = true
	}
	if p.cfg.TargetExtern != "" {
		cfg.TargetExtern = p.cfg.TargetExtern
	}
	if p.cfg.TargetWiki != "" {
		cfg.TargetWiki = p.cfg.TargetWiki
	}
	if p.cfg.TargetInterwiki != "" {
		cfg.TargetInterwiki = p.cfg.TargetInterwiki
	}
	if p.cfg.UseSlash {
		cfg.UseSlash = true
	}
	if p.cfg.ExistingMedia != nil {
		cfg.ExistingMedia = p.cfg.ExistingMedia
	}
	// The per-request resolver (rc.PageExists) takes precedence; fall back to
	// an explicitly configured resolver on the Parser. When neither is set,
	// cfg.PageExists stays nil and every internal link is treated as missing.
	if cfg.PageExists == nil && p.pageExists != nil {
		cfg.PageExists = p.pageExists
	}
	if p.cfg.MediaSize != nil {
		cfg.MediaSize = p.cfg.MediaSize
	}
	if p.mediaExists != nil {
		cfg.MediaExists = p.mediaExists
	}
	if p.mediaSize != nil {
		cfg.MediaSize = p.mediaSize
	}
	// An explicit SetFootnoteStart(n>0) pins the first ID; otherwise keep the
	// value from Config so callers configuring Config directly are not
	// silently overwritten with the zero value (contextFromWiki builds a
	// fresh Config and does not know about p.cfg.FootnoteStart).
	if p.footnoteStart != 0 {
		cfg.FootnoteStart = p.footnoteStart
	} else {
		cfg.FootnoteStart = p.cfg.FootnoteStart
	}
	// The INFO plugin reads plugin.info.txt files from this directory at
	// render time. RenderContext does not carry it, so inherit the configured
	// value. Production callers must inject it via Config.PluginDir.
	if p.cfg.PluginDir != "" {
		cfg.PluginDir = p.cfg.PluginDir
	}

	// Render the body without a TOC first; the TOC is assembled afterwards
	// from the collected metadata (and prepended to Body exactly once).
	body, info := renderWithConfig(cfg, text, rc, false)

	toc := ""
	if info.TOCEnabled {
		toc = buildTOC(info.TOC, rc)
	}
	page := wiki.RenderedPage{
		TOC:                toc,
		SectionEditButtons: map[string]string{},
	}
	for _, se := range info.SectionEdits {
		page.SectionEditButtons[se.Hid] = se.HTML
	}
	page.Body = page.TOC + body
	return page, nil
}

// tocLabels mirrors $lang['toc'] from DokuWiki's inc/lang/<lang>/lang.php.
// Unknown languages fall back to English, matching DokuWiki's language loader.
var tocLabels = map[string]string{
	"en": "Table of Contents", "de": "Inhaltsverzeichnis", "de-informal": "Inhaltsverzeichnis",
	"fr": "Table des matières", "zh": "目录", "zh-tw": "目錄表", "ja": "目次",
	"es": "Tabla de Contenidos", "ru": "Содержание", "it": "Indice",
	"nl": "Inhoud", "pl": "Spis treści", "pt": "Tabela de Conteúdos", "pt-br": "Tabela de conteúdos",
	"cs": "Obsah", "da": "Indholdsfortegnelse", "sv": "Innehållsförteckning",
	"no": "Innholdsfortegnelse", "fi": "Sisällysluettelo", "ko": "목차",
}

func tocLabel(lang string) string {
	if label, ok := tocLabels[lang]; ok && label != "" {
		return label
	}
	return tocLabels["en"]
}

// buildTOC mirrors html_TOC() from inc/html.php. TOC items are generated by
// the renderer with PHP's level-1-relative nesting and threshold filtering.
func buildTOC(items []TOCItem, rc wiki.RenderContext) string {
	if len(items) == 0 {
		return ""
	}
	minHeads := rc.TocMinHeads
	if minHeads == 0 {
		minHeads = 3
	}
	if len(items) < minHeads {
		return ""
	}
	label := tocLabel(rc.Lang)
	var b strings.Builder
	b.WriteString("<!-- TOC START -->\n")
	b.WriteString("<div id=\"dw__toc\" class=\"dw__toc\">\n")
	b.WriteString("<h3 class=\"toggle\">" + hsc(label) + "</h3>\n")
	b.WriteString("<div>\n")
	b.WriteString(buildTOCList(items))
	b.WriteString("</div>\n</div>\n")
	b.WriteString("<!-- TOC END -->\n")
	return b.String()
}

func buildTOCList(items []TOCItem) string {
	level := items[0].Level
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
		b.WriteString(`<li class="level` + strconv.Itoa(it.Level) + `"><div class="li">`)
		b.WriteString(`<a href="#` + hsc(it.ID) + `">` + hsc(it.Text) + `</a></div>`)
	}
	b.WriteString("</li>\n")
	for open > 0 {
		b.WriteString("</ul></li>\n")
		open--
	}
	return "\n<ul class=\"toc\">\n" + b.String() + "</ul>\n"
}

// SetPageExists injects the page-existence resolver used by internal links and
// `this>` interwiki links. Passing nil restores the "nothing exists" default.
func (p *Parser) SetPageExists(fn wiki.PageExistsFunc) {
	p.pageExists = fn
	p.cfg.PageExists = fn
}

// SetMediaExists injects the media-existence resolver used by media links.
func (p *Parser) SetMediaExists(fn func(string) bool) {
	p.mediaExists = fn
	p.cfg.MediaExists = fn
}

// SetMediaSize injects the media-size resolver used by linkonly media links.
// The resolver returns the file size in bytes and whether the file exists.
// When injected, the hardcoded golden-fixture size fallback is not consulted,
// matching PHP's filesize_h(filesize(mediaFN($src))) behaviour.
func (p *Parser) SetMediaSize(fn func(id string) (int64, bool)) {
	p.mediaSize = fn
	p.cfg.MediaSize = fn
}

// SetFootnoteStart pins the first footnote ID for subsequent Render calls.
// Render normally numbers footnotes from 1 per request; a positive value
// overrides that. A zero value clears the override and falls back to the
// Config.FootnoteStart (or 1) for each request.
func (p *Parser) SetFootnoteStart(n int) { p.footnoteStart = n }

// pageExistsFromStore adapts a wiki.Store to wiki.PageExistsFunc.
func pageExistsFromStore(store pageExistsStore, ctx context.Context) wiki.PageExistsFunc {
	return func(id wiki.PageID) bool {
		if store == nil {
			return false
		}
		ok, err := store.PageExists(ctx, id)
		return err == nil && ok
	}
}

// cleanIDForParser uses storage's PHP-compatible CleanID (deaccent, ;;, etc.).
func cleanIDForParser(id string, cfg Config) string {
	icfg := idConfigFromParser(cfg)
	return cleanIDImpl(id, icfg)
}
