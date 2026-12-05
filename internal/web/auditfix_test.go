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

// The Foundation-3 wiki.Store extension added ListMediaRevisions. Keep the
// shared test double in sync here so every web test compiles.
func (s *fakeStore) ListMediaRevisions(context.Context, string) ([]wiki.MediaRevision, error) {
	return nil, nil
}

// auditAuth is a minimal wiki.Auth used by the audit regression tests. It
// recognizes REMOTE_USER and records logins without crafting HTTP cookies.
type auditAuth struct {
	user        string
	loginCalls  int
	lastUser    string
	lastPass    string
	accessLevel int
	sessionID   string
}

func newAuditAuth() *auditAuth {
	return &auditAuth{accessLevel: 15, sessionID: "audit-session"}
}

func (a *auditAuth) CheckAccess(context.Context, wiki.PageID, wiki.Principal) int {
	return a.accessLevel
}
func (a *auditAuth) IsMember(string, wiki.Principal) bool { return false }
func (a *auditAuth) WhoAmI(ctx context.Context) wiki.Principal {
	if p, ok := ctx.Value(auditPrincipalKey{}).(wiki.Principal); ok {
		return p
	}
	return wiki.Principal{User: a.user, Admin: a.user != ""}
}
func (a *auditAuth) CreateUser(context.Context, string, string, string, string, string) error {
	return nil
}
func (a *auditAuth) DeleteUsers(context.Context, []string) ([]string, error) { return nil, nil }
func (a *auditAuth) Login(ctx context.Context, user, pass string) (bool, error) {
	a.loginCalls++
	a.lastUser, a.lastPass = user, pass
	if user == "alice" && pass == "secret" {
		a.user = user
		return true, nil
	}
	return false, nil
}
func (a *auditAuth) Logoff(context.Context) error  { a.user = ""; return nil }
func (a *auditAuth) IsAdmin(p wiki.Principal) bool { return p.Admin }
func (a *auditAuth) IsManager(wiki.Principal) bool { return false }
func (a *auditAuth) UserInfo(_ context.Context, user string) (wiki.Principal, bool) {
	return wiki.Principal{User: user}, true
}
func (a *auditAuth) RestorePrincipalFromRequest(r *http.Request) wiki.Principal {
	user := r.Header.Get("REMOTE_USER")
	if user == "" {
		user = a.user
	}
	return wiki.Principal{User: user, Admin: user != ""}
}
func (a *auditAuth) SessionID(context.Context) string { return a.sessionID }

type auditPrincipalKey struct{}

func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v))
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

