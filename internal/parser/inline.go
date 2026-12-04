package parser

import (
	"regexp"
	"strings"
)

type inlineParser struct {
	r *xhtmlRenderer
}

var (
	reBracketLink   = regexp.MustCompile(`(?s)\[\[[^\]]*\]\]`)
	reMedia         = regexp.MustCompile(`(?s)\{\{(?:[^\}]|\}[^\}])*\}\}`)
	reEmail         = regexp.MustCompile(`<[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}>`)
	reNowiki        = regexp.MustCompile(`(?s)<nowiki>(.*?)</nowiki>`)
	reNowikiAlt     = regexp.MustCompile(`(?s)%%(.*?)%%`)
	reLinebreak     = regexp.MustCompile(`\x5C{2}`)
	reWindowsShare  = regexp.MustCompile(`^\\\\[A-Za-z0-9_]+(?:\\[A-Za-z0-9_\-]+)+`)
	reExternal      = regexp.MustCompile(`(?i)\b(?:https?|ftp|ftps)://[^\s<>"'\[\]{}|\\^]+`)
	reWWW           = regexp.MustCompile(`(?i)\bwww\.[A-Za-z0-9.\-]+\.[A-Za-z]{2,}(?:/[^\s<>"'\[\]{}|\\^]*)?`)
	reFootnoteOpen  = regexp.MustCompile(`\(\(`)
	reFootnoteClose = regexp.MustCompile(`\)\)`)
	reDim           = regexp.MustCompile(`^(\d+)x(\d+)$`)
	reWidthOnly     = regexp.MustCompile(`^\d+$`)
	reLinkClass     = regexp.MustCompile(`\[\[([^\]|]+)(?:\|([^\]]*))?\]\]`)
)

type inlineMode struct {
	kind  string
	start int
}

