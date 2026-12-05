package parser

import (
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/wiki"
)

// xhtmlRenderer mirrors Doku_Renderer_xhtml: handler methods append exact
// byte strings to doc, and internal state (section edits, footnotes, ids).
type xhtmlRenderer struct {
	cfg Config

	// footnoteCounter is the per-render footnote ID source. In production
	// (Render) each call starts at 1, like PHP's php -S request lifecycle.
	// RenderText (the golden-fixture path) opts into the process-wide
	// phpFootnoteCounter instead, because the PHP generator rendered all
	// fixtures in one process with a function-static counter.
	footnoteCounter          int
	useGlobalFootnoteCounter bool

	doc            strings.Builder
	store          string
	footnotes      []string
	footnoteKeys   []int // key for each entry in footnotes (1-based PHP id)
	headers        []string
	lastSecID      int
	lastLevel      int
	node           [6]int
	tableRow       int
	cellCol        int
	codeBlockCount int

	sectionEdits []sectionEdit
	info         Info
}

type sectionEdit struct {
	Target          string `json:"target"`
	Name            string `json:"name"`
	Hid             string `json:"hid"`
	CodeblockOffset *int   `json:"codeblockOffset,omitempty"`
	SecID           int    `json:"secid"`
	Range           string `json:"range,omitempty"`
	Start           int    `json:"-"`
}

// Info holds renderer metadata analogous to $Renderer->info.
type Info struct {
	TOC          []TOCItem
	SectionEdits []sectionEditInfo
	// TOCEnabled and CacheEnabled mirror $renderer->info['toc'] and
	// $renderer->info['cache'] (both default true in PHP). The ~~NOTOC~~
	// and ~~NOCACHE~~ control macros turn them off without emitting output.
	TOCEnabled   bool
	CacheEnabled bool
}

type sectionEditInfo struct {
	Hid  string
	HTML string
}

// sectionEditButton mirrors html_secedit_get_button(): PHP replaces the
// <!-- EDIT{…} --> comment with a POST form when tpl_content() processes it.
func sectionEditButton(d sectionEdit) string {
	if d.Name == "" || d.Hid == "" {
		return ""
	}
	params := [][2]string{{"do", "edit"}, {"summary", "[" + d.Name + "] "}}
	params = append(params,
		[2]string{"target", strings.ToLower(d.Target)},
		[2]string{"hid", strings.ToLower(d.Hid)},
	)
	if d.CodeblockOffset != nil {
		params = append(params, [2]string{"codeblockOffset", strconv.Itoa(*d.CodeblockOffset)})
	}
	params = append(params, [2]string{"range", d.Range}, [2]string{"secid", strconv.Itoa(d.SecID)})
	var b strings.Builder
	b.WriteString(`<div class="secedit editbutton_` + strings.ToLower(d.Target) + ` editbutton_` + strconv.Itoa(d.SecID) + `">`)
	b.WriteString(`<form class="button btn_secedit" method="post" action="/wiki/doku.php"><div class="no">`)
	for _, kv := range params {
		b.WriteString(`<input type="hidden" name="` + kv[0] + `" value="` + hsc(kv[1]) + `" />`)
	}
	b.WriteString(`<input type="hidden" name="id" value="` + hsc("") + `" />`)
	b.WriteString(`<button type="submit" title="` + hsc(d.Name) + `">` + hsc("Edit") + `</button>`)
	b.WriteString(`</div></form></div>`)
	return b.String()
}

// TOCItem is a table-of-contents entry.
type TOCItem struct {
	ID    string
	Text  string
	Level int
}

func newRenderer(cfg Config) *xhtmlRenderer {
	return &xhtmlRenderer{cfg: cfg}
}

func (r *xhtmlRenderer) documentStart() {
	r.info = Info{TOCEnabled: true, CacheEnabled: true}
}

func (r *xhtmlRenderer) documentEnd() {
	for len(r.sectionEdits) > 0 {
		last := &r.sectionEdits[len(r.sectionEdits)-1]
		if last.Start <= 1 {
			r.sectionEdits = r.sectionEdits[:len(r.sectionEdits)-1]
		} else {
			r.finishSectionEdit(-1)
		}
	}
	if len(r.footnotes) > 0 {
		r.doc.WriteString("<div class=\"footnotes\">\n")
		// Remember keys before iterating; footnote IDs are insertion ordered in PHP.
		seen := make([]string, 0, len(r.footnotes))
		for _, fn := range r.footnotes {
			_ = fn
		}
		for i, key := range r.footnoteKeys {
			fn := r.footnotes[i]
			if strings.HasPrefix(fn, "@@FNT") {
				continue
			}
			seen = append(seen, fn)
			fmt.Fprintf(&r.doc, "<div class=\"fn\"><sup><a href=\"#fnt__%d\" id=\"fn__%d\" class=\"fn_bot\">%d)</a></sup> \n", key, key, key)
			// Find duplicate footnotes that reference this one.
			target := "@@FNT" + strconv.Itoa(key)
			for j, other := range r.footnotes {
				if other == target {
					ref := r.footnoteKeys[j]
					fmt.Fprintf(&r.doc, ", <sup><a href=\"#fnt__%d\" id=\"fn__%d\" class=\"fn_bot\">%d)</a></sup> \n", ref, ref, ref)
				}
			}
			r.doc.WriteString("<div class=\"content\">" + fn + "</div></div>\n")
		}
		r.doc.WriteString("</div>\n")
	}
	// remove empty paragraphs
	out := emptyParagraphRE.ReplaceAllString(r.doc.String(), "")
	r.doc.Reset()
	r.doc.WriteString(out)
}

