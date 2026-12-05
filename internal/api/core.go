package api

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// cleanID mirrors DokuWiki's cleanID() using the shared PHP-compatible ID
// implementation (full Unicode de-accenting, not an ASCII approximation).
func cleanID(raw string) string { return storage.CleanID(raw) }

// checkPage mirrors ApiCore::checkPage().
func checkPage(ctx context.Context, s *Server, id string, rev int64, existCheck bool, minAccess int) (wiki.PageID, error) {
	cleaned := cleanID(id)
	if cleaned == "" {
		return "", &RemoteError{Code: 131, Message: "Empty or invalid page ID given"}
	}
	if existCheck {
		exists, err := s.Store.PageExists(ctx, wiki.PageID(cleaned), rev)
		if err != nil {
			return "", &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
		}
		if !exists {
			return "", &RemoteError{Code: 121, Message: "The requested page (revision) does not exist"}
		}
	}
	if minAccess > 0 && s.Auth != nil {
		p := currentPrincipal(ctx, s)
		if perm := s.Auth.CheckAccess(ctx, wiki.PageID(cleaned), p); perm < minAccess {
			verbs := map[int]string{1: "read", 2: "edit", 4: "create", 8: "upload", 16: "delete"}
			verb := verbs[minAccess]
			if verb == "" {
				verb = "access"
			}
			return "", &AccessDeniedError{RemoteError{
				Code: 111, Message: fmt.Sprintf("You are not allowed to %s this page", verb),
			}}
		}
	}
	return wiki.PageID(cleaned), nil
}

// currentPrincipal returns the request's authenticated principal. The HTTP
// layer seeds the context with wiki.Auth.RestorePrincipalFromRequest (the same
// source used by the web UI), so group membership, admin and manager flags all
// come from the auth backend. A REMOTE_USER header still overrides the login
// name like PHP's $_SERVER['REMOTE_USER'].
func currentPrincipal(ctx context.Context, s *Server) wiki.Principal {
	user, present := remoteUser(ctx)
	var p wiki.Principal
	if s.Auth != nil {
		p = s.Auth.WhoAmI(ctx)
	}
	if present && user != "" {
		p.User = user
	}
	return p
}

func pageInfo(ctx context.Context, s *Server, id wiki.PageID, rev int64) wiki.PageInfo {
	info, err := s.Store.PageInfo(ctx, id)
	if err != nil {
		return wiki.PageInfo{ID: id, Exists: true, Revision: rev, ModTime: rev}
	}
	return info
}

// pageValue builds the PHP Response\Page/Response\Media struct in insertion
// order: id, revision, size, title/permission/hash/author.
func pageValue(id wiki.PageID, rev int64, info wiki.PageInfo, title, hash, author string) Value {
	revision := rev
	if revision == 0 {
		revision = info.Revision
		if revision == 0 {
			revision = info.ModTime
		}
	}
	return Struct(
		Member{"id", String(string(id))},
		Member{"revision", Int(revision)},
		Member{"size", Int(info.Size)},
		Member{"title", String(title)},
		Member{"permission", Int(int64(info.Permission))},
		Member{"hash", String(hash)},
		Member{"author", String(author)},
	)
}

func mediaValue(id string, rev int64, info wiki.MediaInfo, hash, author string) Value {
	revision := rev
	if revision == 0 {
		revision = info.ModTime
	}
	// PHP's Media class uses preg_match("/\.(jpe?g|gif|png)$/", $id),
	// which does not consider SVG or other image MIME types an image.
	lower := strings.ToLower(id)
	isimage := strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".jpg") ||
		strings.HasSuffix(lower, ".jpeg") || strings.HasSuffix(lower, ".gif")
	return Struct(
		Member{"id", String(id)},
		Member{"revision", Int(revision)},
		Member{"size", Int(info.Size)},
		Member{"permission", Int(8)},
		Member{"isimage", Bool(isimage)},
		Member{"hash", String(hash)},
		Member{"author", String(author)},
	)
}

func changeValue(id string, r wiki.Revision) Value {
	// PHP's PageChange keeps the changelog user and IP in separate fields;
	// anonymous edits have an empty author and a populated ip column.
	author, ip := r.User, r.IP
	return Struct(
		Member{"id", String(id)},
		Member{"revision", Int(r.Rev)},
		Member{"author", String(author)},
		Member{"ip", String(ip)},
		Member{"summary", String(r.Sum)},
		Member{"type", String(r.Type)},
		Member{"sizechange", Int(r.Size)},
	)
}

