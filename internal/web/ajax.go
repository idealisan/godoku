package web

import (
	"net/http"
	"sort"
	"strings"

	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/storage"
)

// serveAjax implements lib/exe/ajax.php. PHP always sends text/html by
// default, returns 404 when no 'call' was given, and answers unknown calls
// with a plain-text error line.
func (h *Handler) serveAjax(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.handlerError(w, r, err)
		return
	}
	call := r.Form.Get("call")
	if call == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// PHP's Clean::stripspecials() removes control characters and Unicode
	// format characters from the call name.
	call = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, call)

	switch call {
	case "suggestions":
		h.ajaxSuggestions(w, r)
	case "qsearch":
		h.ajaxQsearch(w, r)
	case "lock":
		h.ajaxLock(w, r)
	case "draftdel":
		// PHP deletes the draft only when a matching, writable draft exists;
		// with no draft storage exposed by the store this is a no-op 200.
	default:
		_, _ = w.Write([]byte("AJAX call '" + hsc(call) + "' unknown!\n"))
	}
}

// ajaxSuggestions mirrors Ajax::callSuggestions(): cleanID of the query,
// page-name lookup, 15 results, noNS, unique and sorted, wrapped in the
// OpenSearch suggestions array.
func (h *Handler) ajaxSuggestions(w http.ResponseWriter, r *http.Request) {
	query := r.Form.Get("q")
	if query == "" {
		return
	}
	query = storage.CleanIDWithConfig(query, h.cfg.IDConfig)
	if query == "" {
		return
	}
	var hits []string
	if pages, err := h.cfg.Store.ListPages(r.Context(), ""); err == nil {
		for _, p := range pages {
			id := string(p)
			if id != query && strings.HasPrefix(id, query) {
				hits = append(hits, noNS(id))
			}
		}
	}
	if len(hits) == 0 {
		return
	}
	sort.Strings(hits)
	seen := map[string]bool{}
	unique := hits[:0]
	for _, hit := range hits {
		if !seen[hit] {
			seen[hit] = true
			unique = append(unique, hit)
		}
	}
	if len(unique) > 15 {
		unique = unique[:15]
	}
	w.Header().Set("Content-Type", "application/x-suggestions+json")
	values := []any{query, unique, []string{}, []string{}}
	var b strings.Builder
	b.WriteByte('[')
	for i, v := range values {
		if i > 0 {
			b.WriteByte(',')
		}
		encoded, _ := encodePHPJSON(v)
		b.Write(encoded)
	}
	b.WriteByte(']')
	_, _ = w.Write([]byte(b.String()))
}

func encodePHPJSON(v any) ([]byte, error) {
	switch x := v.(type) {
	case string:
		return phpcompat.EncodeJSON(x)
	case []string:
		var b strings.Builder
		b.WriteByte('[')
		for i, s := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			e, err := phpcompat.EncodeJSON(s)
			if err != nil {
				return nil, err
			}
			b.Write(e)
		}
		b.WriteByte(']')
		return []byte(b.String()), nil
	}
	return []byte("null"), nil
}

// ajaxQsearch mirrors Ajax::callQsearch() closely enough for the quick-hit
// markup: a bold heading and a list of wiki links (no heading titles when
// useheading is off).
func (h *Handler) ajaxQsearch(w http.ResponseWriter, r *http.Request) {
	query := r.Form.Get("q")
	if query == "" {
		return
	}
	var hits []string
	if pages, err := h.cfg.Store.ListPages(r.Context(), ""); err == nil {
		for _, p := range pages {
			id := string(p)
			if strings.Contains(strings.ToLower(id), strings.ToLower(query)) {
				hits = append(hits, id)
			}
		}
	}
	if len(hits) == 0 {
		return
	}
	sort.Strings(hits)
	lang := loadInstallLang(h.cfg.AssetsDir, h.cfg.Lang)
	var b strings.Builder
	b.WriteString("<strong>" + lang["quickhits"] + "</strong><ul>")
	for i, id := range hits {
		if i >= 51 {
			b.WriteString("<li>...</li>")
			break
		}
		name := noNS(id)
		if ns := getNS(id); ns != "" {
			name += " (" + ns + ")"
		}
		b.WriteString("<li><a href=\"" + h.wl(id, "", "&amp;") + "\" class=\"wikilink1\" title=\"" + hsc(id) + "\">" + hsc(name) + "</a></li>")
	}
	b.WriteString("</ul>")
	_, _ = w.Write([]byte(b.String()))
}

// ajaxLock implements the JSON response of Ajax::callLock() for the common
// anonymous/invalid-token cases. Writable locks are handled by the edit
// action; here we only need the documented response shape.
func (h *Handler) ajaxLock(w http.ResponseWriter, r *http.Request) {
	id := storage.CleanIDWithConfig(r.Form.Get("id"), h.cfg.IDConfig)
	if id == "" {
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if p := h.requestPrincipal(r); p.User != "" && h.securityToken(r) != r.Form.Get("sectok") {
		_, _ = w.Write([]byte(`{"errors":["Security token did not match. Please reload the page and try again."],"lock":"0","draft":""}`))
		return
	}
	_, _ = w.Write([]byte(`{"errors":[],"lock":"0","draft":""}`))
}
