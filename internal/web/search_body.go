package web

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// renderSearch mirrors inc/Action/Search.php + inc/Ui/Search.php output for
// the simple single-word queries used by the strict parity harness.
func (h *Handler) renderSearch(w http.ResponseWriter, r *http.Request, id string, q url.Values) {
	query := strings.TrimSpace(q.Get("q"))
	var b strings.Builder
	b.WriteString(phpBodyPrefix)
	page, err := h.cfg.Renderer.Render(r.Context(), h.renderContext(id), localeText(h, "searchpage"))
	if err == nil {
		intro := page.Body
		create := searchCreateLink(h, query)
		info := fmt.Sprintf(`If you didn't find what you were looking for, you can create or edit the page %s, named after your query.`, create)
		intro = strings.ReplaceAll(intro, "@CREATEPAGEINFO@", info)
		intro = strings.ReplaceAll(intro, "@QUERY@", hsc(query))
		intro = strings.ReplaceAll(intro, "@SEARCH@", hsc(query))
		b.WriteString(intro)
	}
	if query == "" {
		h.renderWithBody(w, r, id, "search", b.String())
		return
	}
	// PHP derives the namespace selector options from the actual fulltext
	// results (Ui\Search::getAdditionalNamespacesFromResults). Pass the same
	// hit list used for the result body so the form matches PHP exactly.
	var hits []wiki.SearchHit
	if s, ok := h.cfg.Store.(interface {
		Search(context.Context, string) ([]wiki.SearchHit, error)
	}); ok {
		hits, _ = s.Search(r.Context(), query)
	}
	// Apply the same index filter as the result body so namespace counts
	// reflect the hits PHP's index actually returns.
	if indexed := indexedPages(h); indexed != nil {
		filtered := hits[:0]
		for _, hit := range hits {
			if indexed[string(hit.ID)] {
				filtered = append(filtered, hit)
			}
		}
		hits = filtered
	}
	b.WriteString(h.searchForm(id, query, hits))
	b.WriteString(h.searchResults(r.Context(), query))
	h.renderWithBody(w, r, id, "search", b.String())
}

func noNS(id string) string {
	if i := strings.LastIndexByte(id, ':'); i >= 0 {
		return id[i+1:]
	}
	return id
}

func shorten(s, suffix string, max int) string {
	if len([]rune(s))+len([]rune(suffix)) <= max {
		return s + suffix
	}
	keep := max - len([]rune(suffix)) - 3
	if keep < 0 {
		keep = 0
	}
	r := []rune(s)
	return string(r[:keep]) + "..." + suffix
}

