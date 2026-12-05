// Package storage implements DokuWiki-compatible on-disk page storage.
//
// The file naming and ID normalization rules mirror inc/pageutils.php,
// inc/Utf8/Clean.php and inc/Utf8/PhpString.php of the PHP reference.
package storage

import (
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// PageID is a local alias of wiki.PageID so this package can expose path
// helpers without importing the shared wiki package (other agents own it).
// The types are string-based and fully interchangeable.
type PageID = string

// IDConfig holds the DokuWiki configuration values that affect ID cleaning
// and file-name encoding. The zero value uses DokuWiki's defaults.
//
// Deaccent mirrors PHP's $conf['deaccent']: 0 keeps accents, 1 deaccents,
// 2 romanizes. Because 0 is a meaningful value, use DeaccentSet to
// distinguish an explicit 0 from an unset field (which defaults to 1, like
// DokuWiki's conf/dokuwiki.php). KeepDeaccent is retained as a deprecated
// alias for the old sentinel; setting Deaccent to it also means "keep".
type IDConfig struct {
	SepChar     rune   // default '_'
	UseSlash    bool   // $conf['useslash']; default false
	Deaccent    int    // $conf['deaccent']: 0 keep, 1 deaccent, 2 romanize
	DeaccentSet bool   // true when Deaccent was explicitly supplied
	FNEncode    string // $conf['fnencode']: "url", "safe" or "utf-8"; default "url"
}

// KeepDeaccent is a legacy sentinel meaning "do not deaccent". New code
// should set Deaccent to 0 and DeaccentSet to true instead.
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

// deaccentMode returns the effective PHP deaccent value (default 1).
func (c IDConfig) deaccentMode() int {
	if !c.DeaccentSet {
		return 1
	}
	if c.Deaccent == KeepDeaccent {
		return 0
	}
	return c.Deaccent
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

	// PHP: if ($conf['deaccent'] == 2) $id = Clean::romanize($id);
	//      if ($conf['deaccent'])     $id = Clean::deaccent($id, -1);
	// Note that romanize() then deaccent(-1) are BOTH applied for mode 2.
	mode := cfg.deaccentMode()
	if mode == 2 {
		id = strTr(id, romanization)
	}
	if mode != 0 {
		// Clean::deaccent($string, -1) applies only the lower-case table.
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
// mb_strtolower applies the Unicode SpecialCasing rule for capital sigma:
// a Σ is lowercased to final sigma (ς) when it terminates a cased word, and
// to σ otherwise. We implement that context-sensitive rule here instead of
// using a single foldMap entry, then apply NFC like PHP's Normalizer.
func utf8Fold(s string) string {
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range runes {
		if r == 'Σ' {
			if isFinalSigma(runes, i) {
				b.WriteRune('ς')
			} else {
				b.WriteRune('σ')
			}
			continue
		}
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

// isFinalSigma implements the Unicode SpecialCasing Final_Sigma condition:
// preceded by a cased letter (with optional case-ignorable characters in
// between) and not followed by a cased letter (again ignoring case-ignorable
// characters).
func isFinalSigma(runes []rune, i int) bool {
	// Look backwards for a cased character, skipping case-ignorable ones.
	before := false
	for j := i - 1; j >= 0; j-- {
		if isCaseIgnorable(runes[j]) {
			continue
		}
		before = unicodeIsCased(runes[j])
		break
	}
	if !before {
		return false
	}
	// Look forwards for a cased character, skipping case-ignorable ones.
	for j := i + 1; j < len(runes); j++ {
		if isCaseIgnorable(runes[j]) {
			continue
		}
		return !unicodeIsCased(runes[j])
	}
	return true
}

// unicodeIsCased reports whether r has the Unicode Cased property, which
// mbstring uses for final-sigma detection. CJK ideographs, emoji and symbols
// are uncased; only letters with upper/lower/title case count.
func unicodeIsCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.In(r, unicode.Nl)
}

func isCaseIgnorable(r rune) bool {
	// Case_Ignorable includes format characters (e.g. ZWSP), combining
	// marks and a few apostrophes. libmbfl skips these when looking
	// backwards for the cased character that precedes a sigma.
	if r == '\'' || r == '\u00AD' || r == '\u2019' || r == '\u05F3' || r == '\u05F4' ||
		r == ':' || r == '.' || r == '\uFF1A' || r == '\uFF0E' || r == '\u00B7' {
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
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
	// The colon-to-slash conversion happens in wikiFN() before
	// utf8_encodeFN(); the fast path leaves the now-ASCII path untouched.
	if isFNSafe(clean) {
		return clean + ".txt", nil
	}
	// fnencode=url: PHP urlencode() (RFC 1738), not Go QueryEscape (which
	// uses '+' for space and leaves '~' unescaped). PHP escapes space as
	// %20 and '~' as %7E. utf8_encodeFN restores '%2F' to '/' for the
	// namespace separators that were introduced before encoding.
	encoded := phpURLEncode(clean)
	encoded = strings.ReplaceAll(encoded, "%2F", "/")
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

// isFNSafe mirrors the fast path in utf8_encodeFN():
// preg_match('#^[a-zA-Z0-9/_\-\.%]+$#', $file).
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

// phpURLEncode is PHP's urlencode(): every byte that is not an ASCII letter,
// digit, '-', '_' or '.' is percent-encoded with uppercase hex digits. Space
// becomes %20 and '~' becomes %7E (unlike Go's net/url.QueryEscape).
func phpURLEncode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(upperHex[c>>4])
			b.WriteByte(upperHex[c&0x0f])
		}
	}
	return b.String()
}

const upperHex = "0123456789ABCDEF"

// phpURLDecode is PHP's urldecode(): percent-decoding bytes, '+' left alone.
func phpURLDecode(s string) (string, error) {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '%' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+2 < len(s) {
			hi, ok1 := fromHex(s[i+1])
			lo, ok2 := fromHex(s[i+2])
			if ok1 && ok2 {
				b.WriteByte(hi<<4 | lo)
				i += 3
				continue
			}
		}
		// PHP urldecode() leaves malformed percent escapes untouched.
		b.WriteByte('%')
		i++
	}
	return b.String(), nil
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

const safePlain = "-./[_0123456789abcdefghijklmnopqrstuvwxyz"

// safeFNEncode implements DokuWiki's SafeFN::encode (fnencode=safe):
// base36(codepoint - 32) prefixed by '%', with a trailing ']' delimiter
// whenever a converted run ends before a plain character. See
// inc/SafeFN.class.php:102-125.
func safeFNEncode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	converted := false
	for _, r := range s {
		if r < 127 && strings.ContainsRune(safePlain+"]", r) {
			if converted {
				b.WriteByte(']')
				converted = false
			}
			b.WriteRune(r)
			continue
		}
		if r == '%' {
			b.WriteByte('%')
			converted = true
			continue
		}
		b.WriteByte('%')
		b.WriteString(strconv.FormatInt(int64(r-32), 36))
		converted = true
	}
	if converted {
		b.WriteByte(']')
	}
	return b.String()
}

// safeFNDecode is the inverse of safeFNEncode (SafeFN::decode). Input is
// lowercased first, as PHP does.
func safeFNDecode(s string) (string, error) {
	s = strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	converted := false
	// PHP splits before every '%' or ']' with a lookahead, producing
	// substrings that each start with one of those indicators.
	for i := 0; i < len(s); {
		if s[i] == ']' {
			// A post-indicator closes a converted run; it carries no data.
			i++
			converted = false
			continue
		}
		if s[i] != '%' {
			j := i
			for j < len(s) && s[j] != '%' && s[j] != ']' {
				j++
			}
			b.WriteString(s[i:j])
			converted = false
			i = j
			continue
		}
		// '%' substring: either a literal '%' (length 1) or one
		// base36-encoded codepoint (possibly followed by ']').
		j := i + 1
		for j < len(s) && s[j] != '%' && s[j] != ']' {
			j++
		}
		if j == i+1 {
			b.WriteByte('%')
			converted = true
			i = j
			continue
		}
		n, err := strconv.ParseInt(s[i+1:j], 36, 64)
		if err != nil {
			return "", errInvalidEncoding
		}
		b.WriteRune(rune(n + 32))
		converted = true
		i = j
	}
	_ = converted
	return b.String(), nil
}

// encodeFNSegment encodes a cleaned ID path with the configured fnencode.
func encodeFNSegment(id, fnencode string) (string, error) {
	if fnencode == "utf-8" {
		return id, nil
	}
	if fnencode == "safe" {
		return safeFNEncode(id), nil
	}
	// PHP utf8_encodeFN has a fast path for already-safe ASCII filenames.
	if isFNSafe(id) {
		return id, nil
	}
	return phpURLEncode(id), nil
}

func decodeFNSegment(name, fnencode string) (string, error) {
	switch fnencode {
	case "utf-8":
		if !utf8.ValidString(name) {
			return "", errInvalidEncoding
		}
		return name, nil
	case "safe":
		return safeFNDecode(name)
	default:
		decoded, err := phpURLDecode(name)
		if err != nil {
			return "", err
		}
		if !utf8.ValidString(decoded) {
			return "", errInvalidEncoding
		}
		return decoded, nil
	}
}
