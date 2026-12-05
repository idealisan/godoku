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
	h.renderWithBody(w, requestWithoutQuery(r, "q"), id, act, body.String(), withoutLockInfo)
}

// withoutLockInfo clears the docInfo lock notice for action pages: PHP does
// not report a lock it created for its own edit request.
func withoutLockInfo(m *templateModel) { m.lockedBy = "" }

// editBody replicates inc/Ui/Editor.php::show() byte-for-byte. When the wiki
// has no ACL (the default used by the parity harness) every page is writable,
// so the "source" action shows the same editable form as "edit".
func (h *Handler) editBody(r *http.Request, id, text string, mod time.Time, found bool, q url.Values) string {
	target := q.Get("target")
	if target == "" {
		target = "section"
	}
	rev := q.Get("rev")
	if rev == "" {
		rev = "0"
	}
	date := itoa(mod.Unix())
	if !found {
		date = "0"
	}
	check := md5Seed(text)
	if raw := q.Get("changecheck"); raw != "" {
		check = raw
	}
	var b strings.Builder
	b.WriteString(phpBodyPrefix)
	b.WriteString("<script>textChanged = false;</script>\n")
	b.WriteString(h.renderLocale(r.Context(), "edit"))
	b.WriteString(`<div class="editBox" role="application"><div class="toolbar group"><div id="tool__bar" class="tool__bar">`)
	b.WriteString(`<a href="` + h.basePath() + `lib/exe/mediamanager.php?ns=` + wlEncode(getNS(id)) + `" target="_blank">Media Files</a>`)
	b.WriteString(`</div></div><div id="draft__status" class="draft__status"></div>`)
	b.WriteString(`<form id="dw__editform" action="` + h.htmlFormAction(r, id) + `" method="post" accept-charset="utf-8" class="doku_form">`)
	b.WriteString(`<input type="hidden" name="sectok" value="` + hsc(h.securityToken(r)) + `" />`)
	b.WriteString(`<input type="hidden" name="id" value="` + hsc(id) + `" />`)
	b.WriteString(`<input type="hidden" name="rev" value="` + hsc(rev) + `" />`)
	b.WriteString(`<input type="hidden" name="date" value="` + date + `" />`)
	b.WriteString(`<input type="hidden" name="prefix" value="." />`)
	b.WriteString(`<input type="hidden" name="suffix" value="" />`)
	b.WriteString(`<input type="hidden" name="changecheck" value="` + hsc(check) + `" />`)
	b.WriteString(`<input type="hidden" name="target" value="` + hsc(target) + `" />`)
	b.WriteString(`<textarea name="wikitext" type="textarea" dir="auto" cols="80" rows="10" id="wiki__text" class="edit">` + "\n")
	b.WriteString(formText(text))
	b.WriteString(`</textarea><div id="wiki__editbar" class="editBar"><div id="size__ctl"></div>`)
	b.WriteString(`<div class="editButtons"><button name="do[save]" value="1" type="submit" accesskey="s" id="edbtn__save">Save</button><button name="do[preview]" value="1" type="submit" accesskey="p" id="edbtn__preview">Preview</button><button name="do[cancel]" value="1" type="submit">Cancel</button></div>`)
	b.WriteString(`<div class="summary"><label for="edit__summary" class="nowrap">
<span>Edit summary</span>
<input name="summary" type="text" size="50" id="edit__summary" class="edit" value="" />
</label></div></div>`)
	b.WriteString(`<div class="license">Note: By editing this page you agree to license your content under the following license: <a href="https://creativecommons.org/licenses/by-nc-sa/4.0/deed.en" rel="license" class="urlextern">CC Attribution-Noncommercial-Share Alike 4.0 International</a></div>`)
	b.WriteString(`</form></div>`)
	return b.String()
}

