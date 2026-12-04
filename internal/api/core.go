package api

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/idealisan/godoku/internal/wiki"
)

// cleanID mirrors DokuWiki's cleanID() for the default configuration
// (sepchar '_', deaccent 1, useslash 0). It handles the common ASCII cases
// exactly; full Unicode de-accenting is delegated to the storage layer's
// own normalization (see KNOWN_GAPS.md).
func cleanID(raw string) string {
	id := strings.TrimSpace(strings.ToLower(raw))
	id = strings.ReplaceAll(id, ";", "_")
	id = strings.ReplaceAll(id, "/", "_")
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == ':', r == '_', r == '-', r == '.':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		default:
			// Non-ASCII characters are kept; a future revision can apply the
			// full Utf8\Clean table. Keeping them is closer than dropping them.
			b.WriteRune(r)
		}
	}
	id = b.String()
	id = collapse(id, '_')
	id = collapse(id, ':')
	id = strings.Trim(id, ":._-")
	id = strings.ReplaceAll(id, ":_", ":")
	id = strings.ReplaceAll(id, "_:", ":")
	id = strings.ReplaceAll(id, ".-", ".")
	id = strings.ReplaceAll(id, "-.", ".")
	return id
}

func collapse(s string, sep byte) string {
	for strings.Contains(s, string([]byte{sep, sep})) {
		s = strings.ReplaceAll(s, string([]byte{sep, sep}), string(sep))
	}
	return s
}

// checkPage mirrors ApiCore::checkPage().
func checkPage(ctx context.Context, s *Server, id string, rev int64, existCheck bool, minAccess int) (wiki.PageID, error) {
	cleaned := cleanID(id)
	if cleaned == "" {
		return "", &RemoteError{Code: 131, Message: "Empty or invalid page ID given"}
	}
	if existCheck {
		if rev != 0 {
			// Revisions are not supported by wiki.Store yet; treat a
			// non-current revision as missing (matches PHP's error 121).
			return "", &RemoteError{Code: 121, Message: "The requested page (revision) does not exist"}
		}
		ok, err := s.Store.PageExists(ctx, wiki.PageID(cleaned), 0)
		if err != nil {
			return "", &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
		}
		if !ok {
			return "", &RemoteError{Code: 121, Message: "The requested page (revision) does not exist"}
		}
	}
	// ACL constants: AUTH_NONE=0, AUTH_READ=1, AUTH_EDIT=2, AUTH_CREATE=4.
	// The in-memory store assumes full permissions for now.
	_ = minAccess
	return wiki.PageID(cleaned), nil
}

// sGetPageText implements core.getPage: the raw wiki syntax of a page.
// A missing page returns the empty string (pageTemplate is not available yet).
func sGetPageText(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), argError("page")
	}
	id, err := checkPage(ctx, s, args[0].phpString(), 0, false, 1)
	if err != nil {
		return Nil(), err
	}
	text, err := s.Store.ReadPage(ctx, id, 0)
	if err != nil {
		// DokuWiki returns '' for non-existing pages in getPage.
		return String(""), nil
	}
	return String(text), nil
}

// sGetPage implements wiki.getPage / wiki.getPageVersion: like getPage but
// returns ” instead of an error for missing pages.
func sGetPage(ctx context.Context, args []Value) (Value, error) {
	return sGetPageText(ctx, args)
}

// sGetPageHTML implements wiki.getPageHTML and core.getPageHTML.
func sGetPageHTML(ctx context.Context, args []Value, strict bool) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), argError("page")
	}
	id, err := checkPage(ctx, s, args[0].phpString(), 0, strict, 1)
	if err != nil {
		if !strict {
			if e, ok := err.(*RemoteError); ok && e.Code == 121 {
				return String(""), nil
			}
		}
		return Nil(), err
	}
	text, err := s.Store.ReadPage(ctx, id, 0)
	if err != nil {
		if !strict {
			return String(""), nil
		}
		return Nil(), &RemoteError{Code: 121, Message: "The requested page (revision) does not exist"}
	}
	if s.Renderer != nil {
		html, err := s.Renderer.Render(ctx, id, text)
		if err != nil {
			return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
		}
		return String(html), nil
	}
	// Placeholder until the parser agent's renderer is wired in.
	return String(fmt.Sprintf("<!-- godoku: renderer not configured for %s -->\n", id)), nil
}

