package auth

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// IDConfig mirrors storage.IDConfig without importing that package, so the
// auth layer compiles even while the storage layer is being updated by
// another agent. The zero value uses DokuWiki's defaults (sepchar '_',
// useslash 0, deaccent 1).
type IDConfig struct {
	SepChar  rune
	UseSlash bool
	Deaccent int
}

// cleanIDConfig is the subset of DokuWiki's ID configuration needed for
// cleaning user and group names (authplain's cleanUser/cleanGroup).
type cleanIDConfig struct {
	sepChar  rune
	useSlash bool
	deaccent int
}

// cleanID mirrors cleanID() in inc/pageutils.php for the common cases. It
// lowercases, deaccents, replaces unwanted characters with the separator and
// collapses separator/colon runs.
func cleanID(raw string, cfg cleanIDConfig) string {
	sep := cfg.sepChar
	if sep == 0 {
		sep = '_'
	}
	sepStr := string(sep)
	id := strings.Trim(raw, " \t\n\r\v\f\x00")
	id = strings.Map(unicode.ToLower, id)
	id = norm.NFC.String(id)
	if cfg.useSlash {
		id = strings.NewReplacer(";", ":", "/", ":").Replace(id)
	} else {
		id = strings.NewReplacer(";", ":", "/", sepStr).Replace(id)
	}
	if cfg.deaccent >= 0 {
		id = deaccent(id)
	}
	// stripspecials: control chars, whitespace, punctuation and '*' become
	// the separator. DokuWiki keeps letters, digits, '.', '-' and ':'.
	var b strings.Builder
	for _, r := range id {
		if r < 0x20 || r == 0x7f || r == '*' || unicode.IsSpace(r) ||
			strings.ContainsRune("!\"#$%&'()+,/;<=>?@[]^`{|}~\\", r) {
			b.WriteRune(sep)
		} else {
			b.WriteRune(r)
		}
	}
	id = b.String()
	for strings.Contains(id, sepStr+sepStr) {
		id = strings.ReplaceAll(id, sepStr+sepStr, sepStr)
	}
	for strings.Contains(id, "::") {
		id = strings.ReplaceAll(id, "::", ":")
	}
	id = strings.Trim(id, ":._-")
	// preg_replace('#:[:\._\-]+#', ':') and '#[:\._\-]+:#'.
	runes := []rune(id)
	var out strings.Builder
	for i := 0; i < len(runes); i++ {
		if runes[i] == ':' {
			out.WriteRune(':')
			for i+1 < len(runes) && isIDSeps(runes[i+1]) {
				i++
			}
			continue
		}
		if isIDSeps(runes[i]) {
			j := i
			for j < len(runes) && isIDSeps(runes[j]) {
				j++
			}
			if j > i && runes[j-1] == ':' {
				out.WriteRune(':')
				i = j - 1
				continue
			}
		}
		out.WriteRune(runes[i])
	}
	return out.String()
}

func isIDSeps(r rune) bool { return r == ':' || r == '_' || r == '.' || r == '-' }

// deaccent folds common Latin accented characters. This mirrors DokuWiki's
// Utf8\Clean::deaccent() for the characters relevant to user/group names.
func deaccent(s string) string {
	table := map[rune]string{
		'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "ae", 'å': "a", 'æ': "ae",
		'ç': "c", 'è': "e", 'é': "e", 'ê': "e", 'ë': "e",
		'ì': "i", 'í': "i", 'î': "i", 'ï': "i",
		'ñ': "n", 'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "oe", 'ø': "o",
		'ù': "u", 'ú': "u", 'û': "u", 'ü': "ue", 'ý': "y", 'ÿ': "y",
		'ß': "ss", 'þ': "th", 'ð': "d",
	}
	var b strings.Builder
	for _, r := range s {
		if v, ok := table[r]; ok {
			b.WriteString(v)
		} else if r == utf8.RuneError {
			b.WriteRune(r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
