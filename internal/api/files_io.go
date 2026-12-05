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

// readPageChanges reads data/meta/<id>.changes newest-first. It exposes the
// IP and size-change fields that wiki.Store.ListRevisions omits from its
// wiki.Revision values. Emitting real changelog values is required by the
// remote API's PageChange/MediaChange responses.
func readPageChanges(s *Server, id wiki.PageID) []storage.ChangesEntry {
	store, ok := s.Store.(interface{ DataDir() string })
	if !ok {
		return nil
	}
	rel := strings.ReplaceAll(string(id), ":", "/") + ".changes"
	data, err := readFile(store.DataDir(), "meta", rel)
	if err != nil {
		return nil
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
	// Changelog files are append-only; PHP scans newest-first.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// readMediaChanges reads data/media_meta/<id>.changes newest-first, exposing
// IP and size-change that wiki.MediaRevision omits.
func readMediaChanges(s *Server, id string) []storage.ChangesEntry {
	store, ok := s.Store.(interface{ DataDir() string })
	if !ok {
		return nil
	}
	rel := strings.ReplaceAll(id, ":", "/") + ".changes"
	data, err := readFile(store.DataDir(), "media_meta", rel)
	if err != nil {
		return nil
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
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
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