// sCoreGetPage implements core.getPage($page, $rev = 0).
func sCoreGetPage(ctx context.Context, args []Value) (Value, error) {
	return sGetPageText(ctx, args, true)
}

// sGetPageText returns a page's wiki syntax. When a revision is given the
// Store is asked for that revision instead of always reading the current one.
func sGetPageText(ctx context.Context, args []Value, strict bool) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument page"}
	}
	rev := int64(0)
	if len(args) > 1 {
		rev = args[1].phpInt()
	}
	id, err := checkPage(ctx, s, args[0].phpString(), rev, false, 1)
	if err != nil {
		return Nil(), err
	}
	text, err := s.Store.ReadPage(ctx, id, rev)
	if err != nil {
		if rev == 0 {
			// PHP getPage(): for the current revision a non-existing page
			// returns pageTemplate($page), not an error.
			return String(pageTemplate(ctx, s, id, currentPrincipal(ctx, s))), nil
		}
		return String(""), nil
	}
	if text == "" && rev == 0 {
		return String(pageTemplate(ctx, s, id, currentPrincipal(ctx, s))), nil
	}
	return String(text), nil
}

// sLegacyGetPage implements wiki.getPage; error 121 becomes "".
func sLegacyGetPage(ctx context.Context, args []Value) (Value, error) {
	return sGetPageText(ctx, args, false)
}

// sLegacyGetPageVersion implements wiki.getPageVersion($id, $rev = ”).
func sLegacyGetPageVersion(ctx context.Context, args []Value) (Value, error) {
	return sGetPageText(ctx, args, false)
}

// sGetPageHTML renders a page through the injected wiki.Renderer. PHP's
// getPageHTML uses p_wiki_xhtml: absent pages are an error for core.* and ""
// for the wiki.* legacy wrappers.
func sGetPageHTML(ctx context.Context, args []Value, strict bool) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument page"}
	}
	rev := int64(0)
	if len(args) > 1 {
		rev = args[1].phpInt()
	}
	id, err := checkPage(ctx, s, args[0].phpString(), rev, strict, 1)
	if err != nil {
		if !strict {
			if re, ok := err.(*RemoteError); ok && re.Code == 121 {
				return String(""), nil
			}
		}
		return Nil(), err
	}
	text, err := s.Store.ReadPage(ctx, id, rev)
	if err != nil {
		if !strict {
			return String(""), nil
		}
		return Nil(), &RemoteError{Code: 121, Message: "The requested page (revision) does not exist"}
	}
	if s.Renderer == nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: "no renderer configured"}
	}
	// D-3: getPageHTML renders via p_wiki_xhtml(), which does not prepend a TOC
	// and keeps section-edit markers as <!-- EDIT{...} --> comments (the
	// html_secedit() button replacement only happens in the UI template).
	// Set the renderer to API mode when it supports it; otherwise post-process
	// the body to the same shape.
	apiFootnotesStartAtOne(s)
	rc := wiki.DefaultRenderContext()
	rc.PageID = id
	rc.BaseURL = s.Config.BaseURL
	rc.SiteURL = s.Config.SiteURL
	rendered, err := s.Renderer.Render(ctx, rc, text)
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	return String(apiPageHTML(rendered.Body)), nil
}

func sCoreGetPageHTML(ctx context.Context, args []Value) (Value, error) {
	return sGetPageHTML(ctx, args, true)
}

func sLegacyGetPageHTML(ctx context.Context, args []Value) (Value, error) {
	return sGetPageHTML(ctx, args, false)
}

func sLegacyGetPageHTMLVersion(ctx context.Context, args []Value) (Value, error) {
	return sGetPageHTML(ctx, args, false)
}

// sGetPageInfo implements core.getPageInfo.
func sGetPageInfo(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument page"}
	}
	rev := int64(0)
	if len(args) > 1 {
		rev = args[1].phpInt()
	}
	author := len(args) > 2 && args[2].phpBool()
	withHash := len(args) > 3 && args[3].phpBool()
	id, err := checkPage(ctx, s, args[0].phpString(), rev, true, 1)
	if err != nil {
		return Nil(), err
	}
	info := pageInfo(ctx, s, id, rev)
	text, _ := s.Store.ReadPage(ctx, id, rev)
	hash := ""
	if withHash {
		sum := md5.Sum([]byte(phpcompat.Trim(text)))
		hash = hex.EncodeToString(sum[:])
	}
	authorName := ""
	if author {
		// Read the raw changelog: PHP's Page::retrieveAuthor() uses the
		// user column and falls back to the IP for anonymous edits.
		for _, e := range readPageChanges(s, id) {
			if e.Date == info.Revision {
				authorName = e.User
				if authorName == "" {
					authorName = e.IP
				}
				break
			}
		}
		if authorName == "" {
			revs, _ := s.Store.ListRevisions(ctx, id)
			for _, r := range revs {
				if r.Rev == info.Revision {
					authorName = r.User
					if authorName == "" {
						authorName = r.IP
					}
					break
				}
			}
		}
	}
	title := string(id)
	return pageValue(id, rev, info, title, hash, authorName), nil
}