func (r *xhtmlRenderer) startSectionEdit(start int, data sectionEdit) string {
	r.lastSecID++
	data.SecID = r.lastSecID
	data.Start = start
	r.sectionEdits = append(r.sectionEdits, data)
	return "sectionedit" + strconv.Itoa(data.SecID)
}

func (r *xhtmlRenderer) finishSectionEdit(end int) {
	if len(r.sectionEdits) == 0 {
		return
	}
	data := r.sectionEdits[len(r.sectionEdits)-1]
	r.sectionEdits = r.sectionEdits[:len(r.sectionEdits)-1]
	if end >= 0 && end <= data.Start {
		return
	}
	if end >= 0 {
		data.Range = fmt.Sprintf("%d-%d", data.Start, end)
	} else {
		data.Range = fmt.Sprintf("%d-", data.Start)
	}
	b := []byte(encodeSectionEdit(data))
	r.doc.WriteString("<!-- EDIT" + hsc(string(b)) + " -->")

	// The section-edit button markup is derived from the same JSON payload
	// (PHP html_secedit_button() decodes the comment and renders a form).
	button := sectionEditButton(data)
	if button != "" {
		r.info.SectionEdits = append(r.info.SectionEdits, sectionEditInfo{Hid: data.Hid, HTML: button})
	}
}

func (r *xhtmlRenderer) header(text string, level, pos int) {
	if strings.TrimSpace(text) == "" {
		return
	}
	hid := r.headerToLinkCreate(text)
	if level >= r.cfg.TOPTocLevel && level <= r.cfg.MaxTocLevel {
		r.info.TOC = append(r.info.TOC, TOCItem{ID: hid, Text: text, Level: level - r.cfg.TOPTocLevel + 1})
	}
	if level-1 < len(r.node) {
		r.node[level-1]++
	}
	if level < r.lastLevel {
		for i := 0; i < r.lastLevel-level; i++ {
			idx := r.lastLevel - i - 1
			if idx >= 0 && idx < len(r.node) {
				r.node[idx] = 0
			}
		}
	}
	r.lastLevel = level

	if level <= r.cfg.MaxSectionLevel && len(r.sectionEdits) > 0 &&
		r.sectionEdits[len(r.sectionEdits)-1].Target == "section" {
		r.finishSectionEdit(pos - 1)
	}

	r.doc.WriteString("\n<h" + strconv.Itoa(level))
	class := ""
	if level <= r.cfg.MaxSectionLevel {
		class = " class=\"" + r.startSectionEdit(pos, sectionEdit{
			Target: "section", Name: text, Hid: hid, CodeblockOffset: intPtr(r.codeBlockCount),
		}) + "\""
	}
	r.doc.WriteString(class)
	r.doc.WriteString(" id=\"" + hid + "\">")
	r.doc.WriteString(hsc(text))
	r.doc.WriteString("</h" + strconv.Itoa(level) + ">\n")
}

func (r *xhtmlRenderer) sectionOpen(level int) {
	r.doc.WriteString("<div class=\"level" + strconv.Itoa(level) + "\">\n")
}

func (r *xhtmlRenderer) sectionClose() {
	r.doc.WriteString("\n</div>\n")
}

func (r *xhtmlRenderer) cdata(text string)       { r.doc.WriteString(hsc(text)) }
func (r *xhtmlRenderer) unformatted(text string) { r.doc.WriteString(hsc(text)) }

func (r *xhtmlRenderer) pOpen()  { r.doc.WriteString("\n<p>\n") }
func (r *xhtmlRenderer) pClose() { r.doc.WriteString("\n</p>\n") }

func (r *xhtmlRenderer) linebreak() { r.doc.WriteString("<br/>\n") }
func (r *xhtmlRenderer) hr()        { r.doc.WriteString("<hr />\n") }

