package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/idealisan/godoku/internal/wiki"
)

// memStore is a minimal in-memory wiki.Store used by the API tests.
type memStore struct {
	mu      sync.RWMutex
	pages   map[wiki.PageID]string
	revs    map[wiki.PageID][]wiki.Revision
	info    map[wiki.PageID]wiki.PageInfo
	media   map[string][]byte
	mediaIn map[string]wiki.MediaInfo
}

func newMemStore() *memStore {
	return &memStore{
		pages:   make(map[wiki.PageID]string),
		revs:    make(map[wiki.PageID][]wiki.Revision),
		info:    make(map[wiki.PageID]wiki.PageInfo),
		media:   make(map[string][]byte),
		mediaIn: make(map[string]wiki.MediaInfo),
	}
}

func (m *memStore) ReadPage(_ context.Context, id wiki.PageID, rev int64) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if rev != 0 {
		for _, r := range m.revs[id] {
			if r.Rev == rev {
				return r.Text, nil
			}
		}
		return "", fmt.Errorf("revision %d not found", rev)
	}
	text, ok := m.pages[id]
	if !ok {
		return "", fmt.Errorf("page %q does not exist", id)
	}
	return text, nil
}

func (m *memStore) WritePage(_ context.Context, id wiki.PageID, text string, edit wiki.PageEdit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, existed := m.pages[id]
	if existed {
		ts := edit.Timestamp
		if ts == 0 {
			ts = currentUnix()
		}
		m.revs[id] = append(m.revs[id], wiki.Revision{Rev: ts, User: edit.User, Sum: edit.Summary, Type: "E", Size: int64(len(old)), Text: old})
	}
	m.pages[id] = text
	info := m.info[id]
	info.ID = id
	info.Exists = true
	info.Size = int64(len(text))
	info.Permission = 8
	info.Revision = edit.Timestamp
	if info.Revision == 0 {
		info.Revision = currentUnix()
	}
	info.ModTime = info.Revision
	m.info[id] = info
	return nil
}

func (m *memStore) DeletePage(_ context.Context, id wiki.PageID, _ wiki.PageEdit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pages, id)
	return nil
}

func (m *memStore) PageExists(_ context.Context, id wiki.PageID, rev int64) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if rev != 0 {
		for _, r := range m.revs[id] {
			if r.Rev == rev {
				return true, nil
			}
		}
		return false, nil
	}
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

func (m *memStore) PageInfo(_ context.Context, id wiki.PageID) (wiki.PageInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if info, ok := m.info[id]; ok {
		return info, nil
	}
	text, ok := m.pages[id]
	if !ok {
		return wiki.PageInfo{ID: id}, nil
	}
	return wiki.PageInfo{ID: id, Exists: true, Size: int64(len(text)), Permission: 8, Revision: currentUnix(), ModTime: currentUnix()}, nil
}

func (m *memStore) ReadRevision(ctx context.Context, id wiki.PageID, rev int64) (string, error) {
	return m.ReadPage(ctx, id, rev)
}

func (m *memStore) ListRevisions(_ context.Context, id wiki.PageID) ([]wiki.Revision, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]wiki.Revision(nil), m.revs[id]...), nil
}

func (m *memStore) ReadMeta(context.Context, wiki.PageID) (wiki.Metadata, error) {
	return wiki.Metadata{}, nil
}

func (m *memStore) WriteMeta(context.Context, wiki.PageID, wiki.Metadata, bool) error { return nil }

func (m *memStore) ReadMedia(_ context.Context, id string, _ int64) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	data, ok := m.media[id]
	if !ok {
		return nil, fmt.Errorf("media %q not found", id)
	}
	return data, nil
}

func (m *memStore) WriteMedia(_ context.Context, id string, data []byte, _ wiki.PageEdit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.media[id] = append([]byte(nil), data...)
	info := m.mediaIn[id]
	info.ID = id
	info.Exists = true
	info.Size = int64(len(data))
	info.ModTime = currentUnix()
	m.mediaIn[id] = info
	return nil
}

func (m *memStore) ListMedia(_ context.Context, _ string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make([]string, 0, len(m.media))
	for id := range m.media {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func (m *memStore) MediaInfo(_ context.Context, id string, _ int64) (wiki.MediaInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if info, ok := m.mediaIn[id]; ok {
		return info, nil
	}
	if data, ok := m.media[id]; ok {
		return wiki.MediaInfo{ID: id, Exists: true, Size: int64(len(data)), ModTime: currentUnix()}, nil
	}
	return wiki.MediaInfo{ID: id}, nil
}

func (m *memStore) Lock(_ context.Context, id wiki.PageID) (wiki.UnlockFunc, error) {
	return func() error { return nil }, nil
}

func (m *memStore) DeleteMedia(_ context.Context, id string, _ wiki.PageEdit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.media, id)
	delete(m.mediaIn, id)
	return nil
}

func (m *memStore) IsLocked(context.Context, wiki.PageID) (bool, error) { return false, nil }
func (m *memStore) ForceUnlock(context.Context, wiki.PageID) error      { return nil }
func (m *memStore) Search(_ context.Context, query string) ([]wiki.SearchHit, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	q := strings.ToLower(query)
	var hits []wiki.SearchHit
	for id, text := range m.pages {
		if strings.Contains(strings.ToLower(text), q) {
			hits = append(hits, wiki.SearchHit{ID: id, Score: strings.Count(strings.ToLower(text), q), Title: string(id)})
		}
	}
	return hits, nil
}

var _ wiki.Store = (*memStore)(nil)