// parseInline emits instruction calls for inline markup in s. base is the
// byte offset of s in the padded document source.
func (p *inlineParser) parseInline(s string, base int) []instruction {
	var out []instruction
	var stack []inlineMode
	cdataStart := 0
	doubleQuote := 0

	flush := func(end int) {
		if end > cdataStart {
			out = append(out, call("cdata", base+cdataStart, s[cdataStart:end]))
		}
	}
	open := func(name string, at, end int) {
		flush(at)
		out = append(out, call(name, base+at))
		cdataStart = end
	}
	closeMode := func(name string, at, end int) {
		flush(at)
		out = append(out, call(name, base+at))
		cdataStart = end
	}

	for i := 0; i < len(s); {
		// Closing markers take precedence when their mode is on the stack.
		closed := false
		if len(stack) > 0 {
			top := stack[len(stack)-1]
			var cm string
			var length int
			switch top.kind {
			case "strong":
				if strings.HasPrefix(s[i:], "**") && i > top.start+2 && !isSpaceByte(s[i-1]) {
					cm, length = "strong_close", 2
				}
			case "emphasis":
				if strings.HasPrefix(s[i:], "//") && i > top.start+2 && !isSpaceByte(s[i-1]) {
					cm, length = "emphasis_close", 2
				}
			case "underline":
				if strings.HasPrefix(s[i:], "__") && i > top.start+2 && !isSpaceByte(s[i-1]) {
					cm, length = "underline_close", 2
				}
			case "monospace":
				if strings.HasPrefix(s[i:], "''") && i > top.start+2 && !isSpaceByte(s[i-1]) {
					cm, length = "monospace_close", 2
				}
			case "subscript":
				if strings.HasPrefix(s[i:], "</sub>") && i > top.start+5 && !isSpaceByte(s[i-1]) {
					cm, length = "subscript_close", 6
				}
			case "superscript":
				if strings.HasPrefix(s[i:], "</sup>") && i > top.start+5 && !isSpaceByte(s[i-1]) {
					cm, length = "superscript_close", 6
				}
			case "deleted":
				if strings.HasPrefix(s[i:], "</del>") && i > top.start+5 && !isSpaceByte(s[i-1]) {
					cm, length = "deleted_close", 6
				}
			case "footnote":
				if strings.HasPrefix(s[i:], "))") {
					cm, length = "footnote_close", 2
				}
			}
			if cm != "" {
				closeMode(cm, i, i+length)
				stack = stack[:len(stack)-1]
				i += length
				continue
			}
			_ = closed
		}

		matched := false
		// Inline code spans: <code>...</code> (PHP Code mode, UNMATCHED state).
		if strings.HasPrefix(s[i:], "<code>") {
			if end := strings.Index(s[i+6:], "</code>"); end >= 0 {
				flush(i)
				out = append(out, call("code", base+i, s[i+6:i+6+end]))
				i += 6 + end + len("</code>")
				cdataStart = i
				continue
			}
		}

		// Protected unformatted text.
		if m := reNowiki.FindStringSubmatchIndex(s[i:]); m != nil && m[0] == 0 {
			flush(i)
			out = append(out, call("unformatted", base+i, s[i+m[2]:i+m[3]]))
			i += m[1]
			cdataStart = i
			continue
		}
		if m := reNowikiAlt.FindStringSubmatchIndex(s[i:]); m != nil && m[0] == 0 {
			flush(i)
			out = append(out, call("unformatted", base+i, s[i+m[2]:i+m[3]]))
			i += m[1]
			cdataStart = i
			continue
		}

		// Opening formatting markers.
		type opener struct {
			pat    string
			kind   string
			name   string
			length int
			nextOK bool
		}
		openers := []opener{
			{"**", "strong", "strong_open", 2, i+2 < len(s) && !isSpaceByte(s[i+2]) && s[i+2] != '*'},
			{"//", "emphasis", "emphasis_open", 2, i+2 < len(s) && !isSpaceByte(s[i+2]) && s[i+2] != '/'},
			{"__", "underline", "underline_open", 2, i+2 < len(s) && !isSpaceByte(s[i+2]) && s[i+2] != '_'},
			{"''", "monospace", "monospace_open", 2, i+2 < len(s) && !isSpaceByte(s[i+2]) && s[i+2] != '\''},
			{"<sub>", "subscript", "subscript_open", 5, i+5 < len(s) && !isSpaceByte(s[i+5])},
			{"<sup>", "superscript", "superscript_open", 5, i+5 < len(s) && !isSpaceByte(s[i+5])},
			{"<del>", "deleted", "deleted_open", 5, i+5 < len(s) && !isSpaceByte(s[i+5])},
		}
		for _, o := range openers {
			if o.nextOK && strings.HasPrefix(s[i:], o.pat) {
				open(o.name, i, i+o.length)
				stack = append(stack, inlineMode{kind: o.kind, start: i})
				i += o.length
				matched = true
				break
			}
		}
		if matched {
			continue
		}

		// Footnote opener.
		if strings.HasPrefix(s[i:], "((") {
			open("footnote_open", i, i+2)
			stack = append(stack, inlineMode{kind: "footnote", start: i})
			i += 2
			continue
		}

		// Internal / interwiki / external links.
		if m := reBracketLink.FindStringIndex(s[i:]); m != nil && m[0] == 0 {
			match := s[i : i+m[1]]
			flush(i)
			out = append(out, p.classifyLink(match, base+i)...)
			i += m[1]
			cdataStart = i
			continue
		}

		// Media.
		if m := reMedia.FindStringIndex(s[i:]); m != nil && m[0] == 0 {
			match := s[i : i+m[1]]
			flush(i)
			out = append(out, p.parseMedia(match, base+i)...)
			i += m[1]
			cdataStart = i
			continue
		}

		// Email.
		if m := reEmail.FindStringIndex(s[i:]); m != nil && m[0] == 0 {
			match := s[i : i+m[1]]
			flush(i)
			addr := match[1 : len(match)-1]
			out = append(out, call("emaillink", base+i, addr, nil))
			i += m[1]
			cdataStart = i
			continue
		}

		// Windows network share links (sort 350, before linebreak).
		if m := reWindowsShare.FindStringIndex(s[i:]); m != nil && m[0] == 0 {
			match := s[i : i+m[1]]
			flush(i)
			out = append(out, call("windowssharelink", base+i, match))
			i += m[1]
			cdataStart = i
			continue
		}

		// Forced line break.
		if m := reLinebreak.FindStringIndex(s[i:]); m != nil && m[0] == 0 {
			after := i + m[1]
			if after == len(s) || after < len(s) && (s[after] == ' ' || s[after] == '\t') {
				flush(i)
				out = append(out, call("linebreak", base+i))
				i = after
				if i < len(s) && (s[i] == ' ' || s[i] == '\t') {
					i++
				}
				cdataStart = i
				continue
			}
		}

		// Bare external URLs and www URLs.
		if m := reExternal.FindStringIndex(s[i:]); m != nil && m[0] == 0 && (i == 0 || isBoundary(s[i-1])) {
			match := s[i : i+m[1]]
			trimmed := trimTrailingPunct(match)
			flush(i)
			out = append(out, call("externallink", base+i, trimmed, nil))
			i += len(trimmed)
			cdataStart = i
			continue
		}
		if m := reWWW.FindStringIndex(s[i:]); m != nil && m[0] == 0 && (i == 0 || isBoundary(s[i-1])) {
			match := s[i : i+m[1]]
			trimmed := trimTrailingPunct(match)
			flush(i)
			out = append(out, call("externallink", base+i, "http://"+trimmed, trimmed))
			i += len(trimmed)
			cdataStart = i
			continue
		}

		// Typographic entities (PHP Entity mode).
		if strings.HasPrefix(s[i:], "---") {
			flush(i)
			out = append(out, call("entity", base+i, "---"))
			i += 3
			cdataStart = i
			continue
		}
		if strings.HasPrefix(s[i:], "--") {
			flush(i)
			out = append(out, call("entity", base+i, "--"))
			i += 2
			cdataStart = i
			continue
		}

		// Typographic double quotes.
		if s[i] == '"' {
			openCall := "doublequoteclosing"
			if doubleQuote <= 0 && (i == 0 || isQuoteBoundary(s[i-1])) && i+1 < len(s) && !isSpaceByte(s[i+1]) && !strings.ContainsRune(";,.?!", rune(s[i+1])) {
				openCall = "doublequoteopening"
			}
			if openCall == "doublequoteopening" {
				doubleQuote++
			} else if doubleQuote > 0 {
				doubleQuote--
			}
			flush(i)
			out = append(out, call(openCall, base+i))
			i++
			cdataStart = i
			continue
		}

		// Acronyms from conf/acronyms.conf.
		if p.r != nil && p.r.cfg.Acronyms != nil && (i == 0 || !isWordByte(s[i-1])) {
			end := i
			for end < len(s) && isWordByte(s[end]) {
				end++
			}
			word := s[i:end]
			if _, ok := p.r.cfg.Acronyms[word]; ok && end > i {
				flush(i)
				out = append(out, call("acronym", base+i, word))
				i = end
				cdataStart = i
				continue
			}
		}

		i++
	}
	// Unclosed formatting modes are dropped by the lexer (no close call).
	flush(len(s))
	return out
}

