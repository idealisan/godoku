package storage

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// Store implements wiki.Store against a DokuWiki data directory.
type Store struct {
	dataDir string
	cfg     IDConfig

	// pageLocks serializes writes to the same page. PHP allocates revisions,
	// archives the previous page and appends the changelog in one critical
	// section; without this mutex concurrent writers could read the same
	// "latest" revision, produce duplicate timestamps and overwrite each
	// other's attic files.
	pageLocks sync.Map // map[wiki.PageID]*sync.Mutex

	// lockTimeNS is the lock expiry in nanoseconds (0 = default 15 minutes),
	// mirroring conf['locktime'] used by checklock().
	lockTimeNS atomic.Int64
}

// pageLock returns the per-page mutex used to serialize a page's writes.
func (s *Store) pageLock(id wiki.PageID) *sync.Mutex {
	mu, _ := s.pageLocks.LoadOrStore(id, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

var _ wiki.Store = (*Store)(nil)

// NewStore creates a Store rooted at dataDir (the directory containing
// pages/, meta/, attic/ and locks/).
func NewStore(dataDir string) (*Store, error) {
	if dataDir == "" {
		return nil, errEmptyDataDir
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	return &Store{dataDir: abs}, nil
}

// NewStoreWithConfig is NewStore with explicit ID configuration.
func NewStoreWithConfig(dataDir string, cfg IDConfig) (*Store, error) {
	s, err := NewStore(dataDir)
	if err != nil {
		return nil, err
	}
	s.cfg = cfg
	return s, nil
}

// DataDir returns the configured data directory.
func (s *Store) DataDir() string { return s.dataDir }

// maxPageFileNameBytes is the largest encoded page filename we accept. POSIX
// NAME_MAX is 255 bytes; the encoded filename carries a ".txt" suffix (and
// attic/changelog files add more), so keep a safety margin. An ID whose file
// name would exceed this limit is treated as a missing page instead of being
// passed to the OS, which would fail with ENAMETOOLONG and surface as a 500.
const maxPageFileNameBytes = 200

func (s *Store) pagePath(id wiki.PageID) (string, error) {
	rel, err := PagePath(string(id), s.cfg)
	if err != nil {
		return "", err
	}
	// Check every path segment: any component longer than NAME_MAX makes all
	// file operations on this page fail with ENAMETOOLONG.
	for _, seg := range strings.Split(rel, "/") {
		if len(seg) > maxPageFileNameBytes {
			return "", fmt.Errorf("page %s: %w", id, errNotFound)
		}
	}
	return ResolvePagePathWithConfig(s.dataDir, string(id), s.cfg)
}

func checkCtx(ctx context.Context) error {
	if ctx == nil {
		return errors.New("storage: nil context")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}

// ReadPage returns the raw wiki source for id, byte-for-byte. When rev is
// non-zero the page is read from data/attic at that revision.
func (s *Store) ReadPage(ctx context.Context, id wiki.PageID, rev int64) (string, error) {
	if err := checkCtx(ctx); err != nil {
		return "", err
	}
	path, err := s.pagePath(id)
	if err != nil {
		return "", err
	}
	if rev != 0 {
		path, err = s.atticPath(id, rev)
		if err != nil {
			return "", err
		}
	}
	data, err := readWikiFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("read page %s: %w", id, errNotFound)
		}
		return "", &PathError{Op: "read", Path: path, Err: err}
	}
	return string(data), nil
}

// WritePage stores wiki source for id. It mirrors PageFile::saveWikiText():
// write the page, archive that revision, append a changelog entry and update
// the meta file, exactly like the PHP original. The .indexed marker is left
// absent because only PHP's indexer may claim a page is indexed.
func (s *Store) WritePage(ctx context.Context, id wiki.PageID, text string, edit wiki.PageEdit) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	return s.savePage(ctx, id, text, edit, false)
}

// DeletePage removes the page and records a delete revision.
func (s *Store) DeletePage(ctx context.Context, id wiki.PageID, edit wiki.PageEdit) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	return s.savePage(ctx, id, "", edit, true)
}

