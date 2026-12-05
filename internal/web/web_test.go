package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// --- test doubles ---------------------------------------------------------

type testNotFoundError struct{}

func (*testNotFoundError) Error() string { return "page not found" }

type fakeStore struct {
	pages map[string]string
	mods  map[string]time.Time
	media map[string][]byte
}

func (s *fakeStore) ReadPage(_ context.Context, id wiki.PageID, _ int64) (string, error) {
	text, ok := s.pages[string(id)]
	if !ok {
		return "", &testNotFoundError{}
	}
	return text, nil
}

func (s *fakeStore) PageExists(_ context.Context, id wiki.PageID, _ int64) (bool, error) {
	_, ok := s.pages[string(id)]
	return ok, nil
}

func (s *fakeStore) ListPages(context.Context, string) ([]wiki.PageID, error) {
	out := make([]wiki.PageID, 0, len(s.pages))
	for id := range s.pages {
		out = append(out, wiki.PageID(id))
	}
	return out, nil
}

func (s *fakeStore) PageInfo(_ context.Context, id wiki.PageID) (wiki.PageInfo, error) {
	mod, ok := s.mods[string(id)]
	return wiki.PageInfo{ID: id, Exists: ok, ModTime: mod.Unix(), Permission: 8}, nil
}

func (s *fakeStore) ReadMeta(context.Context, wiki.PageID) (wiki.Metadata, error) {
	return wiki.Metadata{User: "127.0.0.1"}, nil
}

// Stub the rest of wiki.Store with zero values; no test exercises these.
func (s *fakeStore) WritePage(context.Context, wiki.PageID, string, wiki.PageEdit) error {
	return nil
}
func (s *fakeStore) DeletePage(context.Context, wiki.PageID, wiki.PageEdit) error {
	return nil
}
func (s *fakeStore) ReadRevision(context.Context, wiki.PageID, int64) (string, error) {
	return "", nil
}
func (s *fakeStore) ListRevisions(context.Context, wiki.PageID) ([]wiki.Revision, error) {
	return nil, nil
}
func (s *fakeStore) WriteMeta(context.Context, wiki.PageID, wiki.Metadata, bool) error {
	return nil
}
func (s *fakeStore) ReadMedia(_ context.Context, id string, _ int64) ([]byte, error) {
	data, ok := s.media[id]
	if !ok {
		return nil, &testNotFoundError{}
	}
	return data, nil
}
func (s *fakeStore) WriteMedia(context.Context, string, []byte, wiki.PageEdit) error {
	return nil
}
func (s *fakeStore) ListMedia(context.Context, string) ([]string, error) {
	out := make([]string, 0, len(s.media))
	for id := range s.media {
		out = append(out, id)
	}
	return out, nil
}
func (s *fakeStore) MediaInfo(context.Context, string, int64) (wiki.MediaInfo, error) {
	return wiki.MediaInfo{}, nil
}
func (s *fakeStore) Lock(context.Context, wiki.PageID) (wiki.UnlockFunc, error) {
	return func() error { return nil }, nil
}
func (s *fakeStore) DeleteMedia(context.Context, string, wiki.PageEdit) error { return nil }
func (s *fakeStore) IsLocked(context.Context, wiki.PageID) (bool, error)      { return false, nil }
func (s *fakeStore) ForceUnlock(context.Context, wiki.PageID) error           { return nil }
func (s *fakeStore) Search(context.Context, string) ([]wiki.SearchHit, error) { return nil, nil }

// fragmentRenderer returns the golden wiki-body fragment recorded from the
// PHP reference for the requested page. This isolates the web/template layer
// from the wiki parser.
type fragmentRenderer struct{ dir string }

func (r fragmentRenderer) Render(_ context.Context, rc wiki.RenderContext, _ string) (wiki.RenderedPage, error) {
	data, err := os.ReadFile(filepath.Join(r.dir, fixtureName(string(rc.PageID))+".body.frag"))
	if err != nil {
		return wiki.RenderedPage{}, err
	}
	return wiki.RenderedPage{Body: string(data)}, nil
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
		BaseURL:     "http://127.0.0.1:8899/",
		SiteURL:     "http://127.0.0.1:8899/",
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

func TestTemplateOuterShell(t *testing.T) {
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
						t.Errorf("line %d differs:\n got: %.500s\nwant: %.500s", i+1, g, x)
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
}

func TestCanonicalURL(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.BaseURL = ""
	h.cfg.SiteURL = ""
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	req.Host = "wiki.example.com"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	want := `<link rel="canonical" href="http://wiki.example.com/doku.php?id=wiki:welcome"/>`
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("canonical URL not derived from Host: %s", findLine(rec.Body.String(), "canonical"))
	}
	req.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `href="https://wiki.example.com/doku.php?id=wiki:welcome"`) {
		t.Errorf("X-Forwarded-Proto ignored: %s", findLine(rec.Body.String(), "canonical"))
	}
}

