package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// phpBodyPrefix mirrors the whitespace that PHP's template emits between the
// "wikipage start" marker and tpl_content() output. It belongs to the action
// body because the Go template writes the marker and body back-to-back.
const phpBodyPrefix = "\n                    "

// htmlFormAction builds the default Form action URL: PHP's Form constructor
// uses wl($ID, $_GET minus id, '&') when no explicit action is given. The
// result is escaped for use in an HTML attribute.
func (h *Handler) htmlFormAction(r *http.Request, id string) string {
	parts := actionParams(r.URL.RawQuery, "id")
	u := h.basePath() + "doku.php?id=" + wlEncode(id)
	if parts != "" {
		u += "&amp;" + parts
	}
	return u
}

// wlParam builds wl($id, 'key=value') with the HTML '&amp;' separator.
func (h *Handler) wlParam(id, key, value string) string {
	return h.basePath() + "doku.php?id=" + wlEncode(id) + "&amp;" + wlEncode(key) + "=" + wlEncode(value)
}

// actionParams returns the raw query string minus the named keys, with values
// encoded the way PHP's buildURLparams() does and separators escaped for HTML.
func actionParams(raw string, drop ...string) string {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return ""
	}
	for _, k := range drop {
		values.Del(k)
	}
	var out []string
	// Preserve the original parameter order; url.Values.Encode() sorts keys.
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		key := pair
		if i := strings.IndexByte(pair, '='); i >= 0 {
			key = pair[:i]
		}
		decoded, err := url.QueryUnescape(key)
		if err != nil {
			decoded = key
		}
		skip := false
		for _, k := range drop {
			if decoded == k {
				skip = true
			}
		}
		if skip {
			continue
		}
		val := values.Get(decoded)
		out = append(out, wlEncode(decoded)+"="+wlEncode(val))
	}
	return strings.Join(out, "&amp;")
}

// requestWithoutQuery returns a shallow request copy whose URL no longer has
// the named query parameters. renderWithBody() derives the quick-search value
// from r.URL.Query().Get("q"), which PHP only fills for the search action.
func requestWithoutQuery(r *http.Request, drop ...string) *http.Request {
	params := actionParams(r.URL.RawQuery, drop...)
	rr := *r
	u := *r.URL
	if params == "" {
		u.RawQuery = ""
	} else {
		// actionParams escapes '&' for HTML; rebuild a raw query string.
		u.RawQuery = strings.ReplaceAll(params, "&amp;", "&")
	}
	rr.URL = &u
	return &rr
}

// renderLocale renders a DokuWiki locale text file the same way PHP's
// p_locale_xhtml() does: through the normal xhtml renderer.
func (h *Handler) renderLocale(ctx context.Context, name string) string {
	data, err := installAsset(h.cfg.AssetsDir, "inc/lang/"+h.cfg.Lang+"/"+name+".txt")
	if err != nil && h.cfg.Lang != "en" {
		data, err = installAsset(h.cfg.AssetsDir, "inc/lang/en/"+name+".txt")
	}
	if err != nil {
		return ""
	}
	page, err := h.cfg.Renderer.Render(ctx, h.renderContext(""), string(data))
	if err != nil {
		return ""
	}
	// PHP's locale cache starts with '<p>' for paragraph-only locale files;
	// the Go renderer prepends a newline in that case.
	if strings.HasPrefix(page.Body, "\n<p>") {
		return strings.TrimPrefix(page.Body, "\n")
	}
	return page.Body
}

// contextBackground returns a context suitable for renderer calls made while
// preparing action bodies.
func contextBackground() context.Context { return context.Background() }

// formText mirrors PHP's formText(): CRLF line endings and HTML escaping.
func formText(s string) string {
	s = strings.ReplaceAll(s, "\n", "\r\n")
	return hsc(s)
}

// revisionLabel renders PHP's RevisionInfo::showRevisionTitle() plus
// showCurrentIndicator() for a page revision.
func (h *Handler) revisionLabel(e storage.ChangesEntry, current bool) string {
	var b strings.Builder
	b.WriteString(`<bdi><a class="wikilink1" href="` + h.wl(e.ID, "", "&amp;") + `">`)
	b.WriteString(hsc(e.ID) + " [" + dformat(e.Date) + "]</a></bdi>")
	if current {
		b.WriteString(" (current)")
	}
	return b.String()
}

// dformat mirrors PHP's dformat() default format: YYYY/MM/DD HH:MM in UTC.
func dformat(ts int64) string {
	return time.Unix(ts, 0).UTC().Format("2006/01/02 15:04")
}

// revisionSummary renders the summary + editor part of a revision header.
func revisionSummary(e storage.ChangesEntry) string {
	var parts []string
	if e.Summary != "" {
		parts = append(parts, `<span class="sum"> – `+hsc(e.Summary)+`</span>`)
	}
	user := e.User
	if user == "" {
		user = e.IP
	}
	if user != "" {
		parts = append(parts, `<span class="user"><bdo dir="ltr">`+hsc(user)+`</bdo></span>`)
	}
	return strings.Join(parts, " ")
}

// phpSelect renders a PHP Form dropdown element with the given options and
// selected value, including the newlines emitted by InputElement::toHTML().
func phpSelect(name, label string, opts [][2]string, selected string, disabled bool, extraClass string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<label class="quickselect">
<span>%s</span>
<select name="%s" class="quickselect%s">`, hsc(label), name, extraClass)
	for _, o := range opts {
		value, text := o[0], o[1]
		attr := ""
		if value == selected {
			attr = ` selected="selected"`
			if disabled {
				attr += ` disabled="disabled"`
			}
		}
		fmt.Fprintf(&b, `<option%s value="%s" >%s</option>`, attr, hsc(value), text)
	}
	b.WriteString(`</select>
</label>`)
	return b.String()
}

func pageIDExists(h *Handler, id string) bool {
	ok, err := h.cfg.Store.PageExists(contextBackground(), wiki.PageID(id), 0)
	return err == nil && ok
}

func parseIntDefault(s string, def int64) int64 {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	return def
}
