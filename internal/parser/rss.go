package parser

import (
	"encoding/xml"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// rssParams mirrors inc/Parsing/ParserMode/Rss.php.
type rssParams struct {
	Max     int
	Reverse bool
	Author  bool
	Date    bool
	Details bool
	Nosort  bool
	Refresh int
}

// parseRSSParams parses the parameter string after the feed URL exactly like
// PHP's Rss::handle(). Returns the URL and the parsed params.
func parseRSSParams(raw string) (string, rssParams) {
	raw = strings.TrimPrefix(raw, "")
	link, params, _ := strings.Cut(raw, " ")
	p := rssParams{Max: 8, Refresh: 14400}
	if m := reRSSMax.FindStringSubmatch(params); m != nil {
		p.Max, _ = strconv.Atoi(m[1])
	}
	if reRSSRev.MatchString(params) {
		p.Reverse = true
	}
	if reRSSAuthor.MatchString(params) {
		p.Author = true
	}
	if reRSSDate.MatchString(params) {
		p.Date = true
	}
	if reRSSDetail.MatchString(params) {
		p.Details = true
	}
	if reRSSNosort.MatchString(params) {
		p.Nosort = true
	}
	if m := reRSSPeriod.FindStringSubmatch(params); m != nil {
		n, _ := strconv.Atoi(m[1])
		factor := map[string]int{"d": 86400, "h": 3600, "m": 60}[m[2]]
		refresh := n * factor
		if refresh < 600 {
			refresh = 600
		}
		p.Refresh = refresh
	}
	return link, p
}

// rssArg extracts rssParams from an instruction argument.
func rssArg(v any) rssParams {
	if p, ok := v.(rssParams); ok {
		return p
	}
	return rssParams{Max: 8, Refresh: 14400}
}

var (
	reRSSLine   = regexp.MustCompile(`\{\{rss>[^}]+\}\}`)
	reRSSMax    = regexp.MustCompile(`\b(\d+)\b`)
	reRSSRev    = regexp.MustCompile(`rev`)
	reRSSAuthor = regexp.MustCompile(`\b(by|author)`)
	reRSSDate   = regexp.MustCompile(`\b(date)\b`)
	reRSSDetail = regexp.MustCompile(`\b(desc|detail)`)
	reRSSNosort = regexp.MustCompile(`\b(nosort)\b`)
	reRSSPeriod = regexp.MustCompile(`\b(\d+)([dhm])\b`)
)

// feedItem is a normalized feed item.
type feedItem struct {
	Title  string
	Link   string
	Author string
	Date   time.Time
	Desc   string
}

// rssFailedLabels mirrors $lang['rssfailed'] from inc/lang/<lang>/lang.php.
// Unknown languages fall back to English, matching DokuWiki's language loader.
// These are the languages the parser already pins labels for (see tocLabels).
var rssFailedLabels = map[string]string{
	"en": "An error occurred while fetching this feed: ",
	"de": "Es ist ein Fehler beim Laden des Feeds aufgetreten: ", "de-informal": "Es ist ein Fehler beim Laden des Feeds aufgetreten: ",
	"fr": "Une erreur s'est produite en récupérant ce flux : ",
	"zh": "获取该 RSS 信息时产生错误：", "zh-tw": "擷取 RSS 饋送檔時發生錯誤：", "ja": "フィードの取得中にエラーが発生しました：",
	"es": "Se ha producido un error mientras se leían los datos de este feed: ",
	"ru": "Произошла ошибка при получении новостной ленты: ", "it": "Si è verificato un errore cercando questo feed: ",
	"nl": "Er is een fout opgetreden bij het ophalen van de feed: ", "pl": "Wystąpił błąd przy pobieraniu tych danych: ",
	"pt": "Erro ao buscar informação deste feed:", "pt-br": "Ocorreu um erro durante a atualização dessa fonte: ",
	"cs": "Nastala chyba při vytváření tohoto RSS: ", "da": "Der opstod en fejl ved hentning af dette feed: ",
	"sv": "Ett fel uppstod när detta RSS-flöde skulle hämtas: ", "no": "En feil oppstod da denne kilden skulle hentes:",
	"fi": "Virhe tapahtui noudettaessa tätä syötettä: ", "ko": "이 피드를 가져오는 동안 오류가 발생했습니다:",
}

func rssFailedLabel(lang string) string {
	if label, ok := rssFailedLabels[lang]; ok && label != "" {
		return label
	}
	return rssFailedLabels["en"]
}

// rss renders a feed exactly like inc/parser/xhtml.php::rss().
func (r *xhtmlRenderer) rss(url string, p rssParams) {
	r.doc.WriteString(`<ul class="rss">`)
	items, err := r.fetchFeed(url)
	// PHP only shows the error branch when $feed->init() failed. A feed
	// that parses successfully but has zero items renders an empty <ul>.
	if err != nil {
		// PHP's error branch: <em>$lang['rssfailed']</em> + externallink.
		r.doc.WriteString(`<li><div class="li"><em>` + hsc(rssFailedLabel(r.cfg.Lang)) + `</em>`)
		r.doc.WriteString(r.externalLink(url, nil))
		r.doc.WriteString(`</div></li></ul>`)
		return
	}
	if !p.Nosort {
		// SimplePie sorts by date descending by default (newest first).
		sort.SliceStable(items, func(i, j int) bool { return items[i].Date.After(items[j].Date) })
	}
	start, end, step := 0, len(items), 1
	if p.Reverse {
		start = len(items) - 1
		end = start - p.Max
		if end < -1 {
			end = -1
		}
		step = -1
	} else {
		end = len(items)
		if p.Max > 0 && p.Max < end {
			end = p.Max
		}
	}
	for x := start; x != end; x += step {
		if x < 0 || x >= len(items) {
			continue
		}
		it := items[x]
		r.doc.WriteString(`<li><div class="li">`)
		title := phpHTMLDecode(it.Title)
		if it.Link != "" {
			r.doc.WriteString(r.externalLink(it.Link, title))
		} else {
			r.doc.WriteString(" " + hsc(it.Title))
		}
		if p.Author && it.Author != "" {
			r.doc.WriteString(" by " + hsc(it.Author))
		}
		if p.Date && !it.Date.IsZero() {
			r.doc.WriteString(" (" + phpStrftime("%Y/%m/%d %H:%M", it.Date) + ")")
		}
		if p.Details {
			desc := phpHTMLDecode(stripTags(it.Desc))
			r.doc.WriteString(`<div class="detail">` + hsc(desc) + `</div>`)
		}
		r.doc.WriteString(`</div></li>`)
	}
	r.doc.WriteString(`</ul>`)
}

// fetchFeed fetches url and parses RSS 1.0/RDF, RSS 2.0 or Atom.
func (r *xhtmlRenderer) fetchFeed(url string) ([]feedItem, error) {
	var data []byte
	if r.cfg.FeedFetch != nil {
		var err error
		data, err = r.cfg.FeedFetch(url)
		if err != nil {
			return nil, err
		}
	} else {
		client := &http.Client{Timeout: 15 * time.Second}
		resp, err := client.Get(url)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, errBadFeed
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return nil, err
		}
	}
	return parseFeed(data), nil
}