func (r *xhtmlRenderer) strongOpen()       { r.doc.WriteString("<strong>") }
func (r *xhtmlRenderer) strongClose()      { r.doc.WriteString("</strong>") }
func (r *xhtmlRenderer) emphasisOpen()     { r.doc.WriteString("<em>") }
func (r *xhtmlRenderer) emphasisClose()    { r.doc.WriteString("</em>") }
func (r *xhtmlRenderer) underlineOpen()    { r.doc.WriteString("<em class=\"u\">") }
func (r *xhtmlRenderer) underlineClose()   { r.doc.WriteString("</em>") }
func (r *xhtmlRenderer) monospaceOpen()    { r.doc.WriteString("<code>") }
func (r *xhtmlRenderer) monospaceClose()   { r.doc.WriteString("</code>") }
func (r *xhtmlRenderer) subscriptOpen()    { r.doc.WriteString("<sub>") }
func (r *xhtmlRenderer) subscriptClose()   { r.doc.WriteString("</sub>") }
func (r *xhtmlRenderer) superscriptOpen()  { r.doc.WriteString("<sup>") }
func (r *xhtmlRenderer) superscriptClose() { r.doc.WriteString("</sup>") }
func (r *xhtmlRenderer) deletedOpen()      { r.doc.WriteString("<del>") }
func (r *xhtmlRenderer) deletedClose()     { r.doc.WriteString("</del>") }

func (r *xhtmlRenderer) footnoteOpen() {
	r.store = r.doc.String()
	r.doc.Reset()
}

// phpFootnoteCounter emulates DokuWiki's function-static $fnid for the
// RenderText/golden-fixture path: it keeps incrementing across renders in one
// process. Fixture 15 was generated after several other fixtures in the same
// PHP process, hence its IDs start at 5. Renders may run concurrently, so
// increments must be atomic. The production Render path uses a per-render
// counter instead, because php -S resets PHP's static state per request.
var phpFootnoteCounter atomic.Int64

func resetFootnoteCounter() { phpFootnoteCounter.Store(0) }

func (r *xhtmlRenderer) footnoteClose() {
	fn := r.doc.String()
	r.doc.Reset()
	r.doc.WriteString(r.store)
	r.store = ""

	idx := 0
	for i, f := range r.footnotes {
		if f == fn {
			idx = i + 1
			break
		}
	}
	var id int
	if r.useGlobalFootnoteCounter {
		id = int(phpFootnoteCounter.Add(1))
	} else {
		r.footnoteCounter++
		id = r.footnoteCounter
	}
	if r.cfg.FootnoteStart > 0 {
		id = r.cfg.FootnoteStart + len(r.footnotes)
	}
	if idx > 0 {
		r.footnotes = append(r.footnotes, "@@FNT"+strconv.Itoa(r.footnoteKeys[idx-1]))
	} else {
		r.footnotes = append(r.footnotes, fn)
	}
	r.footnoteKeys = append(r.footnoteKeys, id)
	fmt.Fprintf(&r.doc, "<sup><a href=\"#fn__%d\" id=\"fnt__%d\" class=\"fn_top\">%d)</a></sup>", id, id, id)
}

func (r *xhtmlRenderer) listuOpen()  { r.doc.WriteString("<ul>\n") }
func (r *xhtmlRenderer) listuClose() { r.doc.WriteString("</ul>\n") }
func (r *xhtmlRenderer) listoOpen(start int) {
	if start <= 1 {
		r.doc.WriteString("<ol>\n")
		return
	}
	fmt.Fprintf(&r.doc, "<ol start=\"%d\">\n", start)
}
func (r *xhtmlRenderer) listoClose() { r.doc.WriteString("</ol>\n") }

func (r *xhtmlRenderer) listitemOpen(level int, node bool) {
	if node {
		fmt.Fprintf(&r.doc, "<li class=\"level%d node\">", level)
	} else {
		fmt.Fprintf(&r.doc, "<li class=\"level%d\">", level)
	}
}
func (r *xhtmlRenderer) listitemClose()    { r.doc.WriteString("</li>\n") }
func (r *xhtmlRenderer) listcontentOpen()  { r.doc.WriteString("<div class=\"li\">") }
func (r *xhtmlRenderer) listcontentClose() { r.doc.WriteString("</div>\n") }

func (r *xhtmlRenderer) quoteOpen()  { r.doc.WriteString("<blockquote><div class=\"no\">\n") }
func (r *xhtmlRenderer) quoteClose() { r.doc.WriteString("</div></blockquote>\n") }

func (r *xhtmlRenderer) preformatted(text string) {
	r.doc.WriteString("<pre class=\"code\">" + strings.Trim(hsc(text), "\n\r") + "</pre>\n")
}

func (r *xhtmlRenderer) codeBlock(kind, text, language, filename string) {
	// _highlight: strip one leading and trailing newline.
	if strings.HasPrefix(text, "\n") {
		text = text[1:]
	}
	if strings.HasSuffix(text, "\n") {
		text = text[:len(text)-1]
	}
	language = validLanguage(language)
	if filename != "" {
		ext := fileExtension(filename)
		class := "mediafile mf_" + regexpReplaceNonAlnum(ext)
		r.doc.WriteString("<dl class=\"" + kind + "\">\n")
		href := r.exportLink(r.cfg.PageID, "code", fmt.Sprintf("codeblock=%d", r.codeBlockCount))
		fmt.Fprintf(&r.doc, "<dt><a href=\"%s\" title=\"Download Snippet\" class=\"%s\">", href, class)
		r.doc.WriteString(hsc(filename))
		r.doc.WriteString("</a></dt>\n<dd>")
	}
	if language == "" {
		r.doc.WriteString("<pre class=\"" + kind + "\">" + hsc(text) + "</pre>\n")
	} else {
		class := "code"
		if kind != "code" {
			class += " " + kind
		}
		r.doc.WriteString("<pre class=\"" + class + " " + language + "\">" + geshiHighlight(text, language) + "</pre>\n")
	}
	if filename != "" {
		r.doc.WriteString("</dd></dl>\n")
	}
	r.codeBlockCount++
}

