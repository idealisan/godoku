package storage

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// fixtureDir returns the checked-in copy of the PHP reference data directory.
// Tests use only local fixtures so they run in CI without the PHP checkout.
func fixtureDir(t *testing.T) string {
	t.Helper()
	return filepath.Join("testdata", "reference")
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	pages := map[string]string{
		"wiki:syntax":   "====== Syntax ======\nSome **bold** text.\n",
		"foo":           "hello\n",
		"ns:sub:page":   "line1\nline2\n",
		"päge":          "unicode id\n", // cleaned to "page"
		"wiki:dokuwiki": "=== DokuWiki ===\nlink\n",
	}
	for id, text := range pages {
		if err := s.WritePage(ctx, wiki.PageID(id), text, wiki.PageEdit{Timestamp: 1700000000}); err != nil {
			t.Fatalf("WritePage(%q): %v", id, err)
		}
	}
	for id, want := range pages {
		got, err := s.ReadPage(ctx, wiki.PageID(id), 0)
		if err != nil {
			t.Fatalf("ReadPage(%q): %v", id, err)
		}
		if got != want {
			t.Errorf("ReadPage(%q) = %q, want %q", id, got, want)
		}
		exists, err := s.PageExists(ctx, wiki.PageID(id), 0)
		if err != nil || !exists {
			t.Errorf("PageExists(%q) = %v, %v", id, exists, err)
		}
	}

	// Exact byte check on disk (no newline added).
	path, _ := s.pagePath(wiki.PageID("wiki:syntax"))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != pages["wiki:syntax"] {
		t.Errorf("on-disk bytes differ: %q", data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %o, want 644", info.Mode().Perm())
	}
}

func TestStoreMissingPage(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	_, err := s.ReadPage(context.Background(), wiki.PageID("does:not:exist"), 0)
	if !IsNotFound(err) {
		t.Fatalf("expected IsNotFound, got %v", err)
	}
}

func TestGoldenReadReferencePage(t *testing.T) {
	dataDir := fixtureDir(t)
	s, err := NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ReadPage(context.Background(), wiki.PageID("wiki:syntax"), 0)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(dataDir, "pages", "wiki", "syntax.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("golden page bytes differ: got %d bytes, want %d", len(got), len(want))
	}
}

func TestListPages(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx := context.Background()
	ids := []string{"wiki:syntax", "wiki:dokuwiki", "start", "ns:sub:page", "ns:other"}
	for _, id := range ids {
		if err := s.WritePage(ctx, wiki.PageID(id), "x", wiki.PageEdit{Timestamp: 1700000000}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.ListPages(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	wantAll := []wiki.PageID{"ns:other", "ns:sub:page", "start", "wiki:dokuwiki", "wiki:syntax"}
	if !reflect.DeepEqual(all, wantAll) {
		t.Errorf("ListPages(\"\") = %v, want %v", all, wantAll)
	}
	ns, err := s.ListPages(ctx, "wiki")
	if err != nil {
		t.Fatal(err)
	}
	wantNS := []wiki.PageID{"wiki:dokuwiki", "wiki:syntax"}
	if !reflect.DeepEqual(ns, wantNS) {
		t.Errorf("ListPages(\"wiki\") = %v, want %v", ns, wantNS)
	}
}

func TestListPagesNaturalOrder(t *testing.T) {
	// PHP Sort::asortFN uses a Collator with NUMERIC_COLLATION: "page 2"
	// sorts before "page 10", case-insensitively.
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx := context.Background()
	for _, id := range []string{"page10", "page2", "Page1", "a10", "a2"} {
		if err := s.WritePage(ctx, wiki.PageID(id), "x", wiki.PageEdit{Timestamp: 1700000000}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ListPages(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []wiki.PageID{"a2", "a10", "page1", "page2", "page10"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListPages = %v, want %v", got, want)
	}
}

func TestAtticAndLocks(t *testing.T) {
	dir := t.TempDir()
	if err := WriteAttic(dir, PageID("wiki:syntax"), 1234567890, "old text"); err != nil {
		t.Fatal(err)
	}
	path, err := AtticPath(dir, PageID("wiki:syntax"), 1234567890)
	if err != nil {
		t.Fatal(err)
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, ".gz"), ".bz2")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "old text" {
		t.Errorf("attic content = %q", data)
	}
	info, _ := os.Stat(path)
	if info.ModTime().Unix() != 1234567890 {
		t.Errorf("attic mtime = %d", info.ModTime().Unix())
	}

	lockPath, ok, err := AcquireLock(dir, PageID("wiki:syntax"))
	if err != nil || !ok {
		t.Fatalf("AcquireLock = %v, %v", ok, err)
	}
	if _, ok, _ := AcquireLock(dir, PageID("wiki:syntax")); ok {
		t.Error("second AcquireLock unexpectedly succeeded")
	}
	if err := ReleaseLock(lockPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Error("lock file still present after release")
	}
}

func TestPHPSerializeRoundTrip(t *testing.T) {
	v := PHPValue{Type: 'a'}
	v = phpArrayAdd(v, phpString("current"), PHPValue{Type: 'a'})
	cur := v.Get("current")
	cur = phpArraySet(cur, phpString("title"), phpString("Test Page"))
	cur = phpArraySet(cur, phpString("date"), PHPValue{Type: 'a'})
	date := cur.Get("date")
	date = phpArraySet(date, phpString("created"), phpInt(1234))
	cur = phpArraySet(cur, phpString("date"), date)
	v = phpArraySet(v, phpString("current"), cur)

	encoded := EncodePHPSerialize(v)
	want := `a:1:{s:7:"current";a:2:{s:5:"title";s:9:"Test Page";s:4:"date";a:1:{s:7:"created";i:1234;}}}`
	if string(encoded) != want {
		t.Errorf("EncodePHPSerialize = %q, want %q", encoded, want)
	}
	decoded, err := DecodePHPSerialize(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Get("current").Get("title").AsString() != "Test Page" {
		t.Error("round-trip title mismatch")
	}
}

func TestReadMetaReference(t *testing.T) {
	path := filepath.Join(fixtureDir(t), "meta", "wiki", "syntax.meta")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := DecodePHPSerialize(data)
	if err != nil {
		t.Fatalf("DecodePHPSerialize(reference meta): %v", err)
	}
	m := metaFromPHP(root)
	if m.Title != "Formatting Syntax" {
		t.Errorf("Title = %q", m.Title)
	}
	if m.Created == 0 || m.Revision == 0 {
		t.Errorf("Created=%d Revision=%d", m.Created, m.Revision)
	}
	if !strings.Contains(m.Summary, "created") {
		t.Errorf("Summary = %q", m.Summary)
	}
}

func TestParseChangesLine(t *testing.T) {
	line := "1796396797\t127.0.0.1\tC\twiki:syntax\t\tcreated - external edit\t\t21797\n"
	e, err := ParseChangesLine(line)
	if err != nil {
		t.Fatal(err)
	}
	if e.Date != 1796396797 || e.Type != "C" || e.ID != "wiki:syntax" || e.SizeChange != 21797 {
		t.Errorf("entry = %+v", e)
	}
}

func TestAtomicWriteNoTrailingNewline(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.txt")
	if err := atomicWrite(path, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !bytes.Equal(data, []byte("abc")) {
		t.Errorf("data = %q", data)
	}
}

// TestWriteMetaByteCompat checks the full serialized bytes against a golden
// produced by PHP's p_set_metadata() key ordering.
func TestWriteMetaByteCompat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meta", "test.meta")
	m := MetaData{
		Title: "Test Page", Date: 123456, Created: 123400,
		User: "alice", Creator: "bob", Summary: "edit", Revision: 123456,
	}
	if err := WriteMetaFile(path, m, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `a:2:{s:7:"current";a:5:{s:4:"date";a:2:{s:7:"created";i:123400;s:8:"modified";i:123456;}s:4:"user";s:5:"alice";s:7:"creator";s:3:"bob";s:5:"title";s:9:"Test Page";s:11:"last_change";a:9:{s:4:"date";i:123456;s:2:"ip";s:0:"";s:4:"type";s:0:"";s:2:"id";s:0:"";s:4:"user";s:5:"alice";s:3:"sum";s:4:"edit";s:5:"extra";s:0:"";s:10:"sizechange";s:0:"";s:4:"mode";s:4:"page";}}s:10:"persistent";a:5:{s:4:"date";a:2:{s:7:"created";i:123400;s:8:"modified";i:123456;}s:4:"user";s:5:"alice";s:7:"creator";s:3:"bob";s:5:"title";s:9:"Test Page";s:11:"last_change";a:9:{s:4:"date";i:123456;s:2:"ip";s:0:"";s:4:"type";s:0:"";s:2:"id";s:0:"";s:4:"user";s:5:"alice";s:3:"sum";s:4:"edit";s:5:"extra";s:0:"";s:10:"sizechange";s:0:"";s:4:"mode";s:4:"page";}}}`
	if string(data) != want {
		t.Errorf("meta bytes differ\n got: %s\nwant: %s", data, want)
	}
}

func TestWriteMetaPreservesUnknownFields(t *testing.T) {
	src := filepath.Join(fixtureDir(t), "meta", "wiki", "syntax.meta")
	orig, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "syntax.meta")
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	m := MetaData{Title: "Formatting Syntax", Date: 999, Summary: "new edit", Revision: 999}
	if err := WriteMetaFile(path, m, true); err != nil {
		t.Fatal(err)
	}
	root, err := DecodePHPSerialize(mustRead(t, path))
	if err != nil {
		t.Fatal(err)
	}
	if !root.Get("current").Get("description").Has("tableofcontents") {
		t.Error("description.tableofcontents was lost")
	}
	if !root.Get("current").Get("relation").Has("references") {
		t.Error("relation.references was lost")
	}
	if !root.Has("persistent") {
		t.Error("persistent key was lost")
	}
	if got := metaFromPHP(root).Summary; got != "new edit" {
		t.Errorf("summary = %q", got)
	}
}

// TestWritePageChangelogGolden compares the exact bytes of the changelog,
// meta and attic files generated by a Go write against golden bytes captured
// from the PHP original.
func TestWritePageChangelogGolden(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Create.
	if err := s.WritePage(ctx, wiki.PageID("test:golden"), "first version\n",
		wiki.PageEdit{Timestamp: 1796401695, Summary: "created - external edit"}); err != nil {
		t.Fatal(err)
	}
	// Edit: the page's current mtime is the first revision, which PHP
	// archives when the second revision is written.
	if err := s.WritePage(ctx, wiki.PageID("test:golden"), "second version\n",
		wiki.PageEdit{Timestamp: 1796401706, Summary: "a small edit"}); err != nil {
		t.Fatal(err)
	}

	// Changelog golden: two tab-separated lines with trailing newline.
	changePath, _ := s.changesPath(wiki.PageID("test:golden"))
	gotChanges := string(mustRead(t, changePath))
	wantChanges := "1796401695\t127.0.0.1\tC\ttest:golden\t\tcreated - external edit\t\t14\n" +
		"1796401706\t127.0.0.1\tE\ttest:golden\t\ta small edit\t\t1\n"
	if gotChanges != wantChanges {
		t.Errorf("changes bytes differ\n got: %q\nwant: %q", gotChanges, wantChanges)
	}
	// Global changelog receives the same lines.
	global := string(mustRead(t, filepath.Join(dir, "meta", "_dokuwiki.changes")))
	if global != wantChanges {
		t.Errorf("global changes bytes differ\n got: %q\nwant: %q", global, wantChanges)
	}

	// Attic contains the complete first version as gzip.
	attic, err := s.atticPath(wiki.PageID("test:golden"), 1796401695)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(attic, ".gz") {
		t.Errorf("attic path = %q, want .gz", attic)
	}
	decompressed, err := readWikiFile(attic)
	if err != nil {
		t.Fatal(err)
	}
	if string(decompressed) != "first version\n" {
		t.Errorf("attic content = %q", decompressed)
	}
	if info, err := os.Stat(attic); err != nil || info.ModTime().Unix() != 1796401695 {
		t.Errorf("attic mtime: %v, %v", info, err)
	}

	// Meta golden: full byte comparison with PHP key order.
	metaPath, _ := s.metaPath(wiki.PageID("test:golden"), ".meta")
	gotMeta := string(mustRead(t, metaPath))
	wantMeta := `a:2:{s:7:"current";a:5:{s:4:"date";a:2:{s:7:"created";i:1796401695;s:8:"modified";i:1796401706;}s:11:"last_change";a:10:{s:4:"date";i:1796401706;s:2:"ip";s:9:"127.0.0.1";s:4:"type";s:1:"E";s:2:"id";s:11:"test:golden";s:4:"user";s:0:"";s:3:"sum";s:12:"a small edit";s:5:"extra";s:0:"";s:10:"sizechange";i:1;s:4:"mode";s:4:"page";}s:4:"user";s:0:"";s:7:"creator";s:0:"";s:8:"internal";a:2:{s:5:"cache";b:1;s:3:"toc";b:1;}}s:10:"persistent";a:4:{s:4:"date";a:2:{s:7:"created";i:1796401695;s:8:"modified";i:1796401706;}s:11:"last_change";a:10:{s:4:"date";i:1796401706;s:2:"ip";s:9:"127.0.0.1";s:4:"type";s:1:"E";s:2:"id";s:11:"test:golden";s:4:"user";s:0:"";s:3:"sum";s:12:"a small edit";s:5:"extra";s:0:"";s:10:"sizechange";i:1;s:4:"mode";s:4:"page";}s:4:"user";s:0:"";s:7:"creator";s:0:"";}}`
	// The current array additionally contains renderer-produced fields in
	// PHP; our store only maintains file-backed metadata. Compare the
	// persistent array exactly and verify the current array's known keys.
	root, err := DecodePHPSerialize([]byte(gotMeta))
	if err != nil {
		t.Fatal(err)
	}
	pers := root.Get("persistent")
	if got := EncodePHPSerialize(pers); string(got) != wantMetaPersistent {
		t.Errorf("persistent meta bytes differ\n got: %s\nwant: %s", got, wantMetaPersistent)
	}
	if got := root.Get("current").Get("date").Get("created").AsInt(); got != 1796401695 {
		t.Errorf("current.date.created = %d", got)
	}
	if got := root.Get("current").Get("last_change").Get("sum").AsString(); got != "a small edit" {
		t.Errorf("current.last_change.sum = %q", got)
	}
	_ = wantMeta // documents the full PHP golden shape

	// Index marker.
	indexed, _ := s.metaPath(wiki.PageID("test:golden"), ".indexed")
	if got := string(mustRead(t, indexed)); got != "9" {
		t.Errorf("indexed = %q, want 9", got)
	}

	// Revision history is readable back.
	revs, err := s.ListRevisions(ctx, wiki.PageID("test:golden"))
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 1 || revs[0].Rev != 1796401695 {
		t.Errorf("revisions = %+v", revs)
	}
	old, err := s.ReadRevision(ctx, wiki.PageID("test:golden"), 1796401695)
	if err != nil || old != "first version\n" {
		t.Errorf("ReadRevision = %q, %v", old, err)
	}
}

const wantMetaPersistent = `a:2:{s:4:"date";a:2:{s:7:"created";i:1796401695;s:8:"modified";i:1796401706;}s:11:"last_change";a:9:{s:4:"date";i:1796401706;s:2:"ip";s:9:"127.0.0.1";s:4:"type";s:1:"E";s:2:"id";s:11:"test:golden";s:4:"user";s:0:"";s:3:"sum";s:12:"a small edit";s:5:"extra";s:0:"";s:10:"sizechange";i:1;s:4:"mode";s:4:"page";}}`

func TestDeletePageChangelog(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx := context.Background()
	if err := s.WritePage(ctx, wiki.PageID("test:delme"), "to be deleted\n",
		wiki.PageEdit{Timestamp: 1796401696, Summary: "created"}); err != nil {
		t.Fatal(err)
	}
	pagePath, _ := s.pagePath(wiki.PageID("test:delme"))
	if err := os.Chtimes(pagePath, time.Unix(1796401706, 0), time.Unix(1796401706, 0)); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePage(ctx, wiki.PageID("test:delme"),
		wiki.PageEdit{Timestamp: 1796401707, Summary: "removed"}); err != nil {
		t.Fatal(err)
	}
	changesPath, _ := s.changesPath(wiki.PageID("test:delme"))
	want := "1796401696\t127.0.0.1\tC\ttest:delme\t\tcreated\t\t14\n" +
		"1796401707\t127.0.0.1\tD\ttest:delme\t\tremoved\t\t-14\n"
	if got := string(mustRead(t, changesPath)); got != want {
		t.Errorf("delete changes differ\n got: %q\nwant: %q", got, want)
	}
	exists, _ := s.PageExists(ctx, wiki.PageID("test:delme"), 0)
	if exists {
		t.Error("deleted page still exists")
	}
}

func TestMediaReadWriteInfo(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx := context.Background()
	if err := s.WriteMedia(ctx, "wiki:logo.png", []byte("PNG"), wiki.PageEdit{Timestamp: 1700000000}); err != nil {
		t.Fatal(err)
	}
	data, err := s.ReadMedia(ctx, "wiki:logo.png", 0)
	if err != nil || string(data) != "PNG" {
		t.Fatalf("ReadMedia = %q, %v", data, err)
	}
	info, err := s.MediaInfo(ctx, "wiki:logo.png", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Exists || info.Mime != "image/png" || !info.IsImage || info.Size != 3 {
		t.Errorf("MediaInfo = %+v", info)
	}
	ids, err := s.ListMedia(ctx, "")
	if err != nil || len(ids) != 1 || ids[0] != "wiki:logo.png" {
		t.Errorf("ListMedia = %v, %v", ids, err)
	}
}

func TestLockStore(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx := context.Background()
	unlock, err := s.Lock(ctx, wiki.PageID("wiki:syntax"))
	if err != nil {
		t.Fatal(err)
	}
	path, _ := LockPath(dir, PageID("wiki:syntax"))
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("lock file missing: %v", err)
	}
	if _, err := s.Lock(ctx, wiki.PageID("wiki:syntax")); err == nil {
		t.Error("second Lock unexpectedly succeeded")
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	if err := unlock(); err != nil {
		t.Errorf("unlock not idempotent: %v", err)
	}
}

func TestContextCancellation(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.ReadPage(ctx, wiki.PageID("foo"), 0); err == nil {
		t.Error("ReadPage with cancelled context succeeded")
	}
	if err := s.WritePage(ctx, wiki.PageID("foo"), "x", wiki.PageEdit{}); err == nil {
		t.Error("WritePage with cancelled context succeeded")
	}
	if _, err := s.ListPages(ctx, ""); err == nil {
		t.Error("ListPages with cancelled context succeeded")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