// sGetPageHistory implements core.getPageHistory.
func sGetPageHistory(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument page"}
	}
	first := int64(0)
	if len(args) > 1 {
		first = args[1].phpInt()
	}
	id, err := checkPage(ctx, s, args[0].phpString(), 0, false, 1)
	if err != nil {
		return Nil(), err
	}
	revs, err := s.Store.ListRevisions(ctx, id)
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	// Enrich from the raw changelog so IP / size-change are real values
	// (F15). Store.ListRevisions only carries user and summary.
	changes := readPageChanges(s, id)
	changeByRev := make(map[int64]storage.ChangesEntry, len(changes))
	for _, e := range changes {
		changeByRev[e.Date] = e
	}
	for i := range revs {
		if e, ok := changeByRev[revs[i].Rev]; ok {
			revs[i].IP = e.IP
			revs[i].Size = e.SizeChange
			revs[i].Type = e.Type
		}
	}
	// PHP getRevisions($first - 1, $conf['recent']) skips the current revision
	// and returns the changelog in reverse order. "first" counts changelog
	// lines from newest, so skip that many before collecting "recent" entries.
	if first < 0 {
		first = 0
	}
	limit := s.Config.Recent
	if limit <= 0 {
		limit = 20
	}
	items := make([]Value, 0, limit)
	skipped := int64(0)
	// Store.ListRevisions returns entries newest-first; PHP's
	// PageChangeLog::getRevisions() also returns newest-first. Do not
	// reverse here (D#4).
	for _, r := range revs {
		if r.Rev == 0 {
			continue
		}
		if skipped < first {
			skipped++
			continue
		}
		items = append(items, changeValue(string(id), r))
		if len(items) >= limit {
			break
		}
	}
	return Array(items...), nil
}

func sGetPageLinks(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument page"}
	}
	id, err := checkPage(ctx, s, args[0].phpString(), 0, true, 1)
	if err != nil {
		return Nil(), err
	}
	text, err := s.Store.ReadPage(ctx, id, 0)
	if err != nil {
		return Nil(), &RemoteError{Code: 121, Message: "The requested page (revision) does not exist"}
	}
	// DokuWiki's getPageLinks parses instructions and emits Link objects for
	// internal, external and interwiki links. Extract them from the source;
	// duplicates are intentionally kept.
	links := extractLinks(text, s.Config.BaseURL)
	out := make([]Value, 0, len(links))
	for _, l := range links {
		out = append(out, Struct(
			Member{"type", String(l.kind)},
			Member{"page", String(l.page)},
			Member{"href", String(l.href)},
		))
	}
	return Array(out...), nil
}

func sGetPageBackLinks(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument page"}
	}
	id, err := checkPage(ctx, s, args[0].phpString(), 0, false, 1)
	if err != nil {
		return Nil(), err
	}
	// Backlinks come from the metadata index; scan all pages and resolve
	// internal links against the target id.
	ids, err := readablePages(ctx, s)
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	target := string(id)
	out := make([]Value, 0)
	for _, candidate := range ids {
		text, err := s.Store.ReadPage(ctx, candidate, 0)
		if err != nil {
			continue
		}
		if strings.Contains(text, "[["+target) || strings.Contains(text, "[["+target+"|") ||
			strings.Contains(text, "[:"+target+":") {
			out = append(out, String(string(candidate)))
		}
	}
	return Array(out...), nil
}