func (s *Store) savePage(ctx context.Context, id wiki.PageID, text string, edit wiki.PageEdit, forceDelete bool) error {
	cleaned := wiki.PageID(CleanIDWithConfig(string(id), s.cfg))
	if cleaned == "" {
		return errEmptyID
	}
	path, err := s.pagePath(cleaned)
	if err != nil {
		return err
	}

	mu := s.pageLock(cleaned)
	mu.Lock()
	defer mu.Unlock()

	// Determine change type the way PageFile::saveWikiText() does.
	exists, err := s.pageExists(cleaned, 0)
	if err != nil {
		return err
	}
	currentContent := ""
	currentSize := int64(0)
	if exists {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return &PathError{Op: "read", Path: path, Err: err}
		}
		currentContent = string(data)
		currentSize = int64(len(data))
	}
	if text == currentContent && !forceDelete {
		// PHP does nothing when content did not change.
		return nil
	}

	timestamp := edit.Timestamp
	if timestamp == 0 {
		timestamp = time.Now().Unix()
	}
	// PHP guarantees that two changes never share a timestamp. The changelog
	// is authoritative: bump past the newest recorded revision even when the
	// caller supplied an explicit timestamp.
	if entries, err := s.readChanges(cleaned); err == nil && len(entries) > 0 {
		if newest := entries[0].Date; timestamp <= newest {
			timestamp = newest + 1
		}
	}

	changeType := "E"
	switch {
	case edit.IsRevert:
		changeType = "R"
	case forceDelete || strings.TrimSpace(text) == "":
		changeType = "D"
	case !exists:
		changeType = "C"
	case edit.Minor:
		changeType = "M"
	}
	// Honour explicit flags when callers set them.
	if edit.IsCreate {
		changeType = "C"
	}
	if edit.IsDelete {
		changeType = "D"
	}

	summary := edit.Summary
	if summary == "" && changeType == "C" {
		summary = "created - external edit"
	}
	if summary == "" && changeType == "D" {
		summary = "deleted"
	}

	sizeChange := int64(len(text)) - currentSize
	if changeType == "D" {
		sizeChange = -currentSize
	}

	// --- write the current page file (or remove it on delete) ------------
	// PHP's PageFile::saveWikiText() writes the new content first and then
	// calls saveOldRevision(), which archives whatever is in the page file at
	// its current mtime. The changelog date is that same mtime, so after every
	// edit the newest revision is present in the attic and readable through
	// rawWiki($id, $rev). Deletion touches the file before archiving the old
	// content at the new revision, then unlinks it.
	if changeType == "D" {
		if exists {
			t := time.Unix(timestamp, 0)
			if err := os.Chtimes(path, t, t); err != nil {
				return &PathError{Op: "chtimes", Path: path, Err: err}
			}
			if err := s.writeAttic(cleaned, timestamp, []byte(currentContent)); err != nil {
				return err
			}
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return &PathError{Op: "remove", Path: path, Err: err}
		}
	} else {
		if err := atomicWrite(path, []byte(text), 0o644); err != nil {
			return err
		}
		// PHP io_saveFile does not chmod existing files; keep 0644 for new
		// files, including after tests recreate the directory.
		if err := os.Chmod(path, 0o644); err != nil {
			return &PathError{Op: "chmod", Path: path, Err: err}
		}
		if err := os.Chtimes(path, time.Unix(timestamp, 0), time.Unix(timestamp, 0)); err != nil {
			return &PathError{Op: "chtimes", Path: path, Err: err}
		}
		if err := s.writeAttic(cleaned, timestamp, []byte(text)); err != nil {
			return err
		}
	}

	// --- append local and global changelog lines -------------------------
	ip := "127.0.0.1"
	if edit.Target != "" {
		ip = edit.Target
	}
	entry := ChangesEntry{
		Date: timestamp, IP: ip, Type: changeType, ID: string(cleaned),
		User: edit.User, Summary: summary, Extra: "", SizeChange: sizeChange,
	}
	if err := s.appendChangelog(cleaned, entry); err != nil {
		return err
	}

	// --- update metadata -------------------------------------------------
	if err := s.updatePageMeta(ctx, cleaned, entry, changeType, exists, timestamp); err != nil {
		return err
	}

	// --- indexer marker --------------------------------------------------
	// PHP's Indexer::needsIndexing() trusts <id>.indexed and skips any page
	// whose marker carries the current INDEXER_VERSION. Since Go never writes
	// the real data/index files, writing that marker makes Go-created pages
	// invisible to PHP search forever. Leave it absent and clear any stale
	// marker written by an older Go build so PHP reindexes the page.
	// PHP's io_sweepNS() also removes namespaces emptied by a deletion.
	if changeType == "D" {
		s.sweepEmptyNamespaces(cleaned)
	}
	if indexed, err := s.metaPath(cleaned, ".indexed"); err == nil {
		_ = os.Remove(indexed)
	}
	return nil
}

// sweepEmptyNamespaces mirrors io_sweepNS($id, 'datadir'/'mediadir'): after a
// page deletion it removes every now-empty namespace directory, innermost
// first. A non-empty directory stops the sweep.
func (s *Store) sweepEmptyNamespaces(id wiki.PageID) {
	clean := CleanIDWithConfig(string(id), s.cfg)
	for ns := clean; ; {
		i := strings.LastIndex(ns, ":")
		if i < 0 {
			break
		}
		ns = ns[:i]
		rel, err := encodeFNSegment(strings.ReplaceAll(ns, ":", "/"), s.cfg.fnEncode())
		if err != nil {
			return
		}
		for _, base := range []string{"pages", "media"} {
			_ = os.Remove(filepath.Join(s.dataDir, base, filepath.FromSlash(rel)))
		}
	}
}

// PageExists reports whether a page file exists for id. When rev is non-zero
// it checks the attic instead, skipping deleted revisions like PHP does.
func (s *Store) PageExists(ctx context.Context, id wiki.PageID, rev int64) (bool, error) {
	if err := checkCtx(ctx); err != nil {
		return false, err
	}
	return s.pageExists(id, rev)
}

func (s *Store) pageExists(id wiki.PageID, rev int64) (bool, error) {
	path, err := s.pagePath(id)
	if err != nil {
		// An over-long ID is treated as missing, not as an I/O failure.
		if errors.Is(err, errNotFound) {
			return false, nil
		}
		return false, err
	}
	if rev != 0 {
		path, err = s.atticPath(id, rev)
		if err != nil {
			return false, err
		}
	}
	_, err = os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, &PathError{Op: "stat", Path: path, Err: err}
}

// ListPages returns all page IDs under namespace ("": all pages), sorted
// with DokuWiki's UTF-8 natural collation (Sort::asortFN).
func (s *Store) ListPages(ctx context.Context, namespace string) ([]wiki.PageID, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	pagesDir := filepath.Join(s.dataDir, "pages")
	nsPrefix := ""
	if namespace != "" {
		clean := CleanIDWithConfig(namespace, s.cfg)
		if clean == "" {
			return nil, errEmptyID
		}
		nsPrefix = clean + ":"
		rel := strings.ReplaceAll(clean, ":", string(filepath.Separator))
		pagesDir = filepath.Join(pagesDir, rel)
	}
	if _, err := os.Stat(pagesDir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []wiki.PageID{}, nil
		}
		return nil, &PathError{Op: "stat", Path: pagesDir, Err: err}
	}

	var ids []string
	err := filepath.WalkDir(pagesDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".txt") {
			return nil
		}
		rel, err := filepath.Rel(pagesDir, path)
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(filepath.ToSlash(rel), ".txt")
		decoded, err := decodeFNSegment(name, s.cfg.fnEncode())
		if err != nil || decoded == "" {
			// Ignore files that are not valid DokuWiki page files.
			return nil
		}
		ids = append(ids, nsPrefix+strings.ReplaceAll(decoded, "/", ":"))
		return nil
	})
	if err != nil {
		return nil, &PathError{Op: "list", Path: pagesDir, Err: err}
	}
	SortPageIDs(ids)
	res := make([]wiki.PageID, len(ids))
	for i, id := range ids {
		res[i] = wiki.PageID(id)
	}
	return res, nil
}

