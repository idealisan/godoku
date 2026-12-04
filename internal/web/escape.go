package web

import (
	"html"
	"strings"
)

// hsc mirrors PHP's hsc(): htmlspecialchars with ENT_QUOTES | ENT_HTML401.
// Go's html.EscapeString escapes <, >, &, ' and " with the same entities as
// PHP's default (&#39; and &quot;), which is what DokuWiki emits.
func hsc(s string) string {
	return html.EscapeString(s)
}

// rawurlencodePath encodes a page ID the way PHP's rawurlencode does for
// taskrunner.php?id=… (':' -> '%3A', '/' -> '%2F', spaces -> '%20').
func rawurlencodePath(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0xf])
		}
	}
	return b.String()
}

const hexUpper = "0123456789ABCDEF"

// anchorID mirrors PHP's DokuWiki heading anchor generation: lowercase,
// non-alphanumeric characters become underscores, unicode is preserved.
func anchorID(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return '_'
		}
	}, s)
}