// sListPages implements core.listPages($namespace, $depth, $hash).
func sListPages(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	ns := ""
	depth := int64(1)
	withHash := false
	if len(args) > 0 {
		ns = args[0].phpString()
	}
	if len(args) > 1 {
		depth = args[1].phpInt()
	}
	if len(args) > 2 {
		withHash = args[2].phpBool()
	}
	cleaned := cleanID(ns)
	// depth 0 with empty namespace is the indexed "all pages" shortcut:
	// PHP returns only pages that have been indexed (data/index/pages.index).
	var ids []wiki.PageID
	fromIndex := false
	if cleaned == "" && depth == 0 {
		indexed, err := readPageIndex(s)
		if err == nil {
			ids = indexed
			fromIndex = true
		} else {
			ids, err = s.Store.ListPages(ctx, "")
			if err != nil {
				return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
			}
		}
	} else {
		ids, err = s.Store.ListPages(ctx, cleaned)
		if err != nil {
			return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
		}
	}
	if !fromIndex {
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	}
	items := make([]Value, 0, len(ids))
	for _, id := range ids {
		info, err := s.Store.PageInfo(ctx, id)
		if err != nil || !info.Exists {
			continue
		}
		text, _ := s.Store.ReadPage(ctx, id, 0)
		hash := ""
		if withHash {
			sum := md5.Sum([]byte(phpcompat.Trim(text)))
			hash = hex.EncodeToString(sum[:])
		}
		rev := info.Revision
		if info.ModTime > rev {
			rev = info.ModTime
		}
		if rev == 0 {
			rev = info.ModTime
		}
		items = append(items, pageValue(id, rev, info, string(id), hash, ""))
	}
	return Array(items...), nil
}

// readPageIndex reads DokuWiki's data/index/page.idx (the Indexer's "all
// pages" index) used by the depth=0 shortcut and wiki.getAllPages. Each line
// is one page id in insertion order.
func readPageIndex(s *Server) ([]wiki.PageID, error) {
	store, ok := s.Store.(interface{ DataDir() string })
	if !ok {
		return nil, fmt.Errorf("store has no data dir")
	}
	data, err := readFile(store.DataDir(), "index", "page.idx")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	ids := make([]wiki.PageID, 0, len(lines))
	for _, line := range lines {
		line = phpcompat.Trim(line)
		if line == "" {
			continue
		}
		ids = append(ids, wiki.PageID(line))
	}
	// PHP's Indexer::getAllPages() preserves the page.idx insertion order;
	// callers that need a different order sort explicitly.
	return ids, nil
}

// sSearchPages and sLegacySearch mirror DokuWiki's fulltext search. Scores,
// snippets and titles come from wiki.Store.Search, which ports the PHP
// fulltext indexer's tokenization, scoring and snippet extraction.
func sSearchPages(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument query"}
	}
	hits, err := s.Store.Search(ctx, args[0].phpString())
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	items := make([]Value, 0, len(hits))
	for _, hit := range hits {
		info := pageInfo(ctx, s, hit.ID, 0)
		title := hit.Title
		if !s.Config.UseHeading {
			title = string(hit.ID)
		}
		// PageHit inherits Page's fields, then adds score and snippet.
		v := pageValue(hit.ID, 0, info, title, "", "")
		members := v.Members()
		members = append(members,
			Member{"score", Int(int64(hit.Score))},
			Member{"snippet", String(hit.Snippet)},
		)
		items = append(items, Struct(members...))
	}
	return Array(items...), nil
}

func sLegacySearch(ctx context.Context, args []Value) (Value, error) {
	hits, err := sSearchPages(ctx, args)
	if err != nil {
		return Nil(), err
	}
	out := make([]Value, 0)
	for _, hit := range hits.List() {
		id, _ := hit.Get("id")
		score, _ := hit.Get("score")
		rev, _ := hit.Get("revision")
		size, _ := hit.Get("size")
		snippet, _ := hit.Get("snippet")
		title, _ := hit.Get("title")
		out = append(out, Struct(
			Member{"id", id},
			Member{"score", score},
			Member{"rev", rev},
			Member{"lastModified", DateUnix(rev.phpInt())},
			Member{"size", size},
			Member{"snippet", snippet},
			Member{"title", title},
		))
	}
	return Array(out...), nil
}

