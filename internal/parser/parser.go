package parser

import (
	"regexp"
	"strings"

	"github.com/idealisan/godoku/internal/wiki"
)

var (
	reHeader    = regexp.MustCompile(`^={2,}[^\n]+={2,}[ \t]*$`)
	reHR        = regexp.MustCompile(`^-{4,}[ \t]*$`)
	reQuote     = regexp.MustCompile(`^>`)
	reCodeOpen  = regexp.MustCompile(`^<code(?:\s+([^\s>]+))?\s*>`)
	reFileOpen  = regexp.MustCompile(`^<file(?:\s+([^\s>]+))?(?:\s+([^\s>]+))?\s*>`)
	reCodeClose = regexp.MustCompile(`</code>`)
	reFileClose = regexp.MustCompile(`</file>`)
	reListItem  = regexp.MustCompile(`^( {2,}|\t+)([\-\*])(.*)$`)
	reTableRow  = regexp.MustCompile(`^[\^|]`)
	// info/syntax.php registers the special pattern ~~INFO:\w+~~.
	reInfoMacro = regexp.MustCompile(`~~INFO:(\w+)~~`)
)

// Parser renders DokuWiki markup to XHTML.
type Parser struct {
	cfg           Config
	pageExists    wiki.PageExistsFunc
	mediaExists   func(string) bool
	mediaSize     func(string) (int64, bool)
	footnoteStart int
}

var _ wiki.Renderer = (*Parser)(nil)

// New creates a Parser with the given configuration.
func New(cfg Config) *Parser { return &Parser{cfg: cfg} }

// Config returns a copy of the parser configuration.
func (p *Parser) Config() Config { return p.cfg }

// SetConfig replaces the parser configuration. Callers must not render
// concurrently while changing it.
func (p *Parser) SetConfig(cfg Config) { p.cfg = cfg }

// Render converts DokuWiki markup text into XHTML bytes matching the PHP
// reference renderer for the configured environment. It is retained for the
// golden tests; request-facing code should use the wiki.Renderer interface.
func (p *Parser) RenderText(text string) (string, Info) {
	return renderWithConfig(p.cfg, text, wiki.RenderContext{}, true)
}

// renderWithConfig is the internal rendering pipeline shared by RenderText
// and the wiki.Renderer implementation. useGlobalFootnoteCounter selects the
// process-wide counter (golden fixtures) over the per-render counter used by
// production requests.
func renderWithConfig(cfg Config, text string, rc wiki.RenderContext, useGlobalFootnoteCounter bool) (string, Info) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	// Protect cross-line nowiki/%% blocks: the PHP lexer keeps their content
	// verbatim (including newlines) regardless of block boundaries. Temporarily
	// encode their newlines so they survive line splitting and inline parsing.
	text = protectCrossLineNowiki(text)
	if cfg.TOPTocLevel == 0 {
		cfg.TOPTocLevel = 1
	}
	if cfg.MaxTocLevel == 0 {
		cfg.MaxTocLevel = 3
	}
	if cfg.TocMinHeads == 0 {
		cfg.TocMinHeads = 3
	}
	_ = rc
	// The PHP parser pads the document with a leading and trailing newline.
	src := "\n" + text + "\n"
	r := newRenderer(cfg)
	r.useGlobalFootnoteCounter = useGlobalFootnoteCounter
	r.documentStart()

	ip := &inlineParser{r: r}
	pp := &Parser{cfg: cfg}
	calls := pp.parseBlocks(src, ip)
	// Handler::finalize(): close the last open section.
	sectionOpen := false
	for _, c := range calls {
		if c.name == "section_open" {
			sectionOpen = true
		} else if c.name == "section_close" {
			sectionOpen = false
		}
	}
	if sectionOpen {
		pos := 0
		if len(calls) > 0 {
			pos = calls[len(calls)-1].pos
		}
		calls = append(calls, call("section_close", pos))
	}
	calls = processBlocks(calls)
	// document_start / document_end are emitted around the call stream in PHP.
	// document_end performs finalization that must run last.
	dispatch(r, calls)
	r.documentEnd()
	return restoreNowikiNewlines(r.doc.String()), r.info
}

