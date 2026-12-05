package api

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/storage"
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
	cleanNS := cleanID(ns)
	ids, err := s.Store.ListMedia(ctx, ns)
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	sort.Strings(ids)
	// PHP's search() calls search_media() with a depth check on directories:
	// substr_count($file, '/') >= $opts['depth'] stops recursion. Files in
	// the requested namespace are listed regardless of depth (search_media
	// has no depth check for files); deeper files need every ancestor
	// directory below the limit.
	nsColons := strings.Count(cleanNS, ":")
	var re *regexp.Regexp
	if pattern != "" {
		re = compilePHPattern(pattern)
		if re == nil {
			// PHP's @preg_match() suppresses the warning and returns false,
			// which search_media() treats as "no match".
			return Array(), nil
		}
	}
	items := make([]Value, 0, len(ids))
	for _, id := range ids {
		if depth > 0 {
			colons := strings.Count(id, ":")
			// A file directly in the requested namespace has one extra ':'
			// for the filename separator. An empty base namespace gets a
			// leading '/' from search(), adding one to relative path depth.
			inBase := colons == 0 && cleanNS == ""
			if cleanNS != "" {
				inBase = colons == nsColons+1
			}
			if !inBase {
				required := colons
				if cleanNS == "" {
					required++
				}
				if int64(required) > depth {
					continue
				}
			}
		}
		if re != nil && !re.MatchString(id) {
			continue
		}
		info, err := s.Store.MediaInfo(ctx, id, 0)
		if err != nil || !info.Exists {
			continue
		}
		hash := ""
		if withHash {
			data, _ := s.Store.ReadMedia(ctx, id, 0)
			sum := md5.Sum(data)
			hash = hex.EncodeToString(sum[:])
		}
		items = append(items, mediaValue(id, 0, info, hash, ""))
	}
	return Array(items...), nil
}

// compilePHPattern converts a PCRE pattern with delimiters and modifiers into
// a Go regexp. Unsupported patterns return nil, matching PHP's @preg_match().
func compilePHPattern(pattern string) *regexp.Regexp {
	if len(pattern) < 2 {
		return nil
	}
	delim := pattern[0]
	switch delim {
	case '[', '{', '(', '<':
		// Paired delimiters are not used by DokuWiki callers.
		return nil
	}
	last := strings.LastIndexByte(pattern, delim)
	if last <= 0 {
		return nil
	}
	body := pattern[1:last]
	mods := pattern[last+1:]
	prefix := ""
	for _, m := range mods {
		switch m {
		case 'i':
			prefix += "i"
		case 's':
			prefix += "s"
		case 'm':
			prefix += "m"
		case 'U':
			prefix += "U"
		case 'u':
			// Go regexps are UTF-8 by default.
		default:
			return nil
		}
	}
	if prefix != "" {
		body = "(?" + prefix + ")" + body
	}
	re, err := regexp.Compile(body)
	if err != nil {
		return nil
	}
	return re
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
	rev = s.currentMediaRev(ctx, id, rev)
	data, err := s.Store.ReadMedia(ctx, id, rev)
	if err != nil {
		return Nil(), &RemoteError{Code: 221, Message: "The requested media file (revision) does not exist"}
	}
	return String(base64.StdEncoding.EncodeToString(data)), nil
}

// currentMediaRev mirrors ApiCore::isCurrentMediaRev(): asking for the
// current file's mtime is normalized to revision 0 so the live file is used.
func (s *Server) currentMediaRev(ctx context.Context, id string, rev int64) int64 {
	if rev == 0 {
		return 0
	}
	info, err := s.Store.MediaInfo(ctx, id, 0)
	if err == nil && info.Exists && info.ModTime == rev {
		return 0
	}
	return rev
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
	rev = s.currentMediaRev(ctx, id, rev)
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
	if author {
		authorName = mediaAuthor(ctx, s, id, info.ModTime)
	}
	return mediaValue(id, rev, info, hash, authorName), nil
}