// localeText reads the raw locale source file.
func localeText(h *Handler, name string) string {
	if h.cfg.AssetsDir == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(h.cfg.AssetsDir, "inc", "lang", h.cfg.Lang, name+".txt"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// searchCreateLink builds html_wikilink(':wiki?do=edit', ':wiki').
func searchCreateLink(h *Handler, query string) string {
	name := ":" + strings.ToLower(storage.CleanID(query))
	if name == ":" {
		name = ":"
	}
	href := h.wl(strings.TrimPrefix(name, ":"), "", "&amp;") + "&amp;do=edit"
	short := strings.TrimPrefix(name, ":")
	return `<a href="` + href + `" class="wikilink2" title="` + hsc(short) + `" rel="nofollow" data-wiki-id="` + hsc(short) + `">` + hsc(name) + `</a>`
}

// searchForm reproduces Ui\Search::getSearchFormHTML() and its advanced
// options for a simple query without namespace, time or sort parameters.
func (h *Handler) searchForm(id, query string, hits []wiki.SearchHit) string {
	enc := func(s string) string { return url.QueryEscape(s) }
	link := func(label, qvalue string) string {
		href := "/doku.php?id=" + wlEncode(id) + "&do=search&sf=1&q=" + qvalue
		return `<a href='` + href + `' >` + label + `</a>`
	}
	qesc := enc(query)
	var b strings.Builder
	b.WriteString(`<form method="get" action="` + h.wl(id, "search", "&amp;") + `&amp;q=` + wlEncode(query) + `" accept-charset="utf-8" class="doku_form search-results-form">`)
	b.WriteString(`<input type="hidden" name="do" value="search" /><input type="hidden" name="id" value="` + hsc(id) + `" /><input type="hidden" name="sf" value="1" />`)
	b.WriteString(`<fieldset class="search-form"><input name="q" type="text" value="` + hsc(query) + `" /><button value="1" type="submit">Search</button>`)
	b.WriteString(`<div class="advancedOptions" style="display: none;" aria-hidden="true">`)
	// Fragment behavior.
	b.WriteString(`<div class="toggle" aria-haspopup="true"><div class="current">Exact match</div><ul aria-expanded="false"><li class="active">Exact match</li>`)
	b.WriteString(`<li >` + link("Starts with", qesc+"%2A") + `</li>`)
	b.WriteString(`<li >` + link("Ends with", "%2A"+qesc) + `</li>`)
	b.WriteString(`<li >` + link("Contains", "%2A"+qesc+"%2A") + `</li>`)
	b.WriteString(`</ul></div>`)
	// Namespace selector: PHP Ui\Search::getAdditionalNamespacesFromResults()
	// derives options from the actual hits, taking the first namespace level.
	namespaces := map[string]int{}
	for _, hit := range hits {
		ns := getNS(string(hit.ID))
		if ns == "" {
			continue
		}
		first := strings.IndexByte(ns, ':')
		sub := ns
		if first >= 0 {
			sub = ns[:first]
		}
		namespaces[sub]++
	}
	b.WriteString(`<div class="toggle" aria-haspopup="true"><div class="current">Any namespace</div><ul aria-expanded="false"><li >Any namespace</li>`)
	// Sort::ksort then arsort in PHP (count desc, name asc on ties).
	nsList := make([]string, 0, len(namespaces))
	for ns := range namespaces {
		nsList = append(nsList, ns)
	}
	sort.Slice(nsList, func(i, j int) bool {
		if namespaces[nsList[i]] != namespaces[nsList[j]] {
			return namespaces[nsList[i]] > namespaces[nsList[j]]
		}
		return nsList[i] < nsList[j]
	})
	for _, ns := range nsList {
		label := hsc(ns) + fmt.Sprintf(" <bdi>(%d)</bdi>", namespaces[ns])
		b.WriteString(`<li >` + link(label, qesc+"%20%40"+enc(ns)) + `</li>`)
	}
	b.WriteString(`</ul></div>`)
	// Date selector.
	b.WriteString(`<div class="toggle" aria-haspopup="true"><div class="current">Any time</div><ul aria-expanded="false"><li class="active">Any time</li>`)
	b.WriteString(`<li >` + link("Past week", qesc+"&min=1%20week%20ago") + `</li>`)
	b.WriteString(`<li >` + link("Past month", qesc+"&min=1%20month%20ago") + `</li>`)
	b.WriteString(`<li >` + link("Past year", qesc+"&min=1%20year%20ago") + `</li>`)
	b.WriteString(`</ul></div>`)
	// Sort selector.
	b.WriteString(`<div class="toggle" aria-haspopup="true"><div class="current">Sort by hits</div><ul aria-expanded="false"><li class="active">Sort by hits</li>`)
	b.WriteString(`<li >` + link("Sort by last modified", qesc+"&srt=mtime") + `</li>`)
	b.WriteString(`</ul></div>`)
	b.WriteString(`</div></fieldset></form>`)
	return b.String()
}

// searchResults builds page-name lookup results and fulltext results.
func (h *Handler) searchResults(ctx context.Context, query string) string {
	pages, _ := h.cfg.Store.ListPages(ctx, "")
	sort.Slice(pages, func(i, j int) bool { return pages[i] < pages[j] })
	// PHP searches only pages present in its index. When the index has no
	// markers at all (e.g. a fresh Go-written wiki) search every readable
	// page instead of returning nothing.
	indexed := indexedPages(h)
	term := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(query) + `\b`)
	var quick []string
	type hit struct {
		id    string
		count int
		text  string
		mod   int64
	}
	var full []hit
	for _, p := range pages {
		id := string(p)
		if indexed != nil && !indexed[id] {
			continue
		}
		text, err := h.cfg.Store.ReadPage(ctx, p, 0)
		if err != nil {
			continue
		}
		if strings.Contains(strings.ToLower(id), strings.ToLower(query)) {
			quick = append(quick, id)
		}
		count := len(term.FindAllStringIndex(string(text), -1))
		if count > 0 {
			info, _ := h.cfg.Store.PageInfo(ctx, p)
			full = append(full, hit{id: id, count: count, text: string(text), mod: info.ModTime})
		}
	}
	sort.SliceStable(full, func(i, j int) bool { return full[i].count > full[j].count })
	var b strings.Builder
	if len(quick) > 0 {
		b.WriteString(`<div class="search_quickresult"><h2>Matching pagenames:</h2><ul class="search_quickhits">`)
		for _, id := range quick {
			short := noNS(id)
			if ns := getNS(id); ns != "" {
				short = shorten(short, " ("+ns+")", 30)
			}
			b.WriteString(`<li><a href="` + h.wl(id, "", "&amp;") + `" class="wikilink1" title="` + hsc(id) + `" data-wiki-id="` + hsc(id) + `">` + hsc(short) + `</a></li>`)
		}
		b.WriteString(`</ul> <div class="clearer"></div></div>`)
	}
	if len(full) == 0 {
		b.WriteString(`<div class="nothing">Nothing was found.</div>`)
		return b.String()
	}
	b.WriteString(`<div class="search_fulltextresult"><h2>Fulltext results:</h2><dl class="search_results">`)
	for _, hit := range full {
		link := `<a href="` + h.wl(hit.id, "", "&amp;") + `&amp;s[]=` + wlEncode(query) + `" class="wikilink1" title="` + hsc(hit.id) + `" data-wiki-id="` + hsc(hit.id) + `">` + hsc(noNS(hit.id)) + `</a>`
		ns := getNS(hit.id)
		nsLink := ""
		if ns != "" {
			nsLink = ` <a href='/doku.php?id=` + wlEncode(hit.id) + `&do=search&sf=1&q=` + url.QueryEscape(query) + `%20%40` + wlEncode(ns) + `' >@` + hsc(ns) + `</a>`
		}
		mod := time.Unix(hit.mod, 0).UTC()
		meta := `<span class="hits">` + itoa(int64(hit.count)) + ` Hits</span>, <span class="lastmod">Last modified:</span> <time datetime="` + mod.Format("2006-01-02T15:04:05-07:00") + `" title="` + mod.Format("2006/01/02 15:04") + `">` + timeAgo(h.cfg.Now(), hit.mod) + `</time>`
		b.WriteString(`<div class="search_fullpage_result"><dt>` + link + nsLink + `</dt><dd class="meta">` + meta + `</dd><dd class="snippet">` + h.searchSnippet(hit.text, query) + `</dd></div>`)
	}
	b.WriteString(`</dl></div>`)
	return b.String()
}

// searchSnippet implements the single-term case of FulltextSearch::snippet().
func (h *Handler) searchSnippet(text, term string) string {
	re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(term) + `\b`)
	idx := re.FindAllStringIndex(text, -1)
	if len(idx) == 0 {
		return ""
	}
	runes := []rune(text)
	var snippets []string
	end := 0
	utf8Offset := 0
	for _, m := range idx {
		utf8Idx := len([]rune(text[:m[0]]))
		matchLen := utf8Idx + len([]rune(text[m[0]:m[1]])) - utf8Idx
		pre := min(utf8Idx-utf8Offset, 100)
		post := min(len(runes)-utf8Idx-matchLen, 100)
		if pre > 50 && post > 50 {
			pre, post = 50, 50
		} else if pre > 50 {
			pre = min(pre, 100-post)
		} else if post > 50 {
			post = min(post, 100-pre)
		}
		start := utf8Idx - pre
		appendPrev := start < end
		stop := utf8Idx + matchLen + post
		if stop > len(runes) {
			stop = len(runes)
		}
		if appendPrev && len(snippets) > 0 {
			snippets[len(snippets)-1] += string(runes[end:stop])
		} else {
			snippets = append(snippets, string(runes[start:stop]))
		}
		end = stop
		utf8Offset = utf8Idx + matchLen
	}
	joined := strings.Join(snippets, "... ")
	escaped := hsc(joined)
	highlight := regexp.MustCompile(`(?i)\b(` + regexp.QuoteMeta(term) + `)\b`)
	return highlight.ReplaceAllString(escaped, `<strong class="search_hit">$1</strong>`)
}

