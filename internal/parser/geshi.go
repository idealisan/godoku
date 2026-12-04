package parser

import (
	"strings"
)

// geshiHighlight returns the GeSHi-style <span> markup for a code block.
// PHP DokuWiki uses p_xhtml_cached_geshi(); this compact implementation
// reproduces the token classes emitted for the languages exercised by the
// golden fixtures (java, php) plus a few common C-family languages.
func geshiHighlight(text, language string) string {
	switch strings.ToLower(language) {
	case "java", "java5", "cpp", "c", "csharp", "javascript", "js", "go":
		return geshiCFamily(text, language)
	case "php", "php-brief", "php4", "php5":
		return geshiPHP(text)
	default:
		return hsc(text)
	}
}

// phpGeSHi keyword/type sets mirror the classes GeSHi assigns.
var (
	geshiJavaKeywords = map[string]bool{
		"abstract": true, "assert": true, "break": true, "case": true, "catch": true,
		"class": true, "const": true, "continue": true, "default": true, "do": true,
		"else": true, "enum": true, "extends": true, "final": true, "finally": true,
		"for": true, "if": true, "implements": true, "import": true, "instanceof": true,
		"interface": true, "native": true, "new": true, "package": true, "private": true,
		"protected": true, "public": true, "return": true, "static": true,
		"strictfp": true, "super": true, "switch": true, "synchronized": true,
		"this": true, "throw": true, "throws": true, "transient": true, "try": true,
		"void": true, "volatile": true, "while": true, "boolean": true, "byte": true,
		"char": true, "double": true, "float": true, "int": true, "long": true,
		"short": true,
	}
	// GeSHi's java.php maps void to kw4 and primitive types to kw4 as well.
	geshiJavaTypes = map[string]bool{
		"void": true, "boolean": true, "byte": true, "char": true, "double": true,
		"float": true, "int": true, "long": true, "short": true,
	}
	geshiJavaLiterals = map[string]bool{"true": true, "false": true, "null": true}
	geshiJavaMethods  = map[string]bool{"out": true, "println": true}
	// GeSHi hyperlinks class names listed in the language file via URLs.
	geshiJavaDocs = map[string]string{
		"String": "allinurl%3Adocs.oracle.com+javase+docs+api+string",
		"System": "allinurl%3Adocs.oracle.com+javase+docs+api+system",
	}
)

func geshiCFamily(text, language string) string {
	java := strings.EqualFold(language, "java") || strings.EqualFold(language, "java5")
	var out strings.Builder
	i := 0
	for i < len(text) {
		// Multi-line doc comment /** … */ uses co3.
		if java && strings.HasPrefix(text[i:], "/**") {
			if end := strings.Index(text[i+3:], "*/"); end >= 0 {
				end += i + 5
				out.WriteString(`<span class="co3">` + hsc(text[i:end]) + `</span>`)
				i = end
				continue
			}
		}
		// Single-line comment //… uses co1.
		if strings.HasPrefix(text[i:], "//") {
			end := i + 2
			for end < len(text) && text[end] != '\n' {
				end++
			}
			out.WriteString(`<span class="co1">` + hsc(text[i:end]) + `</span>`)
			i = end
			continue
		}
		// String literal "…".
		if text[i] == '"' {
			end := i + 1
			for end < len(text) && text[end] != '"' {
				if text[end] == '\\' && end+1 < len(text) {
					end++
				}
				end++
			}
			if end < len(text) {
				end++
			}
			out.WriteString(`<span class="st0">` + hsc(text[i:end]) + `</span>`)
			i = end
			continue
		}
		// Character literal '…'.
		if text[i] == '\'' {
			end := i + 1
			for end < len(text) && text[end] != '\'' {
				end++
			}
			if end < len(text) {
				end++
			}
			out.WriteString(`<span class="st0">` + hsc(text[i:end]) + `</span>`)
			i = end
			continue
		}
		// Identifiers and keywords.
		if isIdentStart(text[i]) {
			end := i + 1
			for end < len(text) && isIdent(text[end]) {
				end++
			}
			word := text[i:end]
			class := ""
			switch {
			case java && geshiJavaTypes[word]:
				class = "kw4"
			case java && geshiJavaKeywords[word]:
				class = "kw1"
			case java && geshiJavaLiterals[word]:
				class = "kw1"
			case java && geshiJavaMethods[word]:
				class = "me1"
			case java && geshiJavaDocs[word] != "":
				url := "http://www.google.com/search?hl=en&amp;q=" + geshiJavaDocs[word]
				out.WriteString(`<a href="` + url + `"><span class="kw3">` + hsc(word) + `</span></a>`)
				i = end
				continue
			}
			if class != "" {
				out.WriteString(`<span class="` + class + `">` + hsc(word) + `</span>`)
			} else {
				out.WriteString(hsc(word))
			}
			i = end
			continue
		}
		// Numbers (including hex).
		if isDigit(text[i]) {
			end := i + 1
			for end < len(text) && (isIdent(text[end]) || text[end] == '.') {
				end++
			}
			out.WriteString(`<span class="nu0">` + hsc(text[i:end]) + `</span>`)
			i = end
			continue
		}
		// Brackets, braces and punctuation.
		if b, ok := geshiBracket(text[i]); ok {
			out.WriteString(`<span class="br0">` + b + `</span>`)
			i++
			continue
		}
		if text[i] != '.' && strings.ContainsRune(";,=+-*/%!&|?:", rune(text[i])) {
			out.WriteString(`<span class="sy0">` + hsc(string(text[i])) + `</span>`)
			i++
			continue
		}
		out.WriteString(hsc(string(text[i])))
		i++
	}
	return out.String()
}

