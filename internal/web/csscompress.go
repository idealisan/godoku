package web

// A faithful Go port of lib/exe/css.php's css_compress(). The order of the
// substitutions matters: strings are protected first, then comments and
// whitespace are stripped, numbers/colors shortened, and strings restored.

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	reBlockComment  = regexp.MustCompile(`(?s)(/\*)(.*?)(\*/)`)
	reLineComment   = regexp.MustCompile(`(?m)^.*//.*$`)
	reWhitespace    = regexp.MustCompile(`[\r\n\t ]+`)
	rePunctSpace    = regexp.MustCompile(` ?([;,{}/]) ?`)
	reColonSpace    = regexp.MustCompile(` ?: `)
	reStringRestore = regexp.MustCompile(`"STR(\d+)"`)
)

// protectCSSStrings replaces quoted strings with "STR<n>" placeholders.
func protectCSSStrings(s string, storage *[]string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\'' || c == '"' {
			start := i
			q := c
			i++
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if s[i] == q {
					i++
					break
				}
				i++
			}
			m := s[start:i]
			*storage = append(*storage, m)
			b.WriteString(`"STR` + strconv.Itoa(len(*storage)-1) + `"`)
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func compressCSSExact(css string) string {
	var storage []string
	css = protectCSSStrings(css, &storage)
	// Block comments: keep short ones (<= 4 chars) for browser hacks.
	css = reBlockComment.ReplaceAllStringFunc(css, func(m string) string {
		sub := reBlockComment.FindStringSubmatch(m)
		if len(sub[2]) > 4 {
			return ""
		}
		return m
	})
	css = reLineComment.ReplaceAllStringFunc(css, stripCSSLineComment)
	css = reWhitespace.ReplaceAllString(css, " ")
	css = rePunctSpace.ReplaceAllString(css, "$1")
	css = reColonSpace.ReplaceAllString(css, ":")

	css = compressNumbers(css)
	css = shortenQuadValues(css)
	css = shortenColors(css)

	css = reStringRestore.ReplaceAllStringFunc(css, func(m string) string {
		sub := reStringRestore.FindStringSubmatch(m)
		i, err := strconv.Atoi(sub[1])
		if err != nil || i >= len(storage) {
			return m
		}
		return storage[i]
	})
	return strings.TrimSpace(css)
}

// cssLookaheadOK implements PHP's (?=[^{]*[;}]) assertion: after 'pos',
// before the next '{', there must be a ';' or '}'.
func cssLookaheadOK(s string, pos int) bool {
	for i := pos; i < len(s); i++ {
		if s[i] == '{' {
			return false
		}
		if s[i] == ';' || s[i] == '}' {
			return true
		}
	}
	return false
}

var cssUnits = []string{"pt", "pc", "in", "mm", "cm", "em", "ex", "px"}

// matchCSSUnit returns the length of a CSS unit or '%' at s[pos:].
func matchCSSUnit(s string, pos int) int {
	if pos < len(s) && s[pos] == '%' {
		return 1
	}
	for _, u := range cssUnits {
		if strings.HasPrefix(s[pos:], u) && (pos+len(u) == len(s) || !isWordByte(s[pos+len(u)])) {
			return len(u)
		}
	}
	return 0
}

func isWordByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// compressNumbers applies the five number-shortening regexes in order.
func compressNumbers(s string) string {
	// 1. "0.1em" -> ".1em", "1.10em" -> "1.1em":
	//    ([: ])0+(\.\d+?)0*(unit|%)
	s = transformNumberRuns(s, func(pre, num, unit string) string {
		if strings.HasPrefix(num, "0.") {
			num = num[1:] // drop leading 0 of the fraction
		}
		num = strings.TrimRight(num, "0")
		if num == "" || num == "." {
			num = "0"
		}
		return pre + num + unit
	}, numModeLeadingZero)
	// 2. ".0em" -> "0"
	s = transformNumberRuns(s, func(pre, num, unit string) string {
		return pre + "0"
	}, numModeZeroFrac)
	// 3. "0.0em" -> "0"
	s = transformNumberRuns(s, func(pre, num, unit string) string {
		return pre + "0"
	}, numModeZeroAll)
	// 4. "1.0em" -> "1em"
	s = transformNumberRuns(s, func(pre, num, unit string) string {
		if i := strings.IndexByte(num, '.'); i >= 0 {
			num = num[:i]
		}
		return pre + num + unit
	}, numModeTrailingZero)
	// 5. "001em" -> "1em"
	s = transformNumberRuns(s, func(pre, num, unit string) string {
		return pre + num + unit
	}, numModeLeadingIntZero)
	return s
}

type numMode int

const (
	numModeLeadingZero numMode = iota
	numModeZeroFrac
	numModeZeroAll
	numModeTrailingZero
	numModeLeadingIntZero
)

// transformNumberRuns finds numbers preceded by ':' or ' ' with a CSS unit,
// applies fn, and honours each regex's specific match shape.
func transformNumberRuns(s string, fn func(pre, num, unit string) string, mode numMode) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		if s[i] != ':' && s[i] != ' ' {
			b.WriteByte(s[i])
			i++
			continue
		}
		pre := s[i : i+1]
		j := i + 1
		start := j
		// Match varying forms depending on mode.
		switch mode {
		case numModeLeadingZero:
			// 0+ then \.\d+? then 0* then unit
			if j >= len(s) || s[j] != '0' {
				break
			}
			for j < len(s) && s[j] == '0' {
				j++
			}
			if j >= len(s) || s[j] != '.' {
				j = -1
				break
			}
			fracStart := j + 1
			j = fracStart
			for j < len(s) && isDigit(s[j]) {
				j++
			}
			if j == fracStart {
				j = -1
				break
			}
			// Minimal \d+? then trailing 0*; consume all digits, trailing
			// zeros will be trimmed by fn.
			u := matchCSSUnit(s, j)
			if u == 0 || !cssLookaheadOK(s, j+u) {
				j = -1
				break
			}
			num := s[start:j]
			unit := s[j : j+u]
			b.WriteString(fn(pre, num, unit))
			i = j + u
			continue
		case numModeZeroFrac:
			// \.(0)+ then unit
			if j >= len(s) || s[j] != '.' {
				break
			}
			z := j + 1
			for z < len(s) && s[z] == '0' {
				z++
			}
			if z == j+1 {
				break
			}
			u := matchCSSUnit(s, z)
			if u == 0 || !cssLookaheadOK(s, z+u) {
				break
			}
			b.WriteString(fn(pre, s[j:z], s[z:z+u]))
			i = z + u
			continue
		case numModeZeroAll:
			// 0 then 0* then (\.0*)? then unit
			if j >= len(s) || s[j] != '0' {
				break
			}
			z := j
			for z < len(s) && s[z] == '0' {
				z++
			}
			if z < len(s) && s[z] == '.' {
				z++
				for z < len(s) && s[z] == '0' {
					z++
				}
			}
			u := matchCSSUnit(s, z)
			if u == 0 || !cssLookaheadOK(s, z+u) {
				break
			}
			b.WriteString(fn(pre, s[j:z], s[z:z+u]))
			i = z + u
			continue
		case numModeTrailingZero:
			// \d+ then \.0* then unit
			if j >= len(s) || !isDigit(s[j]) {
				break
			}
			z := j
			for z < len(s) && isDigit(s[z]) {
				z++
			}
			if z >= len(s) || s[z] != '.' {
				break
			}
			z++
			for z < len(s) && s[z] == '0' {
				z++
			}
			u := matchCSSUnit(s, z)
			if u == 0 || !cssLookaheadOK(s, z+u) {
				break
			}
			b.WriteString(fn(pre, s[j:z], s[z:z+u]))
			i = z + u
			continue
		case numModeLeadingIntZero:
			// 0+ then (\d+|\d*\.\d+) then unit
			if j >= len(s) || s[j] != '0' {
				break
			}
			z := j
			for z < len(s) && s[z] == '0' {
				z++
			}
			if z >= len(s) || !isDigit(s[z]) {
				break
			}
			for z < len(s) && isDigit(s[z]) {
				z++
			}
			if z < len(s) && s[z] == '.' {
				z++
				for z < len(s) && isDigit(s[z]) {
					z++
				}
			}
			u := matchCSSUnit(s, z)
			if u == 0 || !cssLookaheadOK(s, z+u) {
				break
			}
			b.WriteString(fn(pre, s[j:z], s[z:z+u]))
			i = z + u
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func shortenQuadValues(s string) string {
	// margin/padding/border: A A A A -> A ; A B A B -> A B.
	// Implemented on declaration text between ':' and ';' or '}'.
	for pass := 0; pass < 2; pass++ {
		var b strings.Builder
		i := 0
		for i < len(s) {
			if isPrefixProperty(s, i) {
				colon := strings.IndexByte(s[i:], ':')
				if colon < 0 {
					b.WriteByte(s[i])
					i++
					continue
				}
				end := i + colon
				b.WriteString(s[i : end+1])
				i = end + 1
				start := i
				for i < len(s) && s[i] != ';' && s[i] != '}' && s[i] != '{' {
					i++
				}
				val := s[start:i]
				trimmed := strings.TrimSuffix(val, " !important")
				parts := strings.Fields(trimmed)
				if pass == 0 && len(parts) == 4 && parts[0] == parts[1] && parts[1] == parts[2] && parts[2] == parts[3] && isSimpleValue(parts[0]) {
					b.WriteString(parts[0] + strings.TrimPrefix(val, trimmed))
				} else if pass == 1 && len(parts) == 4 && parts[0] == parts[2] && parts[1] == parts[3] && isSimpleValue(parts[0]) && isSimpleValue(parts[1]) {
					b.WriteString(parts[0] + " " + parts[1] + strings.TrimPrefix(val, trimmed))
				} else {
					b.WriteString(val)
				}
				continue
			}
			b.WriteByte(s[i])
			i++
		}
		s = b.String()
	}
	return s
}

func isPrefixProperty(s string, i int) bool {
	if i > 0 && isWordByte(s[i-1]) {
		return false
	}
	for _, name := range []string{"margin", "padding", "border", "border-width", "border-radius"} {
		if strings.HasPrefix(s[i:], name+":") {
			return true
		}
	}
	return false
}

func isSimpleValue(v string) bool {
	if v == "" {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if !isWordByte(c) && c != '.' {
			return false
		}
	}
	return true
}

func shortenColors(s string) string {
	var b strings.Builder
	i := 0
	for i < len(s) {
		if s[i] == '#' && i+6 < len(s) {
			r, g, bl := s[i+1], s[i+3], s[i+5]
			if isHex(r) && r == s[i+2] && isHex(g) && g == s[i+4] && isHex(bl) && bl == s[i+6] && cssLookaheadOK(s, i+7) {
				b.WriteByte('#')
				b.WriteByte(r)
				b.WriteByte(g)
				b.WriteByte(bl)
				i += 7
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// stripCSSLineComment mirrors css_onelinecomment_cb(): a '//' inside a
// url() is not a comment.
func stripCSSLineComment(line string) string {
	i := 0
	for i < len(line) {
		nextCom := strings.Index(line[i:], "//")
		if nextCom < 0 {
			break
		}
		nextCom += i
		nextURL := strings.Index(strings.ToLower(line[i:]), "url(")
		if nextURL >= 0 {
			nextURL += i
		}
		if nextURL < 0 || nextCom < nextURL {
			return line[:nextCom]
		}
		close := strings.IndexByte(line[nextURL:], ')')
		if close < 0 {
			break
		}
		i = nextURL + close + 1
	}
	return line
}