func TestStartPageCanonicalUsesSiteURL(t *testing.T) {
	h := newTestHandler(t)
	h.cfg.StartPage = "wiki:welcome"
	h.cfg.BaseURL = ""
	h.cfg.SiteURL = ""
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `<link rel="canonical" href="http://example.com/"`) {
		t.Errorf("start page canonical should be DOKU_URL: %s", findLine(rec.Body.String(), "canonical"))
	}
}

func TestReferrerPolicyHeader(t *testing.T) {
	h := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil))
	if got := rec.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Errorf("Referrer-Policy = %q", got)
	}
}

func TestMissingPageClasses(t *testing.T) {
	h := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=no:such:page", nil))
	if !strings.Contains(rec.Body.String(), `class="site dokuwiki mode_show tpl_dokuwiki  notFound   "`) {
		t.Error("missing-page classes differ from PHP reference")
	}
}

func TestCleanURL(t *testing.T) {
	h := newTestHandler(t)
	for path, want := range map[string]string{
		"/wiki_syntax": "wiki_syntax",
		"/wiki:syntax": "wiki:syntax",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<div class="pageId"><span>`+want+`</span></div>`) {
			t.Errorf("%s => %d, %s", path, rec.Code, findLine(rec.Body.String(), "pageId"))
		}
	}
}

func TestIDFilterInLinks(t *testing.T) {
	h := newTestHandler(t)
	model := templateModel{
		cfg: h.cfg, baseURL: h.baseURL, siteURL: h.siteURL, act: "show",
		pageID: "wiki:welcome", crumbs: []string{"café:über"},
	}
	html := string(h.render(model))
	if !strings.Contains(html, `doku.php?id=caf%C3%A9:%C3%BCber`) {
		t.Errorf("non-ASCII ID not urlencoded: %s", findLine(html, "caf"))
	}
}

func TestActClean(t *testing.T) {
	cases := map[string]string{
		"EDIT":           "edit",
		"ExPoRt_Html":    "export_xhtml",
		"export-html":    "exporthtml",
		"ExportHTML":     "exporthtml",
		"!!!":            "show",
		"SHOW":           "show",
		"profile_delete": "profile_delete",
	}
	for in, want := range cases {
		if got := actClean(in); got != want {
			t.Errorf("actClean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAllActionsAreNot501(t *testing.T) {
	actions := []string{
		"show", "source", "revisions", "diff", "backlink", "index", "recent",
		"sitemap", "search", "export_xhtml", "export_raw", "export_xhtmlbody", "edit", "preview", "cancel",
		"draftdel", "draft", "recover", "redirect", "revert", "conflict",
		"locked", "check", "denied", "login", "logout", "register", "resendpwd",
		"profile", "profile_delete", "subscribe", "authtoken", "admin", "media", "plugin",
	}
	h := newTestHandler(t)
	for _, act := range actions {
		t.Run(act, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do="+act, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code == http.StatusNotImplemented {
				t.Fatalf("action %s still returns 501", act)
			}
			if rec.Code != http.StatusOK && rec.Code != http.StatusFound {
				t.Fatalf("action %s returned %d", act, rec.Code)
			}
		})
	}
}

func TestXDoHeaderAndIdx(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/wiki:syntax", nil)
	req.Header.Set("X-DokuWiki-Do", "source")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `mode_source`) {
		t.Errorf("X-DokuWiki-Do ignored: %s", findLine(rec.Body.String(), "mode_"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:syntax&idx=1", nil))
	if !strings.Contains(rec.Body.String(), `mode_index`) {
		t.Errorf("idx=1 ignored: %s", findLine(rec.Body.String(), "mode_"))
	}
}

func TestSectionEditButtonsInBody(t *testing.T) {
	// The golden body fragment contains real section edit buttons from PHP.
	data, err := os.ReadFile("testdata/syntax.body.frag")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `<div class="secedit editbutton_section editbutton_1"><form`) {
		t.Fatal("golden body lost its section edit buttons")
	}
	h := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:syntax", nil))
	if !strings.Contains(rec.Body.String(), `<div class="secedit editbutton_section editbutton_1"><form`) {
		t.Error("template did not render section edit buttons")
	}
}

func TestNormalizeHTMLDoesNotHideCanonicalOrEditor(t *testing.T) {
	in := []byte(`<link rel="canonical" href="http://wiki.example.com/doku.php?id=x"/> by <bdi>Alice</bdi>`)
	out := string(NormalizeHTML(in))
	if !strings.Contains(out, "http://wiki.example.com") || !strings.Contains(out, "Alice") {
		t.Fatalf("normalizer hid a real bug: %s", out)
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

// --- asset serving --------------------------------------------------------

func TestAssetServing(t *testing.T) {
	h, err := NewHandler(Config{Store: &fakeStore{}, Renderer: fragmentRenderer{dir: "testdata"}})
	if err != nil {
		t.Fatal(err)
	}
	for path, mime := range map[string]string{
		"/lib/tpl/dokuwiki/images/logo.svg":    "image/svg+xml",
		"/lib/tpl/dokuwiki/images/favicon.ico": "image/vnd.microsoft.icon",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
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
	for _, path := range []string{"/lib/../../etc/passwd", "/lib/%2e%2e/%2e%2e/etc/passwd", "/lib/tpl/../../../../etc/passwd"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 403/404", path, rec.Code)
		}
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

func TestGeneratedEndpoints(t *testing.T) {
	h := newTestHandler(t)
	for path, mime := range map[string]string{
		"/lib/exe/css.php?t=dokuwiki":      "text/css; charset=utf-8",
		"/lib/exe/js.php?t=dokuwiki":       "application/javascript; charset=utf-8",
		"/lib/exe/jquery.php":              "application/javascript; charset=utf-8",
		"/lib/exe/manifest.php":            "application/manifest+json",
		"/lib/exe/opensearch.php":          "application/opensearchdescription+xml; charset=utf-8",
		"/lib/exe/taskrunner.php?id=x&123": "image/gif",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Errorf("%s: status=%d len=%d", path, rec.Code, rec.Body.Len())
		}
		if got := rec.Header().Get("Content-Type"); got != mime {
			t.Errorf("%s: Content-Type = %q, want %q", path, got, mime)
		}
	}
}

// TestGeneratedAssetByteParity verifies the two generated endpoints whose
// PHP output is fully deterministic: manifest.php uses json_encode() with
// escaped slashes, and taskrunner.php returns a fixed 42-byte transparent GIF.
// These are the byte-level findings F5/F6 of the E2E integration audit.
func TestGeneratedAssetByteParity(t *testing.T) {
	h := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lib/exe/manifest.php", nil))
	manifest := rec.Body.String()
	// Every slash in a PHP json_encode() string must be escaped, including
	// the MIME literal ("image\/svg+xml"), not just URLs.
	for _, escaped := range []string{`http:\/\/`, `image\/svg+xml`} {
		if !strings.Contains(manifest, escaped) {
			t.Errorf("manifest.php does not escape slashes as PHP json_encode(): %s", manifest)
		}
	}
	if strings.Contains(manifest, `"image/svg+xml"`) {
		t.Errorf("manifest.php contains an unescaped slash: %s", manifest)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lib/exe/taskrunner.php?id=x", nil))
	// PHP taskrunner GIF: 42 bytes, GCE transparent index 0x01, image data
	// sub-block 02 01 4c.
	want := []byte{
		0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 0x01, 0x00, 0x01, 0x00,
		0x80, 0x00, 0x00, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff,
		0x21, 0xf9, 0x04, 0x01, 0x00, 0x00, 0x01, 0x00,
		0x2c, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
		0x02, 0x01, 0x4c, 0x00, 0x3b,
	}
	if !bytes.Equal(rec.Body.Bytes(), want) {
		t.Errorf("taskrunner.php bytes differ from PHP golden:\ngot:  % x\nwant: % x", rec.Body.Bytes(), want)
	}
}

func TestLongIDDoesNotPanic(t *testing.T) {
	h := newTestHandler(t)
	id := strings.Repeat("a", 20000)
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id="+id, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK && rec.Body.Len() == 0 {
		t.Error("200 with empty body for too-long id")
	}
}

func TestGoldenFixturesExist(t *testing.T) {
	files := []string{"welcome.html", "syntax.html", "missing.html", "welcome.body.frag", "syntax.body.frag", "missing.body.frag"}
	for _, f := range files {
		if _, err := os.Stat(filepath.Join("testdata", f)); err != nil {
			t.Errorf("fixture %s: %v", f, err)
		}
	}
}

func findLine(html, needle string) string {
	for _, line := range strings.Split(html, "\n") {
		if strings.Contains(line, needle) {
			return line
		}
	}
	return "(not found)"
}
