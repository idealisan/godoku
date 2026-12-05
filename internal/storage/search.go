package storage

import (
	"context"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/idealisan/godoku/internal/wiki"
)

// This file ports DokuWiki's fulltext search (inc/Search/*) to Go. The index
// format used by PHP (binary .idx files) is not read here; instead the tokens
// are computed directly from each page's raw source, which produces the same
// term frequencies and therefore the same scores as the PHP indexer for the
// default (non-plugin) configuration. Pages are limited to those with a
// meta/<id>.indexed marker, matching DokuWiki's MetadataSearch::filterPages.

var searchStopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields("about are as an and you your them their com for from into if in is it how of on or that the this to was what when where who will with und the www") {
		searchStopwords[w] = true
	}
}

// searchTokens mirrors Tokenizer::getWords($text, false) in inc/Search/Tokenizer.php
// with the default minimum word length of 2.
func searchTokens(text string) []string {
	text = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ", "\u00AD", "").Replace(text)
	// Clean::stripspecials($text, ' ', '\._\-:') replaces control chars and
	// DokuWiki's special characters (but not letters/digits) with spaces.
	var b strings.Builder
	for _, r := range text {
		// Tokenizer::getWords() passes '\._\-:\*' as additional stripped
		// characters, so dots, underscores, hyphens and colons split words.
		if r < 0x20 || r == 0x7f || r == '.' || r == '_' || r == '-' || r == ':' || r == '*' || specialCodePoint(r) {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	text = b.String()
	out := make([]string, 0)
	for _, word := range strings.Split(text, " ") {
		if word == "" {
			continue
		}
		word = strings.ToLower(word)
		base := strings.Trim(word, "*")
		if base == "" || (!isNumeric(base) && len([]rune(base)) < 2) || searchStopwords[word] {
			continue
		}
		out = append(out, word)
	}
	return out
}

func specialCodePoint(r rune) bool {
	for _, s := range specialCodePoints {
		if r == s {
			return true
		}
	}
	return false
}

func isNumeric(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// searchTerms extracts the positive search terms from a DokuWiki query,
// mirroring the common path of QueryParser::convert(): lowercased words,
// optional phrases in quotes, "-term" exclusions and "@ns" namespace limits.
func searchTerms(query string) (positive []string, negative []string, phrases []string, namespaces []string) {
	query = strings.ToLower(query)
	re := regexp.MustCompile(`-?"[^"]*"`)
	parts := re.FindAllString(query, -1)
	rest := re.ReplaceAllString(query, " ")
	rest = strings.NewReplacer("(", " ", ")", " ", "|", " ").Replace(rest)
	parts = append(parts, strings.Fields(rest)...)
	for _, token := range parts {
		token = strings.TrimSpace(token)
		if token == "" || token == "and" || token == "or" {
			continue
		}
		if strings.HasPrefix(token, "\"") || (strings.HasPrefix(token, "-\"") && len(token) > 2 && strings.HasSuffix(token, "\"")) {
			neg := strings.HasPrefix(token, "-")
			phrase := strings.Trim(token, "-")
			phrase = strings.Trim(phrase, "\"")
			terms := searchTokens(phrase)
			if len(terms) == 0 {
				continue
			}
			if neg {
				negative = append(negative, terms...)
			} else {
				positive = append(positive, terms...)
				phrases = append(phrases, strings.Join(terms, " "))
			}
			continue
		}
		if strings.HasPrefix(token, "@") || strings.HasPrefix(token, "ns:") {
			ns := strings.TrimPrefix(strings.TrimPrefix(token, "@"), "ns:")
			namespaces = append(namespaces, CleanID(ns))
			continue
		}
		if strings.HasPrefix(token, "^") || strings.HasPrefix(token, "-ns:") {
			ns := strings.TrimPrefix(strings.TrimPrefix(token, "^"), "-ns:")
			namespaces = append(namespaces, "!"+CleanID(ns))
			continue
		}
		neg := strings.HasPrefix(token, "-")
		word := strings.TrimPrefix(token, "-")
		for _, w := range searchTokens(word) {
			if neg {
				negative = append(negative, w)
			} else {
				positive = append(positive, w)
			}
		}
	}
	return
}

// Search returns DokuWiki-style fulltext hits. Snippets follow the algorithm
// in FulltextSearch::snippet(): up to four highlight matches, each surrounded
// by 100 characters of context (50/50 when both sides allow it), joined by
// "... ", with hits wrapped in <strong class="search_hit"> and HTML-escaped.
func (s *Store) Search(ctx context.Context, query string) ([]wiki.SearchHit, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	positive, negative, phrases, namespaces := searchTerms(query)
	if len(positive) == 0 {
		return []wiki.SearchHit{}, nil
	}
	ids, err := s.ListPages(ctx, "")
	if err != nil {
		return nil, err
	}
	type result struct {
		hit  wiki.SearchHit
		text string
	}
	results := make([]result, 0)
	for _, id := range ids {
		meta, err := s.metaPath(id, ".indexed")
		if err != nil {
			continue
		}
		if _, err := os.Stat(meta); err != nil {
			continue
		}
		text, err := s.ReadPage(ctx, id, 0)
		if err != nil {
			continue
		}
		tokens := searchTokens(text)
		freq := make(map[string]int, len(tokens))
		for _, t := range tokens {
			freq[t]++
		}
		score := 0
		ok := true
		for _, term := range positive {
			n, matched := matchToken(freq, term)
			if !matched {
				ok = false
				break
			}
			score += n
		}
		if !ok {
			continue
		}
		for _, term := range negative {
			if _, matched := matchToken(freq, term); matched {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		nsOK := true
		for _, ns := range namespaces {
			exclude := strings.HasPrefix(ns, "!")
			prefix := strings.TrimPrefix(ns, "!")
			if prefix != "" {
				prefix += ":"
			}
			inside := strings.HasPrefix(string(id), prefix)
			if exclude == inside {
				nsOK = false
				break
			}
		}
		if !nsOK {
			continue
		}
		lower := strings.ToLower(text)
		for _, phrase := range phrases {
			if !strings.Contains(lower, phrase) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		results = append(results, result{hit: wiki.SearchHit{
			ID: id, Score: score, Snippet: searchSnippet(text, positive),
			Title: firstHeading(id, text),
		}, text: text})
	}
	sort.SliceStable(results, func(i, j int) bool {
		return results[i].hit.Score > results[j].hit.Score
	})
	out := make([]wiki.SearchHit, 0, len(results))
	for i, r := range results {
		hit := r.hit
		if i >= 15 {
			hit.Snippet = ""
		}
		out = append(out, hit)
	}
	return out, nil
}

func matchToken(freq map[string]int, term string) (int, bool) {
	if !strings.Contains(term, "*") {
		n := freq[term]
		return n, n > 0
	}
	starts := strings.HasSuffix(term, "*")
	ends := strings.HasPrefix(term, "*")
	base := strings.Trim(term, "*")
	total := 0
	found := false
	for tok, n := range freq {
		match := false
		switch {
		case starts && ends:
			match = strings.Contains(tok, base)
		case starts:
			match = strings.HasPrefix(tok, base)
		case ends:
			match = strings.HasSuffix(tok, base)
		}
		if match {
			total += n
			found = true
		}
	}
	return total, found
}

// firstHeading returns the first DokuWiki heading in text, or id if none.
func firstHeading(id wiki.PageID, text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if len(line) >= 3 && strings.HasPrefix(line, "==") {
			level := 0
			for _, r := range line {
				if r == '=' {
					level++
				} else {
					break
				}
			}
			rest := strings.TrimSpace(strings.Trim(line[level:], "= "))
			if rest != "" {
				return rest
			}
		}
	}
	return string(id)
}

// searchSnippet implements FulltextSearch::snippet() including its preference
// for grouping three nearby hits, then two, then a single hit.
func searchSnippet(text string, terms []string) string {
	if len(terms) == 0 {
		return ""
	}
	text = strings.ReplaceAll(text, "\u00AD", "")
	patterns := make([]string, 0, len(terms))
	for _, t := range terms {
		q := strings.Trim(t, "*")
		if q == "" {
			continue
		}
		patterns = append(patterns, regexp.QuoteMeta(q))
	}
	if len(patterns) == 0 {
		return ""
	}
	re := regexp.MustCompile("(?i)" + strings.Join(patterns, "|"))
	allHits := filterWordMatches(re, text)
	if len(allHits) == 0 {
		return ""
	}
	runes := []rune(text)
	snippets := make([]string, 0, 4)
	end := 0
	utf8Offset := 0
	byteOffset := 0
	for len(snippets) < 4 {
		span, next := findSnippetSpan(text, allHits, byteOffset, len(patterns))
		if span == nil {
			break
		}
		mStart, mEnd := span[0], span[1]
		utf8Idx := len([]rune(text[:mStart]))
		utf8Len := len([]rune(text[mStart:mEnd]))
		pre := min(utf8Idx-utf8Offset, 100)
		post := min(len(runes)-utf8Idx-utf8Len, 100)
		if pre > 50 && post > 50 {
			pre, post = 50, 50
		} else if pre > 50 {
			pre = min(pre, 100-post)
		} else if post > 50 {
			post = min(post, 100-pre)
		} else if utf8Offset == 0 {
			snippets = []string{text}
			break
		}
		start := utf8Idx - pre
		appendAt := -1
		if start < end {
			appendAt = end
		}
		end = utf8Idx + utf8Len + post
		chunk := string(runes[start:end])
		if appendAt >= 0 {
			snippets[len(snippets)-1] += string(runes[appendAt:end])
		} else {
			snippets = append(snippets, chunk)
		}
		utf8Offset = utf8Idx + utf8Len
		byteOffset = next
	}
	joined := strings.Join(snippets, "... ")
	marked := joined
	hits := filterWordMatches(re, joined)
	for i := len(hits) - 1; i >= 0; i-- {
		m := hits[i]
		marked = marked[:m[0]] + "\x01" + marked[m[0]:m[1]] + "\x01" + marked[m[1]:]
	}
	var out strings.Builder
	for i, part := range strings.Split(marked, "\x01") {
		escaped := phpHTMLEscape(part)
		if i%2 == 1 {
			out.WriteString(`<strong class="search_hit">`)
			out.WriteString(escaped)
			out.WriteString(`</strong>`)
		} else {
			out.WriteString(escaped)
		}
	}
	return out.String()
}

// findSnippetSpan prefers a group of three hits separated by at most 45 runes,
// then two hits separated by at most 75 runes, then a single hit, mirroring
// FulltextSearch::snippet()'s re3/re2/re1 selection.
func findSnippetSpan(text string, hits [][]int, offset, termCount int) (span []int, next int) {
	groups := []struct{ count, gap int }{{1, 0}}
	if termCount > 1 {
		// PHP's re3/re2 use back-references that only match when different
		// highlight terms are involved.
		groups = []struct{ count, gap int }{{3, 45}, {2, 75}, {1, 0}}
	}
	for _, spec := range groups {
		for i := 0; i < len(hits); i++ {
			if hits[i][0] < offset {
				continue
			}
			end := i + 1
			for end < len(hits) && end < i+spec.count {
				prevEndRune := len([]rune(text[:hits[end-1][1]]))
				thisStartRune := len([]rune(text[:hits[end][0]]))
				if thisStartRune-prevEndRune > spec.gap {
					break
				}
				end++
			}
			if end-i == spec.count {
				return []int{hits[i][0], hits[end-1][1]}, hits[end-1][1]
			}
		}
	}
	return nil, 0
}

// phpHTMLEscape matches htmlspecialchars(..., ENT_QUOTES|ENT_HTML401, 'UTF-8'):
// Go's html.EscapeString uses &#39; for apostrophes, PHP uses &#039;.
func phpHTMLEscape(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "&#39;", "&#039;")
}

// filterWordMatches applies PHP's (?<!\pL) ... (?!\pL) boundary checks to
// regexp matches, since Go has no look-around assertions.
func filterWordMatches(re *regexp.Regexp, s string) [][]int {
	all := re.FindAllStringIndex(s, -1)
	matches := make([][]int, 0, len(all))
	runes := []rune(s)
	for _, m := range all {
		prevLetter := m[0] > 0 && unicode.IsLetter(runes[len([]rune(s[:m[0]]))-1])
		nextLetter := false
		if m[1] < len(s) {
			idx := len([]rune(s[:m[1]]))
			nextLetter = idx < len(runes) && unicode.IsLetter(runes[idx])
		}
		if !prevLetter && !nextLetter {
			matches = append(matches, m)
		}
	}
	return matches
}

// min is the Go 1.21 builtin, redefined here for older toolchains.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = fmt.Sprintf
var _ = filepath.Join
var _ = unicode.IsLetter
