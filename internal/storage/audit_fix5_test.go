package storage

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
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

	// PHP archives the just-written content at every revision, so all writes
	// have an attic file (the current page duplicates the newest one).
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
	if atticCount != writes {
		t.Errorf("attic has %d files, want %d", atticCount, writes)
	}
	// The newest revision must be readable from the attic, as PHP's
	// rawWiki($id, $rev) does for the changelog's newest entry.
	newest, err := s.readChanges(id)
	if err != nil || len(newest) == 0 {
		t.Fatalf("readChanges: %v", err)
	}
	if text, err := s.ReadRevision(ctx, id, newest[0].Date); err != nil {
		t.Errorf("ReadRevision(newest %d): %v", newest[0].Date, err)
	} else if !strings.HasPrefix(text, "version ") {
		t.Errorf("newest revision = %q", text)
	}

	// Revisions are strictly monotone (newest first) and all are readable.
	revs, err := s.ListRevisions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != writes {
		t.Fatalf("ListRevisions returned %d entries, want %d", len(revs), writes)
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

// TestFirstCreateMetaPHPColden verifies that a first page write produces
// exactly the .meta bytes of the real PHP DokuWiki reference. The golden was
// generated with testdata/firstcreate/generate.php; the creation date is
// pinned because PHP uses filectime(), which cannot be set portably.
func TestFirstCreateMetaPHPGolden(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.WritePage(ctx, "test:golden", "line1\nline2\n",
		wiki.PageEdit{Timestamp: 1796401695, Summary: "created - external edit"}); err != nil {
		t.Fatal(err)
	}
	// Replace the real creation timestamp with the pinned golden value so the
	// rest of the file can be compared byte-for-byte.
	metaPath, _ := s.metaPath("test:golden", ".meta")
	data := mustRead(t, metaPath)
	root, err := DecodePHPSerialize(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"current", "persistent"} {
		date := phpArraySet(root.Get(scope).Get("date"), phpString("created"), phpInt(1796400000))
		root = phpArraySet(root, phpString(scope), phpArraySet(root.Get(scope), phpString("date"), date))
	}

	want := string(mustRead(t, filepath.Join("testdata", "firstcreate", "meta.php.golden")))
	if got := string(EncodePHPSerialize(root)); got != want {
		t.Errorf("first-create meta bytes differ\n got: %s\nwant: %s", got, want)
	}
	// The golden must be valid PHP: date,last_change,user,creator,internal,
	// description,relation in that order; no empty tableofcontents array.
	cur := root.Get("current")
	if !cur.Get("date").Has("created") || !cur.Get("date").Has("modified") {
		t.Errorf("current.date = %v, want created+modified", cur.Get("date").Keys)
	}
	if got := len(cur.Keys); got != 7 {
		t.Errorf("current has %d keys, want 7", got)
	}
	if cur.Get("description").Has("tableofcontents") {
		t.Error("empty tableofcontents key written")
	}
}

// TestFirstCreateAttic verifies PHP's saveOldRevision() behaviour on create:
// the just-written current content is also archived in data/attic at the
// changelog revision timestamp.
func TestFirstCreateAttic(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const rev = int64(1796401695)
	if err := s.WritePage(ctx, "test:golden", "line1\nline2\n",
		wiki.PageEdit{Timestamp: rev, Summary: "created - external edit"}); err != nil {
		t.Fatal(err)
	}
	path, err := s.atticPath("test:golden", rev)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(path, ".gz") {
		t.Fatalf("attic path = %q, want .gz", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	text, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if string(text) != "line1\nline2\n" {
		t.Errorf("attic content = %q, want line1\\nline2\\n", text)
	}
	// Compare against the real PHP-generated attic for byte parity.
	wantGz := mustRead(t, filepath.Join("testdata", "firstcreate", "attic.php.golden.gz"))
	if !bytes.Equal(data, wantGz) {
		t.Errorf("attic gzip bytes differ: got %d bytes, want %d", len(data), len(wantGz))
	}
	if text, err := s.ReadRevision(ctx, "test:golden", rev); err != nil || text != "line1\nline2\n" {
		t.Errorf("ReadRevision(%d) = %q, %v", rev, text, err)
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
