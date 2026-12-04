package api

import (
	"regexp"
	"strings"
)

type pageLink struct {
	kind string
	page string
	href string
}

var (
	// [[target|label]] with optional interwiki prefix.
	reWikiLink = regexp.MustCompile(`\[\[([^\]|]+)(?:\|[^\]]*)?\]\]`)
	// Bare external URL.
	reExternal = regexp.MustCompile(`https?://[^\s<>\[\]"]+`)
)

// extractLinks mirrors the subset of DokuWiki's internal link instructions
// needed by getPageLinks/listLinks: internal, external and interwiki links.
func extractLinks(text, baseURL string) []pageLink {
	out := make([]pageLink, 0)
	for _, m := range reWikiLink.FindAllStringSubmatch(text, -1) {
		target := strings.TrimSpace(m[1])
		if target == "" {
			continue
		}
		if i := strings.IndexByte(target, '>'); i > 0 {
			prefix := target[:i]
			page := target[i+1:]
			out = append(out, pageLink{kind: "interwiki", page: target, href: interwikiURL(prefix, page)})
			continue
		}
		if strings.Contains(target, "://") {
			out = append(out, pageLink{kind: "extern", page: target, href: target})
			continue
		}
		id := cleanID(target)
		out = append(out, pageLink{kind: "local", page: target, href: wlURL(baseURL, id)})
	}
	for _, m := range reExternal.FindAllString(text, -1) {
		out = append(out, pageLink{kind: "extern", page: m, href: m})
	}
	return out
}

func wlURL(baseURL, id string) string {
	if baseURL == "" {
		baseURL = "/"
	}
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	return baseURL + "doku.php?id=" + urlQueryEscape(id)
}

func interwikiURL(prefix, page string) string {
	links := map[string]string{
		"doku": "https://www.dokuwiki.org/",
		"wiki": "https://en.wikipedia.org/wiki/",
		"wp":   "https://en.wikipedia.org/wiki/",
		"php":  "https://www.php.net/",
		"this": "",
	}
	base, ok := links[strings.ToLower(prefix)]
	if !ok {
		base = "https://www.dokuwiki.org/"
	}
	return base + urlQueryEscape(page)
}

func urlQueryEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.', r == '~':
			b.WriteRune(r)
		case r == ':':
			b.WriteString("%3A")
		case r == '#':
			b.WriteString("%23")
		case r == '/':
			b.WriteString("%2F")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// reMediaUse returns a regex matching DokuWiki media syntax referencing id.
func reMediaUse(id string) *regexp.Regexp {
	quoted := regexp.QuoteMeta(id)
	return regexp.MustCompile(`\{\{\s*` + quoted + `(\?|\||\s|\})`)
}