func sGetRecentPageChanges(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	timestamp := int64(0)
	if len(args) > 0 {
		timestamp = args[0].phpInt()
	}
	entries, err := readGlobalChanges(s, "changes")
	if err != nil {
		// Fixture data directories may lack the global changelog; fall back
		// to per-page changelogs so IP / author remain real values (F15).
		ids, listErr := s.Store.ListPages(ctx, "")
		if listErr == nil {
			for _, id := range ids {
				for _, e := range readPageChanges(s, id) {
					entries = append(entries, e)
				}
			}
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Date > entries[j].Date })
	}
	items := make([]Value, 0)
	// getRecentsSince() keeps only the newest change per page (D#10).
	seen := make(map[string]bool)
	for _, e := range entries {
		if e.Date < timestamp {
			continue
		}
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		items = append(items, changeValue(e.ID, wiki.Revision{
			Rev: e.Date, User: e.User, IP: e.IP, Sum: e.Summary, Type: e.Type, Size: e.SizeChange,
		}))
		if len(items) >= s.Config.Recent {
			break
		}
	}
	// getRecentsSince() returns array_reverse($recent): the changelog is
	// scanned newest-first to pick the newest change per page, then the
	// collected entries are reversed so callers receive them oldest-first.
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	return Array(items...), nil
}

func sGetAllPages(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	ids, err := readPageIndex(s)
	if err != nil {
		ids, err = s.Store.ListPages(ctx, "")
		if err != nil {
			return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
		}
	}
	out := make([]Value, 0, len(ids))
	for _, id := range ids {
		info, err := s.Store.PageInfo(ctx, id)
		if err != nil || !info.Exists {
			continue
		}
		out = append(out, Struct(
			Member{"id", String(string(id))},
			Member{"perms", Int(int64(info.Permission))},
			Member{"size", Int(info.Size)},
			Member{"lastModified", DateUnix(info.Revision)},
		))
	}
	return Array(out...), nil
}

// sGetPagelist implements dokuwiki.getPagelist($ns, $opts).
func sGetPagelist(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	ns := ""
	if len(args) > 0 {
		ns = args[0].phpString()
	}
	opts := Struct()
	if len(args) > 1 && args[1].kind == kindStruct {
		opts = args[1]
	}
	withHash := false
	if v, ok := opts.Get("hash"); ok {
		withHash = v.phpBool()
	}
	depth := int64(1)
	if v, ok := opts.Get("depth"); ok {
		depth = v.phpInt()
	}
	var ids []wiki.PageID
	// D-6: ns='' with depth=0 means "indexed pages only" in PHP's
	// dokuwiki.getPagelist; otherwise the namespace tree is walked.
	fromIndex := false
	if cleanID(ns) == "" && depth == 0 {
		if indexed, err := readPageIndex(s); err == nil {
			ids = indexed
			fromIndex = true
		} else {
			ids, err = s.Store.ListPages(ctx, "")
		}
	} else {
		ids, err = s.Store.ListPages(ctx, cleanID(ns))
	}
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	if !fromIndex {
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	}
	items := make([]Value, 0, len(ids))
	for _, id := range ids {
		info, err := s.Store.PageInfo(ctx, id)
		if err != nil || !info.Exists {
			continue
		}
		text, _ := s.Store.ReadPage(ctx, id, 0)
		hash := ""
		if withHash {
			sum := md5.Sum([]byte(phpcompat.Trim(text)))
			hash = hex.EncodeToString(sum[:])
		}
		rev := info.Revision
		if info.ModTime > rev {
			rev = info.ModTime
		}
		if rev == 0 {
			rev = info.ModTime
		}
		items = append(items, Struct(
			Member{"id", String(string(id))},
			Member{"perms", Int(int64(info.Permission))},
			Member{"size", Int(info.Size)},
			Member{"rev", Int(rev)},
			Member{"mtime", Int(rev)},
			Member{"hash", String(hash)},
		))
	}
	return Array(items...), nil
}

// cleanText mirrors cleanText(): normalize CR/CRLF line endings to LF.
func cleanText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return text
}

// editMetadata builds a PageEdit from the current request context.
func editMetadata(ctx context.Context, s *Server, summary string, minor bool) wiki.PageEdit {
	p := currentPrincipal(ctx, s)
	return wiki.PageEdit{
		User: p.User, Summary: summary, Minor: minor, Timestamp: currentUnix(),
	}
}

// sSavePage implements core.savePage.
func sSavePage(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 2 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument text"}
	}
	summary := ""
	if len(args) > 2 {
		summary = args[2].phpString()
	}
	minor := len(args) > 3 && args[3].phpBool()
	id, err := checkPage(ctx, s, args[0].phpString(), 0, false, 2)
	if err != nil {
		return Nil(), err
	}
	text := cleanText(args[1].phpString())
	exists, err := s.Store.PageExists(ctx, id, 0)
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	if !exists && phpcompat.Trim(text) == "" {
		return Nil(), &RemoteError{Code: 132, Message: "Refusing to write an empty new wiki page"}
	}
	if exists && text == "" && summary == "" {
		summary = s.Config.Deleted
	}
	if !exists && summary == "" {
		summary = s.Config.Created
	}
	edit := editMetadata(ctx, s, summary, minor)
	edit.IsCreate = !exists
	edit.IsDelete = text == ""
	if text == "" {
		if err := s.Store.DeletePage(ctx, id, edit); err != nil {
			return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
		}
	} else if err := s.Store.WritePage(ctx, id, text, edit); err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	return Bool(true), nil
}