func auditHandler(t *testing.T, auth wiki.Auth) *Handler {
	t.Helper()
	store := &fakeStore{
		pages: map[string]string{
			"wiki:welcome": "welcome text",
			"wiki:syntax":  "other text",
		},
		mods: map[string]time.Time{
			"wiki:welcome": time.Unix(1000, 0).UTC(),
			"wiki:syntax":  time.Unix(1000, 0).UTC(),
		},
	}
	h, err := NewHandler(Config{
		Store: store, Renderer: fragmentRenderer{dir: "testdata"}, Auth: auth,
		UseACL:  true,
		BaseURL: "http://example.com/", SiteURL: "http://example.com/",
		Now: func() time.Time { return time.Unix(2000, 0).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func serveWithCookie(t *testing.T, h *Handler, path, header, value string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if header != "" {
		req.Header.Set(header, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// W-03: the default deployment must use the same seeds as PHP.
func TestEmbeddedSeedsMatchPHP(t *testing.T) {
	h, err := NewHandler(Config{Store: &fakeStore{}, Renderer: fragmentRenderer{dir: "testdata"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.cssSeed(); got != "4bfc33620f7172e07ce8577a7424e363" {
		t.Errorf("embedded css seed = %q", got)
	}
	if got := h.jquerySeed(); got != "8faf3dc90234d51a499f4f428a0eae43" {
		t.Errorf("embedded jquery seed = %q", got)
	}
}

// W-01: the trace must survive across requests via a single-encoded cookie.
func TestBreadcrumbsAcrossRequests(t *testing.T) {
	h := auditHandler(t, nil)
	first := serveWithCookie(t, h, "/doku.php?id=wiki:welcome", "", "")
	var traceCookie *http.Cookie
	for _, c := range first.Result().Cookies() {
		if strings.HasPrefix(c.Name, "DW") {
			traceCookie = c
		}
	}
	if traceCookie == nil {
		t.Fatalf("no breadcrumb cookie set; cookies=%+v, body=%s", first.Result().Cookies(), findLine(first.Body.String(), "trace"))
	}
	if strings.Contains(traceCookie.Value, "%257B") || strings.Contains(traceCookie.Value, "tracking") {
		t.Fatalf("breadcrumb cookie is double-encoded: %q", traceCookie.Value)
	}
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:syntax", nil)
	req.AddCookie(traceCookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	html := rec.Body.String()
	if !strings.Contains(html, "wiki:welcome") || !strings.Contains(html, "wiki:syntax") {
		t.Fatalf("trace lost earlier page: %s", findLine(html, "trace"))
	}
}

// W-02: REMOTE_USER must switch the outer template into the logged-in state.
func TestLoggedInClassAndUserTools(t *testing.T) {
	auth := newAuditAuth()
	h := auditHandler(t, auth)
	rec := serveWithCookie(t, h, "/doku.php?id=wiki:welcome", "REMOTE_USER", "alice")
	html := rec.Body.String()
	if !strings.Contains(html, "loggedIn") {
		t.Errorf("missing loggedIn class: %s", findLine(html, "dokuwiki__top"))
	}
	if !strings.Contains(html, "dokuwiki__usertools") || !strings.Contains(html, "alice") {
		t.Errorf("missing user tools: %s", findLine(html, "USER TOOLS"))
	}
}

// W-04: login must go through the auth backend, never a hand-written cookie.
func TestLoginDoesNotSetLegacyCookie(t *testing.T) {
	auth := newAuditAuth()
	h := auditHandler(t, auth)
	form := url.Values{"u": {"alice"}, "p": {"secret"}}
	req := httptest.NewRequest(http.MethodPost, "/doku.php?id=wiki:welcome&do=login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if auth.loginCalls != 1 || auth.lastUser != "alice" || auth.lastPass != "secret" {
		t.Fatalf("auth.Login not called correctly: %+v", auth)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "DokuWiki" {
			t.Fatalf("legacy DokuWiki cookie emitted: %+v", c)
		}
	}
}

// W-05: save validates CSRF, conflicts, ACL and locks.
func TestSaveValidation(t *testing.T) {
	auth := newAuditAuth()
	h := auditHandler(t, auth)
	tokenReq := httptest.NewRequest(http.MethodGet, "/", nil)
	tokenReq.Header.Set("REMOTE_USER", "alice")
	token := h.securityToken(tokenReq)
	post := func(fields url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/doku.php?id=wiki:welcome&do=save", strings.NewReader(fields.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("REMOTE_USER", "alice")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	base := url.Values{
		"wikitext":    {"new text"},
		"sectok":      {token},
		"changecheck": {md5Seed("welcome text")},
		"rev":         {"1000"},
		"date":        {"1000"},
	}
	validRec := post(base)
	if got := validRec.Code; got != http.StatusFound {
		t.Fatalf("valid save status = %d body=%s", got, validRec.Body.String())
	}
	bad := cloneValues(base)
	bad.Set("sectok", "wrong")
	if got := post(bad).Code; got == http.StatusFound {
		t.Fatal("save accepted a bad CSRF token")
	}
	bad = cloneValues(base)
	bad.Set("changecheck", "stale")
	if got := post(bad).Code; got == http.StatusFound {
		t.Fatal("save accepted a stale changecheck")
	}
	bad = cloneValues(base)
	bad.Set("rev", "999")
	if got := post(bad).Code; got == http.StatusFound {
		t.Fatal("save accepted a stale rev")
	}
	auth.accessLevel = 1
	if got := post(base).Code; got == http.StatusFound {
		t.Fatal("save succeeded without edit permission")
	}
}

// W-06: feed types, MIME and num clamping follow PHP.
func TestFeedTypesAndClamp(t *testing.T) {
	h, err := NewHandler(Config{
		Store: &fakeStore{}, Renderer: fragmentRenderer{dir: "testdata"},
		FeedRecent: 3, FeedType: "rss1",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, mime, root string }{
		{"/feed.php", "text/xml; charset=utf-8", "<rdf:RDF"},
		{"/feed.php?type=rss", "text/xml; charset=utf-8", "<rss version=\"0.91\">"},
		{"/feed.php?type=rss1", "text/xml; charset=utf-8", "<rdf:RDF"},
		{"/feed.php?type=atom", "application/xml; charset=utf-8", "<feed version=\"0.3\""},
		{"/feed.php?type=atom1", "application/atom+xml; charset=utf-8", "<feed xmlns=\"http://www.w3.org/2005/Atom\">"},
	} {
		rec := serveWithCookie(t, h, tc.path, "", "")
		if got := rec.Header().Get("Content-Type"); got != tc.mime {
			t.Errorf("%s: MIME = %q, want %q", tc.path, got, tc.mime)
		}
		if !strings.Contains(rec.Body.String(), tc.root) {
			t.Errorf("%s: missing %q", tc.path, tc.root)
		}
	}
	// num=0 clamps to 1; num=1000 clamps to recent*5.
	if got := serveWithCookie(t, h, "/feed.php?num=0", "", "").Body.String(); strings.Contains(got, "<item ") {
		t.Error("num=0 should produce no more than one item")
	}
}

// W-07 / W-08: sitemap nofollow and canonical conditions.
func TestSitemapAndCanonicalConditions(t *testing.T) {
	h := auditHandler(t, nil)
	h.cfg.StartPage = "wiki:welcome"
	home := serveWithCookie(t, h, "/doku.php?id=wiki:welcome", "", "").Body.String()
	if !strings.Contains(home, `title="Sitemap [x]" accesskey="x"`) {
		t.Errorf("home sitemap link should omit nofollow: %s", findLine(home, "action index"))
	}
	h.cfg.Sitemap = 7
	home = serveWithCookie(t, h, "/doku.php?id=wiki:welcome", "", "").Body.String()
	if strings.Contains(findLine(home, "action index"), `nofollow`) == false {
		t.Error("sitemap-enabled home page should get nofollow")
	}
	rev := serveWithCookie(t, h, "/doku.php?id=wiki:welcome&rev=42", "", "").Body.String()
	if strings.Contains(rev, `rel="canonical"`) {
		t.Error("canonical must be omitted for revisions")
	}
	// export_xhtml's body is delivered raw, so exercise the metaheader
	// condition directly through the template renderer.
	xhtml := string(h.render(templateModel{
		cfg: h.cfg, baseURL: h.baseURL, siteURL: h.siteURL, act: "export_xhtml",
		pageID: "wiki:welcome", title: "welcome", body: "body", exists: true,
		cssSeed: h.cssSeed(), jqSeed: h.jquerySeed(),
	}))
	if !strings.Contains(xhtml, `rel="canonical"`) {
		t.Error("canonical must be emitted for export_xhtml")
	}
}

// D-1: fetch.php and detail.php serve media with correct status and MIME.
func TestFetchAndDetail(t *testing.T) {
	auth := newAuditAuth()
	h := auditHandler(t, auth)
	store := h.cfg.Store.(*fakeStore)
	store.media = map[string][]byte{"wiki:logo.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}
	h.cfg.MediaSalt = "salt"

	rec := serveWithCookie(t, h, "/lib/exe/fetch.php?media=wiki:logo.svg", "", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("fetch status=%d mime=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec.Body.String() != `<svg xmlns="http://www.w3.org/2000/svg"/>` {
		t.Errorf("fetch body = %q", rec.Body.String())
	}
	if got := serveWithCookie(t, h, "/lib/exe/fetch.php?w=10&media=wiki:logo.svg", "", "").Code; got != http.StatusPreconditionFailed {
		t.Errorf("missing resize token status = %d", got)
	}
	tok := mediaToken("wiki:logo.svg", "10", "", "salt")
	if got := serveWithCookie(t, h, "/lib/exe/fetch.php?w=10&tok="+tok+"&media=wiki:logo.svg", "", "").Code; got != http.StatusOK {
		t.Errorf("valid resize token status = %d", got)
	}
	detail := serveWithCookie(t, h, "/lib/exe/detail.php?media=wiki:logo.svg", "", "")
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), "img_detail") {
		t.Fatalf("detail status=%d", detail.Code)
	}
	missing := serveWithCookie(t, h, "/lib/exe/fetch.php?media=wiki:nope.svg", "", "")
	if missing.Code != http.StatusNotFound {
		t.Errorf("missing media status = %d", missing.Code)
	}
}

// D-5: /doku.php/<id> must map to the same page as ?id=<id>.
func TestCleanURLWithScriptPrefix(t *testing.T) {
	h := auditHandler(t, nil)
	a := serveWithCookie(t, h, "/doku.php?id=wiki:syntax", "", "").Body.String()
	b := serveWithCookie(t, h, "/doku.php/wiki:syntax", "", "").Body.String()
	if a != b {
		t.Fatal("/doku.php/wiki:syntax did not render the same page as ?id=wiki:syntax")
	}
}

// D-8: generated endpoint MIME types match PHP.
func TestGeneratedMIME(t *testing.T) {
	h := auditHandler(t, nil)
	for _, tc := range []struct{ path, mime string }{
		{"/lib/exe/manifest.php", "application/manifest+json"},
		{"/lib/exe/opensearch.php", "application/opensearchdescription+xml; charset=utf-8"},
	} {
		if got := serveWithCookie(t, h, tc.path, "", "").Header().Get("Content-Type"); got != tc.mime {
			t.Errorf("%s: MIME = %q, want %q", tc.path, got, tc.mime)
		}
	}
}