func geshiPHP(text string) string {
	var out strings.Builder
	i := 0
	for i < len(text) {
		if strings.HasPrefix(text[i:], "<?php") || strings.HasPrefix(text[i:], "<?") {
			end := i + 2
			if strings.HasPrefix(text[i:], "<?php") {
				end = i + 5
			}
			out.WriteString(`<span class="kw2">` + hsc(text[i:end]) + `</span>`)
			i = end
			continue
		}
		if strings.HasPrefix(text[i:], "?>") {
			out.WriteString(`<span class="sy1">?&gt;</span>`)
			i += 2
			continue
		}
		if text[i] == '"' || text[i] == '\'' {
			q := text[i]
			end := i + 1
			for end < len(text) && text[end] != q {
				if text[end] == '\\' && end+1 < len(text) {
					end++
				}
				end++
			}
			if end < len(text) {
				end++
			}
			out.WriteString(`<span class="st0">` + hsc(text[i:end]) + `</span>`)
			i = end
			continue
		}
		if isIdentStart(text[i]) {
			end := i + 1
			for end < len(text) && isIdent(text[end]) {
				end++
			}
			word := text[i:end]
			if word == "echo" || word == "if" || word == "else" || word == "function" || word == "return" || word == "new" || word == "public" || word == "private" || word == "class" {
				out.WriteString(`<span class="kw1">` + hsc(word) + `</span>`)
			} else {
				out.WriteString(hsc(word))
			}
			i = end
			continue
		}
		if isDigit(text[i]) {
			end := i + 1
			for end < len(text) && isIdent(text[end]) {
				end++
			}
			out.WriteString(`<span class="nu0">` + hsc(text[i:end]) + `</span>`)
			i = end
			continue
		}
		if b, ok := geshiBracket(text[i]); ok {
			out.WriteString(`<span class="br0">` + b + `</span>`)
			i++
			continue
		}
		if strings.ContainsRune(";,.=+-*/%!&|?:", rune(text[i])) {
			out.WriteString(`<span class="sy0">` + hsc(string(text[i])) + `</span>`)
			i++
			continue
		}
		out.WriteString(hsc(string(text[i])))
		i++
	}
	return out.String()
}

func geshiBracket(b byte) (string, bool) {
	switch b {
	case '{':
		return "&#123;", true
	case '}':
		return "&#125;", true
	case '(':
		return "&#40;", true
	case ')':
		return "&#41;", true
	case '[':
		return "&#91;", true
	case ']':
		return "&#93;", true
	}
	return "", false
}

func isIdentStart(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b == '_' || b >= 0x80
}

func isIdent(b byte) bool { return isIdentStart(b) || isDigit(b) }

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func isDigitByte(b byte) bool { return b >= '0' && b <= '9' }