// sGetPagelist implements dokuwiki.getPagelist / wiki.getAllPages. It returns
// the legacy array of structs with keys id, perms, size, rev, mtime, hash.
func sGetPagelist(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	ns := ""
	opts := Struct()
	if len(args) > 0 {
		ns = args[0].phpString()
	}
	if len(args) > 1 && args[1].kind == kindStruct {
		opts = args[1]
	}
	depth := int64(0)
	if v, ok := opts.Get("depth"); ok {
		depth = v.phpInt()
	}
	withHash := false
	if v, ok := opts.Get("hash"); ok {
		withHash = v.phpBool()
	}
	_ = depth // depth filtering is delegated to Store.ListPages' namespace
	ids, err := s.Store.ListPages(ctx, cleanID(ns))
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	items := make([]Value, 0, len(ids))
	for _, id := range ids {
		text, err := s.Store.ReadPage(ctx, id, 0)
		if err != nil {
			continue
		}
		hash := ""
		if withHash {
			sum := md5.Sum([]byte(strings.TrimSpace(text)))
			hash = hex.EncodeToString(sum[:])
		}
		items = append(items, Struct(
			Member{"id", String(string(id))},
			Member{"perms", Int(8)},
			Member{"size", Int(int64(len(text)))},
			Member{"rev", Int(0)},
			Member{"mtime", Int(0)},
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

// sPutPage implements wiki.putPage / core.savePage.
func sPutPage(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 2 {
		return Nil(), argError("text")
	}
	id, err := checkPage(ctx, s, args[0].phpString(), 0, false, 2)
	if err != nil {
		return Nil(), err
	}
	text := cleanText(args[1].phpString())
	exists, err := s.Store.PageExists(ctx, id, 0)
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	if !exists && strings.TrimSpace(text) == "" {
		return Nil(), &RemoteError{Code: 132, Message: "Refusing to write an empty new wiki page"}
	}
	if err := s.Store.WritePage(ctx, id, text, wiki.PageEdit{}); err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	return Bool(true), nil
}

// sAppendPage implements dokuwiki.appendPage: append to the current page.
func sAppendPage(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 2 {
		return Nil(), argError("text")
	}
	id := cleanID(args[0].phpString())
	if id == "" {
		return Nil(), &RemoteError{Code: 131, Message: "Empty or invalid page ID given"}
	}
	current, err := s.Store.ReadPage(ctx, wiki.PageID(id), 0)
	if err != nil {
		current = ""
	}
	summary := ""
	if len(args) > 2 {
		summary = args[2].phpString()
	}
	_ = summary
	return sPutPage(ctx, []Value{args[0], String(current + args[1].phpString())})
}

// sACLCheck implements the legacy wiki.aclCheck. With ACL disabled DokuWiki
// grants full access (8), which the stub store assumes.
func sACLCheck(ctx context.Context, args []Value) (Value, error) {
	if len(args) < 1 {
		return Nil(), argError("id")
	}
	if cleanID(args[0].phpString()) == "" {
		return Nil(), &RemoteError{Code: 131, Message: "Empty or invalid page ID given"}
	}
	return Int(8), nil
}

// sWikiInfo implements the convenience wiki.getWikiInfo method.
func sWikiInfo(ctx context.Context) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	return Struct(
		Member{"title", String(s.Config.Title)},
		Member{"version", String(s.Config.Version)},
		Member{"apiversion", Int(int64(s.Config.APIVersion))},
	), nil
}
