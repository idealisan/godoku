package storage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// DeleteMedia removes a media file and records a delete changelog entry,
// mirroring DokuWiki's media_delete hook.
func (s *Store) DeleteMedia(ctx context.Context, id string, edit wiki.PageEdit) error {
	edit.IsDelete = true
	return s.WriteMedia(ctx, id, nil, edit)
}

// IsLocked reports whether data/locks/<id>.lock currently exists.
func (s *Store) IsLocked(ctx context.Context, id wiki.PageID) (bool, error) {
	if err := checkCtx(ctx); err != nil {
		return false, err
	}
	path, err := LockPathWithConfig(s.dataDir, PageID(id), s.cfg)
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
	return false, err
}

// ForceUnlock removes another request's lock file (core.unlockPages).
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

// Search implements DokuWiki fulltext search. It scans the page sources and
// returns hits ordered by score (number of occurrences) then id, with a
// short snippet around the first match.
func (s *Store) Search(ctx context.Context, query string) ([]wiki.SearchHit, error) {
	if err := checkCtx(ctx); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(strings.ToLower(query))
	if query == "" {
		return nil, nil
	}
	pages, err := s.ListPages(ctx, "")
	if err != nil {
		return nil, err
	}
	var hits []wiki.SearchHit
	for _, id := range pages {
		text, err := s.ReadPage(ctx, id, 0)
		if err != nil {
			continue
		}
		lower := strings.ToLower(text)
		count := strings.Count(lower, query)
		if count == 0 {
			continue
		}
		idx := strings.Index(lower, query)
		start := idx - 40
		if start < 0 {
			start = 0
		}
		end := idx + len(query) + 80
		if end > len(text) {
			end = len(text)
		}
		title := string(id)
		if meta, err := s.ReadMeta(ctx, id); err == nil && meta.Title != "" {
			title = meta.Title
		}
		hits = append(hits, wiki.SearchHit{
			ID: id, Score: count, Snippet: text[start:end], Title: title,
		})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].ID < hits[j].ID
	})
	return hits, nil
}

var _ = time.Now
