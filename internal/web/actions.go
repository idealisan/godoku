package web

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/storage"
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
	b.WriteString("                    <script>textChanged = false;</script>\n")
	b.WriteString(`<div class="editBox" role="application"><div class="toolbar group"><div id="tool__bar" class="tool__bar"><a href="` + h.basePath() + `lib/exe/mediamanager.php?ns=` + wlEncode(getNS(id)) + `" target="_blank">Media Files</a></div></div><div id="draft__status" class="draft__status"></div><form id="dw__editform" action="` + h.wl(id, "edit", "&amp;") + `" method="post" accept-charset="utf-8" class="doku_form"><input type="hidden" name="sectok" value="` + hsc(h.securityToken(r)) + `" /><input type="hidden" name="id" value="` + hsc(id) + `" /><input type="hidden" name="rev" value="` + hsc(rev) + `" /><input type="hidden" name="date" value="` + date + `" /><input type="hidden" name="prefix" value="." /><input type="hidden" name="suffix" value="" /><input type="hidden" name="changecheck" value="` + sum + `" /><input type="hidden" name="target" value="` + hsc(target) + `" /><textarea name="wikitext" type="textarea" dir="auto" cols="80" rows="10" id="wiki__text" class="edit">`)
	b.WriteString(hsc(text))
	b.WriteString(`</textarea><div id="wiki__editbar" class="editBar"><div id="size__ctl"></div><div class="editButtons"><button name="do[save]" value="1" type="submit" accesskey="s" id="edbtn__save">Save</button><button name="do[preview]" value="1" type="submit" accesskey="p" id="edbtn__preview">Preview</button><button name="do[cancel]" value="1" type="submit">Cancel</button></div><div class="summary"><label for="edit__summary" class="nowrap"><span>Edit summary</span><input name="summary" type="text" size="50" id="edit__summary" class="edit" value="" /></label></div></div><div class="license">Note: By editing this page you agree to license your content under the following license: <a href="https://creativecommons.org/licenses/by-nc-sa/4.0/deed.en" rel="license" class="urlextern">CC Attribution-Noncommercial-Share Alike 4.0 International</a></div></form></div>`)
	return b.String()
}