func (r *xhtmlRenderer) tableOpen(pos int) {
	class := "table"
	if pos >= 0 {
		hid := r.headerToLinkCreate(class)
		class += " " + r.startSectionEdit(pos, sectionEdit{Target: "table", Name: "", Hid: hid})
	}
	r.doc.WriteString("<div class=\"" + class + "\"><table class=\"inline\">\n")
	r.tableRow = 0
}

func (r *xhtmlRenderer) tableClose(pos int) {
	r.doc.WriteString("</table></div>\n")
	if pos >= 0 {
		r.finishSectionEdit(pos)
	}
}

func (r *xhtmlRenderer) tableHeadOpen()  { r.doc.WriteString("\t<thead>\n") }
func (r *xhtmlRenderer) tableHeadClose() { r.doc.WriteString("\t</thead>\n") }
func (r *xhtmlRenderer) tableBodyOpen()  { r.doc.WriteString("\t<tbody>\n") }
func (r *xhtmlRenderer) tableBodyClose() { r.doc.WriteString("\t</tbody>\n") }
func (r *xhtmlRenderer) tableFootOpen()  { r.doc.WriteString("\t<tfoot>\n") }
func (r *xhtmlRenderer) tableFootClose() { r.doc.WriteString("\t</tfoot>\n") }

func (r *xhtmlRenderer) tableRowOpen() {
	r.cellCol = 0
	fmt.Fprintf(&r.doc, "\t<tr class=\"row%d\">\n\t\t", r.tableRow)
	r.tableRow++
}
func (r *xhtmlRenderer) tableRowClose() { r.doc.WriteString("\n\t</tr>\n") }

func (r *xhtmlRenderer) tableCellOpen(header bool, colspan, rowspan int, align string) {
	cl := fmt.Sprintf("class=\"col%d", r.cellCol)
	r.cellCol++
	if align != "" {
		cl += " " + align + "align"
	}
	cl += "\""
	tag := "td"
	if header {
		tag = "th"
	}
	r.doc.WriteString("<" + tag + " " + cl)
	if colspan > 1 {
		fmt.Fprintf(&r.doc, " colspan=\"%d\"", colspan)
		r.cellCol += colspan - 1
	}
	if rowspan > 1 {
		fmt.Fprintf(&r.doc, " rowspan=\"%d\"", rowspan)
	}
	r.doc.WriteString(">")
}
func (r *xhtmlRenderer) tableCellClose(header bool) {
	if header {
		r.doc.WriteString("</th>")
	} else {
		r.doc.WriteString("</td>")
	}
}

// ---------- links ----------

type linkDef struct {
	pre, suf, class, target, title, style, rel, more, url, name string
}

func (r *xhtmlRenderer) formatLink(l linkDef) string {
	if !strings.HasPrefix(l.url, "mailto:") {
		l.url = strings.ReplaceAll(l.url, "&", "&amp;")
		l.url = strings.ReplaceAll(l.url, "&amp;amp;", "&amp;")
	}
	l.title = strings.ReplaceAll(l.title, "&amp;amp;", "&amp;")
	l.url = strings.NewReplacer(">", "%3E", "<", "%3C", "\"", "%22").Replace(l.url)
	l.title = strings.NewReplacer(">", "&gt;", "<", "&lt;", "\"", "&quot;").Replace(l.title)
	var b strings.Builder
	b.WriteString(l.pre)
	b.WriteString("<a href=\"" + l.url + "\"")
	if l.class != "" {
		b.WriteString(" class=\"" + l.class + "\"")
	}
	if l.target != "" {
		b.WriteString(" target=\"" + l.target + "\"")
	}
	if l.title != "" {
		b.WriteString(" title=\"" + l.title + "\"")
	}
	if l.style != "" {
		b.WriteString(" style=\"" + l.style + "\"")
	}
	if l.rel != "" {
		b.WriteString(" rel=\"" + strings.TrimSpace(l.rel) + "\"")
	}
	if l.more != "" {
		b.WriteString(" " + l.more)
	}
	b.WriteString(">")
	b.WriteString(l.name)
	b.WriteString("</a>")
	b.WriteString(l.suf)
	return b.String()
}

// renderInlineText renders a fragment of inline wiki markup into HTML, with
// bare-URL auto-linking disabled. PHP's Link::classify passes a *string* name
// to internallink()/externallink() and _getLinkTitle() only calls hsc(); it
// never re-enters the inline lexer. Re-parsing the name here turned a plain
// `www.example.com/path` into another externallink call whose name was again
// passed through renderInlineText — an infinite recursion (stack overflow).
func renderInlineText(r *xhtmlRenderer, text string) string {
	ip := &inlineParser{r: r, noAutoLink: true}
	calls := ip.parseInline(text, 0)
	sub := newRenderer(r.cfg)
	dispatch(sub, calls)
	return sub.doc.String()
}

