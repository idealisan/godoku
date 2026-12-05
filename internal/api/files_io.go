package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

func osReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func joinPath(base string, parts ...string) string {
	return filepath.Join(append([]string{base}, parts...)...)
}

// readGlobalChanges reads data/meta/_dokuwiki.changes (or the media
// changelog) and returns entries newest-first, matching getRecentsSince().
func readGlobalChanges(s *Server, kind string) ([]storage.ChangesEntry, error) {
	store, ok := s.Store.(interface{ DataDir() string })
	if !ok {
		return nil, os.ErrNotExist
	}
	rel := []string{"meta", "_dokuwiki.changes"}
	if kind == "media" {
		rel = []string{"meta", "_media.changes"}
	}
	data, err := readFile(store.DataDir(), rel...)
	if err != nil {
		return nil, err
	}
	out := make([]storage.ChangesEntry, 0)
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		e, err := storage.ParseChangesLine(line)
		if err == nil {
			out = append(out, e)
		}
	}
	// file order is oldest-first; PHP reverses before scanning.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// unlockPage releases a lock held for id, including locks acquired by a
// different request, via the Store's cross-request lock API.
func unlockPage(ctx context.Context, s *Server, id wiki.PageID) error {
	locked, err := s.Store.IsLocked(ctx, id)
	if err != nil || !locked {
		return os.ErrNotExist
	}
	if err := s.Store.ForceUnlock(ctx, id); err != nil {
		return err
	}
	return nil
}

// indexedPages returns the set of page ids that have a .indexed marker in
// data/meta/. DokuWiki's MetadataSearch only searches indexed pages, so this
// is required for byte-compatible backlinks/mediause results.
func indexedPages(s *Server) map[string]bool {
	out := make(map[string]bool)
	store, ok := s.Store.(interface{ DataDir() string })
	if !ok {
		return out
	}
	metaDir := filepath.Join(store.DataDir(), "meta")
	_ = filepath.WalkDir(metaDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".indexed") {
			return nil
		}
		rel, err := filepath.Rel(metaDir, path)
		if err != nil {
			return nil
		}
		id := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(rel), ".indexed"), "/", ":")
		if strings.HasSuffix(id, "/_dokuwiki") {
			return nil
		}
		out[id] = true
		return nil
	})
	return out
}