// PageInfo returns file-backed metadata in one snapshot.
func (s *Store) PageInfo(ctx context.Context, id wiki.PageID) (wiki.PageInfo, error) {
	if err := checkCtx(ctx); err != nil {
		return wiki.PageInfo{}, err
	}
	info := wiki.PageInfo{ID: wiki.PageID(CleanIDWithConfig(string(id), s.cfg)), Permission: 8}
	path, err := s.pagePath(id)
	if err != nil {
		return info, err
	}
	stat, err := os.Stat(path)
	if err == nil {
		info.Exists = true
		info.ModTime = stat.ModTime().Unix()
		info.Size = stat.Size()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return info, &PathError{Op: "stat", Path: path, Err: err}
	}
	lockPath, err := LockPathWithConfig(s.dataDir, PageID(id), s.cfg)
	if err != nil {
		return info, err
	}
	if _, err := os.Stat(lockPath); err == nil {
		info.Locked = true
	}
	revs, err := s.readChanges(id)
	if err != nil {
		return info, err
	}
	if len(revs) > 0 {
		info.Revision = revs[0].Date
	}
	return info, nil
}

// ReadRevision returns the raw text of a revision from the attic.
func (s *Store) ReadRevision(ctx context.Context, id wiki.PageID, rev int64) (string, error) {
	return s.ReadPage(ctx, id, rev)
}

// ListRevisions returns changelog entries, newest first, like
// PageChangeLog::getRevisions()/getRevisionInfo().
func (s *Store) ListRevisions(ctx context.Context, id wiki.PageID) ([]wiki.Revision, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	entries, err := s.readChanges(id)
	if err != nil {
		return nil, err
	}
	revs := make([]wiki.Revision, 0, len(entries))
	for _, e := range entries {
		if e.Type == "D" {
			continue
		}
		if exists, err := s.pageExists(id, e.Date); err != nil || !exists {
			continue
		}
		revs = append(revs, wiki.Revision{
			Rev: e.Date, Time: e.Date, User: e.User, IP: e.IP, Sum: e.Summary,
			Size: e.SizeChange, Type: e.Type,
		})
	}
	return revs, nil
}

// ReadMeta reads the .meta file for id.
func (s *Store) ReadMeta(ctx context.Context, id wiki.PageID) (wiki.Metadata, error) {
	if err := checkCtx(ctx); err != nil {
		return wiki.Metadata{}, err
	}
	path, err := s.metaPath(id, ".meta")
	if err != nil {
		return wiki.Metadata{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return wiki.Metadata{}, nil
		}
		return wiki.Metadata{}, err
	}
	root, err := DecodePHPSerialize(data)
	if err != nil {
		return wiki.Metadata{}, fmt.Errorf("decode meta %s: %w", path, err)
	}
	return metaFromPHPWiki(root), nil
}

// WriteMeta writes the .meta file for id. Unknown fields are preserved when
// merge is true, as with DokuWiki's p_set_metadata().
func (s *Store) WriteMeta(ctx context.Context, id wiki.PageID, m wiki.Metadata, merge bool) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	path, err := s.metaPath(id, ".meta")
	if err != nil {
		return err
	}
	return WriteMetaFile(path, fromWikiMetadata(m), merge)
}

// ReadMedia returns the raw bytes of a media file. When rev is non-zero the
// file is read from data/media_attic/<ns>/<name>.<rev>.<ext>, matching
// mediaFN($id, $rev) in inc/pageutils.php.
func (s *Store) ReadMedia(ctx context.Context, id string, rev int64) ([]byte, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	path, err := s.mediaPathAtRev(wiki.PageID(id), rev)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read media %s rev %d: %w", id, rev, errNotFound)
		}
		return nil, &PathError{Op: "read", Path: path, Err: err}
	}
	return data, nil
}

// WriteMedia stores a media file, archiving the old revision and appending
// a media changelog entry like media_upload_finish().
func (s *Store) WriteMedia(ctx context.Context, id string, data []byte, edit wiki.PageEdit) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	cleaned := CleanIDWithConfig(id, s.cfg)
	if cleaned == "" {
		return errEmptyID
	}
	path, err := s.mediaPath(wiki.PageID(cleaned))
	if err != nil {
		return err
	}
	oldRev := int64(0)
	oldSize := int64(0)
	if info, err := os.Stat(path); err == nil {
		oldRev = info.ModTime().Unix()
		oldSize = info.Size()
	}
	timestamp := edit.Timestamp
	if timestamp == 0 {
		timestamp = time.Now().Unix()
	}
	if timestamp <= oldRev {
		timestamp = oldRev + 1
	}
	if revs, err := s.ListMediaRevisions(ctx, cleaned); err == nil && len(revs) > 0 {
		if newest := revs[0].Rev; timestamp <= newest {
			timestamp = newest + 1
		}
	}
	changeType := "E"
	if oldRev == 0 {
		changeType = "C"
	}
	if edit.IsDelete {
		changeType = "D"
	}
	summary := edit.Summary
	if summary == "" && changeType == "C" {
		summary = "created"
	}

	if oldRev != 0 {
		if err := s.writeMediaAttic(wiki.PageID(cleaned), oldRev, path); err != nil {
			return err
		}
	}
	if changeType == "D" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return &PathError{Op: "remove", Path: path, Err: err}
		}
	} else {
		if err := atomicWrite(path, data, 0o644); err != nil {
			return err
		}
		if err := os.Chtimes(path, time.Unix(timestamp, 0), time.Unix(timestamp, 0)); err != nil {
			return &PathError{Op: "chtimes", Path: path, Err: err}
		}
	}
	ip := "127.0.0.1"
	if edit.Target != "" {
		ip = edit.Target
	}
	entry := ChangesEntry{
		Date: timestamp, IP: ip, Type: changeType, ID: cleaned,
		User: edit.User, Summary: summary, SizeChange: int64(len(data)) - oldSize,
	}
	if changeType == "D" {
		entry.SizeChange = -oldSize
	}
	return s.appendMediaChangelog(entry)
}

