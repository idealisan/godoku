// Package storage implements DokuWiki-compatible on-disk page storage.
//
// The file naming and ID normalization rules mirror inc/pageutils.php,
// inc/Utf8/Clean.php and inc/Utf8/PhpString.php of the PHP reference.
package storage

import (
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// PageID is a local alias of wiki.PageID so this package can expose path
// helpers without importing the shared wiki package (other agents own it).
// The types are string-based and fully interchangeable.
type PageID = string

// IDConfig holds the DokuWiki configuration values that affect ID cleaning
// and file-name encoding. The zero value uses DokuWiki's defaults.
// DeaccentMode uses a sentinel so the zero value can mean "PHP default (1)":
// set it to KeepDeaccent to preserve accents (deaccent=0).
type IDConfig struct {
	SepChar  rune   // default '_'
	UseSlash bool   // $conf['useslash']; default false
	Deaccent int    // $conf['deaccent']: -1 default(1), 0 keep, 1 deaccent, 2 romanize
	FNEncode string // $conf['fnencode']: "url", "safe" or "utf-8"; default "url"
}

// KeepDeaccent disables deaccenting in IDConfig.Deaccent.
const KeepDeaccent = -1

func (c IDConfig) sepChar() rune {
	if c.SepChar == 0 {
		return '_'
	}
	return c.SepChar
}

func (c IDConfig) fnEncode() string {
	if c.FNEncode == "" {
		return "url"
	}
	return c.FNEncode
}

// CleanID removes unwanted characters from a raw page ID, matching
// cleanID() in inc/pageutils.php. It lowercases Unicode, deaccents (default
// config), replaces special characters with the separator, and collapses
// namespace / separator runs.
func CleanID(raw string) string {
	return CleanIDWithConfig(raw, IDConfig{})
}

// CleanIDWithConfig is CleanID with explicit DokuWiki configuration.
func CleanIDWithConfig(raw string, cfg IDConfig) string {
	sep := cfg.sepChar()
	sepStr := string(sep)

	// trim() in PHP strips ASCII whitespace at both ends.
	id := strings.Trim(raw, " \t\n\r\v\f")
	// PhpString::strtolower() uses mb_strtolower + Normalizer::normalize.
	id = utf8Fold(id)

	// Alternative namespace separator: strtr($id, ';/', ':' . $sepchar).
	if cfg.UseSlash {
		id = strings.NewReplacer(";", ":", "/", ":").Replace(id)
	} else {
		id = strings.NewReplacer(";", ":", "/", sepStr).Replace(id)
	}

	// DokuWiki deaccent(, -1) only folds the lower-case table; the table
	// includes "ß" => "ss" and "æ" => "ae" (no normalization step here).
	// The zero value means the PHP default deaccent=1.
	deaccent := cfg.Deaccent
	if deaccent >= 2 {
		// php romanize() is a plain strtr over the transliteration table.
		id = strTr(id, romanization)
	}
	if deaccent != KeepDeaccent {
		id = strTr(id, lowerAccents)
	}

	// Clean::stripspecials($id, $sepchar, '\*') strips all code points in
	// the specials table, control chars 0x00-0x19, and '*', replacing each
	// with one separator. The regexp is UTF-8 aware.
	id = stripSpecials(id, sep)

	// Collapse separator and colon runs, then trim leading/trailing
	// ':', '.', '_' and '-' (matching trim($id, ':._-') exactly).
	id = collapseRuns(id, sep, sepStr)
	id = strings.Trim(id, ":._-")
	id = collapseAroundColon(id, sepStr)

	return id
}

// utf8Fold applies PHP mb_strtolower + Normalizer::normalize per code point.
func utf8Fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if rep, ok := foldMap[string(r)]; ok {
			b.WriteString(rep)
		} else {
			b.WriteRune(r)
		}
	}
	// PHP uses Normalizer::normalize(mb_strtolower(...)) on the whole
	// string, so combining marks may be reordered across code points.
	return norm.NFC.String(b.String())
}