// sPutPage implements wiki.putPage($id, $text, $params = []).
func sPutPage(ctx context.Context, args []Value) (Value, error) {
	summary := ""
	minor := false
	if len(args) > 2 && args[2].kind == kindStruct {
		if v, ok := args[2].Get("sum"); ok {
			summary = v.phpString()
		}
		if v, ok := args[2].Get("minor"); ok {
			minor = v.phpBool()
		}
	}
	return sSavePage(ctx, []Value{args[0], args[1], String(summary), Bool(minor)})
}

// sAppendPage implements core.appendPage.
func sAppendPage(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 2 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument text"}
	}
	summary := ""
	if len(args) > 2 {
		summary = args[2].phpString()
	}
	minor := len(args) > 3 && args[3].phpBool()
	current, err := s.Store.ReadPage(ctx, wiki.PageID(cleanID(args[0].phpString())), 0)
	if err != nil {
		current = ""
	}
	return sSavePage(ctx, []Value{args[0], String(current + args[1].phpString()), String(summary), Bool(minor)})
}

func sLegacyAppendPage(ctx context.Context, args []Value) (Value, error) {
	summary := ""
	minor := false
	if len(args) > 2 && args[2].kind == kindStruct {
		if v, ok := args[2].Get("sum"); ok {
			summary = v.phpString()
		}
		if v, ok := args[2].Get("minor"); ok {
			minor = v.phpBool()
		}
	}
	ok, err := sAppendPage(ctx, []Value{args[0], args[1], String(summary), Bool(minor)})
	if err != nil {
		return Nil(), err
	}
	if ok.phpBool() {
		return String(cleanID(args[0].phpString())), nil
	}
	return ok, nil
}

// sLockPages / sUnlockPages mirror core.lockPages/unlockPages.
func sLockPages(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 || args[0].kind != kindArray {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument pages"}
	}
	out := make([]Value, 0)
	for _, v := range args[0].List() {
		id := cleanID(v.phpString())
		if id == "" {
			continue
		}
		locked, err := s.Store.IsLocked(ctx, wiki.PageID(id))
		if err != nil || locked {
			continue
		}
		unlock, err := s.Store.Lock(ctx, wiki.PageID(id))
		if err != nil || unlock == nil {
			continue
		}
		out = append(out, String(id))
		_ = unlock
	}
	return Array(out...), nil
}

func sUnlockPages(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 || args[0].kind != kindArray {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument pages"}
	}
	out := make([]Value, 0)
	for _, v := range args[0].List() {
		id := cleanID(v.phpString())
		if id == "" {
			continue
		}
		if err := unlockPage(ctx, s, wiki.PageID(id)); err != nil {
			continue
		}
		out = append(out, String(id))
	}
	return Array(out...), nil
}

func sSetLocks(ctx context.Context, args []Value) (Value, error) {
	if len(args) < 1 || args[0].kind != kindStruct {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument set"}
	}
	set := args[0]
	lockArr, _ := set.Get("lock")
	unlockArr, _ := set.Get("unlock")
	locked, err := sLockPages(ctx, []Value{lockArr})
	if err != nil {
		return Nil(), err
	}
	unlocked, err := sUnlockPages(ctx, []Value{unlockArr})
	if err != nil {
		return Nil(), err
	}
	lockFail := arrayDiff(lockArr, locked)
	unlockFail := arrayDiff(unlockArr, unlocked)
	return Struct(
		Member{"locked", locked},
		Member{"lockfail", lockFail},
		Member{"unlocked", unlocked},
		Member{"unlockfail", unlockFail},
	), nil
}

func arrayDiff(all, subset Value) Value {
	out := make([]Value, 0)
	for _, v := range all.List() {
		found := false
		for _, u := range subset.List() {
			if u.phpString() == v.phpString() {
				found = true
				break
			}
		}
		if !found {
			out = append(out, v)
		}
	}
	return Array(out...)
}

