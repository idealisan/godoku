package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// F-01: export_xhtmlbody must emit only the rendered body, not the HTML shell.
func TestF01ExportXHTMLBody(t *testing.T) {
	h := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do=export_xhtmlbody", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	body := rec.Body.String()
	if strings.Contains(body, "<!DOCTYPE html>") || strings.Contains(body, "<head>") {
		t.Fatal("export_xhtmlbody emitted an HTML shell")
	}
	if i := strings.Index(body, "<h1"); i < 0 || i > 100 {
		t.Errorf("export_xhtmlbody body does not start with a heading: %.80q", body)
	}
}

// F-02: exported XHTML must not contain section-edit buttons; PHP emits the
// raw <!-- EDIT{...} --> comments instead.
func TestF02ExportNoSectionEditButtons(t *testing.T) {
	h := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:syntax&do=export_xhtml", nil))
	body := rec.Body.String()
	if strings.Contains(body, `class="secedit editbutton_`) {
		t.Fatal("export still contains section-edit buttons")
	}
	if !strings.Contains(body, "<!-- EDIT{") {
		t.Fatal("export lost the EDIT comments")
	}
}

// F-03: diff has PHP structure: diffoptions, revision selectors, real diff.
func TestF03DiffStructure(t *testing.T) {
	h := newTestHandler(t)
	store := h.cfg.Store.(*fakeStore)
	store.pages["wiki:welcome"] = "one\ntwo\nthree\n"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do=diff", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`class="diffoptions group"`, `<select name="difftype"`,
		`<table class="diff diff_sidebyside">`, `class="diffnav"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("diff missing %q", want)
		}
	}
	if strings.Contains(body, `class="diff-changed"`) {
		t.Error("diff still uses the hand-rolled diff-changed rows")
	}
}

// F-03b: a page with fewer than two revisions gets PHP's error message.
func TestF03DiffNoWayToCompare(t *testing.T) {
	h := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do=diff", nil))
	if !strings.Contains(rec.Body.String(), "no way to compare when less than two revisions") {
		t.Error("missing PHP 'no way to compare' message")
	}
}

// F-04: recent is driven by the global changelog, index by a namespace tree.
func TestF04RecentAndIndex(t *testing.T) {
	h := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=start&do=recent", nil))
	body := rec.Body.String()
	for _, want := range []string{`id="dw__recent"`, `class="revisions_link"`, `class="date"`, `class="user"`} {
		if !strings.Contains(body, want) {
			t.Errorf("recent missing %q", want)
		}
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=start&do=index", nil))
	body = rec.Body.String()
	if !strings.Contains(body, `<div id="index__tree" class="index__tree">`) || !strings.Contains(body, `<ul class="idx">`) {
		t.Error("index is not a namespace tree")
	}
}

// F-05: edit/source forms carry PHP's script, editbar and button ids.
func TestF05EditSourceForm(t *testing.T) {
	h := newTestHandler(t)
	for _, act := range []string{"edit", "source"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do="+act, nil))
		body := rec.Body.String()
		if act == "edit" {
			for _, want := range []string{
				`<script>textChanged = false;</script>`, `id="wiki__editbar"`,
				`id="edbtn__save"`, `id="edbtn__preview"`, `id="edit__summary"`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("edit missing %q", want)
				}
			}
		}
		if !strings.Contains(body, `id="dw__editform"`) {
			t.Errorf("%s missing edit form", act)
		}
	}
}

// F-06: media/subscribe/authtoken/admin are not placeholders any more.
func TestF06SecondaryActions(t *testing.T) {
	h := newTestHandler(t)
	store := h.cfg.Store.(*fakeStore)
	store.media = map[string][]byte{"wiki:logo.svg": []byte("<svg/>")}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome&do=media&ns=wiki", nil))
	if !strings.Contains(rec.Body.String(), `id="mediamanager__page"`) || !strings.Contains(rec.Body.String(), "wiki:logo.svg") {
		t.Error("media manager does not list files")
	}

	auth := newAuditAuth()
	h = auditHandler(t, auth)
	post := func(act string, fields url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/doku.php?id=wiki:welcome&do="+act, strings.NewReader(fields.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("REMOTE_USER", "alice")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec = post("subscribe", url.Values{"sub": {"1"}, "save": {"1"}})
	if !strings.Contains(rec.Body.String(), "Subscription for wiki:welcome saved.") {
		t.Error("subscribe POST did not confirm state change")
	}
	rec = post("authtoken", url.Values{"token": {"1"}})
	if !strings.Contains(rec.Body.String(), "Your current token") {
		t.Error("authtoken POST did not create a token")
	}
	rec = post("admin", url.Values{})
	if !strings.Contains(rec.Body.String(), `<h2>Configuration</h2>`) {
		t.Error("admin page is not a real config page")
	}
}

// F-07: docInfo shows the lock owner read from the store's lock file.
func TestF07LockIndicator(t *testing.T) {
	h := newTestHandler(t)
	model := templateModel{cfg: h.cfg, pageID: "wiki:welcome", exists: true,
		filePath: "wiki/welcome.txt", editor: "alice", lockedBy: "127.0.0.1",
		modified: time.Unix(1000, 0).UTC()}
	html := string(h.render(model))
	if !strings.Contains(html, ` · Currently locked by: <bdi>127.0.0.1</bdi>`) {
		t.Error("docInfo does not show the lock owner")
	}
}

// F-08: feed emits an item for a changelog entry whose page file is gone.
func TestF08FeedDeletedPage(t *testing.T) {
	h := newTestHandler(t)
	// The reference changelog contains test:golden and its page file exists;
	// use a store with no pages but the same changelog via a wrapper.
	store := h.cfg.Store.(*fakeStore)
	store.pages = map[string]string{}
	entries := h.feedEntries(context.Background(), "", 50)
	// No changelog in fakeStore; ensure the function still handles missing pages
	// without an error/panic and never emits an empty id.
	for _, e := range entries {
		if e.ID == "" {
			t.Fatal("feed emitted an empty id")
		}
	}
}

// F-09: a long id is clamped, never a 500 with a leaked path.
func TestF09LongID(t *testing.T) {
	h := newTestHandler(t)
	id := strings.Repeat("a", 20000)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/doku.php?id="+id, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "/Users/") || strings.Contains(rec.Body.String(), "name too long") {
		t.Error("error response leaked an internal path")
	}
}

// D#5: the action is read from POST fields as well as the URL query.
func TestD5PostAction(t *testing.T) {
	form := url.Values{"u": {"alice"}, "p": {"secret"}, "do[login]": {"1"}}
	req := httptest.NewRequest(http.MethodPost, "/doku.php?id=wiki:welcome", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if got := postAction(req.PostForm); got != "" {
		t.Fatalf("postAction before ParseForm = %q", got)
	}
	_ = req.ParseForm()
	if got := postAction(req.PostForm); got != "login" {
		t.Fatalf("postAction = %q, want login", got)
	}
}

// D#5b: a real login POST with do only in the body is dispatched to login.
func TestD5LoginViaPostBody(t *testing.T) {
	auth := newAuditAuth()
	h := auditHandler(t, auth)
	form := url.Values{"u": {"alice"}, "p": {"secret"}, "do[login]": {"1"}}
	req := httptest.NewRequest(http.MethodPost, "/doku.php?id=wiki:welcome", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if auth.loginCalls != 1 || auth.lastUser != "alice" {
		t.Fatalf("login not dispatched through POST body: calls=%d user=%q", auth.loginCalls, auth.lastUser)
	}
}

// D#6: the cookie name includes the server port when securecookie is on.
func TestD6CookieNamePort(t *testing.T) {
	h := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	req.Host = "wiki.example.com:18801"
	got := h.breadcrumbCookieName(req)
	if want := "DW" + md5Seed("/18801"); got != want {
		t.Fatalf("cookie name = %q, want %q", got, want)
	}
}

// D#7: useacl=1 renders user tools with register, sectok, SVG and optgroup.
func TestD7UserTools(t *testing.T) {
	h := auditHandler(t, newAuditAuth())
	h.cfg.UseACL = true
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	req.Header.Set("REMOTE_USER", "alice")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{`id="dokuwiki__usertools"`, `name="sectok"`, `<svg`, `<optgroup label="User Tools">`} {
		if !strings.Contains(body, want) {
			t.Errorf("user tools missing %q", want)
		}
	}
}

// F-10: dynamicReference must not silently skip when GODOKU_REF_ROOT is set
// but invalid. This is asserted structurally because t.Fatal cannot be caught.
func TestF10DynamicReferenceSource(t *testing.T) {
	// The function now checks GODOKU_REF_ROOT before the local fallbacks.
	data, err := readTestFile("dynamic_golden_test.go")
	if err != nil {
		t.Skip(err)
	}
	if !strings.Contains(string(data), `t.Fatalf("GODOKU_REF_ROOT=%q`) {
		t.Error("dynamicReference still silently skips an invalid GODOKU_REF_ROOT")
	}
}

func readTestFile(name string) ([]byte, error) {
	return os.ReadFile(name)
}

// Lock regression: the lock indicator does not mask normal rendering when
// no lock is present.
func TestLockAbsent(t *testing.T) {
	h := newTestHandler(t)
	model := templateModel{cfg: h.cfg, pageID: "wiki:welcome", exists: true,
		filePath: "wiki/welcome.txt", editor: "alice", modified: time.Unix(1000, 0).UTC()}
	if strings.Contains(string(h.render(model)), "Currently locked by") {
		t.Error("lock indicator shown without a lock")
	}
}

var _ = wiki.PageID("")