func (h *Handler) sourceBody(r *http.Request, id, text string) string {
	var b strings.Builder
	b.WriteString("<p>\nThis page is read only. You can view the source, but not change it. Ask your administrator if you think this is wrong.\n</p>\n")
	b.WriteString(`<div class="editBox" role="application"><div class="toolbar group"><div id="tool__bar" class="tool__bar"></div></div><div id="draft__status" class="draft__status"></div><form id="dw__editform" action="` + h.wl(id, "source", "&amp;") + `" method="post" accept-charset="utf-8" class="doku_form"><input type="hidden" name="sectok" value="` + hsc(h.securityToken(r)) + `" /><input type="hidden" name="id" value="` + hsc(id) + `" /><input type="hidden" name="rev" value="0" /><input type="hidden" name="date" value="0" /><input type="hidden" name="prefix" value="." /><input type="hidden" name="suffix" value="" /><input type="hidden" name="changecheck" value="` + md5Seed(text) + `" /><input type="hidden" name="target" value="section" /><textarea name="wikitext" type="textarea" dir="auto" readonly="readonly" cols="80" rows="10" id="wiki__text" class="edit">`)
	b.WriteString(hsc(text))
	b.WriteString(`</textarea><div id="wiki__editbar" class="editBar"><div id="size__ctl"></div></div></form></div>`)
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
		b.WriteString(h.diffActionBody(ctx, r, id, text, q))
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

// diffActionBody builds PHP's PageDiff content: revision selector, diff view
// options, revision navigation and a side-by-side/inline diff table. It reads
// the per-page changelog (or its mtime fallback) so exact revisions can be
// selected, and emits PHP's "no way to compare" error when fewer than two
// revisions exist.
func (h *Handler) diffActionBody(ctx context.Context, r *http.Request, id, currentText string, q url.Values) string {
	var b strings.Builder
	// PHP's intro locale text.
	b.WriteString("<h1 class=\"sectionedit1\" id=\"differences\">Differences</h1>\n" +
		"<div class=\"level1\">\n\n<p>\nThis shows you the differences between two versions of the page.\n</p>\n\n</div>\n")

	// Available revisions (newest first) from the page changelog.
	changes := h.pageChanges(ctx, id)
	var revs []storage.ChangesEntry
	for _, e := range changes {
		if e.Type != "D" {
			revs = append(revs, e)
		}
	}
	// Fall back to the page mtime when no changelog is available.
	if len(revs) == 0 {
		_, mod, found, _ := h.readPage(ctx, id, 0)
		if found {
			revs = append(revs, storage.ChangesEntry{Date: mod.Unix(), ID: id, Type: "C", Summary: "created - external edit"})
		}
	}
	currentRev := int64(0)
	if len(revs) > 0 {
		currentRev = revs[0].Date
	}

	// Determine the comparison pair (PHP Ui\Diff::handle()).
	rev1, _ := strconv.ParseInt(q.Get("rev"), 10, 64)
	rev2, _ := strconv.ParseInt(q.Get("rev2"), 10, 64)
	if raw := q.Get("rev2[0]"); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
			rev1 = n
		}
	}
	if raw := q.Get("rev2[1]"); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
			rev2 = n
		}
	}
	if rev2 < rev1 {
		rev1, rev2 = rev2, rev1
	}
	if rev1 <= 0 || rev2 <= 0 || rev1 == rev2 {
		b.WriteString(`<div class="error">no way to compare when less than two revisions</div>`)
	}
	if rev1 <= 0 && len(revs) > 1 {
		rev1 = revs[1].Date
	}
	if rev2 <= 0 {
		rev2 = currentRev
	}
	if rev1 <= 0 || rev1 == rev2 {
		// Still not comparable: fall back to an empty left side.
		rev1 = 0
	}

	difftype := q.Get("difftype")
	if difftype != "inline" {
		difftype = "sidebyside"
	}
	b.WriteString(diffOptionForm(h, id, rev1, rev2, difftype))

	oldText := ""
	if rev1 > 0 {
		if t, err := h.cfg.Store.ReadRevision(ctx, wiki.PageID(id), rev1); err == nil {
			oldText = t
		} else {
			oldText = ""
		}
	}
	newText := currentText
	if rev2 > 0 && rev2 != currentRev {
		if t, err := h.cfg.Store.ReadRevision(ctx, wiki.PageID(id), rev2); err == nil {
			newText = t
		}
	}

	leftEntry := storage.ChangesEntry{ID: id, Date: rev1, Type: "C"}
	rightEntry := storage.ChangesEntry{ID: id, Date: rev2, Type: "C"}
	for _, e := range revs {
		if e.Date == rev1 {
			leftEntry = e
		}
		if e.Date == rev2 {
			rightEntry = e
		}
	}
	left := revisionPairFrom(leftEntry, false, revs, h, rev2)
	right := revisionPairFrom(rightEntry, rev2 == currentRev, revs, h, rev1)
	b.WriteString(diffTable(h, id, difftype, left, right, oldText, newText))
	return b.String()
}

