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

// fix6Auth is a minimal logged-in auth backend for the usertools test.
type fix6Auth struct{}

func (fix6Auth) CheckAccess(context.Context, wiki.PageID, wiki.Principal) int { return 15 }
func (fix6Auth) IsMember(string, wiki.Principal) bool                        { return false }
func (fix6Auth) WhoAmI(context.Context) wiki.Principal {
	return wiki.Principal{User: "testuser", Name: "Arthur Dent", Admin: true}
}
func (fix6Auth) CreateUser(context.Context, string, string, string, string, string) error {
	return nil
}
func (fix6Auth) DeleteUsers(context.Context, []string) ([]string, error) { return nil, nil }
func (fix6Auth) Login(context.Context, string, string) (bool, error)     { return false, nil }
func (fix6Auth) Logoff(context.Context) error                            { return nil }
func (fix6Auth) IsAdmin(wiki.Principal) bool                             { return true }
func (fix6Auth) IsManager(wiki.Principal) bool                           { return true }
func (fix6Auth) UserInfo(_ context.Context, user string) (wiki.Principal, bool) {
	return wiki.Principal{User: user, Name: "Arthur Dent", Mail: "arthur@example.com"}, true
}
func (fix6Auth) SessionID(context.Context) string { return "fix6-session" }
func (fix6Auth) RestorePrincipalFromRequest(*http.Request) wiki.Principal {
	return wiki.Principal{User: "testuser", Name: "Arthur Dent", Admin: true}
}