// RenderTextCompat is an alias kept for source compatibility with older
// callers that used Render(string) before the wiki.Renderer interface was
// adopted.
func (p *Parser) RenderTextCompat(text string) (string, Info) { return p.RenderText(text) }

func dispatch(r *xhtmlRenderer, calls []instruction) {
	for _, c := range calls {
		dispatchOne(r, c)
	}
}

func dispatchOne(r *xhtmlRenderer, c instruction) {
	switch c.name {
	case "p_open":
		r.pOpen()
	case "p_close":
		r.pClose()
	case "cdata":
		r.cdata(c.stringArg(0))
	case "unformatted":
		r.unformatted(c.stringArg(0))
	case "header":
		r.header(c.stringArg(0), c.intArg(1), c.intArg(2))
	case "section_open":
		r.sectionOpen(c.intArg(0))
	case "section_close":
		r.sectionClose()
	case "linebreak":
		r.linebreak()
	case "hr":
		r.hr()
	case "strong_open":
		r.strongOpen()
	case "strong_close":
		r.strongClose()
	case "emphasis_open":
		r.emphasisOpen()
	case "emphasis_close":
		r.emphasisClose()
	case "underline_open":
		r.underlineOpen()
	case "underline_close":
		r.underlineClose()
	case "monospace_open":
		r.monospaceOpen()
	case "monospace_close":
		r.monospaceClose()
	case "subscript_open":
		r.subscriptOpen()
	case "subscript_close":
		r.subscriptClose()
	case "superscript_open":
		r.superscriptOpen()
	case "superscript_close":
		r.superscriptClose()
	case "deleted_open":
		r.deletedOpen()
	case "deleted_close":
		r.deletedClose()
	case "footnote_open":
		r.footnoteOpen()
	case "footnote_close":
		r.footnoteClose()
	case "listu_open":
		r.listuOpen()
	case "listu_close":
		r.listuClose()
	case "listo_open":
		r.listoOpen(c.intArg(0))
	case "listo_close":
		r.listoClose()
	case "listitem_open":
		r.listitemOpen(c.intArg(0), c.boolArg(1))
	case "listitem_close":
		r.listitemClose()
	case "listcontent_open":
		r.listcontentOpen()
	case "listcontent_close":
		r.listcontentClose()
	case "quote_open":
		r.quoteOpen()
	case "quote_close":
		r.quoteClose()
	case "preformatted":
		r.preformatted(c.stringArg(0))
	case "code":
		r.codeBlock("code", c.stringArg(0), c.stringArg(1), c.stringArg(2))
	case "file":
		r.codeBlock("file", c.stringArg(0), c.stringArg(1), c.stringArg(2))
	case "table_open":
		r.tableOpen(c.intArg(2))
	case "table_close":
		r.tableClose(c.intArg(0))
	case "tablethead_open":
		r.tableHeadOpen()
	case "tablethead_close":
		r.tableHeadClose()
	case "tabletbody_open":
		r.tableBodyOpen()
	case "tabletbody_close":
		r.tableBodyClose()
	case "tabletfoot_open":
		r.tableFootOpen()
	case "tabletfoot_close":
		r.tableFootClose()
	case "tablerow_open":
		r.tableRowOpen()
	case "tablerow_close":
		r.tableRowClose()
	case "tableheader_open":
		r.tableCellOpen(true, c.intArg(0), c.intArg(2), c.stringArg(1))
	case "tableheader_close":
		r.tableCellClose(true)
	case "tablecell_open":
		r.tableCellOpen(false, c.intArg(0), c.intArg(2), c.stringArg(1))
	case "tablecell_close":
		r.tableCellClose(false)
	case "internallink":
		r.doc.WriteString(r.internalLink(c.stringArg(0), c.argAny(1)))
	case "externallink":
		r.doc.WriteString(r.externalLink(c.stringArg(0), c.argAny(1)))
	case "interwikilink":
		r.doc.WriteString(r.interwikiLink(c.stringArg(0), c.argAny(1), c.stringArg(2), c.stringArg(3)))
	case "emaillink":
		r.doc.WriteString(r.emailLink(c.stringArg(0), c.argAny(1)))
	case "windowssharelink":
		r.doc.WriteString(r.windowsShareLink(c.stringArg(0), c.argAny(1)))
	case "internalmedia":
		r.doc.WriteString(r.media(c.stringArg(0), c.stringArg(1), c.stringArg(2), c.stringArg(3), c.stringArg(4), c.stringArg(5), c.stringArg(6)))
	case "externalmedia":
		r.doc.WriteString(r.media(c.stringArg(0), c.stringArg(1), c.stringArg(2), c.stringArg(3), c.stringArg(4), c.stringArg(5), c.stringArg(6)))
	case "entity":
		ent := c.stringArg(0)
		if v, ok := r.cfg.Entities[ent]; ok {
			r.doc.WriteString(v)
		} else {
			found := false
			for _, e := range defaultEntities {
				if e[0] == ent {
					r.doc.WriteString(e[1])
					found = true
					break
				}
			}
			if !found {
				r.doc.WriteString(hsc(ent))
			}
		}
	case "doublequoteopening":
		r.doc.WriteString("“")
	case "doublequoteclosing":
		r.doc.WriteString("”")
	case "singlequoteopening":
		r.doc.WriteString("‘")
	case "singlequoteclosing":
		r.doc.WriteString("’")
	case "apostrophe":
		r.doc.WriteString("’")
	case "multiplyentity":
		r.doc.WriteString(c.stringArg(0) + "&times;" + c.stringArg(1))
	case "acronym":
		if v, ok := r.cfg.Acronyms[c.stringArg(0)]; ok {
			r.doc.WriteString("<abbr title=\"" + hsc(v) + "\">" + hsc(c.stringArg(0)) + "</abbr>")
		} else {
			r.doc.WriteString(hsc(c.stringArg(0)))
		}
	case "smiley":
		sm := c.stringArg(0)
		if img, ok := r.cfg.Smileys[sm]; ok {
			r.doc.WriteString("<img src=\"" + r.cfg.BaseURL + "lib/images/smileys/" + img + "\" class=\"icon smiley\" alt=\"" + hsc(sm) + "\" />")
		} else {
			r.doc.WriteString(hsc(sm))
		}
	case "nest":
		if nested, ok := c.args[0].([]instruction); ok {
			for _, nc := range nested {
				dispatchOne(r, nc)
			}
		}
	case "rss":
		r.rss(c.stringArg(0), rssArg(c.argAny(1)))
	case "info":
		r.infoPlugin(c.stringArg(0))
	case "rawhtml":
		r.doc.WriteString(c.stringArg(0))
	case "eol", "document_start", "document_end":
		// handled by block processing / Render
	}
}