// pageChanges reads the per-page changelog when the store exposes its data
// directory. It is empty for stores that keep history in memory.
func (h *Handler) pageChanges(ctx context.Context, id string) []storage.ChangesEntry {
	_ = ctx
	store, ok := h.cfg.Store.(interface{ DataDir() string })
	if !ok {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(store.DataDir(), "meta", strings.ReplaceAll(id, ":", "/")+".changes"))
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

// renderSiteAction implements index, recent and sitemap using PHP's
// recentChanges()/search_index() data shape.
func (h *Handler) renderSiteAction(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	ctx := r.Context()
	var b strings.Builder
	switch act {
	case "index", "sitemap":
		b.WriteString(`<h1 class="sectionedit1" id="sitemap">Sitemap</h1>` + "\n" +
			`<div class="level1">` + "\n\n<p>\nThis is a sitemap over all available pages ordered by namespaces.\n</p>\n\n</div>\n")
		pages, _ := h.cfg.Store.ListPages(ctx, "")
		sort.Slice(pages, func(i, j int) bool { return pages[i] < pages[j] })
		b.WriteString(`<div id="index__tree" class="index__tree">` + "\n<ul class=\"idx\">\n")
		b.WriteString(indexTree(pages, "", 0))
		b.WriteString("</ul>\n</div>")
	case "recent":
		b.WriteString(`<h1 class="sectionedit1" id="recent_changes">Recent Changes</h1>` + "\n" +
			`<div class="level1">` + "\n\n<p>\nThe following pages were changed recently:\n</p>\n\n</div>\n")
		b.WriteString(`<form id="dw__recent" method="GET" action="` + h.wl(id, "recent", "&amp;") + `" class="changes doku_form" accept-charset="utf-8">`)
		b.WriteString(`<input type="hidden" name="sectok" value="" /><input type="hidden" name="do" value="recent" /><input type="hidden" name="id" value="` + hsc(id) + `" />`)
		b.WriteString(`<div class="no"><ul>`)
		changes := h.recentChanges(ctx)
		if len(changes) == 0 {
			// Stores without a changelog file still expose page mtimes; build
			// pseudo entries so recent is driven by change data, not a flat
			// page list (F-04).
			pages, _ := h.cfg.Store.ListPages(ctx, "")
			for _, p := range pages {
				info, err := h.cfg.Store.PageInfo(ctx, p)
				if err != nil || !info.Exists || info.ModTime == 0 {
					continue
				}
				changes = append(changes, storage.ChangesEntry{Date: info.ModTime, ID: string(p), Type: "E", IP: "127.0.0.1"})
			}
			sort.SliceStable(changes, func(i, j int) bool { return changes[i].Date > changes[j].Date })
		}
		limit := h.cfg.FeedRecent
		if limit <= 0 {
			limit = 20
		}
		for i, e := range changes {
			if i >= limit {
				break
			}
			if e.Type == "D" {
				continue
			}
			class := ""
			if e.Type == "e" || strings.Contains(strings.ToLower(e.Extra), "minor") {
				class = "minor"
			}
			user := e.User
			if user == "" {
				user = e.IP
			}
			linkClass := "wikilink2"
			if ok, _ := h.cfg.Store.PageExists(ctx, wiki.PageID(e.ID), 0); ok {
				linkClass = "wikilink1"
			}
			fmt.Fprintf(&b, `<li class="%s"><div class="li">`, hsc(class))
			fmt.Fprintf(&b, `<img class="icon" src="%slib/images/fileicons/file.png" alt="%s" /> `, h.basePath(), hsc(e.ID))
			fmt.Fprintf(&b, `<span class="date">%s</span> `, time.Unix(e.Date, 0).UTC().Format("2006/01/02 15:04"))
			fmt.Fprintf(&b, `<img src="%slib/images/blank.gif" width="15" height="11" alt="" /> `, h.basePath())
			b.WriteString(`<a href="` + h.wl(e.ID, "revisions", "&amp;") + `" class="revisions_link"><img src="` + h.basePath() + `lib/images/history.png" width="12" height="14" title="Old revisions" alt="Old revisions" /></a> `)
			fmt.Fprintf(&b, `<a href="%s" class="%s">%s</a> `, h.wl(e.ID, "", "&amp;"), linkClass, hsc(e.ID))
			if e.Summary != "" {
				fmt.Fprintf(&b, `<span class="sum"> – %s</span> `, hsc(e.Summary))
			}
			if user != "" {
				fmt.Fprintf(&b, `<span class="user"><bdo dir="ltr">%s</bdo></span> `, hsc(user))
			}
			b.WriteString(diffSizeChange(e.SizeChange))
			b.WriteString(`</div></li>`)
		}
		b.WriteString(`</ul></div><div class="pagenav"></div></form>`)
	}
	h.renderWithBody(w, r, id, act, b.String())
}

// indexTree renders a nested namespace tree the way inc/search.php's
// search_index() output is consumed by the template: <ul class="idx"> lists
// of namespace links with nested page links.
func indexTree(pages []wiki.PageID, ns string, depth int) string {
	prefix := ""
	if ns != "" {
		prefix = ns + ":"
	}
	namespaces := map[string]bool{}
	var roots []string
	for _, p := range pages {
		name := strings.TrimPrefix(string(p), prefix)
		if i := strings.IndexByte(name, ':'); i >= 0 {
			child := ns
			if child == "" {
				child = name[:i]
			} else {
				child += ":" + name[:i]
			}
			namespaces[child] = true
		} else if name != "" && !strings.Contains(string(p), ":") {
			roots = append(roots, string(p))
		}
	}
	nsList := sortedStrings(namespaces)
	var out strings.Builder
	baseID := "start"
	for _, child := range nsList {
		short := noNSorNS(child)
		out.WriteString(`<li class="closed"><div class="li"><a href="doku.php?id=` + wlEncode(baseID) + `&amp;idx=` + wlEncode(child) + `" title="` + hsc(child) + `" class="idx_dir" rel="nofollow"><strong>` + hsc(short) + `</strong></a></div></li>` + "\n")
	}
	for _, p := range roots {
		out.WriteString(`<li class="level1"><div class="li"><a href="doku.php?id=` + wlEncode(p) + `" class="wikilink1" title="` + hsc(p) + `">` + hsc(p) + `</a></div></li>` + "\n")
	}
	// Render nested namespaces on their own line when there are pages inside.
	for _, child := range nsList {
		sub := []wiki.PageID{}
		for _, p := range pages {
			if strings.HasPrefix(string(p), child+":") {
				sub = append(sub, p)
			}
		}
		if len(sub) > 0 {
			out.WriteString(indexTree(sub, child, depth+1))
		}
	}
	return out.String()
}

// renderExport implements the export_* actions with the correct MIME type and
// the exact PHP output shape. PHP's Export action renders with section-edit
// buttons disabled, so exported XHTML contains only <!-- EDIT{…} --> comments.
func (h *Handler) renderExport(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	ctx := r.Context()
	text, modTime, found, err := h.readPage(ctx, id, 0)
	if err != nil {
		h.handlerError(w, r, err)
		return
	}
	rev := q.Get("rev")
	if rev != "" {
		if n, err := strconv.ParseInt(rev, 10, 64); err == nil && n > 0 {
			if old, err := h.cfg.Store.ReadRevision(ctx, wiki.PageID(id), n); err == nil {
				text, found = old, true
			}
		}
	}
	switch act {
	case "export_raw":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename="+noNSorNS(id)+".txt")
		w.Header().Set("X-Robots-Tag", "noindex")
		if found {
			_, _ = w.Write([]byte(text))
		}
	case "export_xhtml", "export_xhtmlbody":
		// PHP inc/Action/Export.php: export_xhtml wraps the wikipage in a
		// complete HTML document (DOCTYPE, head with tpl_metaheaders, a
		// <div class="dokuwiki export"> and the TOC); export_xhtmlbody emits
		// just the bare wikipage XHTML with a single leading newline.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Robots-Tag", "noindex")
		if !found {
			_, _ = w.Write([]byte(missingPageBody(id)))
			return
		}
		page, err := h.cfg.Renderer.Render(ctx, h.renderContext(id), text)
		if err != nil {
			h.handlerError(w, r, err)
			return
		}
		body := stripSectionEditButtons(page.Body)
		if act == "export_xhtmlbody" {
			// PHP's export_xhtmlbody emits the bare wikipage XHTML; the TOC
			// wrapper is only added by the full export_xhtml shell. The
			// renderer prepends template indentation whitespace that PHP
			// does not produce — trim it and keep PHP's single leading LF.
			body = stripTOC(body)
			body = "\n" + strings.TrimLeft(body, " \t\n")
		} else {
			principal := h.requestPrincipal(r)
			editor, filePath, lockedBy := h.pageInfo(ctx, id, true, modTime)
			model := templateModel{
				cfg: h.cfg, baseURL: h.baseURL, siteURL: h.siteURL, act: act,
				pageID: id, title: id, body: body, exists: true,
				modified: modTime, editor: editor, filePath: filePath, lockedBy: lockedBy,
				rev: rev, loggedIn: principal.User != "", principal: principal,
				sectok: h.securityToken(r), searchQuery: q.Get("q"),
				now: h.cfg.Now(), cssSeed: h.cssSeed(), jqSeed: h.jquerySeed(),
				exportShell: true,
			}
			body = string(h.render(model))
		}
		_, _ = w.Write([]byte(body))
	case "export_odt", "export_pdf":
		// PHP delegates these to plugins (action_export_odt/pdf). Without the
		// plugin they produce an error message in the normal page template
		// rather than a made-up binary document.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		h.renderWithBody(w, r, id, act, msgArea("error", "No renderer available for export "+act+"."))
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, "<html><body><h1>%s</h1><p>Export format %s is not available.</p></body></html>", hsc(id), hsc(act))
	}
}

