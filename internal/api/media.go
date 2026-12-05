package api

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/wiki"
)

func mediaACLPath(id string) string {
	ns := ""
	if i := strings.LastIndex(id, ":"); i >= 0 {
		ns = id[:i]
	}
	if ns == "" {
		return "*"
	}
	return ns + ":*"
}

func checkMedia(ctx context.Context, s *Server, id string, minAccess int) (string, error) {
	cleaned := cleanID(id)
	if cleaned == "" {
		return "", &RemoteError{Code: 231, Message: "Empty or invalid media ID given"}
	}
	if s.Auth != nil && minAccess > 0 {
		p := currentPrincipal(ctx, s)
		if perm := s.Auth.CheckAccess(ctx, wiki.PageID(mediaACLPath(cleaned)), p); perm < minAccess {
			return "", &AccessDeniedError{RemoteError{Code: 211, Message: "You are not allowed to read this media file"}}
		}
	}
	return cleaned, nil
}

func sListMedia(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	ns, pattern, depth, withHash := "", "", int64(1), false
	if len(args) > 0 {
		ns = args[0].phpString()
	}
	if len(args) > 1 {
		pattern = args[1].phpString()
	}
	if len(args) > 2 {
		depth = args[2].phpInt()
	}
	if len(args) > 3 {
		withHash = args[3].phpBool()
	}
	ids, err := s.Store.ListMedia(ctx, cleanID(ns))
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	sort.Strings(ids)
	items := make([]Value, 0, len(ids))
	for _, id := range ids {
		if pattern != "" {
			// PHP uses preg_match with delimiters; Go has no PCRE. A plain
			// substring match covers the common case without pretending to
			// support arbitrary regexes.
			needle := pattern
			if len(needle) >= 2 && needle[0] == needle[len(needle)-1] {
				needle = needle[1 : len(needle)-1]
			}
			if !strings.Contains(id, needle) {
				continue
			}
		}
		info, err := s.Store.MediaInfo(ctx, id, 0)
		if err != nil || !info.Exists {
			continue
		}
		data, _ := s.Store.ReadMedia(ctx, id, 0)
		hash := ""
		if withHash {
			sum := md5.Sum(data)
			hash = hex.EncodeToString(sum[:])
		}
		items = append(items, mediaValue(id, 0, info, hash, ""))
	}
	_ = depth
	return Array(items...), nil
}

func sGetMedia(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument media"}
	}
	rev := int64(0)
	if len(args) > 1 {
		rev = args[1].phpInt()
	}
	id, err := checkMedia(ctx, s, args[0].phpString(), 1)
	if err != nil {
		return Nil(), err
	}
	data, err := s.Store.ReadMedia(ctx, id, rev)
	if err != nil {
		return Nil(), &RemoteError{Code: 221, Message: "The requested media file (revision) does not exist"}
	}
	return String(base64.StdEncoding.EncodeToString(data)), nil
}

func sGetMediaInfo(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument media"}
	}
	rev := int64(0)
	if len(args) > 1 {
		rev = args[1].phpInt()
	}
	withHash := len(args) > 3 && args[3].phpBool()
	author := len(args) > 2 && args[2].phpBool()
	id, err := checkMedia(ctx, s, args[0].phpString(), 1)
	if err != nil {
		return Nil(), err
	}
	info, err := s.Store.MediaInfo(ctx, id, rev)
	if err != nil || !info.Exists {
		return Nil(), &RemoteError{Code: 221, Message: "The requested media file (revision) does not exist"}
	}
	hash := ""
	if withHash {
		data, _ := s.Store.ReadMedia(ctx, id, rev)
		sum := md5.Sum(data)
		hash = hex.EncodeToString(sum[:])
	}
	authorName := ""
	_ = author
	return mediaValue(id, rev, info, hash, authorName), nil
}

func sGetMediaUsage(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument media"}
	}
	id, err := checkMedia(ctx, s, args[0].phpString(), 1)
	if err != nil {
		return Nil(), err
	}
	info, err := s.Store.MediaInfo(ctx, id, 0)
	if err != nil || !info.Exists {
		return Nil(), &RemoteError{Code: 221, Message: "The requested media file (revision) does not exist"}
	}
	ids, err := s.Store.ListPages(ctx, "")
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	indexed := indexedPages(s)
	out := make([]Value, 0)
	for _, page := range ids {
		if !indexed[string(page)] {
			continue
		}
		text, err := s.Store.ReadPage(ctx, page, 0)
		if err != nil {
			continue
		}
		if reMediaUse(id).MatchString(text) {
			out = append(out, String(string(page)))
		}
	}
	return Array(out...), nil
}

