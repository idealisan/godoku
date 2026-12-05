package storage

import (
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/idealisan/godoku/internal/wiki"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// This file implements DokuWiki's fulltext search (inc/Search/*) without
// reading the binary index files: the searchable tokens are derived from the
// page sources on disk, which is equivalent as long as every page is indexed
// (the .indexed marker is checked below). Scores and snippets follow the PHP
// implementation in inc/Search/FulltextSearch.php and inc/Search/Tokenizer.php.

// searchStopwords mirrors inc/lang/en/stopwords.txt (the default language).
var searchStopwords = map[string]bool{
	"about": true, "are": true, "as": true, "an": true, "and": true,
	"you": true, "your": true, "them": true, "their": true, "com": true,
	"for": true, "from": true, "into": true, "if": true, "in": true,
	"is": true, "it": true, "how": true, "of": true, "on": true,
	"or": true, "that": true, "the": true, "this": true, "to": true,
	"was": true, "what": true, "when": true, "where": true, "who": true,
	"will": true, "with": true, "und": true, "www": true,
}

// tokenLower is PHP's Utf8\PhpString::strtolower (case folding via mbstring).
var tokenLower = cases.Lower(language.Und)

// pcreFoldLower maps r to the canonical rune PCRE uses for case-insensitive
// (/iu) matching. Go's cases.Lower(Und) folds Σ to σ but leaves ς separate,
// while PCRE treats σ, Σ and ς as the same character. Conversely PCRE's /iu
// does not equate the Turkish dotted İ (U+0130) with ASCII i or I, whereas
// Unicode full lowercase expands İ into "i" plus a combining dot. We keep
// İ unmapped here so it only matches itself.
func pcreFoldLower(r rune) rune {
	switch r {
	case 'Σ', 'ς':
		return 'σ'
	case 'İ':
		return 'İ'
	default:
		return unicode.ToLower(r)
	}
}

// isAsianTerm reports whether term contains any character treated as a word
// by PHP's dokuwiki\Utf8\Asian::isAsianWords(). FulltextSearch::
// snippetRePreprocess() deliberately omits \pL word boundaries for such
// terms, so a CJK term must match inside a run of Latin letters too.
func isAsianTerm(term string) bool {
	for _, r := range term {
		if isAsianRune(r) {
			return true
		}
	}
	return false
}

// unicodeLetter reports whether r is a Unicode letter (\pL in PCRE).
func unicodeLetter(r rune) bool {
	return unicode.IsLetter(r)
}

// phpIsNumeric mirrors PHP's is_numeric() for the tokens we produce: plain
// decimal numbers with an optional sign/exponent.
var phpNumericRE = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$`)

func phpIsNumeric(s string) bool { return phpNumericRE.MatchString(s) }

// searchStripSpecials mirrors Clean::stripspecials($text, ' ', '\._\-:'):
// every character that is not a letter, digit or whitespace is replaced with
// a space (the escaped punctuation in PHP's $additional is also replaced).
func searchStripSpecials(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// tokenLength mirrors Tokenizer::tokenLength(): byte length with a small
// adjustment for Asian lead bytes. For ASCII this is len(token).
func tokenLength(token string) int {
	n := len(token)
	for i := 0; i < len(token); i++ {
		b := token[i]
		// PHP's Tokenizer::tokenLength() inspects UTF-8 lead bytes and adds
		// the lower three bits as a length correction. Iterate bytes here,
		// not runes, so multi-byte characters are counted exactly like PHP.
		if b >= 0xE2 && b <= 0xEF {
			n += int(b) - 0xE1
		}
	}
	return n
}

// isAsianRune reports whether r belongs to any Unicode range in
// dokuwiki\Utf8\Asian::REGEXP. Those characters are treated as single words by
// PHP's tokenizer because many Asian scripts do not separate words with
// spaces. The ranges below mirror Asian.php exactly, including the small
// Hiragana/Katakana ranges that may be followed by one combining character.
func isAsianRune(r rune) bool {
	switch {
	case r >= 0x0E00 && r <= 0x0E7F: // Thai
		return true
	case r >= 0x2E80 && r <= 0x3040: // CJK -> Hangul
		return true
	case r >= 0x309D && r <= 0x30A0:
		return true
	case r >= 0x30FD && r <= 0x31EF:
		return true
	case r >= 0x3200 && r <= 0xD7AF:
		return true
	case r >= 0xF900 && r <= 0xFAFF: // CJK Compatibility Ideographs
		return true
	case r >= 0xFE30 && r <= 0xFE4F: // CJK Compatibility Forms
		return true
	// CJK Extension B/C/D and Compatibility Supplement (astral planes).
	case r >= 0x20000 && r <= 0x2A6DF:
		return true
	case r >= 0x2A700 && r <= 0x2B73F:
		return true
	case r >= 0x2B740 && r <= 0x2B81F:
		return true
	case r >= 0x2F800 && r <= 0x2FA1F:
		return true
	}
	// The regexp treats a handful of Hiragana/Katakana characters as a single
	// two-character word when followed by a combining mark. For tokenization
	// purposes it is enough to mark both the lead and the trailing combining
	// range as Asian; a lead followed by e.g. an ASCII letter is still split.
	switch r {
	case 0x3042, 0x3044, 0x3046, 0x3048, 0x304A, 0x304E, 0x3050,
		0x3052, 0x3054, 0x3056, 0x3058, 0x305A, 0x305C, 0x305E, 0x3060,
		0x3062, 0x3064, 0x3066, 0x3068, 0x306A, 0x306C, 0x306E, 0x3070,
		0x3072, 0x3074, 0x3076, 0x3078, 0x307A, 0x307C, 0x307E, 0x3080,
		0x3082, 0x3084, 0x3086, 0x3088, 0x3089, 0x308A, 0x308B, 0x308C,
		0x308D, 0x308F, 0x3090, 0x3091, 0x3092, 0x3093, 0x3094,
		0x30A2, 0x30A4, 0x30A6, 0x30A8, 0x30AA, 0x30AC, 0x30AE, 0x30B0,
		0x30B2, 0x30B4, 0x30B6, 0x30B8, 0x30BA, 0x30BC, 0x30BE, 0x30C0,
		0x30C2, 0x30C4, 0x30C6, 0x30C8, 0x30CA, 0x30CC, 0x30CE, 0x30D0,
		0x30D2, 0x30D4, 0x30D6, 0x30D8, 0x30DA, 0x30DC, 0x30DE, 0x30DF,
		0x30E0, 0x30E1, 0x30E2, 0x30E4, 0x30E6, 0x30E8, 0x30E9, 0x30EA,
		0x30EB, 0x30EC, 0x30ED, 0x30EF, 0x30F0, 0x30F1, 0x30F2, 0x30F3,
		0x30F4, 0x30F7, 0x30F8, 0x30F9, 0x30FA:
		return true
	}
	if r >= 0x3041 && r <= 0x309C || r >= 0x30A1 && r <= 0x30FC || r >= 0x31F0 && r <= 0x31FF {
		return true
	}
	return false
}

// separateAsianWords mirrors Asian::separateAsianWords(): each run of Asian
// characters becomes its own whitespace-delimited token.
func separateAsianWords(text string) string {
	if !hasNonASCIINonSpace(text) {
		return text
	}
	var b strings.Builder
	for _, r := range text {
		if isAsianRune(r) {
			b.WriteByte(' ')
			b.WriteRune(r)
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hasNonASCIINonSpace(s string) bool {
	for _, r := range s {
		if r > 0x7F {
			return true
		}
	}
	return false
}

// getWords mirrors Tokenizer::getWords(text, wcOk) for wcOk=false (indexing):
// case-normalize, replace specials with spaces, split on whitespace, drop
// tokens shorter than MINWORDLENGTH (numeric tokens exempt) and stopwords.
func getWords(text string) []string {
	// PHP calls Asian::separateAsianWords() before strtr()/stripspecials()
	// whenever the text contains a character outside [0-9A-Za-z ].
	if hasNonASCIINonSpace(text) {
		text = separateAsianWords(text)
	}
	text = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ", "\u00ad", "").Replace(text)
	text = searchStripSpecials(text)
	fields := strings.Fields(text)
	out := make([]string, 0, len(fields))
	for _, word := range fields {
		word = tokenLower.String(word)
		if !phpIsNumeric(word) && tokenLength(word) < 2 {
			continue
		}
		if searchStopwords[word] {
			continue
		}
		out = append(out, word)
	}
	return out
}

// validSearchTerm mirrors Tokenizer::isValidSearchTerm(): wildcards are
// stripped before checking the minimum length (numeric terms always valid).
func validSearchTerm(term string) bool {
	base := strings.Trim(term, "*")
	if base == "" {
		return false
	}
	if phpIsNumeric(base) {
		return true
	}
	return tokenLength(base) >= 2
}

// searchQuery is the parsed form of a DokuWiki search query. Only the
// features relevant to the API are modelled: positive/negative words,
// phrases, namespace filters and OR groups.
type searchQuery struct {
	include   []string // words that must be present
	exclude   []string // words that must be absent
	phrases   []string // quoted phrases that must appear verbatim
	highlight []string // terms used for snippet highlighting
	includeNS []string
	excludeNS []string
	orGroups  [][]string // each group matches if any of its words is present
}

// parseSearchQuery mirrors QueryParser::convert() for the common cases and
// fills highlight exactly as PHP does (excluding negated words).
func parseSearchQuery(query string) searchQuery {
	q := searchQuery{}
	// Split out quoted phrases first, as PHP does with preg_split('/(-?".*?")/u').
	lower := tokenLower.String(query)
	var parts []string
	start := 0
	for i := 0; i < len(lower); i++ {
		if lower[i] != '"' {
			continue
		}
		// find closing quote
		if j := strings.IndexByte(lower[i+1:], '"'); j >= 0 {
			j += i + 1
			if i > start {
				parts = append(parts, lower[start:i])
			}
			parts = append(parts, lower[i:j+1])
			start = j + 1
			i = j
		}
	}
	if start < len(lower) {
		parts = append(parts, lower[start:])
	}
	for _, part := range parts {
		if len(part) >= 2 && part[0] == '"' && part[len(part)-1] == '"' {
			phrase := strings.TrimSpace(part[1 : len(part)-1])
			if phrase != "" {
				q.phrases = append(q.phrases, phrase)
				q.highlight = append(q.highlight, phrase)
				for _, w := range getWords(phrase) {
					q.include = append(q.include, w)
				}
			}
			continue
		}
		// Negated phrase: -"..."
		if len(part) >= 3 && strings.HasPrefix(part, `-"`) && strings.HasSuffix(part, `"`) {
			phrase := strings.TrimSpace(part[2 : len(part)-1])
			if phrase != "" {
				for _, w := range getWords(phrase) {
					q.exclude = append(q.exclude, w)
				}
			}
			continue
		}
		// Inline partial quote handling: PHP replaces stray '"' with a space.
		part = strings.ReplaceAll(part, `"`, " ")
		part = strings.ReplaceAll(part, "|", " or ")
		tokens := strings.Fields(part)
		orMode := false
		var orGroup []string
		flush := func() {
			if len(orGroup) > 0 {
				q.orGroups = append(q.orGroups, orGroup)
				orGroup = nil
			}
		}
		for _, tok := range tokens {
			tok = strings.Trim(tok, "()")
			if tok == "" || tok == "and" {
				continue
			}
			if tok == "or" {
				orMode = true
				continue
			}
			if strings.HasPrefix(tok, "^") || strings.HasPrefix(tok, "-ns:") {
				ns := strings.TrimPrefix(strings.TrimPrefix(tok, "^"), "-ns:")
				q.excludeNS = append(q.excludeNS, strings.ReplaceAll(ns, ":", "/"))
				continue
			}
			if strings.HasPrefix(tok, "@") || strings.HasPrefix(tok, "ns:") {
				ns := strings.TrimPrefix(strings.TrimPrefix(tok, "@"), "ns:")
				q.includeNS = append(q.includeNS, strings.ReplaceAll(ns, ":", "/"))
				continue
			}
			if strings.HasPrefix(tok, "-") {
				word := strings.TrimPrefix(tok, "-")
				for _, w := range getWords(word) {
					if validSearchTerm(w) {
						q.exclude = append(q.exclude, w)
					}
				}
				continue
			}
			words := getWords(tok)
			for _, w := range words {
				if !validSearchTerm(w) {
					continue
				}
				if orMode {
					orGroup = append(orGroup, w)
					q.highlight = append(q.highlight, w)
				} else {
					q.include = append(q.include, w)
					q.highlight = append(q.highlight, w)
				}
			}
		}
		flush()
	}
	return q
}

