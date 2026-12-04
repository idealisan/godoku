package storage

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/idealisan/godoku/internal/wiki"
)

// Store implements wiki.Store against a DokuWiki data directory.
type Store struct {
	dataDir string
	cfg     IDConfig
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

func (s *Store) pagePath(id wiki.PageID) (string, error) {
	return ResolvePagePathWithConfig(s.dataDir, string(id), s.cfg)
}

// ReadPage returns the raw wiki source for id at revision rev. rev == 0 reads
// the current page; a non-zero revision is read from data/attic/.
func (s *Store) ReadPage(_ context.Context, id wiki.PageID, rev int64) (string, error) {
	path, err := s.pagePathWithRev(id, rev)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("read page %s: %w", id, errNotFound)
		}
		return "", &PathError{Op: "read", Path: path, Err: err}
	}
	if strings.HasSuffix(path, ".gz") {
		zr, err := gzip.NewReader(strings.NewReader(string(data)))
		if err != nil {
			return "", err
		}
		defer zr.Close()
		var buf strings.Builder
		if _, err := io.Copy(&buf, zr); err != nil {
			return "", err
		}
		return buf.String(), nil
	}
	return string(data), nil
}

func (s *Store) pagePathWithRev(id wiki.PageID, rev int64) (string, error) {
	if rev == 0 {
		return s.pagePath(id)
	}
	path, err := AtticPathWithConfig(s.dataDir, string(id), rev, s.cfg)
	if err != nil {
		return "", err
	}
	// PHP wikiFN() appends the configured compression extension when no
	// uncompressed attic file exists.
	for _, ext := range []string{".gz", ".bz2", ""} {
		candidate := path + ext
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return path, nil
}

// WritePage stores raw wiki source for id using the supplied edit metadata.
// It creates parent directories matching PHP's io_makeFileDir().
func (s *Store) WritePage(_ context.Context, id wiki.PageID, text string, _ wiki.PageEdit) error {
	path, err := s.pagePath(id)
	if err != nil {
		return err
	}
	return atomicWrite(path, []byte(text), 0o644)
}

// DeletePage removes a page and records a delete revision. The DokuWiki data
// layout archives the previous content in data/attic/ before deleting.
func (s *Store) DeletePage(_ context.Context, id wiki.PageID, edit wiki.PageEdit) error {
	path, err := s.pagePath(id)
	if err != nil {
		return err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	rev := edit.Timestamp
	if rev == 0 {
		rev = time.Now().Unix()
	}
	_ = WriteAttic(s.dataDir, string(id), rev, string(text))
	return os.Remove(path)
}

// PageExists reports whether a page file exists for id at revision rev.
func (s *Store) PageExists(_ context.Context, id wiki.PageID, rev int64) (bool, error) {
	path, err := s.pagePathWithRev(id, rev)
	if err != nil {
		return false, err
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

// ListPages returns all page IDs under namespace ("": all pages), sorted.
func (s *Store) ListPages(_ context.Context, namespace string) ([]wiki.PageID, error) {
	pagesDir := filepath.Join(s.dataDir, "pages")
	if namespace != "" {
		clean := CleanIDWithConfig(namespace, s.cfg)
		if clean == "" {
			return nil, errEmptyID
		}
		rel := strings.ReplaceAll(clean, ":", string(filepath.Separator))
		pagesDir = filepath.Join(pagesDir, rel)
	}
	// Check that the namespace directory exists before walking.
	if _, err := os.Stat(pagesDir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []wiki.PageID{}, nil
		}
		return nil, &PathError{Op: "stat", Path: pagesDir, Err: err}
	}

	var ids []string
	nsPrefix := ""
	if namespace != "" {
		nsPrefix = CleanIDWithConfig(namespace, s.cfg) + ":"
	}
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
		// Decode URL-encoded file names back to UTF-8 IDs.
		decoded, err := decodeFNSegment(name, s.cfg.fnEncode())
		if err != nil {
			// Ignore files that are not valid DokuWiki page files.
			return nil
		}
		if decoded == "" {
			return nil
		}
		ids = append(ids, nsPrefix+strings.ReplaceAll(decoded, "/", ":"))
		return nil
	})
	if err != nil {
		return nil, &PathError{Op: "list", Path: pagesDir, Err: err}
	}
	sort.Strings(ids)
	res := make([]wiki.PageID, len(ids))
	for i, id := range ids {
		res[i] = wiki.PageID(id)
	}
	return res, nil
}

// ReadMeta reads the .meta file for id.
func (s *Store) ReadMeta(_ context.Context, id wiki.PageID) (wiki.Metadata, error) {
	path, err := metaFilePathWithConfig(s.dataDir, string(id), s.cfg)
	if err != nil {
		return wiki.Metadata{}, err
	}
	md, err := ReadMetaFile(path)
	if err != nil {
		return wiki.Metadata{}, err
	}
	return wiki.Metadata{
		Title: md.Title, Date: md.Date, Created: md.Created,
		User: md.User, Creator: md.Creator, Summary: md.Summary,
		Revision: md.Revision,
	}, nil
}

// WriteMeta writes the .meta file for id.
func (s *Store) WriteMeta(_ context.Context, id wiki.PageID, m wiki.Metadata, merge bool) error {
	path, err := metaFilePathWithConfig(s.dataDir, string(id), s.cfg)
	if err != nil {
		return err
	}
	md := MetaData{
		Title: m.Title, Date: m.Date, Created: m.Created,
		User: m.User, Creator: m.Creator, Summary: m.Summary,
		Revision: m.Revision,
	}
	return WriteMetaFile(path, md, merge)
}

// PageInfo returns a file-backed metadata snapshot for id.
func (s *Store) PageInfo(ctx context.Context, id wiki.PageID) (wiki.PageInfo, error) {
	path, err := s.pagePath(id)
	if err != nil {
		return wiki.PageInfo{}, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return wiki.PageInfo{ID: id}, nil
	}
	info := wiki.PageInfo{
		ID: id, Exists: true, ModTime: st.ModTime().Unix(), Size: st.Size(),
		Permission: 8,
	}
	changes, err := pageChanges(s.dataDir, id)
	if err == nil && len(changes) > 0 {
		info.Revision = changes[len(changes)-1].Date
	}
	_ = ctx
	return info, nil
}

func pageChanges(dataDir string, id wiki.PageID) ([]ChangesEntry, error) {
	path, err := metaFilePathWithConfig(dataDir, string(id), IDConfig{})
	if err != nil {
		return nil, err
	}
	path = strings.TrimSuffix(path, ".meta") + ".changes"
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := make([]ChangesEntry, 0)
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if e, err := ParseChangesLine(line); err == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

// ReadRevision returns the text of a specific attic revision.
func (s *Store) ReadRevision(ctx context.Context, id wiki.PageID, rev int64) (string, error) {
	return s.ReadPage(ctx, id, rev)
}

// ListRevisions returns the changelog entries for id, oldest first.
func (s *Store) ListRevisions(_ context.Context, id wiki.PageID) ([]wiki.Revision, error) {
	changes, err := pageChanges(s.dataDir, id)
	if err != nil {
		return nil, err
	}
	out := make([]wiki.Revision, 0, len(changes))
	for _, c := range changes {
		out = append(out, wiki.Revision{
			Rev: c.Date, Time: c.Date, User: c.User, IP: c.IP, Sum: c.Summary,
			Size: c.SizeChange, Type: c.Type,
		})
	}
	return out, nil
}

// atomicWrite writes data to path with mode, creating parent directories.
func atomicWrite(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return &PathError{Op: "mkdir", Path: filepath.Dir(path), Err: err}
	}
	// PHP io_saveFile writes directly (wb); we do the same for byte-level
	// compatibility, including not adding a trailing newline.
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
	// Match PHP fperm handling: only chmod newly created files.
	return nil
}

// encodeFNSegment encodes a cleaned ID path with the configured fnencode.
func encodeFNSegment(id, fnencode string) (string, error) {
	if fnencode == "utf-8" {
		return id, nil
	}
	if fnencode == "safe" {
		return safeFNEncode(id), nil
	}
	if isFNSafe(id) {
		return id, nil
	}
	encoded := url.QueryEscape(id)
	encoded = strings.ReplaceAll(encoded, "%2F", "/")
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	return encoded, nil
}

func decodeFNSegment(name, fnencode string) (string, error) {
	if fnencode == "utf-8" {
		if !utf8.ValidString(name) {
			return "", fmt.Errorf("invalid UTF-8 file name")
		}
		return name, nil
	}
	decoded, err := url.QueryUnescape(name)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(decoded) {
		return "", fmt.Errorf("invalid UTF-8 after decoding")
	}
	return decoded, nil
}

// mediaPath resolves a media id to its file path under data/media/.
func (s *Store) mediaPath(id string) (string, error) {
	clean := CleanIDWithConfig(id, s.cfg)
	rel := strings.ReplaceAll(clean, ":", string(filepath.Separator))
	seg, err := encodeFNSegment(rel, s.cfg.fnEncode())
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dataDir, "media", filepath.FromSlash(seg)), nil
}