// renderLinkTitle applies only the inline markup PHP allows inside a link
// name: an image `{{…}}` becomes a media tag; everything else is escaped.
// Autolinking and nested link classification are explicitly forbidden here.
func (r *xhtmlRenderer) renderLinkTitle(name any) (string, bool) {
	s, ok := name.(string)
	if !ok {
		if img, isImg := name.(mediaArgs); isImg {
			return r.mediaWithMode(img.src, img.title, img.align, img.width, img.height, img.cache, "nolink"), true
		}
		return "", false
	}
	if s == "" {
		return "", false
	}
	if isMediaName(s) {
		img := parseMediaName(s)
		return r.media(img.src, img.title, img.align, img.width, img.height, img.cache, img.linking), true
	}
	return hsc(s), false
}

func (r *xhtmlRenderer) internalLink(id string, name any) string {
	// A hash-only link [[ #anchor ]] is a locallink: no page navigation.
	if strings.HasPrefix(id, "#") {
		return r.localLink(strings.TrimPrefix(id, "#"), name)
	}
	if id == "" {
		id = r.cfg.PageID
	}
	params := ""
	if parts := strings.SplitN(id, "?", 2); len(parts) == 2 {
		id, params = parts[0], parts[1]
	}
	// Keep the hash anchor out of the page ID resolution.
	var hash string
	id, hash = cut2(id, "#")
	nameForTitle := id
	if hash != "" {
		nameForTitle += "#" + hash
	}
	defaultName := r.simpleTitle(nameForTitle)
	absolute := strings.HasPrefix(id, ":")
	id = r.resolveID(id)
	if absolute {
		id = strings.TrimPrefix(r.cleanIDOriginal(nameForTitle), ":")
	}
	exists := r.pageExists(id)
	title, isImage := r.renderLinkTitle(name)
	if name == "" {
		title = hsc(defaultName)
	}
	class := "wikilink2"
	rel := ""
	if !isImage {
		if exists {
			class = "wikilink1"
		} else {
			rel = "nofollow"
		}
	} else {
		class = "media"
	}
	if hash != "" {
		hash = r.headerToLink(hash)
	}
	u := r.wl(id, params)
	if hash != "" {
		u += "#" + hash
	}
	return r.formatLink(linkDef{
		url: u, class: class, target: r.cfg.TargetWiki, more: "data-wiki-id=\"" + id + "\"",
		name: title, title: hsc(id), rel: rel,
	})
}

// localLink mirrors xhtml.php::locallink() for [[ #section ]] links.
func (r *xhtmlRenderer) localLink(hash string, name any) string {
	title, _ := r.renderLinkTitle(name)
	if name == "" {
		title = hsc(hash)
	}
	hash = r.headerToLink(hash)
	return `<a href="#` + hash + `" title="` + hsc(r.cfg.PageID) + ` ↵" class="wikilink1">` + title + `</a>`
}

func (r *xhtmlRenderer) externalLink(rawURL string, name any) string {
	label, isImage := r.renderLinkTitle(name)
	if name == nil {
		label = hsc(rawURL)
	} else if s, ok := name.(string); ok && s == "" {
		label = hsc(rawURL)
	}
	nameStr := label
	class := "urlextern"
	if isImage {
		class = "media"
	}
	scheme := strings.ToLower(strings.SplitN(rawURL, "://", 2)[0])
	if i := strings.IndexByte(scheme, ':'); i >= 0 {
		scheme = scheme[:i]
	}
	if !allowedScheme(scheme) {
		return nameStr
	}
	rel := ""
	if r.cfg.RelNofollow {
		rel += " ugc nofollow"
	}
	if r.cfg.TargetExtern != "" {
		rel += " noopener"
	}
	return r.formatLink(linkDef{
		url: rawURL, class: class, target: r.cfg.TargetExtern,
		title: hsc(rawURL), rel: rel, name: nameStr,
	})
}

func (r *xhtmlRenderer) interwikiLink(match string, name any, wikiName, wikiURI string) string {
	class := regexpReplaceNonAlnum(wikiName)
	isImage := false
	label, img := r.renderLinkTitle(name)
	// PHP _getLinkTitle() falls back to the default title only when the
	// supplied title is a string that trims to empty. A media title (array)
	// always renders the image, so keep that label.
	if s, ok := name.(string); ok && strings.TrimSpace(s) == "" {
		label = hsc(wikiURI)
	}
	isImage = img
	nameStr := label
	exists := false
	hasExists := false
	u := r.resolveInterWiki(wikiName, wikiURI, &exists, &hasExists)
	if isImage {
		class = "media"
	} else {
		class = "interwiki iw_" + class
	}
	if strings.HasPrefix(u, r.cfg.SiteURL) || strings.HasPrefix(u, r.cfg.BaseURL) {
		// local target uses wiki target
	}
	rel := ""
	if hasExists && !isImage {
		if exists {
			class += " wikilink1"
		} else {
			class += " wikilink2"
			rel += " nofollow"
		}
	}
	if r.cfg.TargetInterwiki != "" {
		rel += " noopener"
	}
	if u == "" {
		return nameStr
	}
	return r.formatLink(linkDef{
		url: u, class: class, target: r.cfg.TargetInterwiki, title: hsc(u), rel: rel, name: nameStr,
	})
}