func sGetMediaHistory(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument media"}
	}
	id, err := checkMedia(ctx, s, args[0].phpString(), 1)
	if err != nil {
		return Nil(), err
	}
	info, err := s.Store.MediaInfo(ctx, id, 0)
	if err != nil || !info.Exists {
		return Nil(), &RemoteError{Code: 221, Message: "The requested media file (revision) does not exist"}
	}
	return Array(), nil
}

func sGetRecentMediaChanges(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	timestamp := int64(0)
	if len(args) > 0 {
		timestamp = args[0].phpInt()
	}
	entries, err := readGlobalChanges(s, "media")
	if err != nil {
		return Array(), nil
	}
	items := make([]Value, 0)
	for _, e := range entries {
		if e.Date < timestamp {
			continue
		}
		items = append(items, Struct(
			Member{"id", String(e.ID)},
			Member{"revision", Int(e.Date)},
			Member{"author", String(e.User)},
			Member{"ip", String(e.IP)},
			Member{"summary", String(e.Summary)},
			Member{"type", String(e.Type)},
			Member{"sizechange", Int(e.SizeChange)},
		))
		if len(items) >= s.Config.Recent {
			break
		}
	}
	return Array(items...), nil
}

func sSaveMedia(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 2 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument base64"}
	}
	overwrite := len(args) > 2 && args[2].phpBool()
	id, err := checkMedia(ctx, s, args[0].phpString(), 4)
	if err != nil && id == "" {
		return Nil(), err
	}
	encoded := strings.NewReplacer("\n", "", "\r", "", "-", "+", "_", "/", " ", "+").Replace(args[1].phpString())
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return Nil(), &RemoteError{Code: 234, Message: "Invalid base64 encoded data"}
	}
	if len(data) == 0 {
		return Nil(), &RemoteError{Code: 235, Message: "Empty file given"}
	}
	info, err := s.Store.MediaInfo(ctx, id, 0)
	if err == nil && info.Exists && !overwrite {
		return Bool(false), nil
	}
	edit := editMetadata(ctx, s, "", false)
	if err := s.Store.WriteMedia(ctx, id, data, edit); err != nil {
		return Nil(), &RemoteError{Code: 236, Message: "Failed to save media: " + err.Error()}
	}
	return Bool(true), nil
}

func sDeleteMedia(ctx context.Context, args []Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument media"}
	}
	id, err := checkMedia(ctx, s, args[0].phpString(), 16)
	if err != nil {
		return Nil(), err
	}
	info, err := s.Store.MediaInfo(ctx, id, 0)
	if err != nil || !info.Exists {
		return Nil(), &RemoteError{Code: 221, Message: "The requested media file (revision) does not exist"}
	}
	edit := editMetadata(ctx, s, "", false)
	if err := s.Store.DeleteMedia(ctx, id, edit); err != nil {
		return Nil(), &RemoteError{Code: 236, Message: "Failed to delete media: " + err.Error()}
	}
	return Bool(true), nil
}

// legacy media wrappers
func sGetAttachments(ctx context.Context, args []Value) (Value, error) {
	media, err := sListMedia(ctx, args)
	if err != nil {
		return Nil(), err
	}
	out := make([]Value, 0)
	for _, m := range media.List() {
		id, _ := m.Get("id")
		rev, _ := m.Get("revision")
		size, _ := m.Get("size")
		perms, _ := m.Get("permission")
		hash, _ := m.Get("hash")
		isimg, _ := m.Get("isimage")
		out = append(out, Struct(
			Member{"id", id},
			Member{"perms", perms},
			Member{"size", size},
			Member{"rev", rev},
			Member{"lastModified", DateUnix(rev.phpInt())},
			Member{"mtime", DateUnix(rev.phpInt())},
			Member{"hash", hash},
			Member{"file", String(mediaBasename(id.phpString()))},
			Member{"writable", Bool(true)},
			Member{"isimg", isimg},
		))
	}
	return Array(out...), nil
}

func sGetAttachment(ctx context.Context, args []Value) (Value, error) {
	v, err := sGetMedia(ctx, args)
	if err != nil {
		return Nil(), err
	}
	data, err := base64.StdEncoding.DecodeString(v.phpString())
	if err != nil {
		return Nil(), err
	}
	return Base64(data), nil
}

func sGetAttachmentInfo(ctx context.Context, args []Value) (Value, error) {
	v, err := sGetMediaInfo(ctx, args)
	if err != nil {
		return Nil(), err
	}
	rev, _ := v.Get("revision")
	size, _ := v.Get("size")
	return Struct(
		Member{"lastModified", DateUnix(rev.phpInt())},
		Member{"size", size},
	), nil
}

