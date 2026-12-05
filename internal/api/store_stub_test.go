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
	mu       sync.RWMutex
	pages    map[wiki.PageID]string
	revs     map[wiki.PageID][]wiki.Revision
	info     map[wiki.PageID]wiki.PageInfo
	media    map[string][]byte
	mediaRev map[string]map[int64][]byte
	mediaIn  map[string]wiki.MediaInfo
	locks    map[wiki.PageID]bool
}

func newMemStore() *memStore {
	return &memStore{
		pages:    make(map[wiki.PageID]string),
		revs:     make(map[wiki.PageID][]wiki.Revision),
		info:     make(map[wiki.PageID]wiki.PageInfo),
		media:    make(map[string][]byte),
		mediaRev: make(map[string]map[int64][]byte),
		mediaIn:  make(map[string]wiki.MediaInfo),
		locks:    make(map[wiki.PageID]bool),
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

func (m *memStore) ReadMedia(_ context.Context, id string, rev int64) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if rev != 0 {
		if byRev, ok := m.mediaRev[id]; ok {
			if data, ok := byRev[rev]; ok {
				return data, nil
			}
		}
		return nil, fmt.Errorf("media %q revision %d not found", id, rev)
	}
	data, ok := m.media[id]
	if !ok {
		return nil, fmt.Errorf("media %q not found", id)
	}
	return data, nil
}

func (m *memStore) WriteMedia(_ context.Context, id string, data []byte, edit wiki.PageEdit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.media[id]; ok {
		rev := edit.Timestamp
		if rev == 0 {
			rev = currentUnix() - 1
		}
		if m.mediaRev[id] == nil {
			m.mediaRev[id] = make(map[int64][]byte)
		}
		m.mediaRev[id][rev] = old
	}
	m.media[id] = append([]byte(nil), data...)
	info := m.mediaIn[id]
	info.ID = id
	info.Exists = true
	info.Size = int64(len(data))
	info.ModTime = currentUnix()
	m.mediaIn[id] = info
	return nil
}

func (m *memStore) DeleteMedia(_ context.Context, id string, _ wiki.PageEdit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.media, id)
	delete(m.mediaIn, id)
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

func (m *memStore) MediaInfo(ctx context.Context, id string, rev int64) (wiki.MediaInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if rev != 0 {
		if byRev, ok := m.mediaRev[id]; ok {
			if data, ok := byRev[rev]; ok {
				return wiki.MediaInfo{ID: id, Exists: true, Size: int64(len(data)), ModTime: rev}, nil
			}
		}
		return wiki.MediaInfo{ID: id}, nil
	}
	if info, ok := m.mediaIn[id]; ok {
		return info, nil
	}
	if data, ok := m.media[id]; ok {
		return wiki.MediaInfo{ID: id, Exists: true, Size: int64(len(data)), ModTime: currentUnix()}, nil
	}
	return wiki.MediaInfo{ID: id}, nil
}

func (m *memStore) Lock(_ context.Context, id wiki.PageID) (wiki.UnlockFunc, error) {
	m.mu.Lock()
	m.locks[id] = true
	m.mu.Unlock()
	return func() error {
		m.mu.Lock()
		delete(m.locks, id)
		m.mu.Unlock()
		return nil
	}, nil
}

func (m *memStore) IsLocked(_ context.Context, id wiki.PageID) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.locks[id], nil
}

func (m *memStore) ForceUnlock(_ context.Context, id wiki.PageID) error {
	m.mu.Lock()
	delete(m.locks, id)
	m.mu.Unlock()
	return nil
}

func (m *memStore) ListMediaRevisions(_ context.Context, id string) ([]wiki.MediaRevision, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	byRev := m.mediaRev[id]
	out := make([]wiki.MediaRevision, 0, len(byRev))
	for rev, data := range byRev {
		out = append(out, wiki.MediaRevision{Rev: rev, Time: rev, User: "john", Size: int64(len(data)), Type: "E"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rev < out[j].Rev })
	return out, nil
}

// Search implements a minimal case-insensitive fulltext search for tests.
func (m *memStore) Search(ctx context.Context, query string) ([]wiki.SearchHit, error) {
	ids, err := m.ListPages(ctx, "")
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	out := make([]wiki.SearchHit, 0)
	for _, id := range ids {
		text, err := m.ReadPage(ctx, id, 0)
		if err != nil {
			continue
		}
		count := strings.Count(strings.ToLower(text), q)
		if count == 0 {
			continue
		}
		out = append(out, wiki.SearchHit{ID: id, Score: count, Snippet: "snippet:" + string(id), Title: string(id)})
	}
	return out, nil
}

var _ wiki.Store = (*memStore)(nil)