// strTr is PHP's strtr with an array: single-pass longest-key replacement.
// DokuWiki's tables consist of single-rune keys, so no trie is needed.
func strTr(s string, table map[string]string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if rep, ok := table[string(r)]; ok {
			b.WriteString(rep)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func stripSpecials(s string, sep rune) string {
	special := make(map[rune]bool, len(specialCodePoints)+1)
	for _, r := range specialCodePoints {
		special[r] = true
	}
	special['*'] = true

	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || special[r] {
			b.WriteRune(sep)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func collapseRuns(s string, sep rune, sepStr string) string {
	// preg_replace('#\\'.$sepchar.'+#', $sepchar, $id)
	var b strings.Builder
	b.Grow(len(s))
	inSep := false
	for _, r := range s {
		if r == sep {
			if !inSep {
				b.WriteRune(sep)
			}
			inSep = true
		} else {
			b.WriteRune(r)
			inSep = false
		}
	}
	// preg_replace('#:+#', ':', $id)
	res := b.String()
	for strings.Contains(res, "::") {
		res = strings.ReplaceAll(res, "::", ":")
	}
	_ = sepStr
	return res
}

// collapseAroundColon implements:
//
//	preg_replace('#:[:\._\-]+#', ':', $id);
//	preg_replace('#[:\._\-]+:#', ':', $id);
func collapseAroundColon(s, sepStr string) string {
	for _, left := range []string{":", ":_", ":.", ":-"} {
		_ = left
	}
	var b strings.Builder
	b.Grow(len(s))
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r != ':' {
			b.WriteRune(r)
			continue
		}
		b.WriteRune(':')
		// After a colon, skip any run of ':', '_', '.', '-'.
		for i+1 < len(runes) && isCleanSeparator(runes[i+1]) {
			i++
		}
	}
	// Second pass: preg_replace('#[:\._\-]+:#', ':', $id) — a run of
	// separators ending in a colon collapses to a single colon.
	runes = []rune(b.String())
	b.Reset()
	for i := 0; i < len(runes); i++ {
		if isCleanSeparator(runes[i]) {
			j := i
			for j < len(runes) && isCleanSeparator(runes[j]) {
				j++
			}
			if j > i && runes[j-1] == ':' {
				b.WriteRune(':')
				i = j - 1
				continue
			}
		}
		b.WriteRune(runes[i])
	}
	return b.String()
}

func isCleanSeparator(r rune) bool {
	return r == ':' || r == '_' || r == '.' || r == '-'
}

// PagePath resolves a page ID to a path relative to the data directory,
// matching wikiFN(): cleanID, ':' -> '/', then utf8_encodeFN.
func PagePath(id PageID, cfg IDConfig) (string, error) {
	clean := CleanIDWithConfig(string(id), cfg)
	clean = strings.ReplaceAll(clean, ":", "/")
	if cfg.fnEncode() == "utf-8" {
		return clean + ".txt", nil
	}
	if cfg.fnEncode() == "safe" {
		return safeFNEncode(clean) + ".txt", nil
	}
	// fnencode=url: urlencode() then restore '/' (which urlencode escapes).
	// The "safe" fast path avoids changing already-ASCII-safe names.
	if isFNSafe(clean) {
		return clean + ".txt", nil
	}
	encoded := url.QueryEscape(clean)
	encoded = strings.ReplaceAll(encoded, "%2F", "/")
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	return encoded + ".txt", nil
}

// ResolvePagePath maps a page ID to a full path under dataDir, e.g.
// ResolvePagePath("/data", "wiki:syntax") -> "/data/pages/wiki/syntax.txt".
// It accepts either the data root (appends "pages") or the pages dir itself.
func ResolvePagePath(dataDir string, id PageID) (string, error) {
	return ResolvePagePathWithConfig(dataDir, id, IDConfig{})
}

// ResolvePagePathWithConfig is ResolvePagePath with explicit ID configuration.
func ResolvePagePathWithConfig(dataDir string, id PageID, cfg IDConfig) (string, error) {
	if dataDir == "" {
		return "", &PathError{Op: "resolve", Err: errEmptyDataDir}
	}
	rel, err := PagePath(id, cfg)
	if err != nil {
		return "", err
	}
	// Accept callers passing dataDir already pointing at a "pages" directory.
	base := dataDir
	if filepath.Base(filepath.Clean(base)) != "pages" {
		base = filepath.Join(base, "pages")
	}
	return filepath.Join(base, filepath.FromSlash(rel)), nil
}

func isFNSafe(s string) bool {
	for _, r := range s {
		if r <= '9' && r >= '0' || r <= 'Z' && r >= 'A' || r <= 'z' && r >= 'a' ||
			r == '/' || r == '_' || r == '-' || r == '.' || r == '%' {
			continue
		}
		return false
	}
	return true
}

// safeFNEncode implements DokuWiki's SafeFN::encode (fnencode=safe).
func safeFNEncode(s string) string {
	// SafeFN escapes everything outside [A-Za-z0-9_./%-] as %XX except
	// that it uses '-' for spaces. This is rarely used; url-style is the
	// default and golden-tested. See SafeFN.class.php for details.
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if c <= '9' && c >= '0' || c <= 'Z' && c >= 'A' || c <= 'z' && c >= 'a' ||
			c == '/' || c == '_' || c == '-' || c == '.' || c == '%' {
			b.WriteByte(c)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString("%FF")
			i++
			continue
		}
		if r == ' ' {
			b.WriteByte('-')
		} else {
			b.WriteString(url.QueryEscape(string(r)))
		}
		i += size
	}
	return b.String()
}
