package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/storage"
)

// PHP's wiki.getRecentChanges uses @filesize(wikiFN($id)). When a changelog
// entry refers to a page whose current file is absent, filesize() returns
// false and IXR emits <boolean>0</boolean> instead of <int>0</int>.
func TestLegacyRecentChangesMissingPageSizeBool(t *testing.T) {
	s := testServer(t)
	// Use a real file-backed store: a changelog entry can point at a page
	// whose current file is absent. That makes @filesize() return false in
	// PHP, while the page still appears in getRecentChanges().
	dir := t.TempDir()
	for _, d := range []string{"pages", "meta", "cache", "index", "locks", "media", "media_attic", "media_meta", "attic", "tmp", "log"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "meta", "_dokuwiki.changes"),
		[]byte("1796429812\t127.0.0.1\tC\twiki:syntax\t\tcreated\t\t0\n"), 0o644)
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Store = store
	ctx := withServer(context.Background(), s)
	v, err := s.call(ctx, "wiki.getRecentChanges", []Value{Int(0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.List()) != 1 {
		t.Fatalf("recent changes = %d, want 1", len(v.List()))
	}
	size, _ := v.List()[0].Get("size")
	if size.kind != kindBool || size.Bool() {
		t.Fatalf("size = %v, want Bool(false)", size)
	}
	wire := doXML(t, s, xmlRequest(t, "wiki.getRecentChanges", Int(0)))
	if !strings.Contains(wire.Body.String(), "<name>size</name><value><boolean>0</boolean>") {
		t.Errorf("size wire: %s", wire.Body.String())
	}
	// A page that exists with zero bytes is still <int>0</int>, matching PHP.
	// The first call above used a separate store instance; create a fresh one
	// so it sees the new file and changelog entry.
	os.WriteFile(filepath.Join(dir, "meta", "_dokuwiki.changes"),
		[]byte("1796429813\t127.0.0.1\tC\twiki:zero\t\tcreated\t\t0\n"), 0o644)
	if err := os.MkdirAll(filepath.Join(dir, "pages", "wiki"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "wiki", "zero.txt"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	store2, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Store = store2
	ctx = withServer(context.Background(), s)
	v, err = s.call(ctx, "wiki.getRecentChanges", []Value{Int(0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.List()) != 1 {
		t.Fatalf("recent changes after creating page = %d, want 1", len(v.List()))
	}
	entry := v.List()[0]
	size, ok := entry.Get("size")
	if !ok {
		t.Fatal("size member missing")
	}
	if size.kind != kindInt || size.Int() != 0 {
		t.Fatalf("size = %s (kind %s), want Int(0)", size.Kind(), size.Kind())
	}
}

// PHP's legacyGetPageInfoVersion() passes the caller's $rev to
// ApiCore::getPageInfo(), which assigns it to Page::$revision unchanged. A
// string revision therefore stays a string on the wire.
func TestLegacyGetPageInfoVersionStringRevision(t *testing.T) {
	s := testServer(t)
	ctx := withServer(context.Background(), s)
	// wiki.getPageInfoVersion with rev=0 returns the current revision; the
	// raw argument is still "0" on the PHP wire.
	const rev = "0"
	v, err := s.call(ctx, "wiki.getPageInfoVersion", []Value{String("wiki:syntax"), String(rev)})
	if err != nil {
		t.Fatal(err)
	}
	version, ok := v.Get("version")
	if !ok || version.kind != kindString || version.String() != rev {
		t.Fatalf("version = %v, want string %s", version, rev)
	}
	wire := doXML(t, s, xmlRequest(t, "wiki.getPageInfoVersion", String("wiki:syntax"), String(rev)))
	if !strings.Contains(wire.Body.String(), "<name>version</name><value><string>"+rev+"</string>") {
		t.Errorf("version wire: %s", wire.Body.String())
	}
	// A numeric argument remains numeric, matching PHP's typed input.
	v, err = s.call(ctx, "wiki.getPageInfoVersion", []Value{String("wiki:syntax"), Int(0)})
	if err != nil {
		t.Fatal(err)
	}
	version, _ = v.Get("version")
	if version.kind != kindInt {
		t.Fatalf("numeric rev version = %v, want int", version)
	}
	// The sibling method still returns the numeric changelog revision.
	plain, err := s.call(ctx, "wiki.getPageInfo", []Value{String("wiki:syntax")})
	if err != nil {
		t.Fatal(err)
	}
	version, _ = plain.Get("version")
	if version.kind != kindInt {
		t.Fatalf("wiki.getPageInfo version = %v, want int", version)
	}
}