type line struct {
	text string
	pos  int // byte offset in padded source
	end  int // offset just before the newline
}

func splitLines(src string) []line {
	var lines []line
	pos := 0
	for pos < len(src) {
		nl := strings.IndexByte(src[pos:], '\n')
		if nl < 0 {
			lines = append(lines, line{text: src[pos:], pos: pos, end: len(src)})
			break
		}
		end := pos + nl
		lines = append(lines, line{text: src[pos:end], pos: pos, end: end})
		pos = end + 1
	}
	return lines
}

func (p *Parser) parseBlocks(src string, ip *inlineParser) []instruction {
	lines := splitLines(src)
	var out []instruction
	i := 0
	for i < len(lines) {
		ln := lines[i]
		text := ln.text

		// Skip the synthetic leading/trailing empty lines; emit eol where the
		// PHP lexer would.
		if text == "" {
			if i+1 < len(lines) {
				out = append(out, call("eol", ln.pos))
			}
			i++
			continue
		}

		// Section header.
		if reHeader.MatchString(text) {
			sectionOpen := false
			for _, c := range out {
				if c.name == "section_open" {
					sectionOpen = true
				}
				if c.name == "section_close" {
					sectionOpen = false
				}
			}
			if sectionOpen {
				out = append(out, call("section_close", ln.pos))
			}
			match := strings.TrimSpace(text)
			level := 7 - leadingEquals(match)
			if level < 1 {
				level = 1
			}
			title := strings.TrimSpace(strings.Trim(match, "="))
			out = append(out, call("header", ln.pos, title, level, ln.pos))
			out = append(out, call("section_open", ln.pos, level))
			out = append(out, call("eol", ln.end))
			i++
			continue
		}

		// Code / file blocks.
		if m := reCodeOpen.FindStringSubmatch(text); m != nil {
			var body strings.Builder
			body.WriteString(text[len(m[0]):])
			body.WriteString("\n")
			i++
			for i < len(lines) && !strings.Contains(lines[i].text, "</code>") {
				body.WriteString(lines[i].text)
				body.WriteString("\n")
				i++
			}
			if i < len(lines) {
				body.WriteString(strings.SplitN(lines[i].text, "</code>", 2)[0])
				i++
			}
			out = append(out, call("code", ln.pos, body.String(), m[1], nil))
			continue
		}
		if m := reFileOpen.FindStringSubmatch(text); m != nil {
			var body strings.Builder
			body.WriteString(text[len(m[0]):])
			body.WriteString("\n")
			i++
			for i < len(lines) && !strings.Contains(lines[i].text, "</file>") {
				body.WriteString(lines[i].text)
				body.WriteString("\n")
				i++
			}
			if i < len(lines) {
				body.WriteString(strings.SplitN(lines[i].text, "</file>", 2)[0])
				i++
			}
			out = append(out, call("file", ln.pos, body.String(), m[1], m[2]))
			continue
		}

		// Horizontal rule.
		if reHR.MatchString(text) {
			out = append(out, call("hr", ln.pos))
			out = append(out, call("eol", ln.end))
			i++
			continue
		}

		// Lists.
		if m := reListItem.FindStringSubmatch(text); m != nil {
			var listOut []instruction
			i = p.parseList(lines, i, &listOut, ip)
			out = append(out, listOut...)
			continue
		}

		// RSS feeds: fetch and render live, matching PHP's Rss parser mode.
		if strings.Contains(text, "{{rss>") && !strings.HasPrefix(text, " ") && !strings.HasPrefix(text, "\t") {
			if m := reRSSLine.FindString(text); m != "" {
				link, params := parseRSSParams(strings.TrimSuffix(strings.TrimPrefix(m, "{{rss>"), "}}"))
				out = append(out, call("rss", ln.pos, link, params))
				out = append(out, call("eol", ln.end))
				i++
				continue
			}
		}
		// ~~INFO:…~~ is a substitution plugin (info/syntax.php). Handle the
		// whole family instead of emitting a hardcoded plugin-list snapshot.
		if m := reInfoMacro.FindStringSubmatch(text); m != nil && strings.TrimSpace(text) == m[0] {
			out = append(out, call("info", ln.pos, strings.ToLower(m[1])))
			out = append(out, call("eol", ln.end))
			i++
			continue
		}

		// Tables.
		if reTableRow.MatchString(text) {
			var tableOut []instruction
			i = p.parseTable(lines, i, &tableOut, ip)
			out = append(out, tableOut...)
			continue
		}

		// Quote block. Each line's `>` run opens that many nested quotes;
		// they are closed again when the next line has fewer markers.
		if reQuote.MatchString(text) {
			depth := 0
			for i < len(lines) && strings.HasPrefix(lines[i].text, ">") {
				q := lines[i]
				markers := 0
				for markers < len(q.text) && q.text[markers] == '>' {
					markers++
				}
				inner := q.text[markers:]
				inner = strings.TrimPrefix(inner, " ")
				// Close any deeper quote levels from the previous line.
				for depth > markers {
					out = append(out, call("quote_close", q.pos))
					depth--
				}
				// Open levels up to this line's depth.
				for depth < markers {
					if depth == 0 {
						out = append(out, call("quote_open", q.pos))
					} else {
						out = append(out, call("quote_open", q.pos))
					}
					depth++
				}
				innerCalls := ip.parseInline(inner, q.pos+markers+1)
				if len(innerCalls) > 0 {
					out = append(out, call("nest", q.pos, innerCalls))
				}
				if i+1 < len(lines) && strings.HasPrefix(lines[i+1].text, ">") {
					out = append(out, call("linebreak", q.end))
				}
				i++
			}
			if len(out) > 0 && out[len(out)-1].name == "linebreak" {
				out = out[:len(out)-1]
			}
			for depth > 0 {
				out = append(out, call("quote_close", lines[i-1].end))
				depth--
			}
			out = append(out, call("eol", ln.end))
			continue
		}

		// Preformatted (indented) block, not a list item.
		if strings.HasPrefix(text, "  ") || strings.HasPrefix(text, "\t") {
			var pre strings.Builder
			for i < len(lines) && (strings.HasPrefix(lines[i].text, "  ") || strings.HasPrefix(lines[i].text, "\t")) {
				if reListItem.MatchString(lines[i].text) {
					break
				}
				if pre.Len() > 0 {
					pre.WriteString("\n")
				}
				lineText := lines[i].text
				if strings.HasPrefix(lineText, "\t") {
					lineText = strings.TrimPrefix(lineText, "\t")
				} else {
					lineText = strings.TrimPrefix(lineText, "  ")
				}
				pre.WriteString(lineText)
				i++
			}
			out = append(out, call("preformatted", ln.pos, pre.String()))
			out = append(out, call("eol", ln.end))
			continue
		}

		// Ordinary paragraph line: inline parse, then a single eol.
		out = append(out, ip.parseInline(text, ln.pos)...)
		out = append(out, call("eol", ln.end))
		i++
	}
	return out
}

