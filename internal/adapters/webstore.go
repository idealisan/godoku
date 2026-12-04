// Package adapters bridges the independently developed layers (storage,
// parser, web, api) so they can be wired together by cmd/godoku.
package adapters

import (
	"context"
	"time"

	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// WebStore adapts wiki.Store to the narrow PageStore interface expected by
// internal/web. It reads the raw source and its mtime from a single
// wiki.Store.PageInfo/ReadPage pair, eliminating the TOCTOU race of the old
// implementation that stat'ed the page file separately.
type WebStore struct {
	Store wiki.Store
	// Cfg carries fnencode/useslash/deaccent so the adapter can normalize IDs
	// consistently with the store. It is used by NewStore when constructing
	// the underlying store and kept here for callers that resolve paths.
	Cfg storage.IDConfig
}

// ReadPage implements web.PageStore.
func (s *WebStore) ReadPage(pageID string) (text string, modTime time.Time, found bool, err error) {
	ctx := context.Background()
	id := wiki.PageID(pageID)
	info, err := s.Store.PageInfo(ctx, id)
	if err != nil {
		return "", time.Time{}, false, err
	}
	if !info.Exists {
		return "", time.Time{}, false, nil
	}
	text, err = s.Store.ReadPage(ctx, id, 0)
	if err != nil {
		if storage.IsNotFound(err) {
			return "", time.Time{}, false, nil
		}
		return "", time.Time{}, false, err
	}
	if info.ModTime != 0 {
		modTime = time.Unix(info.ModTime, 0)
	} else {
		// Fallback for stores that do not expose mtime in PageInfo.
		modTime = time.Now()
	}
	return text, modTime, true, nil
}

// PageExists implements web.PageStore.
func (s *WebStore) PageExists(pageID string) (bool, error) {
	return s.Store.PageExists(context.Background(), wiki.PageID(pageID), 0)
}
