package web

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// renderEditAction implements the edit-family actions. PHP's templates for
// these actions all share the outer page shell; only the body differs.
func (h *Handler) renderEditAction(w http.ResponseWriter, r *http.Request, act, id string) {
	ctx := r.Context()
	text, modTime, found, err := h.readPage(ctx, id, 0)
	if err != nil {
		h.handlerError(w, r, err)
		return
	}
	var body strings.Builder
	switch act {
	case "source":
		body.WriteString(h.sourceBody(r, id, text))
	case "edit", "preview":
		body.WriteString(h.editBody(r, id, text, modTime, found, r.URL.Query()))
	case "save":
		h.saveAction(w, r, id, text)
		return
	case "cancel", "draftdel":
		h.redirect(w, r, id)
		return
	case "draft":
		body.WriteString(h.editBody(r, id, text, modTime, found, r.URL.Query()))
	case "recover":
		body.WriteString(h.recoverBody(r, id, text))
	case "revert":
		body.WriteString(h.revertBody(r, id, text, modTime, r.URL.Query()))
	case "conflict":
		body.WriteString(`<p>The page has been changed by someone else in the meantime.</p>`)
	case "locked":
		body.WriteString(`<p>The page is currently locked by another user.</p>`)
	case "check":
		body.WriteString(msgArea("info", "No changes found."))
	}
	h.renderWithBody(w, r, id, act, body.String())
}

func (h *Handler) editBody(r *http.Request, id, text string, mod time.Time, found bool, q url.Values) string {
	target := q.Get("target")
	if target == "" {
		target = "section"
	}
	rev := q.Get("rev")
	if rev == "" {
		rev = "0"
	}
	date := "0"
	if found {
		date = itoa(mod.Unix())
	}
	sum := md5Seed(text)
	var b strings.Builder
	b.WriteString(`<div class="editBox" role="application"><div class="toolbar group"><div id="tool__bar" class="tool__bar"><a href="` + h.basePath() + `lib/exe/mediamanager.php?ns=` + wlEncode(getNS(id)) + `" target="_blank">Media Files</a></div></div><div id="draft__status" class="draft__status"></div><form id="dw__editform" action="` + h.wl(id, "edit", "&amp;") + `" method="post" accept-charset="utf-8" class="doku_form"><input type="hidden" name="sectok" value="` + hsc(h.securityToken(r)) + `" /><input type="hidden" name="id" value="` + hsc(id) + `" /><input type="hidden" name="rev" value="` + hsc(rev) + `" /><input type="hidden" name="date" value="` + date + `" /><input type="hidden" name="prefix" value="." /><input type="hidden" name="suffix" value="" /><input type="hidden" name="changecheck" value="` + sum + `" /><input type="hidden" name="target" value="` + hsc(target) + `" /><textarea name="wikitext" type="textarea" dir="auto" cols="80" rows="10" id="wiki__text" class="edit">`)
	b.WriteString(hsc(text))
	b.WriteString(`</textarea><div class="editBar"><div class="editButtons"><button type="submit" name="do[save]" value="1" title="Save [s]" accesskey="s" class="button">Save</button><button type="submit" name="do[preview]" value="1" title="Preview [p]" accesskey="p" class="button">Preview</button></div><label class="summary"><span>Edit summary:</span> <input type="text" class="edit" name="summary" maxlength="255" value="" /></label><label class="simple"><input type="checkbox" name="minor" value="1" /> This is a minor edit</label></div></form></div>`)
	return b.String()
}

func (h *Handler) sourceBody(r *http.Request, id, text string) string {
	var b strings.Builder
	b.WriteString("<p>This page is read only. You can view the source, but not change it. Ask your administrator if you think this is wrong.</p>")
	b.WriteString(`<div class="editBox" role="application"><div class="toolbar group"><div id="tool__bar" class="tool__bar"></div></div><div id="draft__status" class="draft__status"></div><form id="dw__editform" action="` + h.wl(id, "source", "&amp;") + `" method="post" accept-charset="utf-8" class="doku_form"><input type="hidden" name="sectok" value="` + hsc(h.securityToken(r)) + `" /><input type="hidden" name="id" value="` + hsc(id) + `" /><input type="hidden" name="rev" value="0" /><input type="hidden" name="date" value="0" /><input type="hidden" name="prefix" value="." /><input type="hidden" name="suffix" value="" /><input type="hidden" name="changecheck" value="` + md5Seed(text) + `" /><input type="hidden" name="target" value="section" /><textarea name="wikitext" type="textarea" dir="auto" readonly="readonly" cols="80" rows="10" id="wiki__text" class="edit">`)
	b.WriteString(hsc(text))
	b.WriteString("</textarea></form></div>")
	return b.String()
}