type errType string

func (e errType) Error() string { return string(e) }

const errBadFeed = errType("rss: bad feed response")

// parseFeed handles the three common feed formats via encoding/xml:
//   - RSS 2.0: <rss><channel><item>
//   - RSS 1.0 / RDF: <rdf:RDF><item> (root-level items)
//   - Atom 1.0: <feed><entry>
//
// encoding/xml matches by local name, and paths must include every parent
// element: a bare `xml:"item"` only sees root-level (<rdf:RDF>) items, not
// RSS 2.0's <channel><item>. A MIME-style type is not available here, so we
// try each shape and return the first one that yields items.
func parseFeed(data []byte) []feedItem {
	type rssItem struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		Description string `xml:"description"`
		Creator     string `xml:"creator"`
		Author      string `xml:"author"`
		PubDate     string `xml:"pubDate"`
		Date        string `xml:"date"`
	}
	normalize := func(it rssItem) feedItem {
		author := it.Creator
		if author == "" {
			author = it.Author
		}
		date := it.Date
		if date == "" {
			date = it.PubDate
		}
		return feedItem{
			Title:  strings.TrimSpace(it.Title),
			Link:   strings.TrimSpace(it.Link),
			Author: strings.TrimSpace(author),
			Date:   parseFeedDate(date),
			Desc:   it.Description,
		}
	}

	// RSS 2.0: <rss><channel><item>. Also covers an unqualified <channel><item>
	// document (some feeds omit the <rss> root).
	var rss2 struct {
		Items []rssItem `xml:"channel>item"`
	}
	if xml.Unmarshal(data, &rss2) == nil {
		out := make([]feedItem, 0, len(rss2.Items))
		for _, it := range rss2.Items {
			out = append(out, normalize(it))
		}
		if len(out) > 0 {
			return out
		}
	}

	// RSS 1.0 / RDF: items are siblings of <channel> under <rdf:RDF>.
	var rdf struct {
		Items []rssItem `xml:"item"`
	}
	if xml.Unmarshal(data, &rdf) == nil {
		out := make([]feedItem, 0, len(rdf.Items))
		for _, it := range rdf.Items {
			out = append(out, normalize(it))
		}
		if len(out) > 0 {
			return out
		}
	}

	// Atom 1.0: <feed><entry>.
	var atom struct {
		Entries []struct {
			Title string `xml:"title"`
			Link  struct {
				Href string `xml:"href,attr"`
			} `xml:"link"`
			Author struct {
				Name  string `xml:"name"`
				Email string `xml:"email"`
			} `xml:"author"`
			Updated   string `xml:"updated"`
			Published string `xml:"published"`
			Summary   string `xml:"summary"`
			Content   string `xml:"content"`
		} `xml:"entry"`
	}
	if xml.Unmarshal(data, &atom) == nil && len(atom.Entries) > 0 {
		out := make([]feedItem, 0, len(atom.Entries))
		for _, e := range atom.Entries {
			date := e.Updated
			if date == "" {
				date = e.Published
			}
			author := e.Author.Name
			if author == "" {
				author = e.Author.Email
			}
			desc := e.Summary
			if desc == "" {
				desc = e.Content
			}
			out = append(out, feedItem{
				Title:  strings.TrimSpace(e.Title),
				Link:   e.Link.Href,
				Author: author,
				Date:   parseFeedDate(date),
				Desc:   desc,
			})
		}
		return out
	}
	return nil
}

