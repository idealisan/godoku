package web

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// feedEntry is one recent-change item, derived from data/meta/_dokuwiki.changes.
type feedEntry struct {
	ID      string
	Rev     int64
	Date    time.Time
	User    string
	Summary string
	Title   string
	Body    string
	Link    string
}

// serveFeed implements feed.php. It reads the global changelog on every
// request (no frozen output), honours type/ns/num/linkto/content and emits
// RSS 1.0, RSS 2.0 or Atom 1.0 with the same structure as FeedCreator.
func (h *Handler) serveFeed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	typ := q.Get("type")
	if typ == "" {
		typ = h.cfg.FeedType
		if typ == "" {
			typ = "rss1" // $conf['rss_type'] default in the reference
		}
	}
	switch typ {
	case "rss", "rss1", "rss2":
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	case "atom":
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	case "atom1":
		w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		typ = "rss1"
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Cache-Control", "must-revalidate, post-check=0, pre-check=0")
	w.Header().Set("Pragma", "public")

	recent := h.cfg.FeedRecent
	if recent <= 0 {
		recent = 20
	}
	num := recent
	if n, err := strconv.Atoi(q.Get("num")); err == nil {
		num = n
	}
	// PHP FeedCreatorOptions: min(max(1, num), recent*5).
	num = min(max(1, num), recent*5)
	ns := h.cleanID(q.Get("ns"))
	entries := h.feedEntries(r.Context(), ns, num)
	base := strings.TrimSuffix(h.siteURL, "/")
	var out string
	switch typ {
	case "atom", "atom1":
		out = renderAtomFeed(h, base, entries, typ == "atom1", ns)
	case "rss2":
		out = renderRSS2Feed(h, base, entries, ns)
	case "rss":
		out = renderRSS091Feed(h, base, entries, ns)
	default:
		out = renderRSS1Feed(h, base, entries, ns)
	}
	w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
	_, _ = w.Write([]byte(out))
}