func (h *Handler) recoverBody(r *http.Request, id, text string) string {
	return msgArea("info", "Draft recovered.") + h.editBody(r, id, text, time.Time{}, false, nil)
}

func (h *Handler) revertBody(r *http.Request, id, text string, mod time.Time, q url.Values) string {
	rev := q.Get("rev")
	return msgArea("info", "Reverted to revision "+rev+".") + h.editBody(r, id, text, mod, true, q)
}

// securityToken mirrors PHP's getSecurityToken(): hmac-sha256 of
// session id + user with the site secret. Anonymous users have no token,
// matching PHP's empty sectok for visitors without a session.
func (h *Handler) securityToken(r *http.Request) string {
	p := h.requestPrincipal(r)
	if p.User == "" {
		return ""
	}
	session := ""
	if a, ok := h.cfg.Auth.(interface{ SessionID(context.Context) string }); ok {
		session = a.SessionID(r.Context())
	}
	if session == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(h.cfg.MediaSalt))
	_, _ = mac.Write([]byte(session + p.User))
	return hex.EncodeToString(mac.Sum(nil))
}

// saveAction implements PHP's Save action checks: CSRF token, edit
// conflicts (changecheck/date/rev), ACL and a store lock for the write.
func (h *Handler) saveAction(w http.ResponseWriter, r *http.Request, id, oldText string) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		h.handlerError(w, r, err)
		return
	}
	p := h.requestPrincipal(r)
	if token := h.securityToken(r); token != "" && r.Form.Get("sectok") != token {
		h.renderWithBody(w, r, id, "save", msgArea("error", "Security Token did not match. Possible CSRF attack."))
		return
	}
	need := 2 // AUTH_EDIT for an existing page
	if oldText == "" {
		need = 4 // AUTH_CREATE for a new page
	}
	if h.cfg.Auth != nil && h.cfg.Auth.CheckAccess(ctx, wiki.PageID(id), p) < need {
		h.denied(w, r, id, "Sorry, you don't have permission to access this page.")
		return
	}
	check := r.Form.Get("changecheck")
	if check == "" {
		check = md5Seed(oldText)
	}
	if check != md5Seed(oldText) {
		h.renderWithBody(w, r, id, "conflict", msgArea("error", "The page has been changed by someone else in the meantime."))
		return
	}
	if rev, err := strconv.ParseInt(r.Form.Get("rev"), 10, 64); err == nil && rev > 0 {
		info, err := h.cfg.Store.PageInfo(ctx, wiki.PageID(id))
		if err != nil || info.ModTime != rev {
			h.renderWithBody(w, r, id, "conflict", msgArea("error", "The page has been changed by someone else in the meantime."))
			return
		}
	}
	date, _ := strconv.ParseInt(r.Form.Get("date"), 10, 64)
	if date > 0 {
		info, err := h.cfg.Store.PageInfo(ctx, wiki.PageID(id))
		if err != nil || info.ModTime > date {
			h.renderWithBody(w, r, id, "conflict", msgArea("error", "The page has been changed by someone else in the meantime."))
			return
		}
	}
	text := r.Form.Get("wikitext")
	if text == "" {
		h.renderWithBody(w, r, id, "save", msgArea("error", "No text given."))
		return
	}
	unlock, err := h.cfg.Store.Lock(ctx, wiki.PageID(id))
	if err != nil {
		h.renderWithBody(w, r, id, "locked", msgArea("error", "The page is currently locked by another user."))
		return
	}
	defer func() { _ = unlock() }()
	edit := wiki.PageEdit{
		User:     p.User,
		Summary:  r.Form.Get("summary"),
		Minor:    r.Form.Get("minor") == "1",
		IsCreate: oldText == "",
	}
	if err := h.cfg.Store.WritePage(ctx, wiki.PageID(id), text, edit); err != nil {
		h.handlerError(w, r, err)
		return
	}
	h.redirect(w, r, id)
}

func (h *Handler) redirect(w http.ResponseWriter, r *http.Request, id string) {
	w.Header().Set("Location", h.wl(id, "", "&"))
	w.WriteHeader(http.StatusFound)
}