// sACLCheck implements core.aclCheck and wiki.aclCheck. Checking another
// user's permissions is restricted to superusers (error 114).
func sACLCheck(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument page"}
	}
	id, err := checkPage(ctx, s, args[0].phpString(), 0, false, 0)
	if err != nil {
		return Nil(), err
	}
	user := ""
	if len(args) > 1 && args[1].kind != kindNil {
		user = args[1].phpString()
	}
	if user == "" {
		if s.Auth == nil {
			return Int(8), nil
		}
		return Int(int64(s.Auth.CheckAccess(ctx, id, currentPrincipal(ctx, s)))), nil
	}
	current := ""
	if u, ok := remoteUser(ctx); ok {
		current = u
	}
	if s.Auth != nil {
		p := s.Auth.WhoAmI(ctx)
		if current == "" {
			current = p.User
		}
	}
	admin := isAdmin(ctx, s)
	if !admin && cleanUser(user) != cleanUser(current) {
		return Nil(), &AccessDeniedError{RemoteError{
			Code: 114, Message: "Only admins are allowed to check ACL for other users",
		}}
	}
	// PHP resolves the *target* user's groups via $auth->getUserData() when
	// no explicit groups were supplied. The caller's groups must never be
	// substituted, and the caller's admin flag must not be copied onto the
	// target principal (that would force access to 8).
	groups := make([]string, 0)
	if len(args) > 2 && args[2].kind != kindNil {
		switch args[2].kind {
		case kindArray:
			for _, g := range args[2].List() {
				groups = append(groups, g.phpString())
			}
		case kindString:
			// legacyAclCheck casts the groups argument to string.
			if args[2].phpString() != "" {
				groups = append(groups, args[2].phpString())
			}
		}
	}
	if len(groups) == 0 && s.Auth != nil {
		if info, ok := s.Auth.UserInfo(ctx, user); ok {
			groups = append(groups, info.Groups...)
		}
	}
	targetAdmin := false
	if s.Auth != nil {
		targetAdmin = s.Auth.IsAdmin(wiki.Principal{User: user, Groups: groups})
	}
	p := wiki.Principal{User: user, Groups: groups, Admin: targetAdmin}
	if s.Auth == nil {
		return Int(8), nil
	}
	return Int(int64(s.Auth.CheckAccess(ctx, id, p))), nil
}

func sLegacyACLCheck(ctx context.Context, args []Value) (Value, error) {
	// PHP casts both optional arguments to string; a string of groups is
	// passed through as a one-element group list.
	normalized := make([]Value, len(args))
	for i, a := range args {
		normalized[i] = a
	}
	if len(normalized) > 2 && normalized[2].kind == kindString {
		normalized[2] = String(normalized[2].phpString())
	}
	return sACLCheck(ctx, normalized)
}

// sLogin mirrors ApiCore::login(): with ACL enabled PHP returns a boolean
// (true on success, false on failure). Without useacl or without an auth
// backend PHP returns the integer 0.
func sLogin(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if !s.Config.UseACL || s.Auth == nil || len(args) < 2 {
		return Int(0), nil
	}
	user := stripControl(args[0].phpString())
	pass := stripControl(args[1].phpString())
	ok, err := s.Auth.Login(ctx, user, pass)
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	return Bool(ok), nil
}

