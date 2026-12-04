package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/idealisan/godoku/internal/wiki"
)

// memStore is a minimal in-memory wiki.Store used by the API tests. It is
// deliberately independent of the storage agent's unfinished package.
type memStore struct {
	mu    sync.RWMutex
	pages map[wiki.PageID]string
}

func newMemStore() *memStore {
	return &memStore{pages: make(map[wiki.PageID]string)}
}

func (m *memStore) ReadPage(_ context.Context, id wiki.PageID, _ int64) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	text, ok := m.pages[id]
	if !ok {
		return "", fmt.Errorf("page %q does not exist", id)
	}
	return text, nil
}

func (m *memStore) WritePage(_ context.Context, id wiki.PageID, text string, _ wiki.PageEdit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pages[id] = text
	return nil
}

func (m *memStore) PageExists(_ context.Context, id wiki.PageID, _ int64) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.pages[id]
	return ok, nil
}

func (m *memStore) ListPages(_ context.Context, namespace string) ([]wiki.PageID, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	prefix := ""
	if strings.TrimSpace(namespace) != "" {
		prefix = cleanID(namespace) + ":"
	}
	ids := make([]wiki.PageID, 0, len(m.pages))
	for id := range m.pages {
		if strings.HasPrefix(string(id), prefix) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (m *memStore) DeletePage(context.Context, wiki.PageID, wiki.PageEdit) error { return nil }
func (m *memStore) PageInfo(context.Context, wiki.PageID) (wiki.PageInfo, error) {
	return wiki.PageInfo{Permission: 8}, nil
}
func (m *memStore) ReadRevision(context.Context, wiki.PageID, int64) (string, error) {
	return "", nil
}
func (m *memStore) ListRevisions(context.Context, wiki.PageID) ([]wiki.Revision, error) {
	return nil, nil
}
func (m *memStore) ReadMeta(context.Context, wiki.PageID) (wiki.Metadata, error) {
	return wiki.Metadata{}, nil
}
func (m *memStore) WriteMeta(context.Context, wiki.PageID, wiki.Metadata, bool) error {
	return nil
}
func (m *memStore) ReadMedia(context.Context, string) ([]byte, error) { return nil, nil }
func (m *memStore) WriteMedia(context.Context, string, []byte, wiki.PageEdit) error {
	return nil
}
func (m *memStore) ListMedia(context.Context, string) ([]string, error) { return nil, nil }
func (m *memStore) MediaInfo(context.Context, string) (wiki.MediaInfo, error) {
	return wiki.MediaInfo{}, nil
}
func (m *memStore) Lock(context.Context, wiki.PageID) (wiki.UnlockFunc, error) {
	return func() error { return nil }, nil
}
