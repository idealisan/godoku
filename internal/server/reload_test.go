package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/site"
)

// reloadTestRoot builds a DokuWiki root with the bundled lib/inc assets and
// an empty conf/ directory, mirroring a fresh install the PHP installer sees.
func reloadTestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	assets, err := filepath.Abs("../web/testdata/assets")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lib", "inc"} {
		if err := os.Symlink(filepath.Join(assets, name), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "conf"), 0o777); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"", "pages", "attic", "media", "media_attic", "media_meta", "meta", "cache", "locks", "index", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, "data", sub), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func serveRequest(s *Server, method, target string, form url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	s.Handler.ServeHTTP(rec, req)
	return rec
}

// TestInstallTakesEffectWithoutRestart is the end-to-end proof that the Go
// service behaves like PHP's per-request include of conf/local.php: after a
// single POST to install.php, the very next request through the same Server
// sees the new title, ACL, login backend and disabled actions.
func TestInstallTakesEffectWithoutRestart(t *testing.T) {
	root := reloadTestRoot(t)
	cfg := site.Default()
	cfg.DataDir = filepath.Join(root, "data")
	cfg.AssetsDir = root
	// ConfDir is intentionally empty: installConfDir and Reload both fall
	// back to <AssetsDir>/conf, just like the PHP installer.
	srv, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	oldAuth, oldStore := srv.Auth, srv.Store

	form := url.Values{
		"submit": {"Save"}, "l": {"en"}, "d[acl]": {"1"},
		"d[title]": {"Reloaded Wiki"}, "d[superuser]": {"admin"},
		"d[fullname]": {"Joe Bloggs"}, "d[email]": {"joe@example.com"},
		"d[password]": {"secret123"}, "d[confirm]": {"secret123"},
		"d[policy]": {"0"}, "d[license]": {"cc-by"},
		// No allowreg checkbox: install.php writes disableactions=register.
	}
	rec := serveRequest(srv, http.MethodPost, "/install.php", form, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "finished successfully") {
		t.Fatalf("install status=%d body=%.240q", rec.Code, rec.Body.String())
	}

	// The synchronous callback finished before the install response came back.
	if got := srv.Site.Title; got != "Reloaded Wiki" {
		t.Errorf("reloaded title = %q, want %q", got, "Reloaded Wiki")
	}
	if !srv.Site.UseACL || srv.Site.Superuser != "@admin" {
		t.Errorf("reloaded ACL settings: useacl=%t superuser=%q", srv.Site.UseACL, srv.Site.Superuser)
	}
	if srv.Site.DisableActions != "register" {
		t.Errorf("reloaded disableactions = %q, want register", srv.Site.DisableActions)
	}
	if got, want := srv.Site.UsersFile, filepath.Join(root, "conf", "users.auth.php"); got != want {
		t.Errorf("reloaded users file = %q, want %q", got, want)
	}
	if got, want := srv.Site.ACLFile, filepath.Join(root, "conf", "acl.auth.php"); got != want {
		t.Errorf("reloaded ACL file = %q, want %q", got, want)
	}
	if srv.Auth == oldAuth || srv.Store == oldStore {
		t.Error("reload did not replace the auth/store components")
	}

	// No restart: the next request through the same handler sees the title,
	// the Log In entry and no Register entry.
	rec = serveRequest(srv, http.MethodGet, "/doku.php?id=start", nil, nil)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Reloaded Wiki") {
		t.Fatalf("home status=%d body=%.240q", rec.Code, body)
	}
	if !strings.Contains(body, "Log In") {
		t.Error("user tools did not show Log In after enabling ACL")
	}
	if strings.Contains(body, `class="action register"`) || strings.Contains(body, `<option value="register">`) {
		t.Error("Register entry still shown with disableactions=register")
	}

	// The administrator created by the installer can log in immediately.
	rec = serveRequest(srv, http.MethodPost, "/doku.php?id=start&do=login",
		url.Values{"u": {"admin"}, "p": {"secret123"}}, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("login status=%d body=%.240q", rec.Code, rec.Body.String())
	}
	rec = serveRequest(srv, http.MethodGet, "/doku.php?id=start", nil, rec.Result().Cookies())
	if !strings.Contains(rec.Body.String(), "Logged in as:") {
		t.Errorf("logged-in page did not show 'Logged in as': %.240q", rec.Body.String())
	}

	// An explicitly disabled action falls back to show with PHP's message.
	rec = serveRequest(srv, http.MethodGet, "/doku.php?id=start&do=register", nil, nil)
	if !strings.Contains(rec.Body.String(), "Action disabled: register") {
		t.Errorf("do=register was not disabled: %.240q", rec.Body.String())
	}
}

func TestReloadWithoutLocalPHPIsNoop(t *testing.T) {
	srv, err := NewServer(testSiteConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	authBefore, siteBefore := srv.Auth, srv.Site
	if err := srv.Reload(); err != nil {
		t.Fatalf("Reload without conf dir: %v", err)
	}
	if srv.Auth != authBefore || srv.Site.Title != siteBefore.Title {
		t.Error("Reload without local.php replaced the handler")
	}
}
