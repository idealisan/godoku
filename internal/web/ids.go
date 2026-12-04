package web

import (
	"strings"
	"unicode"
)

// cleanID mirrors DokuWiki's cleanID() for the common cases: lowercase,
// collapse whitespace and multiple colons to a single colon, trim colons
// and disallow characters that PHP's cleanID removes.
func cleanID(id string) string {
	id = strings.ReplaceAll(id, "\u00c2\u00ad", "") // soft hyphen
	// DokuWiki replaces these with a separator.
	id = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ':' || r == '_' || r == '-' || r == '.' {
			return r
		}
		if unicode.IsSpace(r) {
			return ':'
		}
		return -1
	}, strings.ToLower(id))
	for strings.Contains(id, "::") {
		id = strings.ReplaceAll(id, "::", ":")
	}
	id = strings.Trim(id, ":")
	// Strip leading/trailing dots and underscores on each segment, matching
	// cleanID's behaviour for ordinary page names.
	parts := strings.Split(id, ":")
	for i, p := range parts {
		parts[i] = strings.Trim(p, "._-")
	}
	return strings.Join(parts, ":")
}

// noNSorNS returns the last segment of a page id (PHP noNSorNS()).
func noNSorNS(id string) string {
	if i := strings.LastIndex(id, ":"); i >= 0 {
		return id[i+1:]
	}
	return id
}

// getNS returns the namespace of a page id (PHP getNS()).
func getNS(id string) string {
	if i := strings.LastIndex(id, ":"); i >= 0 {
		return id[:i]
	}
	return ""
}