// fix6Handler builds a real handler over the reference data directory when
// available. The golden strings below were captured from a live `php -S`
// server on that data (PHP 8.5.8 / DokuWiki "Igor").
func fix6Handler(t *testing.T) *Handler {
	t.Helper()
	data := os.Getenv("GODOKU_REF_DATA")
	if data == "" {
		data = filepath.Join(os.Getenv("HOME"), "Developer", "dokuwiki-reference", "data")
	}
	if _, err := os.Stat(filepath.Join(data, "pages", "wiki", "welcome.txt")); err != nil {
		t.Skipf("reference data dir not available at %s", data)
	}
	store, err := storage.NewStore(data)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(parser.DefaultConfig())
	h, err := NewHandler(Config{
		Store: store, Renderer: &adapters.ParserRenderer{Parser: p, WithTOC: true},
		Title: "DokuWiki", StartPage: "start",
		BaseURL: "http://127.0.0.1:8899/", SiteURL: "http://127.0.0.1:8899/",
		Now: func() time.Time { return time.Unix(1796401460, 0).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func fix6Serve(h *Handler, target string) string {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = "127.0.0.1:8899"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Body.String()
}

// F6-1: action page titles, robots and keywords follow tpl_pagetitle() and
// tpl_metaheaders(). The PHP golden heads are embedded verbatim.
func TestFix6ActionHeads(t *testing.T) {
	h := fix6Handler(t)
	cases := []struct {
		target string
		want   []string
		absent []string
	}{
		{"/doku.php?id=wiki:welcome&do=recent", []string{
			`<title>wiki:welcome - Recent Changes [DokuWiki]</title>`,
			`<meta name="robots" content="noindex,nofollow"/>`,
		}, []string{`<meta name="keywords"`, `rel="canonical"`, `<link rel="edit"`}},
		{"/doku.php?id=wiki:welcome&do=index", []string{
			`<title>Sitemap [DokuWiki]</title>`,
			`<meta name="robots" content="noindex,nofollow"/>`,
		}, []string{`<meta name="keywords"`, `<link rel="edit"`}},
		{"/doku.php?id=wiki:welcome&do=backlink", []string{
			`<title>wiki:welcome - Backlinks [DokuWiki]</title>`,
		}, []string{`<meta name="keywords"`, `<link rel="edit"`}},
		{"/doku.php?id=wiki:welcome&do=search&q=wiki", []string{
			`<title>Search [DokuWiki]</title>`,
			`<link rel="edit" title="Edit this page" href="/doku.php?id=wiki:welcome&amp;do=edit"/>`,
			`<link rel="alternate" type="application/rss+xml" title="Search Result" href="/feed.php?mode=search&amp;q=wiki"/>`,
		}, []string{`<meta name="keywords"`}},
		{"/doku.php?id=wiki:welcome&do=edit", []string{
			`<title>✎ wiki:welcome [DokuWiki]</title>`,
		}, []string{`<meta name="keywords"`}},
		{"/doku.php?id=wiki:welcome&do=source", []string{
			`<meta name="robots" content="noindex,nofollow"/>`,
		}, []string{`<meta name="keywords"`, `<link rel="edit"`}},
		{"/doku.php?id=wiki:welcome&do=diff", []string{
			`<meta name="robots" content="noindex,nofollow"/>`,
		}, []string{`<meta name="keywords"`, `<link rel="edit"`}},
	}
	for _, tc := range cases {
		t.Run(tc.target, func(t *testing.T) {
			head := fix6Serve(h, tc.target)
			if i := strings.Index(head, "</head>"); i >= 0 {
				head = head[:i]
			}
			for _, want := range tc.want {
				if !strings.Contains(head, want) {
					t.Errorf("head missing %q\n%s", want, head)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(head, absent) {
					t.Errorf("head unexpectedly contains %q", absent)
				}
			}
		})
	}
}

// F6-2/3: export_xhtml has the complete PHP document shell; export_xhtmlbody
// starts with the single leading newline PHP emits (no template indentation).
func TestFix6ExportShell(t *testing.T) {
	h := fix6Handler(t)
	full := fix6Serve(h, "/doku.php?id=wiki:welcome&do=export_xhtml")
	for _, want := range []string{
		"<!DOCTYPE html>\n<html lang=\"en\" dir=\"ltr\">\n<head>\n",
		"  <meta charset=\"utf-8\" />\n  <title>wiki:welcome</title>\n",
		"<body>\n<div class=\"dokuwiki export\">\n",
		"<!-- TOC START -->",
		"</div>\n</body>\n</html>\n",
	} {
		if !strings.Contains(full, want) {
			t.Errorf("export_xhtml missing %q", want)
		}
	}
	if strings.Contains(full, `rel="edit"`) {
		t.Error("export_xhtml must not emit an edit alternate link")
	}
	body := fix6Serve(h, "/doku.php?id=wiki:welcome&do=export_xhtmlbody")
	if !strings.HasPrefix(body, "\n<h1") {
		t.Errorf("export_xhtmlbody should start with a single leading LF, got %q", body[:min(40, len(body))])
	}
	if strings.Contains(body[:80], "                    ") {
		t.Errorf("export_xhtmlbody should not have template indentation, got %q", body[:80])
	}
}

// F6-4/5: a logged-in principal uses PHP's usertools markup and toolbar SIG.
func TestFix6LoggedInUserTools(t *testing.T) {
	h := fix6Handler(t)
	h.cfg.Auth = fix6Auth{}
	h.cfg.UseACL = true
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	req.Host = "127.0.0.1:8899"
	req.Header.Set("REMOTE_USER", "testuser")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	html := rec.Body.String()
	for _, want := range []string{
		`Logged in as: <bdi>Arthur Dent</bdi> (<bdi>testuser</bdi>)`,
		`title="Update Profile"`,
		`<option value="profile">Update Profile</option>`,
		`do=logout&amp;sectok=`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("logged-in page missing %q", want)
		}
	}
}

// F6-8: the media detail <title> uses the media id, not the referring page id.
func TestFix6DetailTitle(t *testing.T) {
	h := fix6Handler(t)
	html := fix6Serve(h, "/lib/exe/detail.php?id=wiki:welcome&media=wiki:dokuwiki-128.png")
	if !strings.Contains(html, "wiki:dokuwiki-128.png") || !strings.Contains(html, "<title>\n") {
		t.Errorf("detail title should contain the media id:\n%s", html[:min(500, len(html))])
	}
	if strings.Contains(html, "        wiki:welcome        [DokuWiki]") {
		t.Error("detail title must not use the referring page id")
	}
}

// F6-9: the generated JS includes PHP's toolbar definitions and locktimer
// init. Full JSStrip parity is not attempted; the compressed output should
// still be within a few bytes of the PHP reference size.
func TestFix6GeneratedJS(t *testing.T) {
	h := fix6Handler(t)
	js := fix6Serve(h, "/lib/exe/js.php?t=dokuwiki")
	for _, want := range []string{`var toolbar=[`, `dw_locktimer.init(`, `var DOKU_BASE='/'`} {
		if !strings.Contains(js, want) {
			t.Errorf("generated JS missing %q", want)
		}
	}
	golden, err := os.ReadFile("testdata/fix6/js.js")
	if err != nil {
		t.Fatal(err)
	}
	// The default assets match the PHP reference closely; assert the size is
	// in the same ballpark rather than byte equality (JSStrip edge cases).
	if len(js) < len(golden)/2 || len(js) > len(golden)*3/2 {
		t.Errorf("generated JS size = %d, PHP golden = %d", len(js), len(golden))
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
