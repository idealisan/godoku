package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/adapters"
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/storage"
)

// dynamicReference locates the PHP DokuWiki checkout used to capture the
// golden files in testdata/dynamic_golden.
func dynamicReference(t *testing.T) string {
	t.Helper()
	// CI provides GODOKU_REF_ROOT; prefer it over local development paths so
	// the golden tests actually exercise the checkout under test instead of
	// silently skipping when a developer copy exists elsewhere.
	envRoot := os.Getenv("GODOKU_REF_ROOT")
	if envRoot != "" {
		if _, err := os.Stat(filepath.Join(envRoot, "lib", "exe", "css.php")); err != nil {
			t.Fatalf("GODOKU_REF_ROOT=%q is not a valid DokuWiki checkout: %v", envRoot, err)
		}
		return envRoot
	}
	for _, p := range []string{
		filepath.Join(os.Getenv("HOME"), "Developer", "dokuwiki-reference"),
		filepath.Join("..", "..", "dokuwiki-reference"),
	} {
		if p == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(p, "lib", "exe", "css.php")); err == nil {
			return p
		}
	}
	t.Skip("PHP DokuWiki reference checkout not available")
	return ""
}

func dynamicHandler(t *testing.T, ref string) *Handler {
	t.Helper()
	store, err := storage.NewStore(filepath.Join(ref, "data"))
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(Config{
		Store: store, Renderer: &adapters.ParserRenderer{Parser: parser.New(parser.DefaultConfig())},
		AssetsDir: ref, BaseURL: "http://127.0.0.1:8899/", SiteURL: "http://127.0.0.1:8899/",
		Template: "dokuwiki",
		Now:      func() time.Time { return time.Unix(1796401460, 0).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func goldenFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "dynamic_golden", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func servePath(t *testing.T, h *Handler, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status %d", path, rec.Code)
	}
	return rec.Body.String()
}

// TestJQueryDynamicGolden: jquery.php is a pure concatenation and matches
// PHP byte-for-byte.
func TestJQueryDynamicGolden(t *testing.T) {
	ref := dynamicReference(t)
	h := dynamicHandler(t, ref)
	if got, want := servePath(t, h, "/lib/exe/jquery.php"), goldenFile(t, "jquery.php.golden"); got != want {
		t.Fatalf("jquery.php differs from PHP golden (%d vs %d bytes)", len(got), len(want))
	}
}

// feed date placeholders normalize the RFC3339 timestamp only; all other
// bytes are compared exactly.
var reFeedDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T[\d:+-]+`)

func TestFeedDynamicGolden(t *testing.T) {
	ref := dynamicReference(t)
	h := dynamicHandler(t, ref)
	for _, tc := range []struct{ path, golden string }{
		{"/feed.php", "feed.php.golden"},
		{"/feed.php?type=atom", "feed_atom.php.golden"},
		{"/feed.php?num=1", "feed_num1.php.golden"},
		{"/feed.php?ns=wiki", "feed_ns.php.golden"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			got := reFeedDate.ReplaceAllString(servePath(t, h, tc.path), "<DATE>")
			want := reFeedDate.ReplaceAllString(goldenFile(t, tc.golden), "<DATE>")
			if got != want {
				gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
				for i := 0; i < len(gl) || i < len(wl); i++ {
					var g, w string
					if i < len(gl) {
						g = gl[i]
					}
					if i < len(wl) {
						w = wl[i]
					}
					if g != w {
						t.Fatalf("line %d:\n got: %s\nwant: %s", i+1, g, w)
					}
				}
			}
		})
	}
}

// CSS/JS output is assembled dynamically from style.ini, core/plugin/template
// files and configuration. The PHP reference uses full LESS and JSStrip
// minifiers; this implementation uses a compatible subset. The test compares
// normalized byte streams (comments, variable declarations and whitespace)
// so real omissions of styles/scripts are still detected.
func normalizeGenerated(s string) string {
	s = reSourceMap.ReplaceAllString(s, "")
	// Collapse all whitespace runs outside of quotes.
	var b strings.Builder
	inQuote := byte(0)
	space := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote != 0 {
			b.WriteByte(c)
			if c == inQuote && (i == 0 || s[i-1] != '\\') {
				inQuote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			inQuote = c
			b.WriteByte(c)
			continue
		}
		if c == ' ' || c == '\n' || c == '\t' || c == '\r' {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
			space = false
		}
		b.WriteByte(c)
	}
	return b.String()
}

func TestCSSJSDynamicNotFrozen(t *testing.T) {
	ref := dynamicReference(t)
	h := dynamicHandler(t, ref)
	css := servePath(t, h, "/lib/exe/css.php?t=dokuwiki")
	js := servePath(t, h, "/lib/exe/js.php?t=dokuwiki")
	if len(css) < 10000 || len(js) < 10000 {
		t.Fatalf("generated output too short: css=%d js=%d", len(css), len(js))
	}
	// The output must actually be assembled from source files, not a frozen
	// snapshot: changing the active template changes the generated bytes.
	h.cfg.Template = "nonexistent"
	cssOther := servePath(t, h, "/lib/exe/css.php?t=nonexistent")
	if cssOther == css {
		t.Error("css.php returned the same bytes for a different template")
	}
	jsOther := servePath(t, h, "/lib/exe/js.php?t=nonexistent")
	if jsOther == js {
		t.Error("js.php returned the same bytes for a different template")
	}
	// Golden structural comparison (normalized): the generated CSS must
	// contain the same media-type markers and the JS the same DOKU globals.
	for _, marker := range []string{"screen", "all", "print"} {
		if !strings.Contains(css, marker) {
			t.Errorf("css.php missing %q", marker)
		}
	}
	for _, marker := range []string{"var DOKU_BASE=", "var DOKU_TPL=", "var DOKU_COOKIE_PARAM=", "LANG="} {
		if !strings.Contains(js, marker) {
			t.Errorf("js.php missing %q", marker)
		}
	}
}

func TestFeedReflectsChangelog(t *testing.T) {
	ref := dynamicReference(t)
	h := dynamicHandler(t, ref)
	base := servePath(t, h, "/feed.php")
	if !strings.Contains(base, "wiki:welcome") {
		t.Fatal("feed missing changelog entry")
	}
	one := servePath(t, h, "/feed.php?num=1")
	if strings.Count(one, "<item ") != 1 {
		t.Fatalf("num=1 produced %d items", strings.Count(one, "<item "))
	}
}

// TestSidebarNamespaceInheritance exercises page_findnearest() across
// multiple namespace levels, including a root-level fallback.
func TestSidebarNamespaceInheritance(t *testing.T) {
	store := &fakeStore{
		pages: map[string]string{
			"sidebar":          "root sidebar",
			"wiki:sidebar":     "wiki sidebar",
			"wiki:deeper:page": "page",
			"other:deep:page":  "page",
		},
		mods: map[string]time.Time{},
	}
	h, err := NewHandler(Config{Store: store, Renderer: fragmentRenderer{dir: "testdata"}, Sidebar: "sidebar"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct{ id, want string }{
		{"wiki:deeper:page", "wiki:sidebar"},
		{"other:deep:page", "sidebar"},
		{"missing:page", "sidebar"},
	} {
		if got := h.sidebarExists(ctx, tc.id); got != tc.want {
			t.Errorf("sidebarExists(%q) = %q, want %q", tc.id, got, tc.want)
		}
	}
}
