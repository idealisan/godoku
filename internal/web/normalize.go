package web

import "regexp"

var (
	reTseed      = regexp.MustCompile(`tseed=[0-9a-f]{32}`)
	reTaskrunner = regexp.MustCompile(`taskrunner\.php\?id=([^" ]*?)&(?:amp;)?\d+`)
	reSectionRev = regexp.MustCompile(`(name="rev" value=")\d+(")`)
	reDatetime   = regexp.MustCompile(`(<time datetime=")[^"]*(">)`)
	reDateLocal  = regexp.MustCompile(`(</time>).*?( by <bdi>)`)
	reCanonical  = regexp.MustCompile(`(<link rel="canonical" href=")[^"]*(">)`)
	reEditor     = regexp.MustCompile(`( by <bdi>)[^<]*(</bdi>)`)
)

// NormalizeHTML replaces volatile values in DokuWiki output with stable
// placeholders so that golden fixtures can be compared byte-for-byte across
// runs, machines and PHP versions. The following fields are normalized:
//
//   - tseed=… values (CSS/JS cache keys derived from file mtimes)
//   - the time() suffix in taskrunner.php?id=…&<timestamp>
//   - section edit "rev" values (page modification timestamps)
//   - <time datetime="…"> and the visible last-modified date
//   - the canonical URL (depends on the HTTP Host header)
//   - the editor name shown in docInfo (external edits use the client IP)
//
// Everything else — including whitespace, attribute order and the inline SVG
// icons — is compared exactly.
func NormalizeHTML(html []byte) []byte {
	s := string(html)
	s = reTseed.ReplaceAllString(s, "tseed=<TSEED>")
	s = reTaskrunner.ReplaceAllString(s, "taskrunner.php?id=$1&<TIME>")
	s = reSectionRev.ReplaceAllString(s, "${1}<REV>${2}")
	s = reDatetime.ReplaceAllString(s, "${1}<DATETIME>${2}")
	s = reDateLocal.ReplaceAllString(s, "${1}<DATE>${2}")
	s = reCanonical.ReplaceAllString(s, "${1}<CANONICAL>${2}")
	s = reEditor.ReplaceAllString(s, "${1}<EDITOR>${2}")
	return []byte(s)
}