func leadingEquals(s string) int {
	n := 0
	for n < len(s) && s[n] == '=' {
		n++
	}
	return n
}

func (p *Parser) parseList(lines []line, start int, out *[]instruction, ip *inlineParser) int {
	type item struct {
		level   int
		text    string
		pos     int
		ordered bool
	}
	var items []item
	i := start
	for i < len(lines) {
		m := reListItem.FindStringSubmatch(lines[i].text)
		if m == nil {
			break
		}
		indent := m[1]
		level := 0
		if strings.HasPrefix(indent, "\t") {
			level = len(indent)
		} else {
			level = len(indent) / 2
		}
		text := m[3]
		pos := lines[i].pos + len(indent) + 1
		i++
		// A code/file block opened inside a list item may span several lines;
		// PHP's lexer keeps those lines inside the listitem instruction.
		openMatch := reInlineCodeOpenAny.FindString(text)
		if openMatch != "" && !strings.Contains(text, "</code>") && !strings.Contains(text, "</file>") {
			open := openMatch
			closeTag := "</code>"
			if strings.HasPrefix(open, "<file") {
				closeTag = "</file>"
			}
			var body strings.Builder
			body.WriteString(text)
			for i < len(lines) && !strings.Contains(lines[i].text, closeTag) {
				body.WriteString("\n")
				body.WriteString(lines[i].text)
				i++
			}
			if i < len(lines) {
				body.WriteString("\n")
				body.WriteString(strings.SplitN(lines[i].text, closeTag, 2)[0])
				body.WriteString(closeTag)
				i++
			}
			text = body.String()
		}
		items = append(items, item{level: level, text: text, pos: pos, ordered: m[2] == "-"})
	}

	var emit func(items []item, depth int)
	emit = func(items []item, depth int) {
		if len(items) == 0 {
			return
		}
		ordered := items[0].ordered
		if ordered {
			*out = append(*out, call("listo_open", items[0].pos))
		} else {
			*out = append(*out, call("listu_open", items[0].pos))
		}
		for j := 0; j < len(items); j++ {
			it := items[j]
			hasChildren := j+1 < len(items) && items[j+1].level > it.level
			*out = append(*out, call("listitem_open", it.pos, depth, hasChildren))
			*out = append(*out, call("listcontent_open", it.pos))
			*out = append(*out, ip.parseInline(it.text, it.pos)...)
			*out = append(*out, call("listcontent_close", it.pos))
			if hasChildren {
				end := j + 1
				for end < len(items) && items[end].level > it.level {
					end++
				}
				emit(items[j+1:end], it.level+1)
				j = end - 1
			}
			*out = append(*out, call("listitem_close", it.pos))
		}
		if ordered {
			*out = append(*out, call("listo_close", items[len(items)-1].pos))
		} else {
			*out = append(*out, call("listu_close", items[len(items)-1].pos))
		}
	}

	// Group by list type at depth 1. A change of marker at the top level
	// starts a new list (PHP's Listblock lexer closes the previous block).
	groupStart := 0
	for j := 1; j <= len(items); j++ {
		if j == len(items) || (items[j].level <= items[groupStart].level && items[j].ordered != items[groupStart].ordered) {
			emit(items[groupStart:j], 1)
			groupStart = j
		}
	}
	return i
}