// sLogoff mirrors ApiCore::logoff(): 1 when an auth backend is available,
// otherwise 0.
func sLogoff(ctx context.Context, _ []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if !s.Config.UseACL || s.Auth == nil {
		return Int(0), nil
	}
	if err := s.Auth.Logoff(ctx); err != nil {
		return Int(0), nil
	}
	return Int(1), nil
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

func sWhoAmI(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	p := currentPrincipal(ctx, s)
	if p.User == "" {
		return Nil(), &AccessDeniedError{RemoteError{Code: faultAccessDenied, Message: "No user available"}}
	}
	// php User::__construct() fills name/mail/groups from USERINFO (or the
	// auth backend) and derives isadmin/ismanager with auth_isadmin() and
	// auth_isManager(). Use the same wiki.Auth so API and web UI agree.
	name, mail := p.Name, p.Mail
	if s.Auth != nil {
		if info, ok := s.Auth.UserInfo(ctx, p.User); ok {
			if name == "" {
				name = info.Name
			}
			if mail == "" {
				mail = info.Mail
			}
			if len(p.Groups) == 0 {
				p.Groups = info.Groups
			}
			p.Admin = s.Auth.IsAdmin(p)
			p.Manager = s.Auth.IsManager(p)
		} else {
			p.Admin = s.Auth.IsAdmin(p)
			p.Manager = s.Auth.IsManager(p)
		}
	}
	groups := make([]Value, 0, len(p.Groups))
	for _, g := range p.Groups {
		groups = append(groups, String(g))
	}
	return Struct(
		Member{"login", String(p.User)},
		Member{"name", String(name)},
		Member{"mail", String(mail)},
		Member{"groups", Array(groups...)},
		Member{"isadmin", Bool(p.Admin)},
		Member{"ismanager", Bool(p.Manager)},
	), nil
}

// isAdmin reports whether the current request principal is a superuser,
// mirroring PHP's auth_isadmin(). It delegates to wiki.Auth.IsAdmin (which
// checks the superuser rule and the principal's Admin flag) rather than to
// Config.Superuser, whose empty value would otherwise mean "no admins".
func isAdmin(ctx context.Context, s *Server) bool {
	if s.Auth != nil {
		return s.Auth.IsAdmin(currentPrincipal(ctx, s))
	}
	return s.Config.IsAdmin
}

// sCreateUser mirrors LegacyApiCore::legacyCreateUser(): only admins may
// create users, and the auth backend must support addUser.
func sCreateUser(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if !isAdmin(ctx, s) {
		return Nil(), &AccessDeniedError{RemoteError{Code: 114, Message: "Only admins are allowed to create users"}}
	}
	if s.Auth == nil || len(args) < 1 || args[0].kind != kindStruct {
		return Nil(), &AccessDeniedError{RemoteError{Code: 114, Message: "Authentication backend can't do addUser"}}
	}
	structVal := args[0]
	get := func(name string) string {
		v, ok := structVal.Get(name)
		if !ok || v.kind == kindNil {
			return ""
		}
		return v.phpString()
	}
	user := cleanUser(get("user"))
	password := get("password")
	name := get("name")
	email := get("mail")
	// PHP's authplain createUser expects a comma-separated group string.
	// A string groups value passes through; an array is joined element by
	// element with phpString() semantics (F06).
	groups := ""
	if gv, ok := structVal.Get("groups"); ok && gv.kind != kindNil {
		if gv.kind == kindArray {
			parts := make([]string, 0, len(gv.List()))
			for _, item := range gv.List() {
				parts = append(parts, item.phpString())
			}
			groups = strings.Join(parts, ",")
		} else {
			groups = gv.phpString()
		}
	}
	if user == "" {
		return Nil(), &RemoteError{Code: 401, Message: "Empty or invalid user given"}
	}
	if name == "" {
		return Nil(), &RemoteError{Code: 402, Message: "Empty or invalid user name given"}
	}
	if email == "" || !strings.Contains(email, "@") {
		return Nil(), &RemoteError{Code: 403, Message: "Empty or invalid mail address given"}
	}
	if err := s.Auth.CreateUser(ctx, user, password, name, email, groups); err != nil {
		switch {
		case errors.Is(err, auth.ErrUserExists):
			return Bool(false), nil
		case errors.Is(err, auth.ErrInvalidUser):
			return Nil(), &RemoteError{Code: 401, Message: "Empty or invalid user given"}
		case errors.Is(err, auth.ErrInvalidName):
			return Nil(), &RemoteError{Code: 402, Message: "Empty or invalid user name given"}
		case errors.Is(err, auth.ErrInvalidMail):
			return Nil(), &RemoteError{Code: 403, Message: "Empty or invalid mail address given"}
		default:
			return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
		}
	}
	return Bool(true), nil
}

// sDeleteUsers mirrors LegacyApiCore::legacyDeleteUsers().
func sDeleteUsers(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if !isAdmin(ctx, s) {
		return Nil(), &AccessDeniedError{RemoteError{Code: 114, Message: "Only admins are allowed to delete users"}}
	}
	if s.Auth == nil || len(args) < 1 || args[0].kind != kindArray {
		return Bool(false), nil
	}
	users := []string{}
	for _, v := range args[0].List() {
		users = append(users, v.phpString())
	}
	deleted, err := s.Auth.DeleteUsers(ctx, users)
	if err != nil {
		return Bool(false), nil
	}
	return Bool(len(deleted) > 0), nil
}

// readFile joins dataDir and a relative path and reads the file.
func readFile(dataDir string, parts ...string) ([]byte, error) {
	return osReadFile(joinPath(dataDir, parts...))
}

// sGetPageLinks/sSearchPages use these helpers defined in files_io.go.
var _ = http.MethodGet
var _ = strconv.Itoa
var _ = time.Now
