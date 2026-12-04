package web

import "regexp"

var (
	reTseed      = regexp.MustCompile(`tseed=[0-9a-f]{32}`)
	reTaskrunner = regexp.MustCompile(`taskrunner\.php\?id=([^" ]*?)&(?:amp;)?\d+`)
	reSectionRev = regexp.MustCompile(`(name="rev" value=")\d+(")`)
	reDatetime   = regexp.MustCompile(`(<time datetime=")[^"]*(">)`)
	reDateLocal  = regexp.MustCompile(`(</time>)[^<]*( by <bdi>)`)
)

// NormalizeHTML replaces genuinely volatile values in DokuWiki output with
// stable placeholders so golden fixtures can be compared across runs. Only
// timestamps and cache keys are normalized: the canonical URL and the editor
// name are deliberately compared exactly, because mis-computing either is a
// bug and must not be hidden by the normalizer.
func NormalizeHTML(html []byte) []byte {
	s := string(html)
	s = reTseed.ReplaceAllString(s, "tseed=<TSEED>")
	s = reTaskrunner.ReplaceAllString(s, "taskrunner.php?id=$1&<TIME>")
	s = reSectionRev.ReplaceAllString(s, "${1}<REV>${2}")
	s = reDatetime.ReplaceAllString(s, "${1}<DATETIME>${2}")
	s = reDateLocal.ReplaceAllString(s, "${1}<DATE>${2}")
	return []byte(s)
}
