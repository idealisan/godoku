// Package adapters bridges the independently developed layers (storage,
// parser, web, api) so they can be wired together by cmd/godoku.
package adapters

import (
	"context"
	"os"
	"time"

	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// WebStore adapts a wiki.Store (backed by internal/storage) to the narrow
// PageStore interface expected by internal/web. The modification time is
// read from the underlying page file, matching DokuWiki's filemtime().
type WebStore struct {
	Store   wiki.Store
	DataDir string
	Cfg     storage.IDConfig
}

// ReadPage implements web.PageStore.
func (s *WebStore) ReadPage(pageID string) (text string, modTime time.Time, found bool, err error) {
	ctx := context.Background()
	text, err = s.Store.ReadPage(ctx, wiki.PageID(pageID), 0)
	if err != nil {
		if storage.IsNotFound(err) {
			return "", time.Time{}, false, nil
		}
		return "", time.Time{}, false, err
	}
	path, err := storage.ResolvePagePathWithConfig(s.DataDir, pageID, s.Cfg)
	if err != nil {
		return "", time.Time{}, false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", time.Time{}, false, err
	}
	return text, info.ModTime(), true, nil
}

// PageExists implements web.PageStore.
func (s *WebStore) PageExists(pageID string) (bool, error) {
	return s.Store.PageExists(context.Background(), wiki.PageID(pageID), 0)
}
