package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// ReadPage returns the raw wiki source for id, byte-for-byte.
func (s *Store) ReadPage(ctx context.Context, id wiki.PageID, rev int64) (string, error) {
	if rev != 0 {
		return s.ReadRevision(ctx, id, rev)
	}
	path, err := s.pagePath(id)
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
	return string(data), nil
}

// WritePage stores raw wiki source for id. It creates parent directories
// matching PHP's io_makeFileDir() and sets the file mode to 0644 (fmode).
func (s *Store) WritePage(ctx context.Context, id wiki.PageID, text string, edit wiki.PageEdit) error {
	_ = edit
	path, err := s.pagePath(id)
	if err != nil {
		return err
	}
	return atomicWrite(path, []byte(text), 0o644)
}

// PageExists reports whether a page file exists for id.
func (s *Store) PageExists(ctx context.Context, id wiki.PageID, rev int64) (bool, error) {
	if rev != 0 {
		path, err := AtticPath(s.dataDir, string(id), rev)
		if err != nil {
			return false, err
		}
		_, err = os.Stat(path)
		return err == nil, nil
	}
	path, err := s.pagePath(id)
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

// ReadMeta reads the .meta file for id (wiki.Store signature).
func (s *Store) ReadMeta(ctx context.Context, id wiki.PageID) (wiki.Metadata, error) {
	return s.readMetaTyped(ctx, id)
}

// WriteMeta writes the .meta file for id (wiki.Store signature).
func (s *Store) WriteMeta(ctx context.Context, id wiki.PageID, m wiki.Metadata, merge bool) error {
	return s.writeMetaTyped(ctx, id, m, merge)
}

// readMetaFile is the storage-layer helper with the richer MetaData type.
func (s *Store) readMetaFile(id wiki.PageID) (MetaData, error) {
	path, err := metaFilePathWithConfig(s.dataDir, string(id), s.cfg)
	if err != nil {
		return MetaData{}, err
	}
	return ReadMetaFile(path)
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
