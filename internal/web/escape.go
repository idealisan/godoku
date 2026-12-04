package web

import (
	"strings"

	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/storage"
)

// hsc mirrors PHP's hsc(): htmlspecialchars with ENT_QUOTES | ENT_HTML401.
func hsc(s string) string { return phpcompat.Hsc(s) }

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

// wl builds a DokuWiki URL for a page. PHP's wl() uses rawurlencode() and
// preserves the separators ':', ';' and '/', so non-ASCII IDs are emitted as
// UTF-8 percent escapes (e.g. é -> %C3%A9).
func (h *Handler) wl(id, do string, sep string) string {
	u := h.basePath() + "doku.php?id=" + wlEncode(id)
	if do != "" {
		if sep == "" {
			sep = "&amp;"
		}
		u += sep + "do=" + wlEncode(do)
	}
	return u
}

// wlEncode is PHP's rawurlencode followed by restoring the DokuWiki ID
// separators ":" and ";" (and "/" when useslash is enabled).
func wlEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~':
			b.WriteByte(c)
		case c == ':':
			b.WriteByte(':')
		default:
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0xf])
		}
	}
	return b.String()
}

// cleanID delegates to storage's PHP-compatible cleanID implementation.
func (h *Handler) cleanID(id string) string {
	return storage.CleanIDWithConfig(id, h.cfg.IDConfig)
}