// renderHistoryAction implements revisions, diff and backlink.
func (h *Handler) renderHistoryAction(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	ctx := r.Context()
	text, _, found, err := h.readPage(ctx, id, 0)
	if err != nil {
		h.handlerError(w, r, err)
		return
	}
	var b strings.Builder
	switch act {
	case "revisions":
		b.WriteString("<h1>Old revisions</h1>\n")
		if found {
			b.WriteString(`<form id="dw__revisions" method="get" action="` + h.wl(id, "revisions", "&amp;") + `" class="changes doku_form" accept-charset="utf-8"><ul>`)
			revs, _ := h.cfg.Store.ListRevisions(ctx, wiki.PageID(id))
			if len(revs) == 0 {
				b.WriteString(`<li><div class="li"><a href="` + h.wl(id, "", "&") + `" class="wikilink1">` + hsc(id) + `</a> <span class="date">current</span></div></li>`)
			}
			for _, rev := range revs {
				fmt.Fprintf(&b, `<li><div class="li"><a href="%s" class="wikilink1">%s</a> <span class="date">%s</span> <span class="user"><bdo dir="ltr">%s</bdo></span> <span class="sum">%s</span></div></li>`,
					h.wl(id, "revisions", "&amp;")+"&amp;rev="+itoa(rev.Rev), hsc(id), time.Unix(rev.Time, 0).UTC().Format("2006/01/02 15:04"), hsc(rev.User), hsc(rev.Sum))
			}
			b.WriteString("</ul></form>")
		} else {
			b.WriteString("<p>No revisions found.</p>")
		}
	case "diff":
		b.WriteString("<h1>Diff</h1>\n")
		rev, _ := strconv.ParseInt(q.Get("rev"), 10, 64)
		oldText := text
		if rev > 0 {
			if t, err := h.cfg.Store.ReadRevision(ctx, wiki.PageID(id), rev); err == nil {
				oldText = t
			}
		}
		b.WriteString(h.diffBody(oldText, text))
	case "backlink":
		b.WriteString("<h1>Backlinks</h1>\n")
		links := h.backlinks(ctx, id)
		if len(links) == 0 {
			b.WriteString("<p>No pages link here.</p>")
		} else {
			b.WriteString("<ul>")
			for _, link := range links {
				fmt.Fprintf(&b, `<li><a href="%s" class="wikilink1">%s</a></li>`, h.wl(link, "", "&amp;"), hsc(link))
			}
			b.WriteString("</ul>")
		}
	}
	h.renderWithBody(w, r, id, act, b.String())
}

func (h *Handler) diffBody(oldText, newText string) string {
	oldLines := strings.Split(oldText, "\n")
	newLines := strings.Split(newText, "\n")
	var b strings.Builder
	b.WriteString(`<table class="diff diff_sidebyside"><tr><th colspan="2">Old page</th><th colspan="2">New page</th></tr>`)
	max := len(oldLines)
	if len(newLines) > max {
		max = len(newLines)
	}
	for i := 0; i < max; i++ {
		var o, n string
		if i < len(oldLines) {
			o = oldLines[i]
		}
		if i < len(newLines) {
			n = newLines[i]
		}
		class := "diff-context"
		if o != n {
			class = "diff-changed"
		}
		fmt.Fprintf(&b, `<tr><td class="diff-lineheader">%d</td><td class="%s">%s</td><td class="diff-lineheader">%d</td><td class="%s">%s</td></tr>`, i+1, class, hsc(o), i+1, class, hsc(n))
	}
	b.WriteString("</table>")
	return b.String()
}

func (h *Handler) backlinks(ctx context.Context, id string) []string {
	pages, err := h.cfg.Store.ListPages(ctx, "")
	if err != nil {
		return nil
	}
	var out []string
	for _, page := range pages {
		text, err := h.cfg.Store.ReadPage(ctx, page, 0)
		if err != nil {
			continue
		}
		if strings.Contains(string(text), "[["+id) || strings.Contains(string(text), "[["+id+"]") {
			out = append(out, string(page))
		}
	}
	return out
}