// stripSectionEditButtons reverses the parser's replacement of
// <!-- EDIT{…} --> comments with <div class="secedit …"> forms. Export
// renders show the raw comments (PHP's html_secedit_button() is not run when
// $ACT is an export action).
func stripSectionEditButtons(body string) string {
	const prefix = `<div class="secedit editbutton_`
	// The parser emits <div class="secedit …"><form …><div class="no">…</div></form></div>.
	const suffix = `</div></form></div>`
	out := make([]byte, 0, len(body))
	for pos := 0; ; {
		start := strings.Index(body[pos:], prefix)
		if start < 0 {
			out = append(out, body[pos:]...)
			break
		}
		start += pos
		end := strings.Index(body[start:], suffix)
		if end < 0 {
			out = append(out, body[pos:]...)
			break
		}
		end += start + len(suffix)
		comment := editCommentFromButton(body[start:end])
		out = append(out, body[pos:start]...)
		if comment == "" {
			out = append(out, body[start:end]...)
		} else {
			out = append(out, comment...)
		}
		pos = end
	}
	return string(out)
}

// editCommentFromButton rebuilds the EDIT JSON payload from a section-edit
// form's hidden inputs. Returns "" when the fragment is not a valid button.
func editCommentFromButton(fragment string) string {
	get := func(name string) string {
		needle := `name="` + name + `" value="`
		i := strings.Index(fragment, needle)
		if i < 0 {
			return ""
		}
		i += len(needle)
		j := strings.IndexByte(fragment[i:], '"')
		if j < 0 {
			return ""
		}
		return htmlUnescape(fragment[i : i+j])
	}
	target, name, hid := get("target"), get("summary"), get("hid")
	if name == "" || hid == "" {
		return ""
	}
	// PHP stores the section title in summary as "[Title] "; recover it.
	name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "] ")
	secid := get("secid")
	if secid == "" {
		// The button class is "secedit editbutton_section editbutton_<n>".
		// Take the last editbutton_ token, not the 'section' one.
		if i := strings.LastIndex(fragment, "editbutton_"); i >= 0 {
			s := fragment[i+len("editbutton_"):]
			if j := strings.IndexAny(s, " \""); j > 0 {
				secid = s[:j]
			}
		}
	}
	if secid == "" {
		return ""
	}
	offset := get("codeblockOffset")
	if offset == "" {
		offset = "0"
	}
	data := `{"target":` + jsonQuote(target) + `,"name":` + jsonQuote(name) + `,"hid":` + jsonQuote(hid) +
		`,"codeblockOffset":` + offset + `,"secid":` + secid + `,"range":` + jsonQuote(get("range")) + `}`
	return "<!-- EDIT" + hsc(data) + " -->"
}