var feedDateLayouts = []string{
	time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700",
	"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05Z", "2006-01-02 15:04:05",
}

func parseFeedDate(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range feedDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// phpStrftime implements the subset of PHP strftime() used by DokuWiki's
// dformat (%Y/%m/%d %H:%M) with local time semantics.
func phpStrftime(format string, t time.Time) string {
	repl := [][2]string{
		{"%Y", "2006"}, {"%m", "01"}, {"%d", "02"}, {"%H", "15"},
		{"%i", "04"}, {"%M", "04"}, {"%S", "05"}, {"%a", "Mon"},
		{"%A", "Monday"}, {"%b", "Jan"}, {"%B", "January"}, {"%e", "_2"},
	}
	for _, r := range repl {
		format = strings.ReplaceAll(format, r[0], r[1])
	}
	return t.Format(format)
}

var entityRE = regexp.MustCompile(`&(#x[0-9a-fA-F]+|#\d+|[a-zA-Z]+);`)

func phpHTMLDecode(s string) string {
	return entityRE.ReplaceAllStringFunc(s, func(m string) string {
		inner := m[1 : len(m)-1]
		switch inner {
		case "amp":
			return "&"
		case "lt":
			return "<"
		case "gt":
			return ">"
		case "quot":
			return `"`
		case "apos", "#039", "#39":
			return "'"
		case "nbsp":
			return " "
		}
		if strings.HasPrefix(inner, "#x") {
			if n, err := strconv.ParseUint(inner[2:], 16, 32); err == nil {
				return string(rune(n))
			}
		} else if strings.HasPrefix(inner, "#") {
			if n, err := strconv.ParseUint(inner[1:], 10, 32); err == nil {
				return string(rune(n))
			}
		}
		return m
	})
}

var tagStripRE = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return tagStripRE.ReplaceAllString(s, "") }
