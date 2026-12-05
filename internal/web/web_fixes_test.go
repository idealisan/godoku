package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

func TestFetchHeadersAndIntegerWidth(t *testing.T) {
	h, err := NewHandler(Config{
		Store:     &fakeStore{media: map[string][]byte{"wiki:pic.png": {0x89, 'P', 'N', 'G'}}},
		Renderer:  fragmentRenderer{dir: "testdata"},
		MediaSalt: "salt",
		Now:       func() time.Time { return time.Unix(0, 0).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lib/exe/fetch.php?media=wiki:pic.png", nil))
	checks := map[string]string{
		"Cache-Control":           "public, proxy-revalidate, no-transform, max-age=86400",
		"Content-Disposition":     `inline; filename="pic.png";`,
		"Accept-Ranges":           "bytes",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; media-src 'self'; object-src 'self'; font-src 'self' data:; form-action 'none'; frame-ancestors 'self';",
		"Pragma":                  "no-cache",
	}
	for key, want := range checks {
		if got := rec.Header().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := rec.Header()["ETag"]; len(got) == 0 || got[0] == "" {
		t.Errorf("missing ETag header: %v", rec.Header())
	}
	for _, key := range []string{"Expires", "Last-Modified"} {
		if rec.Header().Get(key) == "" {
			t.Errorf("missing %s header", key)
		}
	}
	if rec.Header().Get("Content-Length") == "" {
		t.Error("missing Content-Length header")
	}
	// PHP casts w/h to int, so w=abc needs no token.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lib/exe/fetch.php?w=abc&media=wiki:pic.png", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("w=abc status = %d, want 200", rec.Code)
	}
}

func TestAjaxEndpoint(t *testing.T) {
	h, err := NewHandler(Config{
		Store:    &fakeStore{pages: map[string]string{"wiki:start": "hello"}},
		Renderer: fragmentRenderer{dir: "testdata"},
		Now:      func() time.Time { return time.Unix(0, 0).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lib/exe/ajax.php", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("no call status = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lib/exe/ajax.php?call=abc", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "AJAX call 'abc' unknown!\n" {
		t.Fatalf("unknown call: status=%d body=%q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lib/exe/ajax.php?call=suggestions&q=wiki", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"wiki"`) {
		t.Fatalf("suggestions: status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestLoginStatusesMatchPHP(t *testing.T) {
	h := auditHandler(t, newAuditAuth())
	post := func(user, pass string) *httptest.ResponseRecorder {
		form := url.Values{"u": {user}, "p": {pass}}
		req := httptest.NewRequest(http.MethodPost, "/doku.php?id=wiki:welcome&do=login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := post("alice", "secret"); rec.Code != http.StatusFound {
		t.Errorf("successful login status = %d, want 302", rec.Code)
	} else if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "http://example.com/") {
		t.Errorf("successful login Location = %q", loc)
	}
	if rec := post("alice", "wrong"); rec.Code != http.StatusForbidden {
		t.Errorf("failed login status = %d, want 403", rec.Code)
	}
}

func TestACLGatedActionFallsBackToShow(t *testing.T) {
	h, err := NewHandler(Config{
		Store:    &fakeStore{pages: map[string]string{"wiki:welcome": "hi"}},
		Renderer: fragmentRenderer{dir: "testdata"},
		UseACL:   false,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do=login", nil))
	if strings.Contains(rec.Body.String(), `id="dw__login"`) {
		t.Error("login form rendered with useacl=0; PHP falls back to show")
	}
}

type echoRenderer struct{}

func (echoRenderer) Render(_ context.Context, _ wiki.RenderContext, text string) (wiki.RenderedPage, error) {
	return wiki.RenderedPage{Body: text}, nil
}

func TestNoCachePageEmitsNoCacheHeaders(t *testing.T) {
	h, err := NewHandler(Config{
		Store:    &fakeStore{pages: map[string]string{"nocache": "~~NOCACHE~~\nhello"}},
		Renderer: echoRenderer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=nocache", nil))
	for _, key := range []string{"Expires", "Cache-Control", "Pragma"} {
		if got := rec.Header().Get(key); got != "" {
			t.Errorf("%s = %q, want empty for a NOCACHE page", key, got)
		}
	}
}