// stripTOC removes the "<!-- TOC START --> … <!-- TOC END -->" wrapper that
// ParserRenderer adds for normal page views.
func stripTOC(body string) string {
	start := strings.Index(body, "<!-- TOC START -->")
	if start < 0 {
		return body
	}
	end := strings.Index(body, "<!-- TOC END -->")
	if end < 0 {
		return body
	}
	end += len("<!-- TOC END -->")
	out := body[:start] + body[end:]
	out = strings.TrimPrefix(out, "\n")
	return out
}

func jsonQuote(s string) string {
	// Compact JSON string encoder for the limited values in EDIT comments.
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func htmlUnescape(s string) string {
	return strings.NewReplacer("&quot;", `"`, "&#039;", "'", "&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(s)
}

// renderMediaAction implements media manager and plugin actions. The media
// manager shows namespace navigation, the file list and a file detail panel
// (PHP inc/Ui/MediaManager.php), instead of a placeholder.
func (h *Handler) renderMediaAction(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	var b strings.Builder
	if act == "media" {
		ns := h.cleanID(q.Get("ns"))
		b.WriteString(`<div id="mediamanager__page">` + "\n<h1>Media Manager</h1>\n")
		b.WriteString(`<div class="panel namespaces"><h2>Namespaces</h2><div class="panelHeader">Choose namespace</div><div class="panelContent" id="media__tree">` + "\n")
		b.WriteString(`<ul class="idx"><li class="media level0 open"><div class="li"><a href="` + h.wl(id, "media", "&amp;") + `&amp;ns=" class="idx_dir">[root]</a></div></li></ul>`)
		b.WriteString(`</div></div>` + "\n")
		b.WriteString(`<div class="panel filelist"><h2 class="a11y">Media Files</h2><ul class="tabs"><li><strong>Media Files</strong></li></ul>`)
		b.WriteString(`<div class="panelHeader"><h3>Files in <strong>` + hsc(nsLabel(ns)) + `</strong></h3></div>`)
		b.WriteString(`<div class="panelContent">`)
		files, _ := h.cfg.Store.ListMedia(r.Context(), ns)
		sort.Strings(files)
		if len(files) == 0 {
			b.WriteString(`<div class="nothing">Nothing was found.</div>`)
		} else {
			b.WriteString(`<ul class="files">`)
			for _, f := range files {
				full := f
				if ns != "" && !strings.HasPrefix(f, ns+":") {
					full = ns + ":" + f
				}
				src := h.basePath() + "lib/exe/fetch.php?media=" + url.QueryEscape(full)
				fmt.Fprintf(&b, `<li><a href="%s" class="mediafile">%s</a> <a href="%s" class="detail_link">%s</a></li>`,
					src, hsc(noNSorNS(full)), h.wl(id, "media", "&amp;")+"&amp;ns="+wlEncode(ns)+"&amp;file="+wlEncode(full), hsc(full))
			}
			b.WriteString(`</ul>`)
		}
		b.WriteString(`</div></div>` + "\n")
		b.WriteString(`<div class="panel file"><h2 class="a11y">File</h2>`)
		if file := q.Get("file"); file != "" {
			info, err := h.cfg.Store.MediaInfo(r.Context(), file, 0)
			src := h.basePath() + "lib/exe/fetch.php?media=" + url.QueryEscape(file)
			if err == nil {
				fmt.Fprintf(&b, `<div class="imgdetail"><a href="%s"><img src="%s" class="media" alt="%s" /></a><div class="filename">%s</div><div class="meta">%s · %d bytes</div></div>`,
					src, src, hsc(file), hsc(file), hsc(info.Mime), info.Size)
			} else {
				b.WriteString(msgArea("error", "File not found"))
			}
		}
		b.WriteString(`</div></div>`)
	} else {
		b.WriteString(msgArea("error", "Plugin not found."))
	}
	h.renderWithBody(w, r, id, act, b.String())
}

func nsLabel(ns string) string {
	if ns == "" {
		return "[root]"
	}
	return ns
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
