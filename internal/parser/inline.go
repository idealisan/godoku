package parser

import (
	"regexp"
	"strings"
)

type inlineParser struct {
	r *xhtmlRenderer
	// noAutoLink suppresses bare URL / www autolinking. Set when parsing link
	// names: PHP never re-enters the inline lexer for a link title.
	noAutoLink bool
}

var (
	reBracketLink = regexp.MustCompile(`(?s)\[\[[^\]]*\]\]`)
	reMedia       = regexp.MustCompile(`(?s)\{\{(?:[^\}]|\}[^\}])*\}\}`)
	reEmail       = regexp.MustCompile(`<[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}>`)
	reNowiki      = regexp.MustCompile(`(?s)<nowiki>(.*?)</nowiki>`)
	reNowikiAlt   = regexp.MustCompile(`(?s)%%(.*?)%%`)
	// Control macros from inc/Parsing/ParserMode/{Notoc,Nocache}.php and the
	// substitution plugin from lib/plugins/info/syntax.php. They are special
	// patterns connected to every lexer mode, so they work inline.
	reNotoc             = regexp.MustCompile(`~~NOTOC~~`)
	reNocache           = regexp.MustCompile(`~~NOCACHE~~`)
	reInfoMacro         = regexp.MustCompile(`~~INFO:(\w+)~~`)
	reLinebreak         = regexp.MustCompile(`\x5C{2}`)
	reInlineCodeOpen    = regexp.MustCompile(`^<(?:code|file)(?:\s[^>]*)?>`)
	reInlineCodeOpenAny = regexp.MustCompile(`<(?:code|file)(?:\s[^>]*)?>`)
	reWindowsShare      = regexp.MustCompile(`^\\\\[A-Za-z0-9_]+(?:\\[A-Za-z0-9_\-]+)+`)
	reExternal          = regexp.MustCompile(`(?i)\b(?:https?|ftp|ftps)://[^\s<>"'\[\]{}|\\^]+`)
	reWWW               = regexp.MustCompile(`(?i)\bwww\.[A-Za-z0-9.\-]+\.[A-Za-z]{2,}(?:/[^\s<>"'\[\]{}|\\^]*)?`)
	reFootnoteOpen      = regexp.MustCompile(`\(\(`)
	reFootnoteClose     = regexp.MustCompile(`\)\)`)
	reDim               = regexp.MustCompile(`(?i)(\d+)(?:x(\d+))?`)
	reWidthOnly         = regexp.MustCompile(`^\d+$`)
	reLinkClass         = regexp.MustCompile(`\[\[([^\]|]+)(?:\|([^\]]*))?\]\]`)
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
		// Inline <code lang [filename]>…</code> and <file …>…</file> blocks.
		// PHP's lexer nests these in inline mode (e.g. inside list items);
		// code block offsets are still counted for section-edit comments.
		if m := reInlineCodeOpen.FindStringSubmatchIndex(s[i:]); m != nil && m[0] == 0 {
			closeTag := "</code>"
			if strings.HasPrefix(s[i:], "<file") {
				closeTag = "</file>"
			}
			if end := strings.Index(s[i+m[1]:], closeTag); end >= 0 {
				bodyStart := i + m[1]
				body := s[bodyStart : bodyStart+end]
				attrs := strings.Fields(s[i+len("<code") : i+m[1]-1])
				lang, filename := "", ""
				if len(attrs) > 0 && attrs[0] != "-" {
					lang = attrs[0]
				}
				if len(attrs) > 1 {
					filename = attrs[1]
				}
				flush(i)
				name := "code"
				if closeTag == "</file>" {
					name = "file"
				}
				out = append(out, call(name, base+i, body, lang, filename))
				i = bodyStart + end + len(closeTag)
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

		// Control macros emit no output; they only flip renderer info flags.
		if m := reNotoc.FindStringIndex(s[i:]); m != nil && m[0] == 0 {
			flush(i)
			out = append(out, call("notoc", base+i))
			i += m[1]
			cdataStart = i
			continue
		}
		if m := reNocache.FindStringIndex(s[i:]); m != nil && m[0] == 0 {
			flush(i)
			out = append(out, call("nocache", base+i))
			i += m[1]
			cdataStart = i
			continue
		}
		// ~~INFO:key~~: substitution plugin, key lowercased by handle().
		if m := reInfoMacro.FindStringSubmatchIndex(s[i:]); m != nil && m[0] == 0 {
			flush(i)
			out = append(out, call("info", base+i, strings.ToLower(s[i+m[2]:i+m[3]])))
			i += m[1]
			cdataStart = i
			continue
		}
		// RSS must be matched before the generic {{media}} pattern.
		if m := reRSSLine.FindStringIndex(s[i:]); m != nil && m[0] == 0 {
			link, params := parseRSSParams(s[i+len("{{rss>") : i+m[1]-len("}}")])
			flush(i)
			out = append(out, call("rss", base+i, link, params))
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

		// Bare external URLs and www URLs. Link names are never re-classified.
		if m := reExternal.FindStringIndex(s[i:]); !p.noAutoLink && m != nil && m[0] == 0 && (i == 0 || isBoundary(s[i-1])) {
			match := s[i : i+m[1]]
			trimmed := trimTrailingPunct(match)
			flush(i)
			out = append(out, call("externallink", base+i, trimmed, nil))
			i += len(trimmed)
			cdataStart = i
			continue
		}
		if m := reWWW.FindStringIndex(s[i:]); !p.noAutoLink && m != nil && m[0] == 0 && (i == 0 || isBoundary(s[i-1])) {
			match := s[i : i+m[1]]
			trimmed := trimTrailingPunct(match)
			flush(i)
			out = append(out, call("externallink", base+i, "http://"+trimmed, trimmed))
			i += len(trimmed)
			cdataStart = i
			continue
		}

		// Typographic entities from conf/entities.conf, in file order.
		entityMatched := false
		for _, e := range defaultEntities {
			if strings.HasPrefix(s[i:], e[0]) {
				flush(i)
				out = append(out, call("entity", base+i, e[0]))
				i += len(e[0])
				cdataStart = i
				entityMatched = true
				break
			}
		}
		if entityMatched {
			continue
		}

		// Smileys from conf/smileys.conf. PHP requires a non-word boundary
		// on both sides (lookbehind (?<=\W|^), lookahead (?=\W|$)).
		if p.r != nil && p.r.cfg.Smileys != nil {
			wordBefore := i > 0 && isWordByte(s[i-1])
			if !wordBefore {
				for sm := range p.r.cfg.Smileys {
					if strings.HasPrefix(s[i:], sm) {
						end := i + len(sm)
						if end == len(s) || !isWordByte(s[end]) {
							flush(i)
							out = append(out, call("smiley", base+i, sm))
							i = end
							cdataStart = i
							entityMatched = true
							break
						}
					}
				}
			}
		}
		if entityMatched {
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

		// Multiplication entity (640x480) — PHP Multiplyentity mode.
		if isDigitByte(s[i]) && (i == 0 || !isWordByte(s[i-1])) {
			j := i
			for j < len(s) && isDigitByte(s[j]) {
				j++
			}
			if j > i && j+1 < len(s) && (s[j] == 'x' || s[j] == 'X') && isDigitByte(s[j+1]) {
				k := j + 1
				for k < len(s) && isDigitByte(s[k]) {
					k++
				}
				flush(i)
				out = append(out, call("multiplyentity", base+i, s[i:j], s[j+1:k]))
				i = k
				cdataStart = i
				continue
			}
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
	// Unclosed formatting modes are dropped entirely by the PHP lexer: no
	// close call is emitted, and the Handler discards the orphaned open calls
	// (so no <strong>/<em> leaks into the output). Trim them from `out`.
	if len(stack) > 0 {
		kept := out[:0]
		for _, c := range out {
			drop := false
			for _, m := range stack {
				if c.name == openCallName(m.kind) {
					drop = true
					break
				}
			}
			if !drop {
				kept = append(kept, c)
			}
		}
		out = kept
	}
	flush(len(s))
	return out
}

func openCallName(kind string) string {
	switch kind {
	case "strong":
		return "strong_open"
	case "emphasis":
		return "emphasis_open"
	case "underline":
		return "underline_open"
	case "monospace":
		return "monospace_open"
	case "subscript":
		return "subscript_open"
	case "superscript":
		return "superscript_open"
	case "deleted":
		return "deleted_open"
	case "footnote":
		return "footnote_open"
	}
	return ""
}

func isSpaceByte(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }

func isWordByte(b byte) bool {
	// PHP's acronym mode builds one token per configured acronym; conf/
	// acronyms.conf contains entries with punctuation ("TL;DR", "WTF?"),
	// so those characters must remain part of the scanned word.
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '?' || b == ';'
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
	var name any
	target, nameStr, _ := strings.Cut(inner, "|")
	name = nameStr
	target = strings.TrimSpace(target)
	if target == "" {
		return []instruction{call("cdata", pos, match)}
	}
	lower := strings.ToLower(target)
	switch {
	case strings.HasPrefix(lower, "mailto:"):
		addr := strings.TrimPrefix(target, "mailto:")
		if s, ok := name.(string); ok && isMediaName(s) {
			return []instruction{call("emaillink", pos, addr, parseMediaName(s))}
		}
		return []instruction{call("emaillink", pos, addr, name)}
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "ftp://"), strings.HasPrefix(lower, "ftps://"),
		strings.HasPrefix(lower, "news:"), strings.HasPrefix(lower, "tel:"):
		if s, ok := name.(string); ok && isMediaName(s) {
			return []instruction{call("externallink", pos, target, parseMediaName(s))}
		}
		return []instruction{call("externallink", pos, target, name)}
	case strings.Contains(target, ">"):
		wiki, uri, _ := strings.Cut(target, ">")
		if s, ok := name.(string); ok && isMediaName(s) {
			name = parseMediaName(s)
		}
		return []instruction{call("interwikilink", pos, match, name, wiki, uri)}
	case strings.HasPrefix(target, `\\`):
		if s, ok := name.(string); ok && isMediaName(s) {
			name = parseMediaName(s)
		}
		return []instruction{call("windowssharelink", pos, target, name)}
	case isEmail(target):
		if s, ok := name.(string); ok && isMediaName(s) {
			name = parseMediaName(s)
		}
		return []instruction{call("emaillink", pos, target, name)}
	default:
		// Strip query params from ID; Link::classify keeps them as search params.
		if s, ok := name.(string); ok && isMediaName(s) {
			name = parseMediaName(s)
		}
		return []instruction{call("internallink", pos, target, name)}
	}
}

func isEmail(s string) bool {
	return reEmail.MatchString("<" + s + ">")
}

func isMediaName(s string) bool {
	return strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}")
}

// mediaArgs is the parsed form of a {{media}} tag used as a link name. PHP
// passes this as an array argument to _getLinkTitle() -> _imageTitle().
type mediaArgs struct {
	src, title, align, width, height, cache, linking string
	external                                         bool
}

// parseMediaName parses a media tag used as a link title into mediaArgs.
func parseMediaName(name string) mediaArgs {
	if !isMediaName(name) || len(name) < 4 {
		return mediaArgs{}
	}
	body := name[2 : len(name)-2]
	srcPart, title, _ := strings.Cut(body, "|")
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
	cache = "cache"
	linking = "details"
	if q := strings.LastIndex(src, "?"); q >= 0 {
		query := src[q+1:]
		src = src[:q]
		if m := reDim.FindStringSubmatch(query); m != nil {
			width, height = m[1], m[2]
		}
		for _, part := range strings.Split(query, "&") {
			lower := strings.ToLower(part)
			switch {
			case lower == "left" || lower == "right" || lower == "center":
				align = lower
			case strings.HasPrefix(lower, "w="):
				width = strings.TrimPrefix(lower, "w=")
			case strings.HasPrefix(lower, "h="):
				height = strings.TrimPrefix(lower, "h=")
			case lower == "nocache" || lower == "recache":
				cache = lower
			case strings.Contains(lower, "nolink"):
				linking = "nolink"
			case strings.Contains(lower, "direct"):
				linking = "direct"
			case strings.Contains(lower, "linkonly"):
				linking = "linkonly"
			}
		}
	}
	return mediaArgs{src: src, title: title, align: align, width: width,
		height: height, cache: cache, linking: linking, external: isExternal(src)}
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

	// Port of inc/Parsing/Helpers/Media.php::parseParameters(): parameters
	// follow the *last* '?' so URLs with their own query string survive.
	var width, height, cache, linking string
	cache = "cache"
	linking = "details"
	if q := strings.LastIndex(src, "?"); q >= 0 {
		query := src[q+1:]
		src = src[:q]
		if m := reDim.FindStringSubmatch(query); m != nil {
			width, height = m[1], m[2]
		}
		for _, part := range strings.Split(query, "&") {
			lower := strings.ToLower(part)
			switch {
			case lower == "left" || lower == "right" || lower == "center":
				align = lower
			case strings.HasPrefix(lower, "w="):
				width = strings.TrimPrefix(lower, "w=")
			case strings.HasPrefix(lower, "h="):
				height = strings.TrimPrefix(lower, "h=")
			case lower == "nocache" || lower == "recache":
				cache = lower
			case strings.Contains(lower, "nolink"):
				linking = "nolink"
			case strings.Contains(lower, "direct"):
				linking = "direct"
			case strings.Contains(lower, "linkonly"):
				linking = "linkonly"
			}
		}
	}
	if isExternal(src) {
		return []instruction{call("externalmedia", pos, src, title, align, width, height, cache, linking)}
	}
	return []instruction{call("internalmedia", pos, src, title, align, width, height, cache, linking)}
}