// mediaAuthor returns the user or IP recorded in the media changelog for rev.
func mediaAuthor(ctx context.Context, s *Server, id string, rev int64) string {
	entries, _ := readGlobalChanges(s, "media")
	for _, e := range entries {
		if e.Date == rev && e.ID == id {
			if e.User != "" {
				return e.User
			}
			return e.IP
		}
	}
	return ""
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
	first := int64(0)
	if len(args) > 1 {
		first = args[1].phpInt()
	}
	if first < 0 {
		first = 0
	}
	id, err := checkMedia(ctx, s, args[0].phpString(), 1)
	if err != nil {
		return Nil(), err
	}
	info, err := s.Store.MediaInfo(ctx, id, 0)
	if err != nil || !info.Exists {
		return Nil(), &RemoteError{Code: 221, Message: "The requested media file (revision) does not exist"}
	}
	// F07: read real MediaChange entries from the store's media changelog.
	// PHP skips the current revision ($first - 1), scans newest-first and
	// returns at most $conf['recent'] entries.
	revs, err := s.Store.ListMediaRevisions(ctx, id)
	if err != nil {
		return Nil(), &RemoteError{Code: faultInternal, Message: err.Error(), Cause: err}
	}
	limit := s.Config.Recent
	if limit <= 0 {
		limit = 20
	}
	// Enrich from the raw media changelog so IP/size-change are real values.
	changes := readMediaChanges(s, id)
	changeByRev := make(map[int64]storage.ChangesEntry, len(changes))
	for _, e := range changes {
		changeByRev[e.Date] = e
	}
	items := make([]Value, 0, limit)
	skipped, emitted := int64(0), 0
	// Store.ListMediaRevisions returns the changelog newest-first (PHP's
	// getRevisions() order), so scan forward.
	for i := 0; i < len(revs); i++ {
		r := revs[i]
		if r.Rev == 0 {
			continue
		}
		if skipped < first {
			skipped++
			continue
		}
		if e, ok := changeByRev[r.Rev]; ok {
			r.User, r.Sum, r.Size, r.Type = e.User, e.Summary, e.SizeChange, e.Type
		}
		items = append(items, mediaChangeValue(id, r, changeByRev[r.Rev].IP))
		emitted++
		if emitted >= limit {
			break
		}
	}
	return Array(items...), nil
}

// mediaChangeValue builds the PHP Response\MediaChange struct in insertion
// order: id, revision, author, ip, summary, type, sizechange.
func mediaChangeValue(id string, r wiki.MediaRevision, ip string) Value {
	author := r.User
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

// uploadMimeExtensions mirrors conf/mime.conf: only these extensions may be
// uploaded, exactly like media_save()'s getMimeTypes() whitelist.
var uploadMimeExtensions = map[string]bool{}

func init() {
	for _, ext := range strings.Fields("jpg jpeg gif png webp ico mp3 ogg wav webm ogv mp4 vtt tgz tar gz bz2 zip rar 7z pdf ps rpm deb doc xls ppt rtf docx xlsx pptx sxw sxc sxi sxd odc odf odg odi odp ods odt svg") {
		uploadMimeExtensions[ext] = true
	}
}

func mediaSaveError(msg string) error {
	return &RemoteError{Code: 236, Message: "Failed to save media: " + msg}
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
	id, aclErr := checkMedia(ctx, s, args[0].phpString(), 0)
	if id == "" {
		return Nil(), aclErr
	}
	// media_save() checks AUTH_UPLOAD itself and reports it as a 236 fault.
	if s.Auth != nil {
		perm := s.Auth.CheckAccess(ctx, wiki.PageID(mediaACLPath(id)), currentPrincipal(ctx, s))
		if perm < 8 {
			return Nil(), mediaSaveError("You don't have permissions to upload files.")
		}
	}
	encoded := strings.NewReplacer("\n", "", "\r", "", "-", "+", "_", "/", " ", "+").Replace(args[1].phpString())
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return Nil(), &RemoteError{Code: 234, Message: "Invalid base64 encoded data"}
	}
	if len(data) == 0 {
		return Nil(), &RemoteError{Code: 235, Message: "Empty file given"}
	}
	dot := strings.LastIndexByte(id, '.')
	if dot < 0 || !uploadMimeExtensions[strings.ToLower(id[dot+1:])] {
		return Nil(), mediaSaveError("Upload denied. This file extension is forbidden!")
	}
	info, err := s.Store.MediaInfo(ctx, id, 0)
	if err == nil && info.Exists && !overwrite {
		return Nil(), mediaSaveError("File already exists. Nothing done.")
	}
	if msg := mediaContentCheck(id, data); msg != "" {
		return Nil(), mediaSaveError(msg)
	}
	edit := editMetadata(ctx, s, "", false)
	if err := s.Store.WriteMedia(ctx, id, data, edit); err != nil {
		return Nil(), mediaSaveError(err.Error())
	}
	return Bool(true), nil
}