// ListMedia returns all media IDs under namespace ("": all files).
func (s *Store) ListMedia(ctx context.Context, namespace string) ([]string, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.dataDir, "media")
	prefix := ""
	if namespace != "" {
		clean := CleanIDWithConfig(namespace, s.cfg)
		if clean == "" {
			return nil, errEmptyID
		}
		prefix = clean + ":"
		dir = filepath.Join(dir, filepath.FromSlash(strings.ReplaceAll(clean, ":", "/")))
	}
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []string{}, nil
		}
		return nil, &PathError{Op: "stat", Path: dir, Err: err}
	}
	var ids []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		decoded, err := decodeFNSegment(name, s.cfg.fnEncode())
		if err != nil || decoded == "" {
			return nil
		}
		ids = append(ids, prefix+strings.ReplaceAll(decoded, "/", ":"))
		return nil
	})
	if err != nil {
		return nil, &PathError{Op: "list", Path: dir, Err: err}
	}
	SortPageIDs(ids)
	return ids, nil
}

// MediaInfo describes a media file (existence, mtime, size, MIME type). When
// rev is non-zero the revision in data/media_attic is described instead.
func (s *Store) MediaInfo(ctx context.Context, id string, rev int64) (wiki.MediaInfo, error) {
	if err := checkCtx(ctx); err != nil {
		return wiki.MediaInfo{}, err
	}
	info := wiki.MediaInfo{ID: CleanIDWithConfig(id, s.cfg), Mime: "application/octet-stream"}
	path, err := s.mediaPathAtRev(wiki.PageID(id), rev)
	if err != nil {
		return info, err
	}
	stat, err := os.Stat(path)
	if err == nil {
		info.Exists = true
		info.ModTime = stat.ModTime().Unix()
		info.Size = stat.Size()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return info, &PathError{Op: "stat", Path: path, Err: err}
	}
	info.Mime = mimeType(info.ID)
	info.IsImage = strings.HasPrefix(info.Mime, "image/")
	return info, nil
}

// DeleteMedia removes a media file, mirroring media_delete() in inc/media.php:
// archive the current revision in media_attic, remove the file, write a media
// changelog entry and delete the associated media meta files.
func (s *Store) DeleteMedia(ctx context.Context, id string, edit wiki.PageEdit) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	cleaned := CleanIDWithConfig(id, s.cfg)
	if cleaned == "" {
		return errEmptyID
	}
	path, err := s.mediaPath(wiki.PageID(cleaned))
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("delete media %s: %w", id, errNotFound)
		}
		return &PathError{Op: "stat", Path: path, Err: err}
	}
	oldSize := info.Size()
	oldRev := info.ModTime().Unix()

	timestamp := edit.Timestamp
	if timestamp == 0 {
		timestamp = time.Now().Unix()
	}
	if timestamp <= oldRev {
		timestamp = oldRev + 1
	}
	if revs, err := s.ListMediaRevisions(ctx, cleaned); err == nil && len(revs) > 0 {
		if newest := revs[0].Rev; timestamp <= newest {
			timestamp = newest + 1
		}
	}

	// media_delete() archives the current file before unlinking it.
	if err := s.writeMediaAttic(wiki.PageID(cleaned), oldRev, path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &PathError{Op: "remove", Path: path, Err: err}
	}

	// PHP keeps media_meta/<id>.changes on delete so the revision history
	// remains available; only purge the cached metadata file.
	metaBase, err := s.mediaMetaPath(wiki.PageID(cleaned))
	if err != nil {
		return err
	}
	if err := os.Remove(metaBase + ".meta"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &PathError{Op: "remove", Path: metaBase + ".meta", Err: err}
	}

	ip := edit.Target
	if ip == "" {
		ip = "127.0.0.1"
	}
	summary := edit.Summary
	if summary == "" {
		summary = "deleted"
	}
	entry := ChangesEntry{
		Date: timestamp, IP: ip, Type: "D", ID: cleaned,
		User: edit.User, Summary: summary, SizeChange: -oldSize,
	}
	return s.appendMediaChangelog(entry)
}

// ListMediaRevisions returns the changelog entries for a media file, newest
// first, mirroring MediaChangeLog::getRevisions()/getRevisionInfo().
func (s *Store) ListMediaRevisions(ctx context.Context, id string) ([]wiki.MediaRevision, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	cleaned := CleanIDWithConfig(id, s.cfg)
	if cleaned == "" {
		return nil, errEmptyID
	}
	base, err := s.mediaMetaPath(wiki.PageID(cleaned))
	if err != nil {
		return nil, err
	}
	entries, err := readChangesAt(base + ".changes")
	if err != nil {
		return nil, err
	}
	revs := make([]wiki.MediaRevision, 0, len(entries))
	for _, e := range entries {
		revs = append(revs, wiki.MediaRevision{
			Rev: e.Date, Time: e.Date, User: e.User,
			Sum: e.Summary, Size: e.SizeChange, Type: e.Type,
		})
	}
	return revs, nil
}

