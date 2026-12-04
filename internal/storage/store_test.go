package storage

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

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
		if err := s.WritePage(ctx, wiki.PageID(id), text, wiki.PageEdit{}); err != nil {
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
	// File mode should be 0644 (PHP fmode default).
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

// referenceDataDir is the path to the PHP DokuWiki reference installation.
// The golden test is skipped if it isn't present.
const referenceDataDir = "/Users/songcheng/Developer/dokuwiki-reference/data"

func TestGoldenReadReferencePage(t *testing.T) {
	if _, err := os.Stat(referenceDataDir); err != nil {
		t.Skip("PHP reference data not available")
	}
	s, err := NewStore(referenceDataDir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ReadPage(context.Background(), wiki.PageID("wiki:syntax"), 0)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(referenceDataDir, "pages", "wiki", "syntax.txt"))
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
		if err := s.WritePage(ctx, wiki.PageID(id), "x", wiki.PageEdit{}); err != nil {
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

func TestAtticAndLocks(t *testing.T) {
	dir := t.TempDir()
	if err := WriteAttic(dir, PageID("wiki:syntax"), 1234567890, "old text"); err != nil {
		t.Fatal(err)
	}
	path, err := AtticPath(dir, PageID("wiki:syntax"), 1234567890)
	if err != nil {
		t.Fatal(err)
	}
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
	// A real DokuWiki meta array subset.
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
	path := filepath.Join(referenceDataDir, "meta", "wiki", "syntax.meta")
	if _, err := os.Stat(path); err != nil {
		t.Skip("PHP reference meta not available")
	}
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
	root, err := DecodePHPSerialize(data)
	if err != nil {
		t.Fatalf("output is not valid PHP serialize: %v", err)
	}
	round := metaFromPHP(root)
	if round.Title != m.Title || round.User != m.User || round.Summary != m.Summary ||
		round.Date != m.Date || round.Created != m.Created || round.Revision != m.Revision {
		t.Errorf("meta round-trip mismatch: got %+v, want %+v", round, m)
	}
	// Verify the exact prefix of a minimal PHP serialization.
	if !strings.HasPrefix(string(data), `a:2:{s:7:"current";`) {
		t.Errorf("unexpected meta prefix: %q", string(data)[:40])
	}
}

func TestWriteMetaPreservesUnknownFields(t *testing.T) {
	src := filepath.Join(referenceDataDir, "meta", "wiki", "syntax.meta")
	if _, err := os.Stat(src); err != nil {
		t.Skip("PHP reference meta not available")
	}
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
	// Unknown structure must survive.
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

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