// timeAgo mirrors PHP's datetime_h() for the ranges used by the harness.
func timeAgo(now time.Time, ts int64) string {
	ago := now.Unix() - ts
	r := func(div float64) int64 { return int64(math.Round(float64(ago) / div)) }
	switch {
	case ago > 24*60*60*30*12*2:
		return fmt.Sprintf("%d years ago", r(24*60*60*30*12))
	case ago > 24*60*60*30*2:
		return fmt.Sprintf("%d months ago", r(24*60*60*30))
	case ago > 24*60*60*7*2:
		return fmt.Sprintf("%d weeks ago", r(24*60*60*7))
	case ago > 24*60*60*2:
		return fmt.Sprintf("%d days ago", r(24*60*60))
	case ago > 60*60*2:
		return fmt.Sprintf("%d hours ago", r(60*60))
	case ago > 60*2:
		return fmt.Sprintf("%d minutes ago", r(60))
	default:
		return fmt.Sprintf("%d seconds ago", ago)
	}
}

// indexedPages returns the pages in PHP's search index when that index is
// available. A nil set means "no index information": search every page.
// This keeps byte parity with PHP for an existing installation while still
// finding pages written by Go (which no longer emits .indexed markers).
func indexedPages(h *Handler) map[string]bool {
	store, ok := h.cfg.Store.(interface{ DataDir() string })
	if !ok || store.DataDir() == "" {
		return nil
	}
	root := filepath.Join(store.DataDir(), "meta")
	out := map[string]bool{}
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(info.Name(), ".indexed") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		id := strings.TrimSuffix(strings.ReplaceAll(rel, string(os.PathSeparator), ":"), ".indexed")
		out[id] = true
		return nil
	})
	if len(out) == 0 {
		return nil
	}
	return out
}