func isSpaceByte(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }

func isWordByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '?'
}

func isBoundary(b byte) bool {
	return isSpaceByte(b) || strings.ContainsRune("([{<\"'", rune(b))
}

func isQuoteBoundary(b byte) bool {
	return isSpaceByte(b) || strings.ContainsRune("/#~:+=&%@-()[]{}><\"'*_", rune(b))
}

func trimTrailingPunct(s string) string {
	return strings.TrimRight(s, ".,;:!?")
}

func (p *inlineParser) classifyLink(match string, pos int) []instruction {
	inner := match[2 : len(match)-2]
	target, name, _ := strings.Cut(inner, "|")
	target = strings.TrimSpace(target)
	if target == "" {
		return []instruction{call("cdata", pos, match)}
	}
	lower := strings.ToLower(target)
	switch {
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "ftp://"), strings.HasPrefix(lower, "ftps://"):
		return []instruction{call("externallink", pos, target, name)}
	case strings.Contains(target, ">"):
		wiki, uri, _ := strings.Cut(target, ">")
		return []instruction{call("interwikilink", pos, match, name, wiki, uri)}
	case strings.HasPrefix(target, `\\`):
		return []instruction{call("windowssharelink", pos, target, name)}
	case isEmail(target):
		return []instruction{call("emaillink", pos, target, name)}
	default:
		// Strip query params from ID; Link::classify keeps them as search params.
		return []instruction{call("internallink", pos, target, name)}
	}
}

func isEmail(s string) bool {
	return reEmail.MatchString("<" + s + ">")
}

func (p *inlineParser) parseMedia(match string, pos int) []instruction {
	body := match[2 : len(match)-2]
	// PHP sexplode('|', ..., 2): only the first pipe separates title.
	srcPart, title, _ := strings.Cut(body, "|")

	// Alignment is derived from spaces around the source part.
	ralign := strings.HasPrefix(srcPart, " ")
	lalign := strings.HasSuffix(srcPart, " ")
	align := ""
	switch {
	case lalign && ralign:
		align = "center"
	case ralign:
		align = "right"
	case lalign:
		align = "left"
	}
	src := strings.TrimSpace(srcPart)

	var width, height, cache, linking string
	if q := strings.Index(src, "?"); q >= 0 {
		query := src[q+1:]
		src = src[:q]
		if reDim.MatchString(query) {
			m := reDim.FindStringSubmatch(query)
			width, height = m[1], m[2]
		}
		if reWidthOnly.MatchString(query) {
			width = query
		}
		for _, part := range strings.Split(query, "&") {
			switch {
			case part == "left" || part == "right" || part == "center":
				align = part
			case strings.HasPrefix(part, "w="):
				width = strings.TrimPrefix(part, "w=")
			case strings.HasPrefix(part, "h="):
				height = strings.TrimPrefix(part, "h=")
			case strings.HasPrefix(part, "cache="):
				cache = strings.TrimPrefix(part, "cache=")
			case part == "nolink":
				linking = "nolink"
			case part == "linkonly":
				linking = "linkonly"
			case part == "direct":
				linking = "direct"
			}
		}
	}
	if isExternal(src) {
		return []instruction{call("externalmedia", pos, src, title, align, width, height, cache, linking)}
	}
	return []instruction{call("internalmedia", pos, src, title, align, width, height, cache, linking)}
}