// SetLockTime configures the lock expiry, mirroring conf['locktime'] used by
// PHP's checklock(). The default is 15 minutes; non-positive values restore
// the default.
func (s *Store) SetLockTime(d time.Duration) {
	if d <= 0 {
		s.lockTimeNS.Store(0)
		return
	}
	s.lockTimeNS.Store(int64(d))
}

func (s *Store) lockTime() time.Duration {
	if ns := s.lockTimeNS.Load(); ns != 0 {
		return time.Duration(ns)
	}
	return 15 * time.Minute
}

// Lock creates data/locks/<md5(id)>.lock and returns an idempotent unlocker.
// The lock file records the owner in PHP's format so checklock()/unlock() can
// recognise an edit session from another process.
func (s *Store) Lock(ctx context.Context, id wiki.PageID) (wiki.UnlockFunc, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	path, err := LockPathWithConfig(s.dataDir, PageID(id), s.cfg)
	if err != nil {
		return nil, err
	}
	owner := lockOwnerFromContext(ctx)
	acquired, ok, err := AcquireLockAtWithOwner(path, owner)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("page %s is locked", id)
	}
	var once bool
	return func() error {
		if once {
			return nil
		}
		once = true
		// Do not release a lock that has since been re-acquired by someone
		// else, just like PHP's unlock().
		data, err := os.ReadFile(acquired)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return &PathError{Op: "read", Path: acquired, Err: err}
		}
		ip, session := parseLockFile(data)
		if !owner.ownsForUnlock(ip, session) {
			return nil
		}
		return ReleaseLock(acquired)
	}, nil
}

// IsLocked reports whether a lock file exists for id and belongs to another
// user. PHP's checklock() removes stale lock files (older than conf['locktime'],
// 15 minutes by default) and treats the caller's own lock as unlocked.
func (s *Store) IsLocked(ctx context.Context, id wiki.PageID) (bool, error) {
	if err := checkCtx(ctx); err != nil {
		return false, err
	}
	path, err := LockPathWithConfig(s.dataDir, PageID(id), s.cfg)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, &PathError{Op: "stat", Path: path, Err: err}
	}
	if time.Since(info.ModTime()) > s.lockTime() {
		if err := ReleaseLock(path); err != nil {
			return false, err
		}
		return false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, &PathError{Op: "read", Path: path, Err: err}
	}
	ip, session := parseLockFile(data)
	return !lockOwnerFromContext(ctx).ownsForCheck(ip, session), nil
}

// ForceUnlock removes a lock file regardless of who acquired it, mirroring
// PHP's unlock() from a different request without requiring the unlock
// function returned by Lock(). It is idempotent.
func (s *Store) ForceUnlock(ctx context.Context, id wiki.PageID) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	path, err := LockPathWithConfig(s.dataDir, PageID(id), s.cfg)
	if err != nil {
		return err
	}
	return ReleaseLock(path)
}

// --- helpers -----------------------------------------------------------------

func (s *Store) atticPath(id wiki.PageID, rev int64) (string, error) {
	return AtticPathWithConfig(s.dataDir, PageID(id), rev, s.cfg)
}

func (s *Store) mediaPath(id wiki.PageID) (string, error) {
	clean := CleanIDWithConfig(string(id), s.cfg)
	rel := strings.ReplaceAll(clean, ":", "/")
	encoded, err := encodeFNSegment(rel, s.cfg.fnEncode())
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dataDir, "media", filepath.FromSlash(encoded)), nil
}

// mediaPathAtRev mirrors mediaFN($id, $rev): for a revision, the filename is
// <name>.<rev>.<ext> under data/media_attic, where <ext> comes from PHP's
// mimetype() lookup (the extension of the media ID).
func (s *Store) mediaPathAtRev(id wiki.PageID, rev int64) (string, error) {
	if rev == 0 {
		return s.mediaPath(id)
	}
	clean := CleanIDWithConfig(string(id), s.cfg)
	ext := mediaExtension(clean)
	base := strings.TrimSuffix(clean, "."+ext)
	rel := strings.ReplaceAll(base, ":", "/")
	encoded, err := encodeFNSegment(rel, s.cfg.fnEncode())
	if err != nil {
		return "", err
	}
	name := encoded + "." + strconv.FormatInt(rev, 10) + "." + ext
	return filepath.Join(s.dataDir, "media_attic", filepath.FromSlash(name)), nil
}

// mediaMetaPath returns the base path (without extension) of a media file's
// metadata in data/media_meta/<ns>/<name>.
func (s *Store) mediaMetaPath(id wiki.PageID) (string, error) {
	clean := CleanIDWithConfig(string(id), s.cfg)
	rel := strings.ReplaceAll(clean, ":", "/")
	encoded, err := encodeFNSegment(rel, s.cfg.fnEncode())
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dataDir, "media_meta", filepath.FromSlash(encoded)), nil
}

// mediaExtension returns the file extension PHP's mimetype() uses: the
// lowercased literal extension from the ID (mime.conf maps it to a MIME type).
func mediaExtension(id string) string {
	dot := strings.LastIndexByte(id, '.')
	if dot < 0 {
		return ""
	}
	return strings.ToLower(id[dot+1:])
}

func (s *Store) metaPath(id wiki.PageID, ext string) (string, error) {
	clean := CleanIDWithConfig(string(id), s.cfg)
	if clean == "" {
		return "", errEmptyID
	}
	rel := strings.ReplaceAll(clean, ":", "/")
	encoded, err := encodeFNSegment(rel, s.cfg.fnEncode())
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dataDir, "meta", filepath.FromSlash(encoded)) + ext, nil
}

func (s *Store) changesPath(id wiki.PageID) (string, error) {
	return s.metaPath(id, ".changes")
}