func sPutAttachment(ctx context.Context, args []Value) (Value, error) {
	params := Struct()
	if len(args) > 2 && args[2].kind == kindStruct {
		params = args[2]
	}
	ow := Bool(false)
	if v, ok := params.Get("ow"); ok {
		ow = Bool(v.phpBool())
	}
	file := ""
	if len(args) > 1 {
		// PHP receives decoded binary data from IXR's <base64> type.
		if args[1].kind == kindBase64 {
			file = base64.StdEncoding.EncodeToString(args[1].bytes)
		} else {
			file = args[1].phpString()
		}
	}
	ok, err := sSaveMedia(ctx, []Value{args[0], String(file), ow})
	if err != nil {
		return Nil(), err
	}
	if ok.phpBool() {
		return String(cleanID(args[0].phpString())), nil
	}
	return ok, nil
}

func sDeleteAttachment(ctx context.Context, args []Value) (Value, error) {
	ok, err := sDeleteMedia(ctx, args)
	if err != nil {
		return Nil(), err
	}
	if ok.phpBool() {
		return Int(0), nil
	}
	return ok, nil
}

// legacy page info wrappers
func sLegacyGetPageInfo(ctx context.Context, args []Value) (Value, error) {
	return legacyPageInfo(ctx, args, 0, false)
}

func sLegacyGetPageInfoVersion(ctx context.Context, args []Value) (Value, error) {
	rev := int64(0)
	if len(args) > 1 {
		rev = args[1].phpInt()
	}
	return legacyPageInfo(ctx, args[:1], rev, false)
}

func legacyPageInfo(ctx context.Context, args []Value, rev int64, _ bool) (Value, error) {
	if len(args) < 1 {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument id"}
	}
	full, err := sGetPageInfo(ctx, []Value{args[0], Int(rev), Bool(false), Bool(false)})
	if err != nil {
		return Nil(), err
	}
	revVal, _ := full.Get("revision")
	author, _ := full.Get("author")
	return Struct(
		Member{"name", String(cleanID(args[0].phpString()))},
		Member{"lastModified", DateUnix(revVal.phpInt())},
		Member{"author", author},
		Member{"version", revVal},
	), nil
}

func sLegacyGetPageVersions(ctx context.Context, args []Value) (Value, error) {
	history, err := sGetPageHistory(ctx, args)
	if err != nil {
		return Nil(), err
	}
	out := make([]Value, 0)
	for _, change := range history.List() {
		author, _ := change.Get("author")
		ip, _ := change.Get("ip")
		typ, _ := change.Get("type")
		sum, _ := change.Get("summary")
		rev, _ := change.Get("revision")
		out = append(out, Struct(
			Member{"user", author},
			Member{"ip", ip},
			Member{"type", typ},
			Member{"sum", sum},
			Member{"modified", DateUnix(rev.phpInt())},
			Member{"version", rev},
		))
	}
	return Array(out...), nil
}

func sListLinks(ctx context.Context, args []Value) (Value, error) {
	links, err := sGetPageLinks(ctx, args)
	if err != nil {
		return Nil(), err
	}
	return links, nil
}

func sLegacyGetRecentChanges(ctx context.Context, args []Value) (Value, error) {
	changes, err := sGetRecentPageChanges(ctx, args)
	if err != nil {
		return Nil(), err
	}
	out := make([]Value, 0)
	for _, change := range changes.List() {
		id, _ := change.Get("id")
		rev, _ := change.Get("revision")
		author, _ := change.Get("author")
		out = append(out, Struct(
			Member{"name", id},
			Member{"lastModified", DateUnix(rev.phpInt())},
			Member{"author", author},
			Member{"version", rev},
			Member{"perms", Int(8)},
			Member{"size", Int(0)},
		))
	}
	return Array(out...), nil
}

func sLegacyGetRecentMediaChanges(ctx context.Context, args []Value) (Value, error) {
	changes, err := sGetRecentMediaChanges(ctx, args)
	if err != nil {
		return Nil(), err
	}
	out := make([]Value, 0)
	for _, change := range changes.List() {
		id, _ := change.Get("id")
		rev, _ := change.Get("revision")
		author, _ := change.Get("author")
		out = append(out, Struct(
			Member{"name", id},
			Member{"lastModified", DateUnix(rev.phpInt())},
			Member{"author", author},
			Member{"version", rev},
			Member{"perms", Int(8)},
			Member{"size", Int(0)},
		))
	}
	return Array(out...), nil
}

func mediaBasename(id string) string {
	if i := strings.LastIndex(id, ":"); i >= 0 {
		return id[i+1:]
	}
	return id
}

var _ = fmt.Sprintf
var _ = phpcompat.Trim