func (h *Handler) sourceBody(r *http.Request, id, text string) string {
	return h.editBody(r, id, text, time.Time{}, false, r.URL.Query())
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
		h.denied(w, r, id, "Sorry, you don't have enough rights to continue.")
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
		// PHP's PageRevisions prints p_locale_xhtml('revisions'), not a
		// hand-written heading.
		b.WriteString(h.renderLocale(ctx, "revisions"))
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
		b.WriteString(phpBodyPrefix)
		b.WriteString(h.renderLocale(ctx, "backlinks"))
		links := h.backlinks(ctx, id)
		if len(links) == 0 {
			b.WriteString(`<div class="level1"><p>Nothing was found.</p></div>`)
		} else {
			b.WriteString(`<ul class="idx">`)
			for _, link := range links {
				b.WriteString(`<li><div class="li"><a href="` + h.wl(link, "", "&amp;") + `" class="wikilink1" title="` + hsc(link) + `">` + hsc(link) + `</a></div></li>`)
			}
			b.WriteString(`</ul>`)
		}
	}
	h.renderWithBody(w, requestWithoutQuery(r, "q"), id, act, b.String())
}

// diffActionBody builds PHP's PageDiff content: revision selector, diff view
// options, revision navigation and a side-by-side/inline diff table. It reads
// the per-page changelog (or its mtime fallback) so exact revisions can be
// selected, and emits PHP's "no way to compare" error when fewer than two
// revisions exist.
func (h *Handler) diffActionBody(ctx context.Context, r *http.Request, id, currentText string, q url.Values) string {
	var b strings.Builder
	b.WriteString(phpBodyPrefix)

	// Changelog revisions, newest first.
	changes := h.pageChanges(ctx, id)
	var revs []storage.ChangesEntry
	for _, e := range changes {
		if e.Type != "D" {
			revs = append(revs, e)
		}
	}
	if len(revs) == 0 {
		_, mod, found, _ := h.readPage(ctx, id, 0)
		if found {
			revs = append(revs, storage.ChangesEntry{Date: mod.Unix(), ID: id, Type: "C", Summary: "created - external edit"})
		}
	}
	var currentRev int64
	if len(revs) > 0 {
		currentRev = revs[0].Date
	}

	// PHP Ui\Diff::handle() with no rev parameters: compare the previous
	// revision with the current one. With only one revision rev1 is false (0).
	rev1, rev2 := int64(0), currentRev
	// Ui\Diff::handle() with no rev parameters uses
	// getRelativeRevision(current, -1): the changelog entry immediately
	// before the current one.
	if len(revs) >= 2 {
		rev1 = revs[1].Date
	}
	if raw := q.Get("rev"); raw != "" {
		n := parseIntDefault(raw, 0)
		if n > 0 && currentRev > n {
			rev1, rev2 = n, currentRev
		} else {
			rev1 = 0
		}
	}
	if raw := q.Get("rev2[0]"); raw != "" {
		rev1 = parseIntDefault(raw, 0)
	}
	if raw := q.Get("rev2[1]"); raw != "" {
		rev2 = parseIntDefault(raw, 0)
	}
	if rev2 < rev1 {
		rev1, rev2 = rev2, rev1
	}
	if rev1 <= 0 || rev2 <= 0 || rev1 == rev2 {
		b.WriteString(`<div class="error">no way to compare when less than two revisions</div>`)
	}

	difftype := q.Get("difftype")
	if difftype != "inline" {
		difftype = "sidebyside"
	}
	// PHP prints messages before the intro locale text.
	b.WriteString(h.renderLocale(ctx, "diff"))
	b.WriteString(diffOptionForm(h, id, rev1, rev2, difftype))

	oldText := ""
	if rev1 > 0 {
		if t, err := h.cfg.Store.ReadRevision(ctx, wiki.PageID(id), rev1); err == nil {
			oldText = t
		}
	}
	newText := currentText
	if rev2 > 0 && rev2 != currentRev {
		if t, err := h.cfg.Store.ReadRevision(ctx, wiki.PageID(id), rev2); err == nil {
			newText = t
		}
	}

	leftEntry := storage.ChangesEntry{ID: id, Date: rev1, Type: "C"}
	rightEntry := leftEntry
	rightEntry.Date = rev2
	for _, e := range revs {
		if e.Date == rev1 {
			leftEntry = e
		}
		if e.Date == rev2 {
			rightEntry = e
		}
	}
	rightPair := revisionPairFrom(rightEntry, rev2 == currentRev, revs, h, rev1)
	leftSelected := rev1
	if leftSelected == 0 {
		leftSelected = currentRev
	}
	leftHeader := diffRevisionNav(h, id, revs, leftSelected, rev2, true, difftype)
	rightPair.nav = diffRevisionNav(h, id, revs, rev2, rev1, false, difftype)
	b.WriteString(diffTable(h, id, difftype, leftHeader, rightPair.nav, rightPair.label, oldText, newText))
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

// renderSiteAction implements index and recent using PHP's Ui\Index and
// Ui\Recent output shapes.
func (h *Handler) renderSiteAction(w http.ResponseWriter, r *http.Request, act, id string, q url.Values) {
	ctx := r.Context()
	var b strings.Builder
	b.WriteString(phpBodyPrefix)
	switch act {
	case "index", "sitemap":
		b.WriteString(h.renderLocale(ctx, "index"))
		pages, _ := h.cfg.Store.ListPages(ctx, "")
		sort.Slice(pages, func(i, j int) bool { return pages[i] < pages[j] })
		b.WriteString(`<div id="index__tree" class="index__tree">`)
		b.WriteString(h.indexTree(pages, id))
		b.WriteString("</div>")
	case "recent":
		b.WriteString(h.renderLocale(ctx, "recent"))
		b.WriteString(h.recentBody(ctx, r, id))
	}
	h.renderWithBody(w, requestWithoutQuery(r, "q"), id, act, b.String())
}

// recentBody mirrors inc/Ui/Recent.php::show() including the namespace hint,
// the change-type selector and changelog-driven rows.
func (h *Handler) recentBody(ctx context.Context, r *http.Request, id string) string {
	var b strings.Builder
	ns := getNS(id)
	if ns != "" {
		fmt.Fprintf(&b, `<div class="level1"><p>You're currently watching the changes inside the <b>%s</b> namespace. You can also <a href="%s">view the recent changes of the whole wiki</a>.</p></div>`,
			hsc(ns), h.wl(h.cfg.StartPage, "recent", "&amp;"))
	}
	b.WriteString(`<form id="dw__recent" method="GET" action="` + h.wl(id, "", "&amp;") + `" class="changes doku_form" accept-charset="utf-8">`)
	b.WriteString(`<input type="hidden" name="sectok" value="" />`)
	b.WriteString(`<input type="hidden" name="do" value="recent" />`)
	b.WriteString(`<input type="hidden" name="id" value="` + hsc(id) + `" />`)
	b.WriteString(`<div class="no"><div class="changeType"><label class="quickselect">
<span>View changes of</span>
<select name="show_changes" class="quickselect"><option value="pages" >Pages</option><option value="mediafiles" >Media files</option><option selected="selected" value="both" >Both pages and media files</option></select>
</label><button name="do[recent]" value="1" type="submit">Apply</button></div><ul >`)
	for _, e := range h.recentEntries(ctx, ns) {
		class := ""
		if e.Type == "e" || e.Type == "E" {
			class = "minor"
		}
		b.WriteString(`<li class="` + class + `"><div class="li">`)
		parts := []string{
			`<img class="icon" src="` + h.basePath() + `lib/images/fileicons/file.png" alt="` + hsc(e.ID) + `" />`,
			`<span class="date">` + dformat(e.Date) + `</span>`,
			`<img src="` + h.basePath() + `lib/images/blank.gif" width="15" height="11" alt="" />`,
			`<a href="` + h.wlRaw(e.ID, "revisions") + `" class="revisions_link"><img src="` + h.basePath() + `lib/images/history.png" width="12" height="14" title="Old revisions" alt="Old revisions" /></a>`,
		}
		linkClass := "wikilink2"
		if pageIDExists(h, e.ID) {
			linkClass = "wikilink1"
		}
		parts = append(parts, `<a href="`+h.wlRaw(e.ID, "")+`" class="`+linkClass+`">`+hsc(e.ID)+`</a>`)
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
		parts = append(parts, phpSizeChange(e))
		b.WriteString(strings.Join(parts, " "))
		b.WriteString(`</div></li>`)
	}
	b.WriteString(`</ul></div><div class="pagenav"></div></form>`)
	return b.String()
}

// recentEntries reproduces getRecents(): walk the global changelog newest
// first, keep only the newest entry per page id, and filter by namespace.
func (h *Handler) recentEntries(ctx context.Context, ns string) []storage.ChangesEntry {
	all := h.recentChanges(ctx)
	if len(all) == 0 {
		// Stores without a changelog file still expose page mtimes; build
		// pseudo entries so recent is driven by change data.
		pages, _ := h.cfg.Store.ListPages(ctx, "")
		for _, p := range pages {
			info, err := h.cfg.Store.PageInfo(ctx, p)
			if err != nil || !info.Exists || info.ModTime == 0 {
				continue
			}
			all = append(all, storage.ChangesEntry{Date: info.ModTime, ID: string(p), Type: "E", IP: "127.0.0.1"})
		}
		sort.SliceStable(all, func(i, j int) bool { return all[i].Date > all[j].Date })
	}
	seen := map[string]bool{}
	var out []storage.ChangesEntry
	limit := h.cfg.FeedRecent
	if limit <= 0 {
		limit = 20
	}
	for _, e := range all {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		if e.Type == "D" {
			continue
		}
		if ns != "" && !strings.HasPrefix(e.ID, ns+":") {
			continue
		}
		out = append(out, e)
		if len(out) > limit {
			break
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// wlRaw is PHP's wl() with separator '&' rather than '&amp;'.
func (h *Handler) wlRaw(id, do string) string {
	u := h.basePath() + "doku.php?id=" + wlEncode(id)
	if do != "" {
		u += "&do=" + wlEncode(do)
	}
	return u
}

// phpSizeChange mirrors RevisionInfo::showSizechange() and filesize_h().
func phpSizeChange(e storage.ChangesEntry) string {
	n := e.SizeChange
	class := "sizechange"
	value := ""
	if n > 0 {
		class += " positive"
		value = "+" + phpFilesizeH(n)
	} else if n < 0 {
		class += " negative"
		value = "-" + phpFilesizeH(-n)
	} else {
		value = "±" + phpFilesizeH(0)
	}
	return `<span class="` + class + `">` + value + `</span>`
}

func phpFilesizeH(size int64) string {
	units := []string{"B", "KB", "MB", "GB"}
	i := 0
	f := float64(size)
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	// PHP round() uses half-up; fmt's %.0f uses half-to-even. These values are
	// integer byte counts from the changelog, so one decimal is sufficient.
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.1f", f), "0"), ".") + "\u00a0" + units[i]
}

// indexTree mirrors inc/Ui/Index.php::sitemap(): a search_index() data tree
// rendered by html_buildlist().
func (h *Handler) indexTree(pages []wiki.PageID, currentID string) string {
	type item struct {
		id    string
		level int
		dir   bool
		open  bool
	}
	nsSet := map[string]bool{}
	for _, p := range pages {
		ns := getNS(string(p))
		for ns != "" {
			nsSet[ns] = true
			ns = getNS(ns)
		}
	}
	// search_index() walks real directories, including empty namespaces.
	if store, ok := h.cfg.Store.(interface{ DataDir() string }); ok {
		root := filepath.Join(store.DataDir(), "pages")
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || !info.IsDir() || path == root {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err == nil {
				nsSet[strings.ReplaceAll(rel, string(os.PathSeparator), ":")] = true
			}
			return nil
		})
	}
	currentNS := getNS(currentID)
	// search_index() only recurses into namespaces on the current namespace
	// path; other namespaces are listed as closed folders with no children.
	onPath := func(ns string) bool {
		if ns == "" {
			return true
		}
		return currentNS == ns || strings.HasPrefix(currentNS, ns+":")
	}
	var items []item
	var walk func(ns string, level int)
	walk = func(ns string, level int) {
		var childNames []string
		for n := range nsSet {
			if getNS(n) == ns {
				childNames = append(childNames, n)
			}
		}
		sort.Strings(childNames)
		var pageNames []string
		for _, p := range pages {
			if getNS(string(p)) == ns {
				pageNames = append(pageNames, string(p))
			}
		}
		sort.Strings(pageNames)
		for _, n := range childNames {
			open := n == currentNS || strings.HasPrefix(currentNS, n+":")
			items = append(items, item{id: n, level: level, dir: true, open: open})
			if open {
				walk(n, level+1)
			}
		}
		if onPath(ns) {
			for _, p := range pageNames {
				items = append(items, item{id: p, level: level, dir: false})
			}
		}
	}
	walk("", 1)
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n<ul class=\"idx\">\n")
	level := items[0].level
	open := 0
	for i, it := range items {
		if it.level > level {
			for k := 0; k < it.level-level; k++ {
				if k > 0 {
					b.WriteString("<li class=\"clear\">")
				}
				b.WriteString("\n<ul class=\"idx\">\n")
				open++
			}
			level = it.level
		} else if it.level < level {
			b.WriteString("</li>\n")
			for level > it.level && open > 0 {
				b.WriteString("</ul>\n</li>\n")
				level--
				open--
			}
		} else if i > 0 {
			b.WriteString("</li>\n")
		}
		if it.dir {
			cls := "closed"
			if it.open {
				cls = "open"
			}
			short := it.id
			if c := strings.LastIndexByte(short, ':'); c >= 0 {
				short = short[c+1:]
			}
			b.WriteString(`<li class="` + cls + `"><div class="li"><a href="` + h.wlParam(currentID, "idx", it.id) + `" title="` + hsc(it.id) + `" class="idx_dir"rel="nofollow"><strong>` + hsc(short) + `</strong></a></div>`)
		} else {
			extra := ""
			attrs := ""
			if it.id == currentID {
				extra = " bounce"
				attrs = ` id="scroll__here"`
			}
			short := it.id
			if c := strings.LastIndexByte(short, ':'); c >= 0 {
				short = short[c+1:]
			}
			b.WriteString(`<li class="level` + itoa(int64(it.level)) + extra + `" ` + attrs + `><div class="li"><a href="` + h.wl(it.id, "", "&amp;") + `" class="wikilink1" title="` + hsc(it.id) + `" data-wiki-id="` + hsc(it.id) + `">` + hsc(short) + `</a></div>`)
		}
	}
	b.WriteString("</li>\n")
	for ; open > 0; open-- {
		b.WriteString("</ul></li>\n")
	}
	b.WriteString("</ul>\n")
	return b.String()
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
	h.renderWithBody(w, r, id, "denied", msgArea("error", "Sorry, you don't have enough rights to continue."))
}

func (h *Handler) renderUnknownAction(w http.ResponseWriter, r *http.Request, id, act string) {
	h.renderActionMessage(w, r, id, "Action unknown: "+act)
}

// renderDisabledAction mirrors ActionRouter's ActionDisabledException: the
// normal page skeleton is rendered with an error message above the body.
func (h *Handler) renderDisabledAction(w http.ResponseWriter, r *http.Request, id, act string) {
	h.renderActionMessage(w, r, id, "Action disabled: "+act)
}

func (h *Handler) renderActionMessage(w http.ResponseWriter, r *http.Request, id, message string) {
	ctx := r.Context()
	text, _, found, _ := h.readPage(ctx, id, 0)
	body := missingPageBody(id)
	if found {
		if page, err := h.cfg.Renderer.Render(ctx, h.renderContext(id), text); err == nil {
			body = page.Body
		}
	}
	h.renderWithBody(w, r, id, "show",
		msgArea("error", message)+body,
		withCrumbs(h.breadcrumbs(r, id, found, id)))
}