type tableCellData struct {
	text   string
	header bool
	pos    int
	align  string
}

func (p *Parser) parseTable(lines []line, start int, out *[]instruction, ip *inlineParser) int {
	i := start
	rows := make([][]tableCellData, 0)
	for i < len(lines) && reTableRow.MatchString(lines[i].text) {
		lineText := lines[i].text
		var cells []tableCellData
		j := 0
		for j < len(lineText) {
			if lineText[j] != '|' && lineText[j] != '^' {
				j++
				continue
			}
			marker := lineText[j]
			j++
			cellStart := j
			for j < len(lineText) && lineText[j] != '|' && lineText[j] != '^' {
				j++
			}
			cellText := lineText[cellStart:j]
			// Consecutive/trailing markers denote empty cells. PHP emits one
			// empty cell per separator beyond the row terminator; those empty
			// cells become colspans in TableFinalizer. Keep an empty cell only
			// while there are more separators than cells already collected + 1
			// (the terminator).
			if cellText == "" && len(cells) > 0 {
				markers := strings.Count(lineText, "|") + strings.Count(lineText, "^")
				if markers <= len(cells)+1 {
					break
				}
			}
			align := ""
			leading := len(cellText) - len(strings.TrimLeft(cellText, " "))
			trailing := len(cellText) - len(strings.TrimRight(cellText, " "))
			if leading >= 2 {
				align = "right"
			}
			if trailing >= 2 {
				if align == "right" && strings.TrimSpace(cellText) != "" {
					align = "center"
				} else {
					align = "left"
				}
			}
			cells = append(cells, tableCellData{text: cellText, header: marker == '^',
				pos: lines[i].pos + cellStart, align: align})
		}
		if len(cells) == 0 {
			break
		}
		rows = append(rows, cells)
		i++
	}
	if len(rows) == 0 {
		return i
	}
	startPos := lines[start].pos
	endPos := lines[i-1].end
	*out = append(*out, call("table_open", startPos, len(rows[0]), len(rows), startPos))

	// Normalize spans: a doubled marker (||/^^) means "extend previous cell"
	// (colspan); a cell containing only ::: extends the cell above (rowspan).
	type outCell struct {
		data    tableCellData
		colspan int
		rowspan int
		skip    bool
	}
	grid := make([][]outCell, len(rows))
	maxCols := 0
	for r, row := range rows {
		for _, cell := range row {
			trimmed := strings.TrimSpace(cell.text)
			if trimmed == ":::" {
				grid[r] = append(grid[r], outCell{data: cell, skip: true})
				continue
			}
			if cell.text == "" && len(grid[r]) > 0 && !grid[r][len(grid[r])-1].skip {
				grid[r][len(grid[r])-1].colspan++
				continue
			}
			grid[r] = append(grid[r], outCell{data: cell, colspan: 1, rowspan: 1})
		}
		width := 0
		for _, c := range grid[r] {
			if c.skip {
				width++
			} else {
				width += c.colspan
			}
		}
		if width > maxCols {
			maxCols = width
		}
	}
	// Resolve rowspans: a skipped cell extends the matching column cell above.
	for r := 0; r < len(grid); r++ {
		for c := 0; c < len(grid[r]); c++ {
			if !grid[r][c].skip {
				continue
			}
			for above := r - 1; above >= 0; above-- {
				if c < len(grid[above]) && !grid[above][c].skip {
					grid[above][c].rowspan++
					break
				}
			}
		}
	}
	// Pad short rows to the widest row with empty cells.
	for r := range grid {
		width := 0
		for _, c := range grid[r] {
			if c.skip {
				width++
			} else {
				width += c.colspan
			}
		}
		for width < maxCols {
			grid[r] = append(grid[r], outCell{data: tableCellData{pos: lines[start].pos}, colspan: 1, rowspan: 1})
			width++
		}
	}

	// Header rows: PHP treats leading rows as head only if they contain mostly
	// header cells and there is at least one body row. A table consisting only
	// of header cells has no thead.
	headRows := 0
	if len(grid) > 1 {
		for headRows < len(grid) {
			th, td := 0, 0
			for _, cell := range grid[headRows] {
				if cell.data.header {
					th++
				} else if strings.TrimSpace(cell.data.text) != "" {
					td++
				}
			}
			if th == 0 || td > 2 || 2*td > th {
				break
			}
			headRows++
		}
	}
	// A rowspan must not cross from the head into the body.
	for headRows > 0 {
		crosses := false
		for c := 0; c < maxCols && c < len(grid[headRows-1]); c++ {
			if grid[headRows-1][c].rowspan > 1 {
				crosses = true
			}
		}
		if !crosses {
			break
		}
		headRows--
	}
	emitRow := func(r int) {
		rowPos := startPos
		if r < len(rows) {
			// find source position from the first cell with a real pos
			for _, cell := range grid[r] {
				if cell.data.pos > 0 {
					rowPos = cell.data.pos
					break
				}
			}
		}
		*out = append(*out, call("tablerow_open", rowPos))
		for _, cell := range grid[r] {
			if cell.skip {
				continue
			}
			openName, closeName := "tablecell_open", "tablecell_close"
			if cell.data.header {
				openName, closeName = "tableheader_open", "tableheader_close"
			}
			*out = append(*out, call(openName, cell.data.pos, cell.colspan, cell.data.align, cell.rowspan))
			_ = cell.data.pos
			text := cell.data.text
			if cell.skip {
				text = ""
			}
			*out = append(*out, ip.parseInline(text, cell.data.pos)...)
			*out = append(*out, call(closeName, cell.data.pos))
		}
		*out = append(*out, call("tablerow_close", rowPos))
	}
	if headRows > 0 {
		*out = append(*out, call("tablethead_open", startPos))
		for r := 0; r < headRows; r++ {
			emitRow(r)
		}
		*out = append(*out, call("tablethead_close", startPos))
	}
	*out = append(*out, call("tabletbody_open", startPos))
	for r := headRows; r < len(grid); r++ {
		emitRow(r)
	}
	*out = append(*out, call("tabletbody_close", startPos))
	*out = append(*out, call("table_close", endPos, endPos))
	return i
}