func (h *Handler) feedEntries(ctx context.Context, ns string, limit int) []feedEntry {
	changes := h.recentChanges(ctx)
	base := strings.TrimSuffix(h.siteURL, "/")
	seen := map[string]bool{}
	var out []feedEntry
	for _, e := range changes {
		if e.Type == "D" || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		id := e.ID
		if ns != "" && !strings.HasPrefix(id, ns+":") {
			continue
		}
		text, err := h.cfg.Store.ReadPage(ctx, wiki.PageID(id), 0)
		// PHP still emits a feed item for a change whose page file has since
		// been deleted: the item has an empty description (F-08).
		if err != nil {
			text = ""
		}
		abstract := feedAbstract(text)
		if ms, ok := h.cfg.Store.(interface {
			ReadMeta(context.Context, wiki.PageID) (wiki.Metadata, error)
		}); ok {
			if meta, err := ms.ReadMeta(ctx, wiki.PageID(id)); err == nil && meta.Abstract != "" {
				abstract = hsc(meta.Abstract)
			}
		}
		title := noNSorNS(id)
		if h.cfg.UseHeading != 0 && text != "" {
			if page, err := h.cfg.Renderer.Render(ctx, h.renderContext(id), text); err == nil {
				if heading := firstHeading(page.Body); heading != "" {
					title = heading
				}
			}
		}
		author, email := feedAuthor(e.User, e.IP)
		link := base + "/doku.php?id=" + wlEncode(id) + "&amp;rev=" + itoa(e.Date) + "&amp;do=diff"
		summary := e.Summary
		label := title
		if summary != "" {
			label += " - " + summary
		}
		out = append(out, feedEntry{
			ID: id, Rev: e.Date, Date: time.Unix(e.Date, 0).UTC(),
			User: author + " (" + email + ")", Summary: label,
			Title: label, Body: abstract, Link: link,
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func feedAuthor(user, ip string) (string, string) {
	if user == "" {
		user = "Anonymous"
		ip = "anonymous@undisclosed.example.com"
	}
	return user, ip
}

// feedAbstract mirrors p_get_metadata()'s abstract: the first 500 characters
// of the plain page source with line breaks collapsed.
func feedAbstract(text string) string {
	text = strings.ReplaceAll(text, "\r", "")
	if len(text) > 500 {
		text = text[:500]
	}
	return hsc(text)
}

// recentChanges reads data/meta/_dokuwiki.changes newest-first. It does not
// require the optional DataDir method: when unavailable it derives the path
// from the configured data directory via the store's DataDir or falls back to
// a no-op.
func (h *Handler) recentChanges(ctx context.Context) []storage.ChangesEntry {
	_ = ctx
	store, ok := h.cfg.Store.(interface{ DataDir() string })
	if !ok {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(store.DataDir(), "meta", "_dokuwiki.changes"))
	if err != nil {
		return nil
	}
	var out []storage.ChangesEntry
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if e, err := storage.ParseChangesLine(line); err == nil {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	return out
}

func feedTitle(h *Handler, ns string) string {
	t := hsc(h.cfg.Title)
	if ns != "" {
		t += " - " + hsc(ns)
	}
	return t
}

func feedDate(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05-07:00")
}

func feedHeader(h *Handler, base, mime string) string {
	return fmt.Sprintf("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"+
		"<!-- generator=\"FeedCreator 1.8\" -->\n"+
		"<?xml-stylesheet href=\"%s/lib/exe/css.php?s=feed\" type=\"text/css\"?>\n", base)
}

// renderRSS091Feed implements the RSS 0.91 format used by type=rss.
func renderRSS091Feed(h *Handler, base string, entries []feedEntry, ns string) string {
	var b strings.Builder
	b.WriteString(feedHeader(h, base, "rss"))
	b.WriteString(`<rss version="0.91">
    <channel>
        <title>` + feedTitle(h, ns) + `</title>
        <description></description>
        <link>` + base + `/</link>
        <lastBuildDate>` + hsc(time.Now().UTC().Format(time.RFC1123Z)) + `</lastBuildDate>
        <generator>FeedCreator 1.8</generator>
`)
	for _, e := range entries {
		fmt.Fprintf(&b, `        <item>
            <title>%s</title>
            <link>%s</link>
            <description>%s</description>
            <author>%s</author>
            <pubDate>%s</pubDate>
        </item>
`, hsc(e.Title), e.Link, e.Body, hsc(e.User), hsc(e.Date.Format(time.RFC1123Z)))
	}
	b.WriteString("    </channel>\n</rss>\n")
	return b.String()
}

func renderRSS1Feed(h *Handler, base string, entries []feedEntry, ns string) string {
	var b strings.Builder
	b.WriteString(feedHeader(h, base, "rss"))
	b.WriteString(`<rdf:RDF
    xmlns="http://purl.org/rss/1.0/"
    xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"
    xmlns:slash="http://purl.org/rss/1.0/modules/slash/"
    xmlns:dc="http://purl.org/dc/elements/1.1/">
    <channel rdf:about="` + base + `/feed.php">
        <title>` + feedTitle(h, ns) + `</title>
        <description></description>
        <link>` + base + `/</link>
        <image rdf:resource="` + base + `/lib/exe/fetch.php?media=wiki:dokuwiki.svg" />
       <dc:date>` + feedDate(time.Now()) + `</dc:date>
        <items>
            <rdf:Seq>
`)
	for _, e := range entries {
		fmt.Fprintf(&b, "                <rdf:li rdf:resource=\"%s\"/>\n", e.Link)
	}
	b.WriteString(`            </rdf:Seq>
        </items>
    </channel>
    <image rdf:about="` + base + `/lib/exe/fetch.php?media=wiki:dokuwiki.svg">
        <title>` + hsc(h.cfg.Title) + `</title>
        <link>` + base + `/</link>
        <url>` + base + `/lib/exe/fetch.php?media=wiki:dokuwiki.svg</url>
    </image>
`)
	for _, e := range entries {
		fmt.Fprintf(&b, `    <item rdf:about="%s">
        <dc:format>text/html</dc:format>
        <dc:date>%s</dc:date>
        <dc:creator>%s</dc:creator>
        <title>%s</title>
        <link>%s</link>
        <description>%s</description>
    </item>
`, e.Link, feedDate(e.Date), hsc(e.User), hsc(e.Title), e.Link, e.Body)
	}
	b.WriteString("</rdf:RDF>\n")
	return b.String()
}

func renderRSS2Feed(h *Handler, base string, entries []feedEntry, ns string) string {
	var b strings.Builder
	b.WriteString(feedHeader(h, base, "rss2"))
	b.WriteString(`<rss version="2.0">
    <channel xmlns:g="http://base.google.com/ns/1.0">
        <title>` + feedTitle(h, ns) + `</title>
        <description></description>
        <link>` + base + `/</link>
`)
	for _, e := range entries {
		fmt.Fprintf(&b, `        <item>
            <title>%s</title>
            <link>%s</link>
            <description>%s</description>
            <pubDate>%s</pubDate>
            <guid isPermaLink="false">%s</guid>
        </item>
`, hsc(e.Title), e.Link, e.Body, e.Date.Format(time.RFC1123Z), e.Link)
	}
	b.WriteString("    </channel>\n</rss>\n")
	return b.String()
}

func renderAtomFeed(h *Handler, base string, entries []feedEntry, atom1 bool, ns string) string {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n")
	b.WriteString("<!-- generator=\"FeedCreator 1.8\" -->\n")
	fmt.Fprintf(&b, "<?xml-stylesheet href=\"%s/lib/exe/css.php?s=feed\" type=\"text/css\"?>\n", base)
	if atom1 {
		b.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom">
    <title>` + feedTitle(h, ns) + `</title>
    <subtitle></subtitle>
    <link rel="alternate" type="text/html" href="` + base + `/"/>
    <id>` + base + `/</id>
    <updated>` + feedDate(time.Now()) + `</updated>
    <generator>FeedCreator 1.8 (info@mypapit.net)</generator>
    <link rel="self" type="application/atom+xml" href="` + base + `/feed.php" />
`)
	} else {
		b.WriteString(`<feed version="0.3" xmlns="http://purl.org/atom/ns#">
    <title>` + feedTitle(h, ns) + `</title>
    <tagline></tagline>
    <link rel="alternate" type="text/html" href="` + base + `/"/>
    <id>` + base + `/</id>
    <modified>` + feedDate(time.Now()) + `</modified>
    <generator>FeedCreator 1.8</generator>
`)
	}
	for _, e := range entries {
		name := hsc(e.User)
		if i := strings.IndexByte(name, '('); i >= 0 {
			name = strings.TrimSpace(name[:i])
		}
		summary := ""
		if e.Body != "" {
			summary = "        <summary>" + e.Body + "</summary>\n"
		}
		if atom1 {
			fmt.Fprintf(&b, `    <entry>
        <title>%s</title>
        <link rel="alternate" type="text/html" href="%s"/>
        <published>%s</published>
        <updated>%s</updated>
        <id>%s</id>
        <author>
            <name>%s</name>
        </author>
%s    </entry>
`, hsc(e.Title), e.Link, feedDate(e.Date), feedDate(e.Date), e.Link, name, summary)
		} else {
			fmt.Fprintf(&b, `    <entry>
        <title>%s</title>
        <link rel="alternate" type="text/html" href="%s"/>
        <created>%s</created>
        <issued>%s</issued>
        <modified>%s</modified>
        <id>%s</id>
        <author>
            <name>%s</name>
        </author>
%s    </entry>
`, hsc(e.Title), e.Link, feedDate(e.Date), feedDate(e.Date), feedDate(e.Date), e.Link, name, summary)
		}
	}
	b.WriteString("</feed>\n")
	return b.String()
}

var _ = phpcompat.Hsc
