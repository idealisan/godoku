package storage

// This file implements the extended wiki.Store methods that the storage
// agent's original Store did not yet have. The web layer relies on the
// compile-time assertion in store.go, so these must be present for the tree
// to build. On-disk formats follow PHP's data/attic layout.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/idealisan/godoku/internal/wiki"
)

func (s *Store) DeletePage(_ context.Context, id wiki.PageID, _ wiki.PageEdit) error {
	path, err := s.pagePath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) PageInfo(ctx context.Context, id wiki.PageID) (wiki.PageInfo, error) {
	exists, err := s.PageExists(ctx, id, 0)
	if err != nil {
		return wiki.PageInfo{}, err
	}
	info := wiki.PageInfo{ID: id, Exists: exists, Permission: 8}
	if !exists {
		return info, nil
	}
	path, err := s.pagePath(id)
	if err != nil {
		return info, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return info, err
	}
	info.ModTime = st.ModTime().Unix()
	info.Size = st.Size()
	return info, nil
}

func (s *Store) ReadRevision(_ context.Context, id wiki.PageID, rev int64) (string, error) {
	path, err := AtticPath(s.dataDir, string(id), rev)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read revision %d of %s: %w", rev, id, err)
	}
	return string(data), nil
}

func (s *Store) ListRevisions(_ context.Context, id wiki.PageID) ([]wiki.Revision, error) {
	dir := filepath.Join(s.dataDir, "attic", filepath.FromSlash(strings.ReplaceAll(string(id), ":", "/")))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	var out []wiki.Revision
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".txt")
		if i := strings.LastIndexByte(name, '.'); i >= 0 {
			name = name[i+1:]
		}
		var rev int64
		if _, err := fmt.Sscanf(name, "%d", &rev); err != nil {
			continue
		}
		timestamp := rev
		if st, err := e.Info(); err == nil {
			timestamp = st.ModTime().Unix()
		}
		out = append(out, wiki.Revision{Rev: rev, Time: timestamp, Type: "E"})
	}
	return out, nil
}

func (s *Store) readMetaTyped(_ context.Context, id wiki.PageID) (wiki.Metadata, error) {
	m, err := s.readMetaFile(id)
	if err != nil {
		return wiki.Metadata{}, err
	}
	return wiki.Metadata{
		Title: m.Title, Date: m.Date, Created: m.Created, User: m.User,
		Creator: m.Creator, Summary: m.Summary, LastChange: m.Revision,
		Revision: m.Revision,
	}, nil
}

func (s *Store) writeMetaTyped(_ context.Context, id wiki.PageID, m wiki.Metadata, merge bool) error {
	path, err := metaFilePathWithConfig(s.dataDir, string(id), s.cfg)
	if err != nil {
		return err
	}
	return WriteMetaFile(path, MetaData{
		Title: m.Title, Date: m.Date, Created: m.Created, User: m.User,
		Creator: m.Creator, Summary: m.Summary, Revision: m.Revision,
	}, merge)
}

func (s *Store) ReadMedia(_ context.Context, id string) ([]byte, error) {
	path, err := s.mediaPath(id)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func (s *Store) WriteMedia(_ context.Context, id string, data []byte, _ wiki.PageEdit) error {
	path, err := s.mediaPath(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicWrite(path, data, 0o644)
}

func (s *Store) ListMedia(_ context.Context, namespace string) ([]string, error) {
	dir := filepath.Join(s.dataDir, "media")
	if namespace != "" {
		dir = filepath.Join(dir, filepath.FromSlash(strings.ReplaceAll(CleanID(namespace), ":", "/")))
	}
	var out []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(filepath.Join(s.dataDir, "media"), path)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out, err
}

func (s *Store) MediaInfo(ctx context.Context, id string) (wiki.MediaInfo, error) {
	data, err := s.ReadMedia(ctx, id)
	if err != nil {
		return wiki.MediaInfo{}, err
	}
	return wiki.MediaInfo{ID: id, Exists: true, Size: int64(len(data))}, nil
}

func (s *Store) Lock(_ context.Context, id wiki.PageID) (wiki.UnlockFunc, error) {
	path, ok, err := AcquireLock(s.dataDir, string(id))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("page %s is locked", id)
	}
	return func() error { return ReleaseLock(path) }, nil
}

func (s *Store) mediaPath(id string) (string, error) {
	clean := CleanID(id)
	clean = strings.ReplaceAll(clean, ":", string(filepath.Separator))
	base := s.dataDir
	if filepath.Base(filepath.Clean(base)) != "media" {
		base = filepath.Join(base, "media")
	}
	return filepath.Join(base, filepath.FromSlash(clean)), nil
}

// CheckAccess implements wiki.Auth for the no-ACL default configuration.
func (s *Store) CheckAccess(_ context.Context, _ wiki.PageID, _ wiki.Principal) int {
	return 8
}
func (s *Store) IsMember(_ string, _ wiki.Principal) bool { return false }
func (s *Store) WhoAmI(_ context.Context) wiki.Principal  { return wiki.Principal{} }

// ChangelogIP returns the IP/user from the last changelog line for id. The
// web layer uses this as PHP's $INFO['lastmod']['user'] fallback when the
// .meta file has no named user.
func (s *Store) ChangelogIP(id string) string {
	path, err := metaFilePathWithConfig(s.dataDir, id, s.cfg)
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(strings.TrimSuffix(path, ".meta") + ".changes")
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		return ""
	}
	entry, err := ParseChangesLine(lines[len(lines)-1])
	if err != nil {
		return ""
	}
	if entry.User != "" {
		return entry.User
	}
	return entry.IP
}