// writeAttic writes a complete old revision as <rev>.txt.gz when the store's
// compression is gzip (DokuWiki's default), matching _io_saveFile().
func (s *Store) writeAttic(id wiki.PageID, rev int64, text []byte) error {
	path, err := s.atticPath(id, rev)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return &PathError{Op: "mkdir", Path: filepath.Dir(path), Err: err}
	}
	// PHP uses gzopen(..., "wb9") which emits a specific zlib deflate stream
	// (Z_SYNC_FLUSH from gzwrite, Z_FINISH from gzclose) and a fixed gzip
	// header. phpGzipCompress reproduces those bytes exactly.
	compressed, err := phpGzipCompress(text)
	if err != nil {
		return err
	}
	// AtticPathWithConfig already appends ".gz" for the default compression.
	base := strings.TrimSuffix(strings.TrimSuffix(path, ".gz"), ".bz2")
	gzPath := base + ".gz"
	if err := atomicWrite(gzPath, compressed, 0o644); err != nil {
		return err
	}
	t := time.Unix(rev, 0)
	return os.Chtimes(gzPath, t, t)
}

func (s *Store) appendChangelog(id wiki.PageID, entry ChangesEntry) error {
	path, err := s.changesPath(id)
	if err != nil {
		return err
	}
	if err := appendChangelogLine(path, entry); err != nil {
		return err
	}
	// The global changelog is a cache of the recent-changes feed.
	global := filepath.Join(s.dataDir, "meta", "_dokuwiki.changes")
	return appendChangelogLine(global, entry)
}

func (s *Store) appendMediaChangelog(entry ChangesEntry) error {
	// MediaChangeLog::addLogEntry() writes to both the per-media changelog in
	// media_meta/ and the global _media.changes feed.
	base, err := s.mediaMetaPath(wiki.PageID(entry.ID))
	if err != nil {
		return err
	}
	if err := appendChangelogLine(base+".changes", entry); err != nil {
		return err
	}
	global := filepath.Join(s.dataDir, "meta", "_media.changes")
	return appendChangelogLine(global, entry)
}

func appendChangelogLine(path string, entry ChangesEntry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return &PathError{Op: "mkdir", Path: filepath.Dir(path), Err: err}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return &PathError{Op: "open", Path: path, Err: err}
	}
	defer f.Close()
	if _, err := f.WriteString(formatChangesLine(entry)); err != nil {
		return &PathError{Op: "write", Path: path, Err: err}
	}
	return nil
}

// formatChangesLine mirrors ChangeLogTrait::buildLogLine(): eight tab-separated
// fields with a trailing newline. Tabs and newlines are stripped from values.
func formatChangesLine(e ChangesEntry) string {
	strip := strings.NewReplacer("\t", "", "\n", "")
	sum := strip.Replace(e.Summary)
	if runes := []rune(sum); len(runes) > 255 {
		sum = string(runes[:255])
	}
	fields := []string{
		strconv.FormatInt(e.Date, 10),
		strip.Replace(e.IP),
		strip.Replace(e.Type),
		e.ID,
		strip.Replace(e.User),
		sum,
		strip.Replace(e.Extra),
		"",
	}
	// PHP's buildLogLine() implodes the integer sizechange directly, so a
	// same-length edit writes "0" (not an empty field).
	fields[7] = strconv.FormatInt(e.SizeChange, 10)
	return strings.Join(fields, "\t") + "\n"
}

func (s *Store) readChanges(id wiki.PageID) ([]ChangesEntry, error) {
	path, err := s.changesPath(id)
	if err != nil {
		return nil, err
	}
	return readChangesAt(path)
}

// readChangesAt reads a changelog file and returns entries newest first.
func readChangesAt(path string) ([]ChangesEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	entries := make([]ChangesEntry, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		e, err := ParseChangesLine(line)
		if err != nil {
			return nil, fmt.Errorf("parse changelog %s: %w", path, err)
		}
		entries = append(entries, e)
	}
	// Changelog files are append-only; newest entries are last.
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return entries, nil
}

