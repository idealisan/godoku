package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// TestSameLengthEditSizeChangeZero pins the PHP changelog/meta representation
// of an edit whose byte count did not change: "0" and i:0, not "".
func TestSameLengthEditSizeChangeZero(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const id = wiki.PageID("test:same")
	if err := s.WritePage(ctx, id, "abcd", wiki.PageEdit{Timestamp: 1700000000, Summary: "created"}); err != nil {
		t.Fatal(err)
	}
	if err := s.WritePage(ctx, id, "efgh", wiki.PageEdit{Timestamp: 1700000001, Summary: "edit"}); err != nil {
		t.Fatal(err)
	}
	changes, err := s.changesPath(id)
	if err != nil {
		t.Fatal(err)
	}
	want := "1700000000\t127.0.0.1\tC\ttest:same\t\tcreated\t\t4\n" +
		"1700000001\t127.0.0.1\tE\ttest:same\t\tedit\t\t0\n"
	if got := string(mustRead(t, changes)); got != want {
		t.Errorf("changelog = %q, want %q", got, want)
	}
	metaPath, err := s.metaPath(id, ".meta")
	if err != nil {
		t.Fatal(err)
	}
	root, err := DecodePHPSerialize(mustRead(t, metaPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"current", "persistent"} {
		sz := root.Get(scope).Get("last_change").Get("sizechange")
		if sz.Type != 'i' || sz.Int != 0 {
			t.Errorf("%s.sizechange = %v, want i:0", scope, sz)
		}
	}
}

// TestDeleteArchivesAndSweeps checks PageFile::saveWikiText()'s delete path:
// touch, saveOldRevision() at the new revision, unlink, purge metadata and
// io_sweepNS() for both the page and media trees.
func TestDeleteArchivesAndSweeps(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const id = wiki.PageID("a:b:page")
	if err := s.WritePage(ctx, id, "old content\n", wiki.PageEdit{Timestamp: 1700000100, Summary: "created"}); err != nil {
		t.Fatal(err)
	}
	// Make the namespace trees non-empty apart from the page, so the sweep
	// has observable directories to remove.
	for _, base := range []string{"pages", "media"} {
		if err := os.MkdirAll(filepath.Join(dir, base, "a", "b"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeletePage(ctx, id, wiki.PageEdit{Timestamp: 1700000200, Summary: "removed"}); err != nil {
		t.Fatal(err)
	}

	// The deleted content is archived at the deletion revision, like PHP's
	// touch() + saveOldRevision() sequence.
	if text, err := s.ReadPage(ctx, id, 1700000200); err != nil || text != "old content\n" {
		t.Errorf("ReadPage(at delete rev) = %q, %v", text, err)
	}
	if exists, err := s.PageExists(ctx, id, 0); err != nil || exists {
		t.Errorf("page still exists after delete: %v, %v", exists, err)
	}
	for _, base := range []string{"pages", "media"} {
		for _, rel := range []string{"a/b", "a"} {
			path := filepath.Join(dir, base, filepath.FromSlash(rel))
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("%s still present: %v", path, err)
			}
		}
	}

	// p_purge_metadata(): every current field is set to '', including the
	// array-valued ones (the check is on the outer array, not on 'current').
	metaPath, err := s.metaPath(id, ".meta")
	if err != nil {
		t.Fatal(err)
	}
	root, err := DecodePHPSerialize(mustRead(t, metaPath))
	if err != nil {
		t.Fatal(err)
	}
	cur := root.Get("current")
	for _, key := range cur.Keys {
		v := cur.Get(key.Str)
		if v.Type != 's' || v.Str != "" {
			t.Errorf("current.%s = %v, want empty string", key.Str, v)
		}
	}
}

// TestLockFileOwnership verifies that lock files carry PHP-readable owner
// data and that checklock-style ownership checks are applied.
func TestLockFileOwnership(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const id = wiki.PageID("test:locked")

	ctxAlice := WithLockOwner(ctx, LockOwner{User: "alice"})
	unlock, err := s.Lock(ctxAlice, id)
	if err != nil {
		t.Fatal(err)
	}
	path, err := LockPath(dir, PageID(id))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, path)); got != "alice" {
		t.Errorf("lock file = %q, want alice", got)
	}
	if locked, err := s.IsLocked(ctx, id); err != nil || !locked {
		t.Errorf("IsLocked(other user) = %v, %v; want true", locked, err)
	}
	if locked, err := s.IsLocked(ctxAlice, id); err != nil || locked {
		t.Errorf("IsLocked(owner) = %v, %v; want false", locked, err)
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("lock file still present after unlock: %v", err)
	}

	// Anonymous locks store "IP\nSession", as common.php's lock() does.
	anon := LockOwner{IP: "192.0.2.7", Session: "sess-1"}
	unlock, err = s.Lock(WithLockOwner(ctx, anon), id)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(mustRead(t, path)); got != "192.0.2.7\nsess-1" {
		t.Errorf("lock file = %q, want IP+session", got)
	}
	if locked, err := s.IsLocked(WithLockOwner(ctx, anon), id); err != nil || locked {
		t.Errorf("IsLocked(same session) = %v, %v; want false", locked, err)
	}
	if locked, err := s.IsLocked(WithLockOwner(ctx, LockOwner{IP: "192.0.2.7", Session: "sess-2"}), id); err != nil || !locked {
		t.Errorf("IsLocked(other session) = %v, %v; want true", locked, err)
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
}

// TestConfigurableLockTime pins conf['locktime'] handling of checklock().
func TestConfigurableLockTime(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const id = wiki.PageID("test:stale")
	path, err := LockPath(dir, PageID(id))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("someone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	s.SetLockTime(time.Second)
	if locked, err := s.IsLocked(ctx, id); err != nil || locked {
		t.Errorf("IsLocked(expired) = %v, %v; want false", locked, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expired lock file was not removed: %v", err)
	}
}

// TestNoIndexedMarkerAfterWrite keeps Go from claiming a page is indexed
// when it never writes PHP's data/index files.
func TestNoIndexedMarkerAfterWrite(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const id = wiki.PageID("test:index")
	if err := s.WritePage(ctx, id, "searchable text", wiki.PageEdit{Timestamp: 1700000000}); err != nil {
		t.Fatal(err)
	}
	path, err := s.metaPath(id, ".indexed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf(".indexed marker exists: %v", err)
	}
	// Go's own search works from page sources without the marker.
	hits, err := s.Search(ctx, "searchable")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, h := range hits {
		if h.ID == id {
			found = true
		}
	}
	if !found {
		t.Errorf("Search did not find %s: %+v", id, hits)
	}
	// A stale marker left by an older Go build is cleared on the next edit.
	if err := os.WriteFile(path, []byte("9"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.WritePage(ctx, id, "searchable text again", wiki.PageEdit{Timestamp: 1700000001}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("stale .indexed marker survived edit: %v", err)
	}
}
