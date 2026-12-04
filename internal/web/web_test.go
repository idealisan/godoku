package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// --- test doubles ---------------------------------------------------------

type fakeStore struct {
	pages map[string]string
	mods  map[string]time.Time
}

func (s *fakeStore) ReadPage(id string) (string, time.Time, bool, error) {
	text, ok := s.pages[id]
	return text, s.mods[id], ok, nil
}

func (s *fakeStore) PageExists(id string) (bool, error) {
	_, ok := s.pages[id]
	return ok, nil
}

// fragmentRenderer returns the golden wiki-body fragment recorded from the
// PHP reference for the requested page. This isolates the web/template layer
// from the wiki parser: the renderer agent owns markup conversion.
type fragmentRenderer struct{ dir string }

func (r fragmentRenderer) RenderPage(id string, _ string, _ time.Time) (PageHTML, error) {
	data, err := os.ReadFile(filepath.Join(r.dir, fixtureName(id)+".body.frag"))
	if err != nil {
		return PageHTML{}, err
	}
	// The golden body fragment already contains the TOC in place, exactly as
	// tpl_content() emits it. Keep it whole: the template writes Body verbatim.
	return PageHTML{Body: string(data)}, nil
}

func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	store := &fakeStore{
		pages: map[string]string{
			"wiki:welcome": "wiki source",
			"wiki:syntax":  "wiki source",
		},
		mods: map[string]time.Time{
			"wiki:welcome": time.Unix(1796396797, 0).UTC(),
			"wiki:syntax":  time.Unix(1796396797, 0).UTC(),
		},
	}
	h, err := NewHandler(Config{
		Store:       store,
		Renderer:    fragmentRenderer{dir: "testdata"},
		Now:         func() time.Time { return time.Unix(1796396933, 0).UTC() },
		TCSSeed:     "4bfc33620f7172e07ce8577a7424e363",
		TJQuerySeed: "8faf3dc90234d51a499f4f428a0eae43",
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func fixtureName(id string) string {
	switch id {
	case "wiki:welcome":
		return "welcome"
	case "wiki:syntax":
		return "syntax"
	case "no:such:page":
		return "missing"
	default:
		return strings.ReplaceAll(id, ":", "_")
	}
}

// --- golden page comparisons ----------------------------------------------

func TestGoldenPages(t *testing.T) {
	h := newTestHandler(t)
	for _, id := range []string{"wiki:welcome", "wiki:syntax", "no:such:page"} {
		t.Run(id, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/doku.php?id="+id, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			want, err := os.ReadFile(filepath.Join("testdata", fixtureName(id)+".html"))
			if err != nil {
				t.Fatal(err)
			}
			got := NormalizeHTML(rec.Body.Bytes())
			w := NormalizeHTML(want)
			if string(got) != string(w) {
				// Report the first differing line for a useful diff.
				gl, wl := strings.Split(string(got), "\n"), strings.Split(string(w), "\n")
				for i := 0; i < len(gl) || i < len(wl); i++ {
					var g, x string
					if i < len(gl) {
						g = gl[i]
					}
					if i < len(wl) {
						x = wl[i]
					}
					if g != x {
						t.Errorf("line %d differs:\n got: %.300s\nwant: %.300s", i+1, g, x)
						break
					}
				}
				t.Fatalf("HTML mismatch: got %d bytes, want %d bytes", len(got), len(w))
			}
		})
	}
}

// --- structural checks ----------------------------------------------------

func TestOuterStructure(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	html := rec.Body.String()
	for _, want := range []string{
		"<!DOCTYPE html>\n<html lang=\"en\" dir=\"ltr\" class=\"no-js\">\n",
		"<div id=\"dokuwiki__site\"><div id=\"dokuwiki__top\" class=\"site dokuwiki mode_show tpl_dokuwiki",
		"<header id=\"dokuwiki__header\">",
		"<main id=\"dokuwiki__content\">",
		"<!-- wikipage start -->",
		"<!-- wikipage stop -->",
		"<div class=\"page group\">",
		"<div class=\"docInfo\">",
		"<nav id=\"dokuwiki__pagetools\"",
		"<footer id=\"dokuwiki__footer\">",
		"<div id=\"screen__mode\" class=\"no\"></div></body>\n</html>\n",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing expected fragment: %q", want)
		}
	}
	if !strings.Contains(html, `class="site dokuwiki mode_show tpl_dokuwiki     "`) {
		t.Error("existing page classes differ from PHP reference")
	}
}