// updatePageMeta mirrors PageFile::updateMetadata(): it writes the persistent
// creation date/creator and the full last_change entry to both the current
// and persistent arrays, preserving the key order of p_set_metadata().
func (s *Store) updatePageMeta(ctx context.Context, id wiki.PageID, entry ChangesEntry, changeType string, existed bool, timestamp int64) error {
	if err := checkCtx(ctx); err != nil {
		return err
	}
	path, err := s.metaPath(id, ".meta")
	if err != nil {
		return err
	}
	root := PHPValue{Type: 'a'}
	if data, err := os.ReadFile(path); err == nil {
		root, err = DecodePHPSerialize(data)
		if err != nil {
			return fmt.Errorf("decode meta %s: %w", path, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !root.Has("current") {
		root = phpArrayAdd(root, phpString("current"), PHPValue{Type: 'a'})
	}
	if !root.Has("persistent") {
		root = phpArrayAdd(root, phpString("persistent"), PHPValue{Type: 'a'})
	}
	cur := root.Get("current")
	pers := root.Get("persistent")

	// On create, both arrays get date.created; on re-create the persistent
	// creation date is carried over and date.modified is set.
	if changeType == "C" || changeType == "R" {
		created := timestamp
		if pers.Get("date").Get("created").AsInt() != 0 {
			created = pers.Get("date").Get("created").AsInt()
		}
		cur = setDateField(cur, "created", created, false)
		pers = setDateField(pers, "created", created, false)
		cur = setDateField(cur, "modified", timestamp, true)
		if changeType == "R" || existed {
			pers = setDateField(pers, "modified", timestamp, true)
		}
		if entry.User != "" {
			cur = phpArraySet(cur, phpString("user"), phpString(entry.User))
			pers = phpArraySet(pers, phpString("user"), phpString(entry.User))
			cur = phpArraySet(cur, phpString("creator"), phpString(entry.User))
			pers = phpArraySet(pers, phpString("creator"), phpString(entry.User))
		}
	} else if changeType != "M" && changeType != "D" {
		cur = setDateField(cur, "modified", timestamp, true)
		pers = setDateField(pers, "modified", timestamp, true)
		if entry.User != "" {
			cur = phpArraySet(cur, phpString("user"), phpString(entry.User))
			pers = phpArraySet(pers, phpString("user"), phpString(entry.User))
		}
	}

	if changeType == "D" {
		// p_purge_metadata empties every non-persistent field.
		cur = purgeCurrent(cur)
	} else {
		// Rebuild the persistent array in PHP's key order. PHP mirrors
		// both date.created and date.modified into persistent (p_set_metadata
		// merges the protected "date" sub-array into both scopes).
		persDate := pers.Get("date")
		created := persDate.Get("created")
		modified := persDate.Get("modified")
		newPers := PHPValue{Type: 'a'}
		if created.Type == 'i' || modified.Type == 'i' {
			d := PHPValue{Type: 'a'}
			if created.Type == 'i' {
				d = phpArraySet(d, phpString("created"), created)
			}
			if modified.Type == 'i' {
				d = phpArraySet(d, phpString("modified"), modified)
			}
			newPers = phpArraySet(newPers, phpString("date"), d)
		}
		if u := pers.Get("user"); u.Type == 's' {
			newPers = phpArraySet(newPers, phpString("user"), u)
		} else {
			newPers = phpArraySet(newPers, phpString("user"), phpString(""))
		}
		if c := pers.Get("creator"); c.Type == 's' {
			newPers = phpArraySet(newPers, phpString("creator"), c)
		} else {
			newPers = phpArraySet(newPers, phpString("creator"), phpString(""))
		}
		// updateMetadata() writes last_change last, after user/creator.
		newPers = phpArraySet(newPers, phpString("last_change"), lastChangeValue(entry, true))
		pers = newPers

		text, _ := s.ReadPage(ctx, id, 0)
		rm := renderMeta(string(id), text, func(target string) bool {
			exists, err := s.pageExists(wiki.PageID(target), 0)
			return err == nil && exists
		})

		// PHP's metadata renderer starts from the persistent array, then
		// document_end() appends internal/description/relation in that order.
		// The renderer has no title for this page (no heading), so there is no
		// title key. Match that exact insertion order.
		newCur := PHPValue{Type: 'a'}
		newCur = phpArraySet(newCur, phpString("date"), cur.Get("date"))
		if u := pers.Get("user"); u.Type == 's' {
			newCur = phpArraySet(newCur, phpString("user"), u)
		} else {
			newCur = phpArraySet(newCur, phpString("user"), phpString(""))
		}
		if c := pers.Get("creator"); c.Type == 's' {
			newCur = phpArraySet(newCur, phpString("creator"), c)
		} else {
			newCur = phpArraySet(newCur, phpString("creator"), phpString(""))
		}
		newCur = phpArraySet(newCur, phpString("last_change"), lastChangeValue(entry, true))
		if rm.Title != "" {
			newCur = phpArraySet(newCur, phpString("title"), phpString(rm.Title))
		}
		// PHP's renderer assigns internal/description/relation in that order.
		newCur = phpArraySet(newCur, phpString("internal"), rm.Internal)
		desc := PHPValue{Type: 'a'}
		if len(rm.TOC.Keys) > 0 {
			desc = phpArraySet(desc, phpString("tableofcontents"), rm.TOC)
		}
		desc = phpArraySet(desc, phpString("abstract"), phpString(rm.Abstract))
		newCur = phpArraySet(newCur, phpString("description"), desc)
		newCur = phpArraySet(newCur, phpString("relation"), rm.Relation)
		cur = newCur
	}

	root = phpArraySet(root, phpString("current"), cur)
	root = phpArraySet(root, phpString("persistent"), pers)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return &PathError{Op: "mkdir", Path: filepath.Dir(path), Err: err}
	}
	return atomicWrite(path, EncodePHPSerialize(root), 0o644)
}

func setDateField(v PHPValue, key string, value int64, modifiedAfter bool) PHPValue {
	date := v.Get("date")
	if date.Type != 'a' {
		date = PHPValue{Type: 'a'}
	}
	// PHP writes "created" before "modified" in p_set_metadata().
	if key == "modified" && !date.Has("created") {
		date = phpArraySet(date, phpString("created"), phpInt(0))
	}
	date = phpArraySet(date, phpString(key), phpInt(value))
	_ = modifiedAfter
	return phpArraySet(v, phpString("date"), date)
}

// lastChangeValue builds the 9-key array DokuWiki stores in last_change.
// From the reference PHP, addLogEntry() normalises the log entry and drops
// any transient "timestamp" key before updateMetadata() writes it. A real
// edit always has an integer sizechange (i:0 for a same-length edit); the
// empty string is only used by metadata synthesised without an edit.
func lastChangeValue(e ChangesEntry, hasSizeChange bool) PHPValue {
	v := PHPValue{Type: 'a'}
	for _, k := range []string{"date", "ip", "type", "id", "user", "sum", "extra", "sizechange"} {
		v = phpArrayAdd(v, phpString(k), PHPValue{Type: 'N'})
	}
	v = phpArraySet(v, phpString("date"), phpInt(e.Date))
	v = phpArraySet(v, phpString("ip"), phpString(e.IP))
	v = phpArraySet(v, phpString("type"), phpString(e.Type))
	v = phpArraySet(v, phpString("id"), phpString(e.ID))
	v = phpArraySet(v, phpString("user"), phpString(e.User))
	v = phpArraySet(v, phpString("sum"), phpString(e.Summary))
	v = phpArraySet(v, phpString("extra"), phpString(e.Extra))
	if hasSizeChange || e.SizeChange != 0 {
		v = phpArraySet(v, phpString("sizechange"), phpInt(e.SizeChange))
	} else {
		v = phpArraySet(v, phpString("sizechange"), phpString(""))
	}
	v = phpArrayAdd(v, phpString("mode"), phpString("page"))
	return v
}

func purgeCurrent(v PHPValue) PHPValue {
	if v.Type != 'a' {
		return PHPValue{Type: 'a'}
	}
	// p_purge_metadata() checks isset($meta[$key]) on the outer metadata
	// array, whose only top-level keys are "current" and "persistent". None
	// of the current fields match, so every field is set to '' -- including
	// the array-valued ones. (Verified against the PHP reference.)
	for i, k := range v.Keys {
		if k.Type == 's' {
			v.Vals[i] = phpString("")
		}
	}
	return v
}

func (s *Store) writeMediaAttic(id wiki.PageID, rev int64, current string) error {
	src, err := os.ReadFile(current)
	if err != nil {
		return err
	}
	clean := CleanIDWithConfig(string(id), s.cfg)
	ext := filepath.Ext(clean)
	base := strings.TrimSuffix(clean, ext)
	rel := strings.ReplaceAll(base, ":", "/")
	encoded, err := encodeFNSegment(rel, s.cfg.fnEncode())
	if err != nil {
		return err
	}
	path := filepath.Join(s.dataDir, "media_attic", filepath.FromSlash(encoded)) + "." + strconv.FormatInt(rev, 10) + ext
	if err := atomicWrite(path, src, 0o644); err != nil {
		return err
	}
	t := time.Unix(rev, 0)
	return os.Chtimes(path, t, t)
}

// mimeTypes is generated from PHP's conf/mime.conf (all active entries, with
// the leading '!' download marker stripped). PHP's mimetype() falls back to
// application/octet-stream for unknown extensions.
var mimeTypes = map[string]string{
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif",
	"png": "image/png", "webp": "image/webp", "ico": "image/vnd.microsoft.icon",
	"mp3": "audio/mpeg", "ogg": "audio/ogg", "wav": "audio/wav",
	"webm": "video/webm", "ogv": "video/ogg", "mp4": "video/mp4",
	"vtt": "text/vtt",
	"tgz": "application/octet-stream", "tar": "application/x-gtar",
	"gz": "application/octet-stream", "bz2": "application/octet-stream",
	"zip": "application/zip", "rar": "application/rar",
	"7z":  "application/x-7z-compressed",
	"pdf": "application/pdf", "ps": "application/postscript",
	"rpm": "application/octet-stream", "deb": "application/octet-stream",
	"doc": "application/msword", "xls": "application/msexcel",
	"ppt": "application/mspowerpoint", "rtf": "application/msword",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"sxw":  "application/soffice", "sxc": "application/soffice",
	"sxi": "application/soffice", "sxd": "application/soffice",
	"odc": "application/vnd.oasis.opendocument.chart",
	"odf": "application/vnd.oasis.opendocument.formula",
	"odg": "application/vnd.oasis.opendocument.graphics",
	"odi": "application/vnd.oasis.opendocument.image",
	"odp": "application/vnd.oasis.opendocument.presentation",
	"ods": "application/vnd.oasis.opendocument.spreadsheet",
	"odt": "application/vnd.oasis.opendocument.text",
	"svg": "image/svg+xml",
}

// mimeType returns the MIME type for a media ID, matching conf/mime.conf.
func mimeType(id string) string {
	dot := strings.LastIndexByte(id, '.')
	if dot < 0 {
		return "application/octet-stream"
	}
	ext := strings.ToLower(id[dot+1:])
	if mt, ok := mimeTypes[ext]; ok {
		return mt
	}
	return "application/octet-stream"
}

// readWikiFile reads a page file, transparently decompressing .gz attic files.
func readWikiFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, ".gz") {
		r, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(r)
	}
	return data, nil
}

