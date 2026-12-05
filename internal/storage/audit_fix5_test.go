package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

// C-2: concurrent writes to the same page must serialize revision allocation,
// attic archiving and changelog appends, just like PHP's lock-protected
// PageFile::saveWikiText(). Without the per-page mutex, writers read the same
// "latest" revision and overwrite each other's attic files.
func TestConcurrentWriteSamePage(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const id = wiki.PageID("test:concurrent")

	const writes = 50
	var wg sync.WaitGroup
	errs := make(chan error, writes)
	start := make(chan struct{})
	for i := 0; i < writes; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			text := fmt.Sprintf("version %d\n", i)
			if err := s.WritePage(ctx, id, text, wiki.PageEdit{}); err != nil {
				errs <- err
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent WritePage: %v", err)
	}

	// The changelog must have one line per write, with strictly unique dates.
	changePath, err := s.changesPath(id)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(mustRead(t, changePath)), "\n"), "\n")
	if len(lines) != writes {
		t.Fatalf("changelog has %d lines, want %d", len(lines), writes)
	}
	seen := make(map[string]bool, writes)
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) == 0 || seen[fields[0]] {
			t.Fatalf("duplicate revision timestamp %q in changelog", fields[0])
		}
		seen[fields[0]] = true
	}

	// Every archived revision keeps its own file: writes-1 attic files
	// (the current page holds the newest revision).
	atticDir := filepath.Join(dir, "attic", "test")
	entries, err := os.ReadDir(atticDir)
	if err != nil {
		t.Fatal(err)
	}
	atticCount := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".txt.gz") || strings.HasSuffix(e.Name(), ".txt.bz2") {
			atticCount++
		}
	}
	if atticCount != writes-1 {
		t.Errorf("attic has %d files, want %d", atticCount, writes-1)
	}

	// Revisions are strictly monotone (newest first) and all are readable.
	revs, err := s.ListRevisions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != writes-1 {
		t.Fatalf("ListRevisions returned %d entries, want %d", len(revs), writes-1)
	}
	for i := 1; i < len(revs); i++ {
		if revs[i-1].Rev <= revs[i].Rev {
			t.Fatalf("revisions not strictly monotone at %d: %d <= %d", i, revs[i].Rev, revs[i-1].Rev)
		}
	}
	for _, rev := range revs {
		text, err := s.ReadRevision(ctx, id, rev.Rev)
		if err != nil {
			t.Errorf("ReadRevision(%d): %v", rev.Rev, err)
		}
		if !strings.HasPrefix(text, "version ") {
			t.Errorf("ReadRevision(%d) = %q, want an archived version", rev.Rev, text)
		}
	}
}

// C-1: an absurdly long ID used to produce a 500 (ENAMETOOLONG) because the
// web layer clamped the raw ID to 255 bytes but the encoded filename still
// exceeded NAME_MAX. The storage layer must treat such IDs as missing pages
// so the web renderer renders the normal "not found" view with HTTP 200.
func TestLongPageIDIsNotFound(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// 255 bytes is the web layer's own clamp: even that leaves a 259-byte
	// encoded filename, which the old code passed straight to the OS.
	for _, n := range []int{255, 256, 10000, 100000} {
		id := wiki.PageID(strings.Repeat("a", n))
		if _, err := s.ReadPage(ctx, id, 0); !IsNotFound(err) {
			t.Errorf("ReadPage(%d chars) error = %v, want notFound (no ENAMETOOLONG)", n, err)
		}
		if exists, err := s.PageExists(ctx, id, 0); err != nil || exists {
			t.Errorf("PageExists(%d chars) = %v, %v; want false, nil", n, exists, err)
		}
		if err := s.WritePage(ctx, id, "content", wiki.PageEdit{}); !IsNotFound(err) {
			t.Errorf("WritePage(%d chars) = %v, want notFound", n, err)
		}
	}
}