// ReadMedia returns the raw bytes of a media file.
func (s *Store) ReadMedia(_ context.Context, id string) ([]byte, error) {
	path, err := s.mediaPath(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read media %s: %w", id, err)
	}
	return data, nil
}

// WriteMedia stores media file bytes.
func (s *Store) WriteMedia(_ context.Context, id string, data []byte, _ wiki.PageEdit) error {
	path, err := s.mediaPath(id)
	if err != nil {
		return err
	}
	return atomicWrite(path, data, 0o644)
}

// ListMedia lists all media ids under namespace.
func (s *Store) ListMedia(_ context.Context, namespace string) ([]string, error) {
	root := filepath.Join(s.dataDir, "media")
	prefix := ""
	if namespace != "" {
		clean := CleanIDWithConfig(namespace, s.cfg)
		prefix = clean + ":"
		root = filepath.Join(root, strings.ReplaceAll(clean, ":", string(filepath.Separator)))
	}
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []string{}, nil
		}
		return nil, err
	}
	var ids []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := strings.ReplaceAll(filepath.ToSlash(rel), "/", ":")
		decoded, err := decodeFNSegment(name, s.cfg.fnEncode())
		if err != nil {
			return nil
		}
		if decoded != "" {
			ids = append(ids, prefix+decoded)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(ids)
	return ids, nil
}

// MediaInfo returns file-backed metadata for a media file.
func (s *Store) MediaInfo(_ context.Context, id string) (wiki.MediaInfo, error) {
	path, err := s.mediaPath(id)
	if err != nil {
		return wiki.MediaInfo{}, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return wiki.MediaInfo{ID: id}, nil
	}
	ext := strings.ToLower(filepath.Ext(id))
	return wiki.MediaInfo{
		ID: id, Exists: true, ModTime: st.ModTime().Unix(), Size: st.Size(),
		IsImage: ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif",
		Mime: "",
	}, nil
}

// Lock creates a lock file for id. The returned function releases it.
func (s *Store) Lock(_ context.Context, id wiki.PageID) (wiki.UnlockFunc, error) {
	path, ok, err := AcquireLockWithConfig(s.dataDir, string(id), s.cfg)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("page %s is locked", id)
	}
	return func() error { return ReleaseLock(path) }, nil
}