// atomicWrite writes data to path with mode, creating parent directories.
func atomicWrite(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return &PathError{Op: "mkdir", Path: filepath.Dir(path), Err: err}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return &PathError{Op: "create", Path: path, Err: err}
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return &PathError{Op: "write", Path: path, Err: err}
	}
	if err := f.Close(); err != nil {
		return &PathError{Op: "close", Path: path, Err: err}
	}
	return nil
}

// AcquireLockAt creates a lock file at an exact path with O_EXCL and writes
// an anonymous owner, matching PHP's "clientIP()\nSessionID()" format.
func AcquireLockAt(path string) (string, bool, error) {
	return AcquireLockAtWithOwner(path, LockOwner{})
}

// AcquireLockAtWithOwner is AcquireLockAt with explicit ownership information.
func AcquireLockAtWithOwner(path string, owner LockOwner) (string, bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return path, false, nil
		}
		return "", false, err
	}
	if _, err := f.WriteString(lockFileContent(owner)); err != nil {
		f.Close()
		return path, false, &PathError{Op: "write", Path: path, Err: err}
	}
	if err := f.Close(); err != nil {
		return path, false, err
	}
	return path, true, nil
}

// pageIDHash mirrors wikiLockFN(): md5(cleanID($id)) . '.lock'.
func pageIDHash(id string) string {
	sum := md5.Sum([]byte(id))
	return hex.EncodeToString(sum[:])
}

// SortPageIDs sorts decoded page IDs with DokuWiki's UTF-8 natural collation.
// PHP uses a Collator with NUMERIC_COLLATION when intl is available, and
// strnatcasecmp otherwise. We use x/text/collate with the same options.
func SortPageIDs(ids []string) {
	c := collate.New(language.English, collate.Numeric, collate.IgnoreCase)
	sort.SliceStable(ids, func(i, j int) bool {
		return c.CompareString(ids[i], ids[j]) < 0
	})
}
