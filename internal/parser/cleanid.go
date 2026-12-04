package parser

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// idConfig is the subset of cleanID settings the parser needs.
type idConfig struct {
	sepChar  rune
	useSlash bool
	deaccent bool // PHP default: deaccent(, -1)
}

func idConfigFromParser(cfg Config) idConfig {
	return idConfig{sepChar: '_', useSlash: cfg.UseSlash, deaccent: !cfg.KeepDeaccent}
}

// cleanIDImpl is a direct port of inc/pageutils.php::cleanID() with the
// default configuration (sepchar '_', useslash as configured, deaccent on).
func cleanIDImpl(raw string, cfg idConfig) string {
	sep := cfg.sepChar
	sepStr := string(sep)
	id := strings.Trim(raw, " \t\n\r\v\f")
	// PhpString::strtolower(): mb_strtolower + NFC normalize.
	var folded strings.Builder
	for _, r := range id {
		if rep, ok := foldMap[string(r)]; ok {
			folded.WriteString(rep)
		} else {
			folded.WriteRune(r)
		}
	}
	id = norm.NFC.String(folded.String())
	if cfg.useSlash {
		id = strings.NewReplacer(";", ":", "/", ":").Replace(id)
	} else {
		id = strings.NewReplacer(";", ":", "/", sepStr).Replace(id)
	}
	if cfg.deaccent {
		var b strings.Builder
		for _, r := range id {
			if rep, ok := lowerAccents[string(r)]; ok {
				b.WriteString(rep)
			} else {
				b.WriteRune(r)
			}
		}
		id = b.String()
	}
	// Clean::stripspecials(): replace each special char with one separator.
	special := make(map[rune]bool, len(specialCodePoints)+1)
	for _, r := range specialCodePoints {
		special[r] = true
	}
	special['*'] = true
	var stripped strings.Builder
	for _, r := range id {
		if r < 0x20 || special[r] {
			stripped.WriteRune(sep)
		} else {
			stripped.WriteRune(r)
		}
	}
	id = stripped.String()
	// Collapse separator and colon runs, then trim, then collapse around colons.
	id = collapseRunsImpl(id, sep)
	id = strings.Trim(id, ":._-")
	id = collapseAroundColonImpl(id)
	return id
}

func collapseRunsImpl(s string, sep rune) string {
	var b strings.Builder
	inSep := false
	for _, r := range s {
		if r == sep {
			if !inSep {
				b.WriteRune(sep)
			}
			inSep = true
			continue
		}
		inSep = false
		b.WriteRune(r)
	}
	res := b.String()
	for strings.Contains(res, "::") {
		res = strings.ReplaceAll(res, "::", ":")
	}
	return res
}

func collapseAroundColonImpl(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r != ':' {
			b.WriteRune(r)
			continue
		}
		b.WriteRune(':')
		for i+1 < len(runes) && isCleanSepImpl(runes[i+1]) {
			i++
		}
	}
	runes = []rune(b.String())
	b.Reset()
	for i := 0; i < len(runes); i++ {
		if isCleanSepImpl(runes[i]) {
			j := i
			for j < len(runes) && isCleanSepImpl(runes[j]) {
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

func isCleanSepImpl(r rune) bool { return r == ':' || r == '_' || r == '.' || r == '-' }

var _ = utf8.RuneError