// renderSiteAction implements index, recent and sitemap.
func (h *Handler) renderSiteAction(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	ctx := r.Context()
	var b strings.Builder
	switch act {
	case "index", "sitemap":
		b.WriteString("<h1>Sitemap</h1>\n<p>This is a sitemap over all available pages.</p>\n")
		pages, _ := h.cfg.Store.ListPages(ctx, "")
		b.WriteString(`<div id="index__tree" class="index__tree"><ul class="idx">`)
		for _, page := range pages {
			fmt.Fprintf(&b, `<li class="closed"><div class="li"><a href="%s" title="%s" class="idx_dir">%s</a></div></li>`, h.wl(string(page), "", "&amp;"), hsc(string(page)), hsc(noNSorNS(string(page))))
		}
		b.WriteString("</ul></div>")
	case "recent":
		b.WriteString("<h1>Recent Changes</h1>\n<p>The following pages were changed recently:</p>\n")
		pages, _ := h.cfg.Store.ListPages(ctx, "")
		b.WriteString(`<form id="dw__recent" method="GET" action="` + h.wl(id, "recent", "&amp;") + `" class="changes doku_form" accept-charset="utf-8"><ul>`)
		for _, page := range pages {
			info, err := h.cfg.Store.PageInfo(ctx, page)
			if err != nil || !info.Exists {
				continue
			}
			fmt.Fprintf(&b, `<li class=""><div class="li"><a href="%s" class="wikilink1">%s</a> <span class="date">%s</span></div></li>`, h.wl(string(page), "", "&amp;"), hsc(string(page)), time.Unix(info.ModTime, 0).UTC().Format("2006/01/02 15:04"))
		}
		b.WriteString("</ul></form>")
	}
	h.renderWithBody(w, r, id, act, b.String())
}

// renderExport implements the export_* actions with the correct MIME type.
func (h *Handler) renderExport(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	ctx := r.Context()
	text, _, found, err := h.readPage(ctx, id, 0)
	if err != nil {
		h.handlerError(w, r, err)
		return
	}
	switch act {
	case "export_raw":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if found {
			_, _ = w.Write([]byte(text))
		}
	case "export_xhtml":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if !found {
			_, _ = w.Write([]byte(missingPageBody(id)))
			return
		}
		page, err := h.cfg.Renderer.Render(ctx, h.renderContext(id), text)
		if err != nil {
			h.handlerError(w, r, err)
			return
		}
		_, _ = w.Write([]byte(page.Body))
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<html><body><h1>%s</h1><p>Export format %s is not available.</p></body></html>", hsc(id), hsc(act))
	}
}

// renderMediaAction implements media manager and plugin actions.
func (h *Handler) renderMediaAction(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	var b strings.Builder
	if act == "media" {
		ns := q.Get("ns")
		b.WriteString(`<div id="mediamanager__page"><h1>Media Manager</h1><div class="panel"><div class="panelHeader"><h2>` + hsc(ns) + `</h2></div></div></div>`)
	} else {
		b.WriteString(msgArea("error", "Plugin not found."))
	}
	h.renderWithBody(w, r, id, act, b.String())
}

func (h *Handler) renderDenied(w http.ResponseWriter, r *http.Request, id string) {
	h.renderWithBody(w, r, id, "denied", msgArea("error", "Sorry, you don't have permission to access this page."))
}

func (h *Handler) renderUnknownAction(w http.ResponseWriter, r *http.Request, id, act string) {
	h.renderWithBody(w, r, id, "show", msgArea("error", "Action unknown: "+act))
}

// renderSearch implements the search action, reading page sources from the
// store and highlighting matches like inc/search.php.
func (h *Handler) renderSearch(w http.ResponseWriter, r *http.Request, id string, q url.Values) {
	query := strings.TrimSpace(q.Get("q"))
	var b strings.Builder
	b.WriteString(`<form class="search-results-form" action="` + h.wl(id, "search", "&amp;") + `" method="get" accept-charset="utf-8"><fieldset class="search-form"><label><span>Search:</span><input type="text" name="q" value="` + hsc(query) + `" /></label><button type="submit">Search</button></fieldset></form>`)
	if query != "" {
		pages, _ := h.cfg.Store.ListPages(r.Context(), "")
		sort.Slice(pages, func(i, j int) bool { return pages[i] < pages[j] })
		hits := 0
		b.WriteString(`<dl class="search_results">`)
		for _, page := range pages {
			text, err := h.cfg.Store.ReadPage(r.Context(), page, 0)
			if err != nil {
				continue
			}
			if idx := strings.Index(strings.ToLower(string(text)), strings.ToLower(query)); idx >= 0 {
				hits++
				start := idx - 40
				if start < 0 {
					start = 0
				}
				end := idx + len(query) + 80
				if end > len(text) {
					end = len(text)
				}
				snippet := hsc(string(text)[start:end])
				fmt.Fprintf(&b, `<dt><a href="%s" class="wikilink1">%s</a></dt><dd class="meta">%s</dd><dd class="snippet">%s</dd>`, h.wl(string(page), "", "&amp;"), hsc(string(page)), hsc(string(page)), snippet)
			}
		}
		b.WriteString("</dl>")
		if hits == 0 {
			b.WriteString(`<div class="nothing">No results found.</div>`)
		}
	}
	h.renderWithBody(w, r, id, "search", b.String())
}