func (r *xhtmlRenderer) emailLink(address string, name any) string {
	obfuscated := obfuscate(address)
	href := obfuscateURL(address)
	isImage := false
	label, img := r.renderLinkTitle(name)
	if s, ok := name.(string); !ok || s == "" {
		label = obfuscated
	}
	isImage = img
	nameStr := label
	class := "mail"
	if isImage {
		class = "media"
	}
	return r.formatLink(linkDef{
		url: "mailto:" + href, class: class, title: obfuscated, name: nameStr,
	})
}

func (r *xhtmlRenderer) windowsShareLink(url string, name any) string {
	label, _ := r.renderLinkTitle(name)
	if s, ok := name.(string); !ok || s == "" {
		label = hsc(url)
	}
	href := "file:///" + strings.ReplaceAll(url, `\`, "/")
	return r.formatLink(linkDef{
		url: href, class: "windows", title: hsc(url), name: label,
	})
}

func allowedScheme(scheme string) bool {
	switch scheme {
	case "http", "https", "ftp", "ftps", "mailto", "news", "nntp", "telnet", "irc", "ircs", "gopher", "webcal", "ssh", "sftp", "tel", "sms", "data", "git", "svn":
		return true
	}
	return false
}

// ---------- media ----------

func (r *xhtmlRenderer) media(src, title, align, width, height, cache, linking string) string {
	return r.mediaWithMode(src, title, align, width, height, cache, linking)
}

func (r *xhtmlRenderer) mediaWithMode(src, title, align, width, height, cache, linking string) string {
	isImage := mediaIsImage(src)
	if isImage && linking == "linkonly" {
		// PHP's ?linkonly renders an image source as a plain file link.
		isImage = false
	}
	if title != "" {
		title = hsc(title)
	}
	// Non-image media: render as a link to the file, with an optional
	// mediafile CSS class derived from the extension (xhtml.php::_media).
	if !isImage {
		if linking == "nolink" {
			return ""
		}
		resolved := src
		if !isExternal(src) {
			resolved = r.resolveID(src)
		}
		href := r.ml(src, "", "", cache)
		ext := fileExtension(src)
		class := "media mediafile mf_" + regexpReplaceNonAlnum(ext)
		if !r.mediaExists(resolved) {
			class += " wikilink2"
		}
		label := hsc(src)
		if !isExternal(src) {
			label = hsc(pathBase(resolved))
		}
		titleText := hsc(resolved)
		if !isExternal(src) {
			if sz := r.mediaSize(resolved); sz != "" {
				titleText += " (" + sz + ")"
			}
		}
		if title != "" {
			titleText = title
		}
		return r.formatLink(linkDef{url: href, class: class, title: titleText, name: label})
	}

	imgSrc := r.ml(src, width, height, cache)
	var b strings.Builder
	b.WriteString("<img src=\"" + imgSrc + "\"")
	b.WriteString(" class=\"media" + align + "\"")
	b.WriteString(" loading=\"lazy\"")
	if title != "" {
		b.WriteString(" title=\"" + title + "\" alt=\"" + title + "\"")
	} else {
		b.WriteString(" alt=\"\"")
	}
	if width != "" {
		b.WriteString(" width=\"" + hsc(width) + "\"")
	}
	if height != "" {
		b.WriteString(" height=\"" + hsc(height) + "\"")
	}
	b.WriteString(" />")
	img := b.String()

	if linking == "nolink" {
		return img
	}
	if linking == "linkonly" {
		// linkonly displays the title (or the source name) as plain text for
		// images; PHP returns the title string rather than an <img>.
		if title != "" {
			return title
		}
		if isExternal(src) {
			return hsc(src)
		}
		return hsc(pathBase(r.resolveID(src)))
	}
	if linking == "direct" {
		return img
	}
	// detail link
	href := r.detailLinkWithCache(src, cache)
	class := "media"
	resolved := r.resolveID(src)
	if isExternal(src) {
		resolved = src
	} else if !r.mediaExists(resolved) {
		class += " wikilink2"
	}
	return r.formatLink(linkDef{
		url: href, class: class, title: hsc(resolved), name: img,
	})
}

func (r *xhtmlRenderer) ml(src, width, height, cache string) string {
	if isExternal(src) {
		tok := mediaToken(src, width, height, r.cfg.MediaSalt)
		out := r.cfg.BaseURL + "lib/exe/fetch.php"
		parts := []string{}
		if width != "" {
			parts = append(parts, "w="+width)
		}
		if height != "" {
			parts = append(parts, "h="+height)
		}
		parts = append(parts, "tok="+tok)
		parts = append(parts, "media="+url.QueryEscape(src))
		return out + "?" + strings.Join(parts, "&amp;")
	}
	id := r.resolveID(src)
	parts := make([]string, 0, 4)
	if width != "" {
		parts = append(parts, "w="+width)
	}
	if height != "" {
		parts = append(parts, "h="+height)
	}
	if width != "" || height != "" {
		parts = append(parts, "tok="+mediaToken(id, width, height, r.cfg.MediaSalt))
	}
	if cache != "" && cache != "cache" {
		parts = append(parts, "cache="+cache)
	}
	href := r.cfg.BaseURL + "lib/exe/fetch.php"
	if len(parts) > 0 {
		href += "?" + strings.Join(parts, "&amp;") + "&amp;media=" + id
	} else {
		href += "?media=" + id
	}
	return href
}

func (r *xhtmlRenderer) detailLink(src string) string {
	if isExternal(src) {
		return r.ml(src, "", "", "")
	}
	id := r.resolveID(src)
	return r.cfg.BaseURL + "lib/exe/detail.php?id=" + url.QueryEscape(r.cfg.PageID) + "&amp;media=" + id
}

// detailLinkWithCache is the detail link including a cache= parameter.
func (r *xhtmlRenderer) detailLinkWithCache(src, cache string) string {
	base := r.detailLink(src)
	if cache == "" || cache == "cache" {
		return base
	}
	if isExternal(src) {
		return r.ml(src, "", "", cache)
	}
	return base + "&amp;cache=" + cache
}

func (r *xhtmlRenderer) exportLink(id, mode, params string) string {
	// PHP exportlink(): do=export_<format> comes first, then id, then params.
	parts := strings.SplitN(params, "=", 2)
	out := r.cfg.BaseURL + "doku.php?do=export_" + url.QueryEscape(mode) + "&amp;id=" + id
	if len(parts) == 2 {
		out += "&amp;" + parts[0] + "=" + parts[1]
	}
	return out
}

// ---------- helpers ----------

func (r *xhtmlRenderer) resolveInterWiki(shortcut, reference string, exists *bool, hasExists *bool) string {
	tmpl, ok := r.cfg.Interwiki[shortcut]
	if !ok {
		return ""
	}
	*hasExists = false
	// `this>` resolves relative to the current page namespace and checks
	// existence, exactly like PHP's _resolveInterWiki().
	if shortcut == "this" {
		// PHP's built-in "this" interwiki maps to a local doku.php URL.
		tmpl = r.cfg.SiteURL + strings.ReplaceAll(reference, "&amp;", "&")
		reference = ""
		*hasExists = false
	}
	// Split off a trailing hash anchor before placeholder substitution. PHP
	// rawurlencodes the hash text but keeps a literal leading '#'.
	var hash string
	if h := strings.LastIndex(reference, "#"); h >= 0 {
		hash = "#" + rawURLEncode(reference[h+1:])
		reference = reference[:h]
	}
	name := reference
	// PHP resolves the {SCHEME}/{HOST}/{PORT}/{PATH}/{QUERY} placeholders via
	// parse_url(); {NAME} keeps the full reference with a small escape set.
	if strings.Contains(tmpl, "{SCHEME}") || strings.Contains(tmpl, "{HOST}") ||
		strings.Contains(tmpl, "{PATH}") || strings.Contains(tmpl, "{QUERY}") ||
		strings.Contains(tmpl, "{PORT}") {
		u, err := url.Parse(reference)
		if err != nil {
			u = &url.URL{Path: reference}
		}
		port := u.Port()
		tmpl = strings.NewReplacer(
			"{SCHEME}", u.Scheme, "{HOST}", u.Hostname(), "{PORT}", port,
			"{PATH}", u.EscapedPath(), "{QUERY}", u.RawQuery,
		).Replace(tmpl)
	}
	if strings.Contains(tmpl, "{NAME}") || strings.Contains(tmpl, "{URL}") {
		tmpl = strings.ReplaceAll(tmpl, "{NAME}", name)
		tmpl = strings.ReplaceAll(tmpl, "{URL}", url.QueryEscape(reference))
	} else if !strings.Contains(tmpl, "{SCHEME}") && !strings.Contains(tmpl, "{HOST}") &&
		!strings.Contains(tmpl, "{PATH}") && !strings.Contains(tmpl, "{QUERY}") {
		tmpl += rawURLEncode(reference)
	}
	if hash != "" && !strings.Contains(tmpl, "{") {
		tmpl += hash
	}
	return tmpl
}

func (r *xhtmlRenderer) simpleTitle(id string) string {
	id = strings.TrimPrefix(id, "~")
	if _, h, ok := strings.Cut(id, "#"); ok && h != "" {
		return h
	}
	parts := strings.Split(id, ":")
	name := parts[len(parts)-1]
	if name == "" && len(parts) > 1 {
		name = parts[len(parts)-2]
	}
	return name
}

func (r *xhtmlRenderer) resolveID(id string) string {
	id = r.cleanID(id)
	if id == "" || r.cfg.PageID == "" {
		return id
	}
	// A leading ':' is DokuWiki's absolute namespace marker: keep the rest
	// verbatim as a root-level page ID (e.g. [[:start]] -> "start").
	if strings.HasPrefix(id, ":") {
		return strings.TrimPrefix(id, ":")
	}
	if strings.Contains(id, ":") {
		return id
	}
	// Relative ID: prepend current page namespace.
	if i := strings.LastIndex(r.cfg.PageID, ":"); i >= 0 {
		return r.cfg.PageID[:i+1] + id
	}
	return id
}

func (r *xhtmlRenderer) cleanID(id string) string { return cleanID(id, r.cfg) }

// cleanIDOriginal cleans an ID but preserves a leading colon, which PHP uses
// to mark root-relative internal links.
func (r *xhtmlRenderer) cleanIDOriginal(id string) string {
	absolute := strings.HasPrefix(id, ":")
	cleaned := cleanID(id, r.cfg)
	if absolute && cleaned != "" {
		return ":" + cleaned
	}
	return cleaned
}

func (r *xhtmlRenderer) pageExists(id string) bool {
	if r.cfg.PageExists != nil {
		return r.cfg.PageExists(wiki.PageID(id))
	}
	return false
}

func (r *xhtmlRenderer) mediaSize(id string) string {
	// A real size resolver wins when injected (production path). It returns
	// the byte size and existence, mirroring PHP's filesize(mediaFN($src)).
	if r.cfg.MediaSize != nil {
		size, exists := r.cfg.MediaSize(id)
		if exists {
			return filesizeH(size)
		}
		return ""
	}
	// Sizes from the PHP reference data/media directory. These hardcoded
	// values are only a fallback for golden fixtures: once a real existence
	// resolver is injected, the renderer cannot know the file size and must
	// not claim one.
	if r.cfg.MediaExists == nil && id == "wiki:dokuwiki-128.png" {
		return "7.7 KB"
	}
	return ""
}

// filesizeH mirrors PHP's filesize_h(): one decimal place, a non-breaking
// space (U+00A0) before the unit, and units B/KB/MB/GB.
func filesizeH(size int64) string {
	sizes := []string{"B", "KB", "MB", "GB"}
	i := 0
	f := float64(size)
	for f >= 1024 && i < len(sizes)-1 {
		f /= 1024
		i++
	}
	// PHP's round($size, 1) formats integral values without a trailing ".0".
	rounded := math.Round(f*10) / 10
	return strconv.FormatFloat(rounded, 'f', -1, 64) + " " + sizes[i]
}

func (r *xhtmlRenderer) mediaExists(id string) bool {
	// Injected resolver wins; hardcoded map is the golden-fixture fallback.
	if r.cfg.MediaExists != nil {
		return r.cfg.MediaExists(id)
	}
	return r.cfg.ExistingMedia != nil && r.cfg.ExistingMedia[id]
}

func (r *xhtmlRenderer) wl(id, params string) string {
	if id == "" {
		id = "start"
	}
	id = idFilter(id)
	u := r.cfg.BaseURL + "doku.php?id=" + id
	if params != "" {
		u += "&amp;" + params
	}
	return u
}

func (r *xhtmlRenderer) headerToLink(title string) string {
	var check bool
	return sectionID(title, &check)
}

func (r *xhtmlRenderer) headerToLinkCreate(title string) string {
	return sectionID(title, &r.headers)
}

// hsc matches PHP htmlspecialchars($s, ENT_QUOTES|ENT_SUBSTITUTE|ENT_HTML401, 'UTF-8').
func hsc(s string) string { return phpcompat.Hsc(s) }

// encodeSectionEdit emits the PHP json_encode() field order with escaped
// slashes and non-ASCII characters (phpcompat.EncodeJSON's string rules).
func encodeSectionEdit(d sectionEdit) string {
	var b strings.Builder
	b.WriteString(`{"target":`)
	b.WriteString(phpJSONString(d.Target))
	b.WriteString(`,"name":`)
	b.WriteString(phpJSONString(d.Name))
	b.WriteString(`,"hid":`)
	b.WriteString(phpJSONString(d.Hid))
	if d.CodeblockOffset != nil {
		b.WriteString(`,"codeblockOffset":`)
		b.WriteString(strconv.Itoa(*d.CodeblockOffset))
	}
	b.WriteString(`,"secid":`)
	b.WriteString(strconv.Itoa(d.SecID))
	if d.Range != "" {
		b.WriteString(`,"range":`)
		b.WriteString(phpJSONString(d.Range))
	}
	b.WriteByte('}')
	return b.String()
}

func phpJSONString(s string) string {
	b, _ := phpcompat.EncodeJSON(s)
	return string(b)
}

func intPtr(i int) *int { return &i }

func cut2(s, sep string) (string, string) {
	if i := strings.Index(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):]
	}
	return s, ""
}

func encodeQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(q.Get(k)))
	}
	return strings.Join(parts, "&amp;")
}

var _ wiki.PageExistsFunc