// mediaContentCheck ports media_contentcheck(): XSS-looking markup in the
// first 256 bytes is rejected, and GIF/JPEG/PNG content must match its
// extension. No configurable upload size limit exists in DokuWiki core.
func mediaContentCheck(id string, data []byte) string {
	prefix := data
	if len(prefix) > 256 {
		prefix = prefix[:256]
	}
	xss := regexp.MustCompile(`(?i)<(script|a|img|html|body|iframe)[\s>]`)
	if xss.Match(prefix) {
		return "The upload was blocked for possibly malicious content."
	}
	ext := strings.ToLower(id[strings.LastIndexByte(id, '.')+1:])
	switch ext {
	case "gif":
		if !bytes.HasPrefix(data, []byte("GIF8")) {
			return "The uploaded content did not match the .gif file extension."
		}
	case "jpg", "jpeg":
		if !bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
			return "The uploaded content did not match the .jpg file extension."
		}
	case "png":
		if !bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
			return "The uploaded content did not match the .png file extension."
		}
	}
	return ""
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
		return Nil(), &RemoteError{Code: 233, Message: "Failed to delete media file"}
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
	result, err := legacyPageInfo(ctx, args[:1], rev, false)
	if err != nil {
		return Nil(), err
	}
	// PHP's legacyGetPageInfoVersion() returns $info->revision, which
	// ApiCore::getPageInfo() copies from the caller's $rev argument. Unlike
	// the other legacy wrappers, this preserves the input's PHP type: a
	// string revision stays a string on the IXR wire.
	version := revValFromArgs(args)
	if version.kind == kindNil {
		return result, nil
	}
	members := result.Members()
	out := make([]Member, len(members))
	copy(out, members)
	for i, m := range out {
		if m.Name == "version" {
			out[i] = Member{Name: m.Name, Value: version}
		}
	}
	return Struct(out...), nil
}

// revValFromArgs returns the raw revision argument when it carries a wire
// type that must be preserved by wiki.getPageInfoVersion (string/bool/float).
func revValFromArgs(args []Value) Value {
	if len(args) < 2 {
		return Nil()
	}
	switch args[1].kind {
	case kindString, kindBool, kindFloat:
		return args[1]
	default:
		return Nil()
	}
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
	// PHP's LegacyApiCore::legacyListLinks() indexes the Link response
	// objects as arrays, which throws:
	//   Cannot use object of type dokuwiki\Remote\Response\Link as array
	// Api::call() turns that Throwable into fault -32603.
	_, err := sGetPageLinks(ctx, args)
	if err != nil {
		return Nil(), err
	}
	return Nil(), &RemoteError{Code: faultInternal,
		Message: "Cannot use object of type dokuwiki\\Remote\\Response\\Link as array"}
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
		// F15: PHP reads the current file's ACL level and byte size.
		pageID := wiki.PageID(cleanID(id.phpString()))
		perms := 8
		sizeValue := Int(0)
		if s, err := serverFrom(ctx); err == nil {
			if s.Auth != nil {
				perms = s.Auth.CheckAccess(ctx, pageID, currentPrincipal(ctx, s))
			}
			if info, err := s.Store.PageInfo(ctx, pageID); err == nil {
				sizeValue = Int(info.Size)
				// PHP's @filesize(wikiFN()) returns false when the current
				// page file is absent (only a stale changelog entry exists),
				// and IXR encodes false as <boolean>0</boolean>. Distinguish
				// that from a real size=0 by checking Exists.
				if !info.Exists {
					sizeValue = Bool(false)
				}
				if info.Permission != 0 {
					perms = info.Permission
				}
			} else {
				sizeValue = Bool(false)
			}
		}
		out = append(out, Struct(
			Member{"name", id},
			Member{"lastModified", DateUnix(rev.phpInt())},
			Member{"author", author},
			Member{"version", rev},
			Member{"perms", Int(int64(perms))},
			Member{"size", sizeValue},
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
		// F15: real ACL level and media size like PHP's legacy wrapper.
		cleaned := cleanID(id.phpString())
		perms, size := 8, int64(0)
		if s, err := serverFrom(ctx); err == nil {
			if s.Auth != nil {
				perms = s.Auth.CheckAccess(ctx, wiki.PageID(mediaACLPath(cleaned)), currentPrincipal(ctx, s))
			}
			if info, err := s.Store.MediaInfo(ctx, cleaned, 0); err == nil && info.Exists {
				size = info.Size
			}
		}
		out = append(out, Struct(
			Member{"name", id},
			Member{"lastModified", DateUnix(rev.phpInt())},
			Member{"author", author},
			Member{"version", rev},
			Member{"perms", Int(int64(perms))},
			Member{"size", Int(size)},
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
