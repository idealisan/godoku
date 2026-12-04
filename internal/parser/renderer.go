package parser

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// xhtmlRenderer mirrors Doku_Renderer_xhtml: handler methods append exact
// byte strings to doc, and internal state (section edits, footnotes, ids).
type xhtmlRenderer struct {
	cfg Config

	doc            strings.Builder
	store          string
	footnotes      []string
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
	TOC []TOCItem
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
	r.info.TOC = nil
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
		for i := 1; i <= len(r.footnotes); i++ {
			fn := r.footnotes[i-1]
			if strings.HasPrefix(fn, "@@FNT") {
				continue
			}
			seen = append(seen, fn)
			fmt.Fprintf(&r.doc, "<div class=\"fn\"><sup><a href=\"#fnt__%d\" id=\"fn__%d\" class=\"fn_bot\">%d)</a></sup> \n", i, i, i)
			// Find duplicate footnotes that reference this one.
			target := "@@FNT" + strconv.Itoa(i)
			for j, other := range r.footnotes {
				if other == target {
					fmt.Fprintf(&r.doc, ", <sup><a href=\"#fnt__%d\" id=\"fn__%d\" class=\"fn_bot\">%d)</a></sup> \n", j+1, j+1, j+1)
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
	b, _ := json.Marshal(data)
	r.doc.WriteString("<!-- EDIT" + hsc(string(b)) + " -->")
}

func (r *xhtmlRenderer) header(text string, level, pos int) {
	if strings.TrimSpace(text) == "" {
		return
	}
	hid := r.headerToLinkCreate(text)
	if level >= 1 && level < len(r.tocAddLevels()) {
		r.info.TOC = append(r.info.TOC, TOCItem{ID: hid, Text: text, Level: level - 1 + 1})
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

func (r *xhtmlRenderer) tocAddLevels() []int { return []int{1, 2, 3, 4, 5, 6} }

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
	id := len(r.footnotes) + 1
	if idx > 0 {
		r.footnotes = append(r.footnotes, "@@FNT"+strconv.Itoa(idx))
	} else {
		r.footnotes = append(r.footnotes, fn)
	}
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
		fmt.Fprintf(&r.doc, "<dt><a href=\"%s\" title=\"Download\" class=\"%s\">", href, class)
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
		// GeSHi highlighting is not implemented; emit the plain escaped text.
		r.doc.WriteString("<pre class=\"" + class + " " + language + "\">" + hsc(text) + "</pre>\n")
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

// renderInlineText renders a fragment of inline wiki markup into HTML.
func renderInlineText(r *xhtmlRenderer, text string) string {
	ip := &inlineParser{r: r}
	calls := ip.parseInline(text, 0)
	sub := newRenderer(r.cfg)
	dispatch(sub, calls)
	return sub.doc.String()
}

func (r *xhtmlRenderer) internalLink(id, name string) string {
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
	isImage := false
	if name == "" {
		name = hsc(defaultName)
	} else if strings.HasPrefix(name, "{{") && strings.HasSuffix(name, "}}") {
		name = renderInlineText(r, name)
		isImage = true
	} else {
		name = renderInlineText(r, name)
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
		name: name, title: hsc(id), rel: rel,
	})
}

func (r *xhtmlRenderer) externalLink(rawURL, name string) string {
	if name == "" {
		name = hsc(rawURL)
	} else if strings.ContainsAny(name, "*/_'[<") {
		name = renderInlineText(r, name)
	} else {
		name = hsc(name)
	}
	scheme := strings.ToLower(strings.SplitN(rawURL, "://", 2)[0])
	if !allowedScheme(scheme) {
		return name
	}
	rel := ""
	if r.cfg.RelNofollow {
		rel += " ugc nofollow"
	}
	if r.cfg.TargetExtern != "" {
		rel += " noopener"
	}
	return r.formatLink(linkDef{
		url: rawURL, class: "urlextern", target: r.cfg.TargetExtern,
		title: hsc(rawURL), rel: rel, name: name,
	})
}

func (r *xhtmlRenderer) interwikiLink(match, name, wikiName, wikiURI string) string {
	class := regexpReplaceNonAlnum(wikiName)
	isImage := false
	if name == "" {
		name = hsc(wikiURI)
	} else if strings.HasPrefix(name, "{{") && strings.HasSuffix(name, "}}") {
		name = renderInlineText(r, name)
		isImage = true
	} else {
		name = renderInlineText(r, name)
	}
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
		return name
	}
	return r.formatLink(linkDef{
		url: u, class: class, target: r.cfg.TargetInterwiki, title: hsc(u), rel: rel, name: name,
	})
}

func (r *xhtmlRenderer) emailLink(address, name string) string {
	obfuscated := obfuscate(address)
	href := obfuscateURL(address)
	isImage := false
	if name == "" {
		name = obfuscated
	} else if strings.HasPrefix(name, "{{") && strings.HasSuffix(name, "}}") {
		name = renderInlineText(r, name)
		isImage = true
	} else {
		name = renderInlineText(r, name)
	}
	class := "mail"
	if isImage {
		class = "media"
	}
	return r.formatLink(linkDef{
		url: "mailto:" + href, class: class, title: obfuscated, name: name,
	})
}

func (r *xhtmlRenderer) windowsShareLink(url, name string) string {
	if name == "" {
		name = hsc(url)
	} else {
		name = hsc(name)
	}
	href := "file:///" + strings.ReplaceAll(url, `\`, "/")
	return r.formatLink(linkDef{
		url: href, class: "windows", title: hsc(url), name: name,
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
	// Simplified image rendering matching xhtml.php::_media for image mime types.
	if title != "" {
		title = hsc(title)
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

	if linking == "nolink" || linking == "linkonly" {
		if linking == "linkonly" {
			return ""
		}
		return img
	}
	// detail link
	href := r.detailLink(src)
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
		return r.cfg.BaseURL + "lib/exe/fetch.php?tok=" + tok + "&amp;media=" + url.QueryEscape(src)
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

func (r *xhtmlRenderer) exportLink(id, mode, params string) string {
	q := url.Values{}
	q.Set("id", id)
	q.Set("do", mode)
	parts := strings.SplitN(params, "=", 2)
	if len(parts) == 2 {
		q.Set(parts[0], parts[1])
	}
	return r.cfg.BaseURL + "doku.php?" + encodeQuery(q)
}

// ---------- helpers ----------

func (r *xhtmlRenderer) resolveInterWiki(shortcut, reference string, exists *bool, hasExists *bool) string {
	tmpl, ok := r.cfg.Interwiki[shortcut]
	if !ok {
		return ""
	}
	*hasExists = false
	// Resolve relative namespace in reference when requested by "this".
	if shortcut == "this" {
		// PHP's built-in "this" interwiki maps to a local doku.php URL.
		tmpl = r.cfg.SiteURL + strings.ReplaceAll(reference, "&amp;", "&")
		reference = ""
		*hasExists = false
	}
	// Split off a trailing hash anchor before placeholder substitution.
	var hash string
	if h := strings.LastIndex(reference, "#"); h >= 0 {
		hash = reference[h:]
		reference = reference[:h]
	}
	encoded := make([]rune, 0, len(reference))
	for _, c := range reference {
		if strings.ContainsRune(`[\]^`+"`"+`{|}#%`, c) {
			encoded = append(encoded, []rune(url.QueryEscape(string(c)))...)
		} else {
			encoded = append(encoded, c)
		}
	}
	name := string(encoded)
	u := tmpl
	if strings.ContainsAny(tmpl, "{}") {
		u = strings.ReplaceAll(u, "{NAME}", name)
		u = strings.ReplaceAll(u, "{URL}", url.QueryEscape(reference))
	} else {
		u += rawURLEncode(reference)
	}
	return u + hash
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
		return r.cfg.PageExists(id)
	}
	return false
}

func (r *xhtmlRenderer) mediaExists(id string) bool {
	if r.cfg.ExistingMedia != nil && r.cfg.ExistingMedia[id] {
		return true
	}
	return false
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
func hsc(s string) string {
	var b strings.Builder
	for _, c := range s {
		switch c {
		case '&':
			b.WriteString("&amp;")
		case '\'':
			b.WriteString("&#039;")
		case '"':
			b.WriteString("&quot;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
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

// html.EscapeString is used only for tests comparing with Go's standard lib.
var _ = html.EscapeString