// Search implements DokuWiki-style fulltext search. It tokenizes page sources
// using PHP's rules, computes word-frequency scores, applies query operators
// and generates PHP-compatible highlighted snippets.
func (s *Store) Search(ctx context.Context, query string) ([]wiki.SearchHit, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	q := parseSearchQuery(query)
	terms := append(append([]string{}, q.include...), q.orGroupsFlatten()...)
	if len(terms) == 0 && len(q.phrases) == 0 {
		return nil, nil
	}

	ids, err := s.ListPages(ctx, "")
	if err != nil {
		return nil, err
	}
	// scores[word][pageID] = frequency, matching the fulltext index.
	scores := make(map[string]map[string]int)
	for _, id := range ids {
		text, err := s.ReadPage(ctx, id, 0)
		if err != nil {
			continue
		}
		// PHP only searches pages present in the fulltext index (marked by
		// <id>.indexed). Pages without a marker have not been indexed.
		indexed, err := s.metaPath(id, ".indexed")
		if err != nil {
			continue
		}
		if _, err := os.Stat(indexed); err != nil {
			continue
		}
		for _, w := range getWords(text) {
			if scores[w] == nil {
				scores[w] = make(map[string]int)
			}
			scores[w][string(id)]++
		}
	}

	// Evaluate the query using PHP's PageSet semantics: AND intersects and
	// sums scores, OR unions and sums scores, NOT subtracts.
	pageScores := map[string]int{}
	first := true
	for _, word := range q.include {
		set := scores[word]
		if first {
			pageScores = cloneScoreSet(set)
			first = false
		} else {
			pageScores = intersectScores(pageScores, set)
		}
	}
	for _, group := range q.orGroups {
		union := map[string]int{}
		for _, word := range group {
			union = unionScores(union, scores[word])
		}
		if first {
			pageScores = union
			first = false
		} else {
			pageScores = intersectScores(pageScores, union)
		}
	}
	// Phrases: PHP ANDs the component words then filters by raw substring.
	for _, phrase := range q.phrases {
		set := map[string]int{}
		needle := tokenLower.String(phrase)
		for id := range pageScores {
			text, err := s.ReadPage(ctx, wiki.PageID(id), 0)
			if err != nil {
				continue
			}
			if strings.Contains(tokenLower.String(text), needle) {
				set[id] = pageScores[id]
			}
		}
		pageScores = set
	}
	for _, word := range q.exclude {
		for id := range scores[word] {
			delete(pageScores, id)
		}
	}
	for _, ns := range q.includeNS {
		for id := range pageScores {
			if !strings.HasPrefix(id, ns+"/") {
				delete(pageScores, id)
			}
		}
	}
	for _, ns := range q.excludeNS {
		for id := range pageScores {
			if strings.HasPrefix(id, ns+"/") {
				delete(pageScores, id)
			}
		}
	}

	hits := make([]wiki.SearchHit, 0, len(pageScores))
	for id, score := range pageScores {
		text, err := s.ReadPage(ctx, wiki.PageID(id), 0)
		if err != nil {
			continue
		}
		title := firstHeading(text)
		hits = append(hits, wiki.SearchHit{
			ID: wiki.PageID(id), Score: score,
			Snippet: buildSnippet(text, q.highlight), Title: title,
		})
	}
	// PHP sorts by descending score (arsort), preserving insertion order for
	// equal scores. Sort IDs for a stable, deterministic fallback.
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].ID < hits[j].ID
	})
	return hits, nil
}