func TestMissingPageClasses(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=no:such:page", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `class="site dokuwiki mode_show tpl_dokuwiki  notFound   "`) {
		t.Error("missing-page classes differ from PHP reference")
	}
}

func TestCleanURL(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/wiki/welcome", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<div class=\"pageId\"><span>wiki:welcome</span></div>") {
		t.Error("clean URL did not map to wiki:welcome")
	}
}

func TestUnsupportedAction(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do=edit", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
}

func TestNewHandlerValidation(t *testing.T) {
	if _, err := NewHandler(Config{}); err == nil {
		t.Error("expected error without Store")
	}
	if _, err := NewHandler(Config{Store: &fakeStore{}}); err == nil {
		t.Error("expected error without Renderer")
	}
}

func TestNormalizeHTML(t *testing.T) {
	in := []byte(`tseed=0123456789abcdef0123456789abcdef" taskrunner.php?id=wiki%3Awelcome&1796396933"`)
	out := string(NormalizeHTML(in))
	if !strings.Contains(out, "tseed=<TSEED>") || !strings.Contains(out, "taskrunner.php?id=wiki%3Awelcome&<TIME>") {
		t.Fatalf("normalization failed: %s", out)
	}
}

// --- asset serving --------------------------------------------------------

func TestAssetServing(t *testing.T) {
	h, err := NewHandler(Config{Store: &fakeStore{}, Renderer: fragmentRenderer{dir: "testdata"}})
	if err != nil {
		t.Fatal(err)
	}
	for path, mime := range map[string]string{
		"/lib/tpl/dokuwiki/images/logo.svg":    "image/svg+xml",
		"/lib/tpl/dokuwiki/images/favicon.ico": "image/x-icon",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d", path, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != mime {
			t.Errorf("%s: Content-Type = %q, want %q", path, got, mime)
		}
	}
}

func TestAssetTraversal(t *testing.T) {
	h, err := NewHandler(Config{Store: &fakeStore{}, Renderer: fragmentRenderer{dir: "testdata"}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/lib/../../etc/passwd", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 403/404", rec.Code)
	}
}

func TestAssetsDirOverride(t *testing.T) {
	dir := t.TempDir()
	full := filepath.Join(dir, "lib", "tpl", "dokuwiki", "images")
	if err := os.MkdirAll(full, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(full, "custom.png"), []byte("PNG"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(Config{Store: &fakeStore{}, Renderer: fragmentRenderer{dir: "testdata"}, AssetsDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lib/tpl/dokuwiki/images/custom.png", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "PNG" {
		t.Errorf("AssetsDir override failed: status=%d body=%q", rec.Code, rec.Body.String())
	}
}

// TestGoldenFixturesExist documents the provenance of the committed fixtures.
func TestGoldenFixturesExist(t *testing.T) {
	files := []string{"welcome.html", "syntax.html", "missing.html", "welcome.body.frag", "syntax.body.frag", "missing.body.frag"}
	for _, f := range files {
		if _, err := os.Stat(filepath.Join("testdata", f)); err != nil {
			t.Errorf("fixture %s: %v", f, err)
		}
	}
}

func ExampleHandler() {
	store := &fakeStore{pages: map[string]string{"wiki:welcome": "====== Welcome ======"}}
	h, _ := NewHandler(Config{Store: store, Renderer: fragmentRenderer{dir: "testdata"}})
	_ = h
	fmt.Println("handler ready")
	// Output: handler ready
}
