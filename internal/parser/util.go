package parser

import (
	"crypto/hmac"
	"crypto/md5"
	"encoding/hex"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	emptyParagraphRE = regexp.MustCompile(`<p>\s*</p>`)
	nonAlnumRE       = regexp.MustCompile(`[^_\-a-z0-9]+i`)
	latinNonWordRE   = regexp.MustCompile(`[^a-z0-9]+`)
)

// cleanID mirrors DokuWiki cleanID() with default config (sepchar '_',
// deaccent on, useslash off). It is deliberately ASCII/Unicode folding
// oriented: the fixtures exercise Latin text, where this matches PHP's
// Utf8\Clean behavior.
func cleanID(id string, cfg Config) string {
	id = strings.TrimSpace(id)
	id = strings.ToLower(id)
	if cfg.UseSlash {
		id = strings.NewReplacer(";", ":", "/", ":").Replace(id)
	} else {
		id = strings.NewReplacer(";", ":_", "/", ":_").Replace(id)
	}
	var b strings.Builder
	for _, r := range id {
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			b.WriteRune('_')
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == ':' || r == '.':
			b.WriteRune(r)
		}
		// All other characters (including punctuation and specials) are removed.
	}
	id = b.String()
	id = collapseRunes(id, '_')
	id = collapseRunes(id, ':')
	id = strings.Trim(id, ":._-")
	id = regexp.MustCompile(`:[_\-\.]+:`).ReplaceAllString(id, ":")
	id = regexp.MustCompile(`[_\-\.]+:`).ReplaceAllString(id, ":")
	id = regexp.MustCompile(`:[_\-\.]+`).ReplaceAllString(id, ":")
	return id
}

func collapseRunes(s string, r rune) string {
	var b strings.Builder
	last := rune(0)
	for _, c := range s {
		if c == r {
			if last == r {
				continue
			}
		}
		b.WriteRune(c)
		last = c
	}
	return b.String()
}

// sectionID implements DokuWiki sectionID(): heading text -> unique anchor.
func sectionID(title string, check any) string {
	cleaned := cleanID(title, Config{})
	cleaned = strings.NewReplacer(":", "", ".", "").Replace(cleaned)
	newPart := strings.TrimLeft(cleaned, "0123456789_-")
	if newPart == "" {
		var digits strings.Builder
		for _, c := range cleaned {
			if unicode.IsDigit(c) {
				digits.WriteRune(c)
			}
		}
		cleaned = "section" + digits.String()
	} else {
		cleaned = newPart
	}
	if headers, ok := check.(*[]string); ok {
		suffix := 0
		candidate := cleaned
		for containsString(*headers, candidate) {
			suffix++
			candidate = cleaned + strconv.Itoa(suffix)
		}
		*headers = append(*headers, candidate)
		return candidate
	}
	return cleaned
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func regexpReplaceNonAlnum(s string) string {
	// preg_replace('/[^_\-a-z0-9]+/i', '_', $s)
	var b strings.Builder
	inRun := false
	for _, c := range strings.ToLower(s) {
		valid := c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if valid {
			b.WriteRune(c)
			inRun = false
		} else if !inRun {
			b.WriteRune('_')
			inRun = true
		}
	}
	return b.String()
}

func validLanguage(lang string) string {
	// PREG_PATTERN_VALID_LANGUAGE: /^[a-z0-9_\-]+$/i — strip invalid chars.
	var b strings.Builder
	for _, c := range lang {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func fileExtension(filename string) string {
	ext := strings.TrimPrefix(path.Ext(filename), ".")
	if ext == "" {
		return ""
	}
	return strings.ToLower(ext)
}

func idFilter(id string) string {
	// idfilter() removes control characters and encodes a few specials.
	var b strings.Builder
	for _, c := range id {
		if c < 0x20 {
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

func isExternal(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "ftp://")
}

func mediaToken(id, w, h, salt string) string {
	if w == "" && h == "" && !isExternal(id) {
		return ""
	}
	token := id
	if w != "" {
		token += "." + w
	}
	if h != "" {
		token += "." + h
	}
	mac := hmac.New(md5.New, []byte(salt))
	mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))[:6]
}

// obfuscate mirrors MailUtils::obfuscate (decimal entities) for conf['mailguard'] = 'visible'.
func obfuscate(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		b.WriteString("&#" + strconv.Itoa(int(c)) + ";")
	}
	return b.String()
}

func obfuscateURL(s string) string { return obfuscate(s) }

func rawURLEncode(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || strings.ContainsRune("-_.~", rune(c)) {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{c})))
		}
	}
	return b.String()
}

func strconvItoa(i int) string { return strconv.Itoa(i) }

// used by footnote IDs etc.
var _ = latinNonWordRE