func (q *searchQuery) orGroupsFlatten() []string {
	var out []string
	for _, g := range q.orGroups {
		out = append(out, g...)
	}
	return out
}

func cloneScoreSet(src map[string]int) map[string]int {
	out := make(map[string]int, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func intersectScores(a, b map[string]int) map[string]int {
	out := map[string]int{}
	for k, v := range a {
		if other, ok := b[k]; ok {
			out[k] = v + other
		}
	}
	return out
}

func unionScores(a, b map[string]int) map[string]int {
	out := cloneScoreSet(a)
	for k, v := range b {
		out[k] += v
	}
	return out
}

var headingRE = regexp.MustCompile(`(?m)^={1,6}\s*(.+?)\s*={1,6}\s*$`)

// firstHeading mirrors p_get_first_heading() with the default configuration
// (useheading=0), which falls back to the page ID; we return the first wiki
// heading when present, which is what the PHP API returns with useheading on.
func firstHeading(text string) string {
	if m := headingRE.FindStringSubmatch(text); len(m) > 1 {
		return m[1]
	}
	return ""
}

// buildSnippet reproduces FulltextSearch::snippet(): locate up to four
// highlight matches, build context windows around them, HTML-escape the
// result and wrap matches in <strong class="search_hit">.
func buildSnippet(text string, highlight []string) string {
	text = strings.ReplaceAll(text, "\u00ad", "")
	terms := make([]string, 0, len(highlight))
	for _, h := range highlight {
		h = strings.TrimSpace(h)
		if h != "" {
			terms = append(terms, h)
		}
	}
	if len(terms) == 0 {
		return ""
	}

	runes := []rune(text)
	lenRunes := len(runes)

	// findAllMatches returns [start,end,termIndex] for every term match,
	// ordered by start (longest first at equal starts).
	type matchInfo struct {
		start, end, term int
	}
	findAllMatches := func() []matchInfo {
		var matches []matchInfo
		for ti, term := range terms {
			tl := []rune(term)
			for i, r := range tl {
				tl[i] = pcreFoldLower(r)
			}
			leadStar := len(tl) > 0 && tl[0] == '*'
			trailStar := len(tl) > 0 && tl[len(tl)-1] == '*'
			if leadStar {
				tl = tl[1:]
			}
			if trailStar && len(tl) > 0 {
				tl = tl[:len(tl)-1]
			}
			if len(tl) == 0 {
				continue
			}
			noBoundary := isAsianTerm(term)
			lowerRunes := make([]rune, lenRunes)
			for i, r := range runes {
				lowerRunes[i] = pcreFoldLower(r)
			}
			for pos := 0; pos+len(tl) <= lenRunes; pos++ {
				ok := true
				for j, ch := range tl {
					if lowerRunes[pos+j] != ch {
						ok = false
						break
					}
				}
				if !ok {
					continue
				}
				if !noBoundary && !leadStar && pos > 0 && unicodeLetter(runes[pos-1]) {
					continue
				}
				if !noBoundary && !trailStar && pos+len(tl) < lenRunes && unicodeLetter(runes[pos+len(tl)]) {
					continue
				}
				matches = append(matches, matchInfo{pos, pos + len(tl), ti})
			}
		}
		sort.Slice(matches, func(i, j int) bool {
			if matches[i].start != matches[j].start {
				return matches[i].start < matches[j].start
			}
			return matches[i].end > matches[j].end
		})
		// drop duplicate ranges at the same start
		var out []matchInfo
		for _, m := range matches {
			if len(out) > 0 && out[len(out)-1].start == m.start && out[len(out)-1].end == m.end {
				continue
			}
			out = append(out, m)
		}
		return out
	}

	all := findAllMatches()
	if len(all) == 0 {
		return ""
	}

	// PHP tries re3 (three matches with <=45 chars gaps), then re2 (two with
	// <=75), then re1 (one). The (?!\N) lookaheads prevent the same term from
	// repeating immediately, so we prefer matches with different term indices.
	selectNext := func(from, maxGap, excludeTerm int) int {
		for i, m := range all {
			if m.start <= from {
				continue
			}
			if m.start-from > maxGap {
				break
			}
			if m.term != excludeTerm {
				return i
			}
		}
		return -1
	}

	utf8Offset := 0
	previousEnd := 0
	var snippetWindows []string
	for cnt := 0; cnt < 4; cnt++ {
		// Find the first match at or after utf8Offset.
		first := -1
		for i, m := range all {
			if m.start >= utf8Offset {
				first = i
				break
			}
		}
		if first < 0 {
			break
		}
		matchStart, matchEnd := all[first].start, all[first].end
		// PHP tries re3 (three matches with <=45 char gaps), then re2 (two
		// with <=75), then re1. Its (?!\1) lookahead only rejects an
		// *immediately* repeated identical capture, so the same term may
		// appear again later in the same window.
		if i2 := selectNext(matchEnd, 45, -1); i2 >= 0 {
			if i3 := selectNext(all[i2].end, 45, -1); i3 >= 0 {
				matchEnd = all[i3].end
			} else {
				matchEnd = all[i2].end
			}
		} else if i2 := selectNext(matchEnd, 75, -1); i2 >= 0 {
			matchEnd = all[i2].end
		}

		idx := matchStart
		matchLen := matchEnd - matchStart
		pre := min(idx-utf8Offset, 100)
		post := min(lenRunes-idx-matchLen, 100)
		if pre > 50 && post > 50 {
			pre, post = 50, 50
		} else if pre > 50 {
			pre = min(pre, 100-post)
		} else if post > 50 {
			post = min(post, 100-pre)
		} else if utf8Offset == 0 {
			snippetWindows = append(snippetWindows, text)
			break
		}
		start := idx - pre
		windowEnd := idx + matchLen + post
		if start < 0 {
			start = 0
		}
		if windowEnd > lenRunes {
			windowEnd = lenRunes
		}
		if len(snippetWindows) > 0 && start < previousEnd {
			snippetWindows[len(snippetWindows)-1] += string(runes[previousEnd:windowEnd])
		} else {
			snippetWindows = append(snippetWindows, string(runes[start:windowEnd]))
		}
		previousEnd = windowEnd
		utf8Offset = matchEnd
	}

	// PHP joins individual context windows with "... " before highlighting.
	var merged strings.Builder
	for i, snip := range snippetWindows {
		if i > 0 {
			merged.WriteString("... ")
		}
		merged.WriteString(snip)
	}
	mergedStr := merged.String()

	// Highlight all matches in the merged snippet.
	var b strings.Builder
	last := 0
	for _, m := range findMatchesInString(mergedStr, terms) {
		b.WriteString(phpHTMLEscape(mergedStr[last:m[0]]))
		b.WriteString(`<strong class="search_hit">`)
		b.WriteString(phpHTMLEscape(mergedStr[m[0]:m[1]]))
		b.WriteString(`</strong>`)
		last = m[1]
	}
	b.WriteString(phpHTMLEscape(mergedStr[last:]))
	return b.String()
}

// findMatchesInString returns byte offsets into s of all case-insensitive
// matches of terms with PHP-style boundaries. PCRE /iu folds σ/Σ/ς together
// and treats İ as distinct; Asian terms have no \pL boundaries at all.
//
// Matching happens on runes so that multi-byte characters are never split;
// every folded rune maps to exactly one original rune, and we keep a
// rune-index map back into s to slice the original bytes safely.
func findMatchesInString(s string, terms []string) [][2]int {
	type match struct{ start, end int }
	var matches []match

	// Build a rune view of s where every folded rune maps back to the byte
	// offset of the original rune it came from. PHP's mb_strtolower can expand
	// one rune into several (e.g. "İ" -> "i" + combining dot), so a plain
	// []rune index is not enough to slice the original string safely.
	type foldedRune struct {
		r         rune
		byteAt    int // byte offset in s of the original rune
		byteAfter int // byte offset just after the original rune
	}
	origRunes := []rune(s)
	var folded []foldedRune
	off := 0
	for _, r := range origRunes {
		after := off + utf8.RuneLen(r)
		// PCRE /iu folds σ/Σ/ς to one rune and keeps İ distinct; a single
		// folded rune maps to exactly one original rune, so byte offsets
		// stay unambiguous.
		folded = append(folded, foldedRune{pcreFoldLower(r), off, after})
		off = after
	}
	lowerRunes := make([]rune, len(folded))
	for i, f := range folded {
		lowerRunes[i] = f.r
	}

	for _, term := range terms {
		tl := []rune(strings.Trim(term, "*"))
		for i, r := range tl {
			tl[i] = pcreFoldLower(r)
		}
		if len(tl) == 0 {
			continue
		}
		noBoundary := isAsianTerm(term)
		for pos := 0; pos+len(tl) <= len(lowerRunes); pos++ {
			ok := true
			for j, ch := range tl {
				if lowerRunes[pos+j] != ch {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			if !noBoundary && pos > 0 && unicodeLetter(lowerRunes[pos-1]) {
				continue
			}
			if !noBoundary && pos+len(tl) < len(lowerRunes) && unicodeLetter(lowerRunes[pos+len(tl)]) {
				continue
			}
			start := folded[pos].byteAt
			end := folded[pos+len(tl)-1].byteAfter
			matches = append(matches, match{start, end})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].start != matches[j].start {
			return matches[i].start < matches[j].start
		}
		return matches[i].end > matches[j].end
	})
	var out [][2]int
	for _, m := range matches {
		if len(out) > 0 && m.start < out[len(out)-1][1] {
			continue
		}
		out = append(out, [2]int{m.start, m.end})
	}
	return out
}

// phpHTMLEscape matches PHP's htmlspecialchars(ENT_QUOTES|ENT_HTML401):
// single quotes are encoded as &#039; (Go uses &#39;).
func phpHTMLEscape(s string) string {
	return strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#039;",
	).Replace(s)
}
