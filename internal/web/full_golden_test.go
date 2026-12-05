package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/adapters"
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// fullWikiStore is the small read-only slice of wiki.Store needed by the
// end-to-end golden test. It is backed by the real PHP-compatible storage
// layer, so metadata and changelogs are genuine.
type fullWikiStore struct {
	wiki.Store
	dir string
}

// isolateLocks copies the reference data directory into a temporary directory
// and drops any lock files left by PHP sessions. A stale lock changes the
// docInfo line and makes golden comparisons flaky (F-11).
func isolateLocks(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if strings.HasPrefix(rel, "locks"+string(filepath.Separator)) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
		return os.Chtimes(target, info.ModTime(), info.ModTime())
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// TestFullChainGolden renders a real page through the real parser and the
// real template, then compares it byte-for-byte with a page captured from
// `php -S` after NormalizeHTML. This is the full-chain complement to
// TestTemplateOuterShell, which injects a frozen body fragment.
func TestFullChainGolden(t *testing.T) {
	dataDir := os.Getenv("GODOKU_REF_DATA")
	if dataDir == "" {
		dataDir = filepath.Join(os.Getenv("HOME"), "Developer", "dokuwiki-reference", "data")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "pages", "wiki", "welcome.txt")); err != nil {
		t.Skipf("reference data dir not available at %s", dataDir)
	}
	dataDir = isolateLocks(t, dataDir)
	store, err := storage.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(parser.Config{
		BaseURL: "/", SiteURL: "http://127.0.0.1:8899/",
		Interwiki: parser.DefaultConfig().Interwiki, Acronyms: parser.DefaultConfig().Acronyms,
		MaxSectionLevel: 3, RelNofollow: true,
	})
	renderer := &adapters.ParserRenderer{Parser: p, WithTOC: true}
	h, err := NewHandler(Config{
		Store: store, Renderer: renderer,
		BaseURL: "http://127.0.0.1:8899/", SiteURL: "http://127.0.0.1:8899/",
		Title: "DokuWiki", StartPage: "start",
		Now:         func() time.Time { return time.Unix(1796401460, 0).UTC() },
		TCSSeed:     "4bfc33620f7172e07ce8577a7424e363",
		TJQuerySeed: "8faf3dc90234d51a499f4f428a0eae43",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	req.Host = "127.0.0.1:8899"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	want, err := os.ReadFile("testdata/welcome.full.html")
	if err != nil {
		t.Fatal(err)
	}
	got := string(NormalizeHTML(rec.Body.Bytes()))
	w := string(NormalizeHTML(want))
	if got != w {
		gl, wl := strings.Split(got, "\n"), strings.Split(w, "\n")
		for i := 0; i < len(gl) || i < len(wl); i++ {
			var g, x string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				x = wl[i]
			}
			if g != x {
				t.Errorf("line %d:\n got: %.400s\nwant: %.400s", i+1, g, x)
				break
			}
		}
		t.Fatalf("full-chain golden mismatch: got %d bytes, want %d bytes", len(got), len(w))
	}
}

// TestActionGolden verifies the edit action body against the PHP golden.
func TestActionGolden(t *testing.T) {
	dataDir := os.Getenv("GODOKU_REF_DATA")
	if dataDir == "" {
		dataDir = filepath.Join(os.Getenv("HOME"), "Developer", "dokuwiki-reference", "data")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "pages", "wiki", "welcome.txt")); err != nil {
		t.Skipf("reference data dir not available at %s", dataDir)
	}
	store, err := storage.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(parser.Config{BaseURL: "/", SiteURL: "http://127.0.0.1:8899/"})
	h, err := NewHandler(Config{
		Store: store, Renderer: &adapters.ParserRenderer{Parser: p},
		BaseURL: "http://127.0.0.1:8899/", SiteURL: "http://127.0.0.1:8899/",
		Title: "DokuWiki", StartPage: "start",
		Now:         func() time.Time { return time.Unix(1796401400, 0).UTC() },
		TCSSeed:     "4bfc33620f7172e07ce8577a7424e363",
		TJQuerySeed: "8faf3dc90234d51a499f4f428a0eae43",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do=edit", nil)
	req.Host = "127.0.0.1:8899"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	// Structural assertions on the edit form, not byte equality: the sectok
	// and changecheck values are request-specific.
	body := rec.Body.String()
	for _, want := range []string{
		`mode_edit`, `<form id="dw__editform"`, `name="wikitext"`,
		`name="changecheck"`, `name="summary"`, `id="edbtn__save"`,
		`id="wiki__editbar"`, `id="edit__summary"`, `<script>textChanged = false;</script>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("edit page missing %q", want)
		}
	}
	_ = context.Background()
}
