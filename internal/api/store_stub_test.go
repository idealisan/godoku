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

func (m *memStore) ReadPage(_ context.Context, id wiki.PageID) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	text, ok := m.pages[id]
	if !ok {
		return "", fmt.Errorf("page %q does not exist", id)
	}
	return text, nil
}

func (m *memStore) WritePage(_ context.Context, id wiki.PageID, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pages[id] = text
	return nil
}

func (m *memStore) PageExists(_ context.Context, id wiki.PageID) (bool, error) {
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
