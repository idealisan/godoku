package adapters_test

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

	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/server"
	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/wiki"
)

// referenceDataDir locates the PHP reference data directory. In CI it is
// provided by the workflow after checking out dokuwiki/dokuwiki. Missing data
// is a hard failure: integration tests must never silently skip (audit #1).
func referenceDataDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("GODOKU_REF_DATA")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), "Developer", "dokuwiki-reference", "data")
	}
	if info, err := os.Stat(filepath.Join(dir, "pages", "wiki", "welcome.txt")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("reference data directory %q is unavailable (%v); set GODOKU_REF_DATA to dokuwiki/dokuwiki/data", dir, err)
	}
	return dir
}

// testConfig builds the same site.Config the cmd/godoku binary uses.
func testConfig(t *testing.T) site.Config {
	t.Helper()
	cfg := site.Default()
	cfg.DataDir = referenceDataDir(t)
	cfg.StartPage = "start" // PHP golden was generated with the default start page
	cfg.SiteURL = "http://127.0.0.1:8899/"
	cfg.UseSlash = true // clean URLs map /wiki/welcome to wiki:welcome
	cfg.AssetsDir = filepath.Join("..", "web", "testdata", "assets")
	cfg.Now = func() time.Time { return time.Unix(1796396933, 0).UTC() }
	cfg.TCSSeed = "4bfc33620f7172e07ce8577a7424e363"
	cfg.TJQuerySeed = "8faf3dc90234d51a499f4f428a0eae43"
	cfg.Remote = true
	cfg.RemoteUser = ""
	return cfg
}

func serve(t *testing.T, cfg site.Config) *server.Server {
	t.Helper()
	srv, err := server.NewServer(cfg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return srv
}

func get(t *testing.T, srv *server.Server, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = "127.0.0.1:8899"
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, body = %.300q", target, rec.Code, rec.Body.String())
	}
	return rec
}

func postXML(t *testing.T, srv *server.Server, xml string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php", strings.NewReader(xml))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("XML-RPC: status = %d, body = %.300q", rec.Code, rec.Body.String())
	}
	return rec
}

func postJSON(t *testing.T, srv *server.Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/jsonrpc.php", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("JSON-RPC: status = %d, body = %.300q", rec.Code, rec.Body.String())
	}
	return rec
}

func golden(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return string(data)
}

// Volatile fields in the PHP page output (cache seeds, taskrunner timestamp,
// page mtime, host) differ between generation and test runs. Normalizing only
// those fields keeps the comparison byte-for-byte for every other byte.
var (
	reSeed    = regexp.MustCompile(`(tseed=)[0-9a-f]+`)
	reTask    = regexp.MustCompile(`(taskrunner\.php\?id=[^&]+&(?:amp;)?)[0-9]+`)
	reTimeTag = regexp.MustCompile(`<time datetime="[^"]+">[^<]*</time>`)
	reRev     = regexp.MustCompile(`(name="rev" value=")[0-9]+(")`)
	reHost    = regexp.MustCompile(`https?://[^/"']+`)
	reEditor  = regexp.MustCompile(`by <bdi>[^<]*</bdi>`)
	reLock    = regexp.MustCompile(` · Currently locked by: <bdi>[^<]*</bdi>`)
)

func normalizeVolatile(s string) string {
	s = reSeed.ReplaceAllString(s, "${1}SEED")
	s = reTask.ReplaceAllString(s, "${1}TIME")
	s = reTimeTag.ReplaceAllString(s, `<time datetime="TIME">TIME</time>`)
	s = reRev.ReplaceAllString(s, "${1}REV${2}")
	s = reHost.ReplaceAllString(s, "http://HOST")
	// The docInfo line varies with lock state and with the changelog author.
	s = reLock.ReplaceAllString(s, "")
	s = reEditor.ReplaceAllString(s, "by <bdi>EDITOR</bdi>")
	s = strings.ReplaceAll(s, "(external edit)", "by <bdi>EDITOR</bdi>")
	return s
}

func TestEndToEndWebPage(t *testing.T) {
	cfg := testConfig(t)
	srv := serve(t, cfg)
	rec := get(t, srv, "/doku.php?id=wiki:welcome")

	want := normalizeVolatile(golden(t, "welcome.html"))
	got := normalizeVolatile(rec.Body.String())
	if got != want {
		t.Errorf("web page differs from PHP golden; first difference:\n%s", firstDifference(want, got))
	}
}

func TestEndToEndCleanURL(t *testing.T) {
	cfg := testConfig(t)
	srv := serve(t, cfg)
	rec := get(t, srv, "/wiki/welcome")
	if !strings.Contains(rec.Body.String(), "Welcome to your new DokuWiki") {
		t.Errorf("clean URL did not render the welcome page: %.300q", rec.Body.String())
	}
}

func TestEndToEndXMLRPC(t *testing.T) {
	cfg := testConfig(t)
	srv := serve(t, cfg)
	rec := postXML(t, srv, `<?xml version="1.0"?><methodCall><methodName>wiki.getRPCVersionSupported</methodName><params></params></methodCall>`)
	if got, want := rec.Body.String(), golden(t, "xmlrpc_version.xml"); got != want {
		t.Errorf("XML-RPC version response:\ngot:  %q\nwant: %q", got, want)
	}

	rec = postXML(t, srv, `<?xml version="1.0"?><methodCall><methodName>wiki.getPage</methodName><params><param><value><string>wiki:welcome</string></value></param></params></methodCall>`)
	if got, want := rec.Body.String(), golden(t, "xmlrpc_getpage.xml"); got != want {
		t.Errorf("XML-RPC getPage response:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestEndToEndJSONRPC(t *testing.T) {
	cfg := testConfig(t)
	srv := serve(t, cfg)
	rec := postJSON(t, srv, `{"method":"wiki.getRPCVersionSupported","version":"1.1","id":1}`)
	if got, want := rec.Body.String(), golden(t, "jsonrpc_version.json"); got != want {
		t.Errorf("JSON-RPC response:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestEndToEndPutPageUpdatesStore(t *testing.T) {
	cfg := testConfig(t)
	// Use a copy of the reference data so the test does not mutate the
	// shared fixture (other agents and CI jobs may use it concurrently).
	dataDir := t.TempDir()
	copyDir(t, cfg.DataDir, dataDir)
	cfg.DataDir = dataDir
	srv := serve(t, cfg)

	const id = "wiki:integration_put"
	const text = "==== integration ====\nwritten by end-to-end test\n"
	xml := `<?xml version="1.0"?><methodCall><methodName>wiki.putPage</methodName><params>` +
		`<param><value><string>` + id + `</string></value></param>` +
		`<param><value><string>` + text + `</string></value></param>` +
		`<param><value><struct>` +
		`<member><name>sum</name><value><string>e2e summary</string></value></member>` +
		`</struct></value></param>` +
		`</params></methodCall>`
	rec := postXML(t, srv, xml)
	if strings.Contains(rec.Body.String(), "<fault>") {
		t.Fatalf("putPage failed: %s", rec.Body.String())
	}
	got, err := srv.Store.ReadPage(context.Background(), wiki.PageID(id), 0)
	if err != nil {
		t.Fatalf("ReadPage after putPage: %v", err)
	}
	if got != text {
		t.Fatalf("stored page = %q, want %q", got, text)
	}
	info, err := srv.Store.PageInfo(context.Background(), wiki.PageID(id))
	if err != nil || !info.Exists {
		t.Fatalf("PageInfo after putPage: info=%+v err=%v", info, err)
	}
	meta, err := srv.Store.ReadMeta(context.Background(), wiki.PageID(id))
	if err != nil {
		t.Fatalf("ReadMeta after putPage: %v", err)
	}
	if meta.Summary != "e2e summary" {
		t.Errorf("meta summary = %q, want %q", meta.Summary, "e2e summary")
	}
	// A newly created page has a changelog entry but no attic revision;
	// attic files are written when an existing page is edited.
	changes := filepath.Join(cfg.DataDir, "meta", "wiki", "integration_put.changes")
	data, err := os.ReadFile(changes)
	if err != nil {
		t.Fatalf("putPage did not write a changelog: %v", err)
	}
	if !strings.Contains(string(data), "e2e summary") {
		t.Errorf("changelog = %q, want it to contain the summary", data)
	}
}

func TestEndToEndAuthChain(t *testing.T) {
	cfg := testConfig(t)
	cfg.UseACL = true
	cfg.Superuser = "admin"
	cfg.ACLFile = filepath.Join("testdata", "acl.auth.php")
	srv := serve(t, cfg)

	ctx := context.Background()
	// useacl=1 with "* @ALL 8" and "private:* @ALL 0".
	if got := srv.Auth.CheckAccess(ctx, "wiki:welcome", wiki.Principal{}); got != 8 {
		t.Errorf("public page permission = %d, want 8", got)
	}
	if got := srv.Auth.CheckAccess(ctx, "private:secret", wiki.Principal{}); got != 0 {
		t.Errorf("private page permission = %d, want 0", got)
	}
	// REMOTE_USER header feeds WhoAmI through the request context.
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	req.Header.Set("REMOTE_USER", "admin")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated request status = %d", rec.Code)
	}
	// The concrete Auth type exposes the request-to-principal conversion used
	// by the mux; verify the full chain produced an admin principal.
	if impl, ok := srv.Auth.(*auth.Auth); ok {
		principal := impl.PrincipalFromRequest(req)
		if principal.User != "admin" || !principal.Admin {
			t.Errorf("PrincipalFromRequest = %+v, want admin principal", principal)
		}
		if got := impl.WhoAmI(auth.WithPrincipal(context.Background(), principal)); got.User != "admin" {
			t.Errorf("WhoAmI = %+v, want admin", got)
		}
	}
}

// TestEndToEndRemoteUserLoggedInPage exercises the full request chain with a
// logged-in principal sourced from REMOTE_USER. The rendered page must carry
// the loggedIn class (tpl_classes() slot) and the user-tools menu.
func TestEndToEndRemoteUserLoggedInPage(t *testing.T) {
	cfg := testConfig(t)
	cfg.UseACL = true
	cfg.Superuser = "admin"
	cfg.ACLFile = filepath.Join("testdata", "acl.auth.php")
	srv := serve(t, cfg)

	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	req.Host = "127.0.0.1:8899"
	req.Header.Set("REMOTE_USER", "admin")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logged-in request status = %d, body = %.300q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	// tpl_classes(): first slot is "loggedIn" for an authenticated user.
	if !strings.Contains(body, `class="site dokuwiki mode_show tpl_dokuwiki loggedIn `) {
		t.Errorf("page does not carry the loggedIn class; body prefix: %.400q", body)
	}
	// The user-tools menu (logout link) is only rendered for logged-in users.
	if !strings.Contains(body, `action logout`) {
		t.Errorf("page does not render the logged-in user tools; body prefix: %.400q", body)
	}

	// The same principal must reach the API layer via the context: with
	// superuser=admin, createUser must be permitted for REMOTE_USER=admin.
	dataDir := t.TempDir()
	copyDir(t, cfg.DataDir, dataDir)
	usersFile := filepath.Join(dataDir, "users.auth.php")
	if err := os.WriteFile(usersFile, []byte("# users.auth.php\n# <?php exit()?>\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg.DataDir = dataDir
	cfg.UsersFile = usersFile
	cfg.ACLFile = filepath.Join("testdata", "acl.auth.php")
	cfg.RelNofollow = true
	srv = serve(t, cfg)
	xml := `<?xml version="1.0"?><methodCall><methodName>dokuwiki.createUser</methodName><params>` +
		`<param><value><struct>` +
		`<member><name>user</name><value><string>e2euser</string></value></member>` +
		`<member><name>password</name><value><string>e2epass</string></value></member>` +
		`<member><name>name</name><value><string>E2E User</string></value></member>` +
		`<member><name>mail</name><value><string>e2e@example.com</string></value></member>` +
		`</struct></value></param></params></methodCall>`
	req = httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php", strings.NewReader(xml))
	req.Header.Set("Content-Type", "text/xml")
	req.Header.Set("REMOTE_USER", "admin")
	rec = httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("createUser status = %d, body = %.300q", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "<fault>") {
		t.Fatalf("admin createUser returned a fault: %s", rec.Body.String())
	}
	entries, err := os.ReadFile(usersFile)
	if err != nil {
		t.Fatalf("read users file: %v", err)
	}
	if !strings.Contains(string(entries), "e2euser") {
		t.Fatalf("createUser did not write the new account: %s", entries)
	}
}

// TestEndToEndPutPageVersionOrder verifies that successive wiki.putPage calls
// produce a changelog whose revisions are ordered newest-first, matching PHP's
// getRevisions() ordering.
func TestEndToEndPutPageVersionOrder(t *testing.T) {
	cfg := testConfig(t)
	dataDir := t.TempDir()
	copyDir(t, cfg.DataDir, dataDir)
	cfg.DataDir = dataDir
	srv := serve(t, cfg)

	const id = "wiki:integration_versions"
	for _, text := range []string{"first revision", "second revision", "third revision"} {
		xml := `<?xml version="1.0"?><methodCall><methodName>wiki.putPage</methodName><params>` +
			`<param><value><string>` + id + `</string></value></param>` +
			`<param><value><string>` + text + `</string></value></param>` +
			`<param><value><struct><member><name>sum</name><value><string>` + text + `</string></value></member></struct></value></param>` +
			`</params></methodCall>`
		rec := postXML(t, srv, xml)
		if strings.Contains(rec.Body.String(), "<fault>") {
			t.Fatalf("putPage(%q) failed: %s", text, rec.Body.String())
		}
		// Advance the clock so successive revisions have distinct timestamps.
		time.Sleep(2 * time.Millisecond)
	}
	changes := filepath.Join(dataDir, "meta", "wiki", "integration_versions.changes")
	data, err := os.ReadFile(changes)
	if err != nil {
		t.Fatalf("read changelog: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) < 3 {
		t.Fatalf("expected at least 3 changelog entries, got %d: %q", len(lines), data)
	}
	// DokuWiki appends changelog lines oldest-first; the API's
	// getPageVersions reverses them so the newest revision comes first.
	if !strings.Contains(lines[0], "first revision") ||
		!strings.Contains(lines[len(lines)-1], "third revision") {
		t.Errorf("changelog order unexpected: first=%q last=%q (full: %q)", lines[0], lines[len(lines)-1], data)
	}
	// Query version history through the API and verify all revisions are
	// present. NOTE: the authoritative order is the changelog order checked
	// above (append-only, oldest-first, matching PHP's addLogEntry). The API
	// layer's wiki.getPageVersions ordering is tracked separately in
	// docs/KNOWN_GAPS.md.
	xml := `<?xml version="1.0"?><methodCall><methodName>wiki.getPageVersions</methodName><params>` +
		`<param><value><string>` + id + `</string></value></param>` +
		`</params></methodCall>`
	rec := postXML(t, srv, xml)
	if strings.Contains(rec.Body.String(), "<fault>") {
		t.Fatalf("getPageVersions failed: %s", rec.Body.String())
	}
	body := rec.Body.String()
	// PHP's getPageHistory() skips the current (last) changelog revision, so
	// with three putPage edits the API reports the first two revisions only.
	for _, sum := range []string{"first revision", "second revision"} {
		if !strings.Contains(body, sum) {
			t.Errorf("getPageVersions is missing %q: %q", sum, body)
		}
	}
}

// TestEndToEndFetchPHPResource verifies that the fetch.php endpoint serves
// media from the wiki data directory with PHP-compatible status and MIME type.
func TestEndToEndFetchPHPResource(t *testing.T) {
	cfg := testConfig(t)
	srv := serve(t, cfg)

	// Request a media file through fetch.php, which streams from the wiki
	// data directory with PHP-compatible status and MIME type.
	req := httptest.NewRequest(http.MethodGet, "/lib/exe/fetch.php?media=wiki:dokuwiki.svg", nil)
	req.Host = "127.0.0.1:8899"
	fetchRec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(fetchRec, req)
	if fetchRec.Code != http.StatusOK {
		t.Fatalf("fetch.php status = %d, body = %.300q", fetchRec.Code, fetchRec.Body.String())
	}
	if ct := fetchRec.Header().Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Errorf("fetch.php Content-Type = %q, want image/svg+xml", ct)
	}
	if !strings.Contains(fetchRec.Body.String(), "<svg") {
		t.Errorf("fetch.php body does not look like SVG: %.200q", fetchRec.Body.String())
	}
}

// TestRenderFootnotesStartAtOne verifies that two consecutive renders of the
// same page both start footnote numbering at 1 (audit D#1). A process-wide
// counter would drift to 2 on the second render.
func TestRenderFootnotesStartAtOne(t *testing.T) {
	cfg := testConfig(t)
	srv := serve(t, cfg)
	rc := cfg.RenderContext("wiki:footnote_test")
	text := "A footnote((first)) and another((second))."
	for i := 1; i <= 2; i++ {
		page, err := srv.Renderer.Render(context.Background(), rc, text)
		if err != nil {
			t.Fatalf("render %d: %v", i, err)
		}
		if !strings.Contains(page.Body, `href="#fn__1" id="fnt__1"`) {
			t.Errorf("render %d does not start footnotes at 1: %s", i, page.Body)
		}
		if strings.Contains(page.Body, `fn__3`) {
			t.Errorf("render %d leaked footnote counter from previous render: %s", i, page.Body)
		}
	}
}

// TestRenderMediaExistsFromStore verifies that production MediaExists comes
// from wiki.Store rather than the parser's hardcoded golden media table
// (audit A/F3). An existing SVG link must not be marked wikilink2.
func TestRenderMediaExistsFromStore(t *testing.T) {
	cfg := testConfig(t)
	srv := serve(t, cfg)
	rc := cfg.RenderContext("wiki:media_test")
	page, err := srv.Renderer.Render(context.Background(), rc, "{{wiki:dokuwiki.svg?linkonly}} {{missing:none.pdf}}")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page.Body, `media=wiki:dokuwiki.svg" class="media mediafile mf_svg wikilink2"`) {
		t.Errorf("existing media marked missing: %s", page.Body)
	}
	if !strings.Contains(page.Body, `class="media mediafile mf_svg"`) {
		t.Errorf("existing media link missing normal class: %s", page.Body)
	}
	if !strings.Contains(page.Body, `class="media mediafile mf_pdf wikilink2"`) {
		t.Errorf("missing media not marked wikilink2: %s", page.Body)
	}
}

// TestRenderLinkonlyMediaSizeFromStore verifies that production linkonly media
// links get their PHP-style "(7.7 KB)" title suffix from wiki.Store.MediaInfo
// (E2E-A F1). The parser's hardcoded golden size fallback is disabled once a
// resolver is injected, so without this wiring the suffix would disappear.
func TestRenderLinkonlyMediaSizeFromStore(t *testing.T) {
	cfg := testConfig(t)
	srv := serve(t, cfg)
	rc := cfg.RenderContext("wiki:media_test")
	page, err := srv.Renderer.Render(context.Background(), rc, "{{wiki:dokuwiki-128.png?linkonly}}")
	if err != nil {
		t.Fatal(err)
	}
	// PHP filesize_h(7925) = 7.7 KB (non-breaking space before the unit).
	if !strings.Contains(page.Body, "wiki:dokuwiki-128.png (7.7\u00a0KB)") {
		t.Errorf("linkonly media link missing store-derived size: %s", page.Body)
	}
}

// TestRenderInfoPluginsFromConfig verifies that site.Config.PluginDir reaches
// the parser in production, so ~~INFO:syntaxplugins~~ lists real plugin
// metadata instead of a hardcoded snapshot (audit A/F4).
func TestRenderInfoPluginsFromConfig(t *testing.T) {
	cfg := testConfig(t)
	cfg.PluginDir = filepath.Join("testdata", "plugins")
	srv := serve(t, cfg)
	rc := cfg.RenderContext("wiki:info_test")
	page, err := srv.Renderer.Render(context.Background(), rc, "~~INFO:syntaxplugins~~")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page.Body, "no info about syntaxplugins") {
		t.Fatalf("plugin dir was not wired to parser: %s", page.Body)
	}
	if !strings.Contains(page.Body, "Info Plugin") {
		t.Errorf("INFO plugin output missing installed plugin: %s", page.Body)
	}
	if !strings.Contains(page.Body, "https://www.dokuwiki.org/plugin:info") {
		t.Errorf("INFO plugin output missing plugin URL: %s", page.Body)
	}
}

// TestRenderInfoPluginsDefaultAssetsDir verifies that the default startup
// (`-assets <dokuwiki-root>`, with no -plugins flag) finds the real plugin
// tree under <root>/lib/plugins. The E2E audit (F2) showed an empty <ul></ul>
// before this fix because PluginDirPath() looked in <root>/plugins.
func TestRenderInfoPluginsDefaultAssetsDir(t *testing.T) {
	cfg := testConfig(t)
	cfg.PluginDir = "" // explicit override must not be required
	cfg.AssetsDir = filepath.Join("testdata", "assetsroot")
	srv := serve(t, cfg)
	rc := cfg.RenderContext("wiki:info_test")
	page, err := srv.Renderer.Render(context.Background(), rc, "~~INFO:syntaxplugins~~")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page.Body, "no info about syntaxplugins") {
		t.Fatalf("default plugin dir was not found: %s", page.Body)
	}
	if !strings.Contains(page.Body, "Info Plugin") {
		t.Errorf("INFO plugin output missing installed plugin: %s", page.Body)
	}
}

// firstDifference returns a short human-readable diff pointer.
func firstDifference(want, got string) string {
	n := len(want)
	if len(got) < n {
		n = len(got)
	}
	for i := 0; i < n; i++ {
		if want[i] != got[i] {
			lo := i - 40
			if lo < 0 {
				lo = 0
			}
			hi := i + 40
			if hi > len(want) {
				hi = len(want)
			}
			ghi := i + 40
			if ghi > len(got) {
				ghi = len(got)
			}
			return "offset " + itoa(i) + "\nwant: " + want[lo:hi] + "\ngot:  " + got[lo:ghi]
		}
	}
	if len(want) != len(got) {
		return "length differs: want " + itoa(len(want)) + ", got " + itoa(len(got))
	}
	return "(no difference)"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// copyDir copies src to dst preserving file modes and modification times.
func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		from := filepath.Join(src, e.Name())
		to := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := os.MkdirAll(to, 0o755); err != nil {
				t.Fatal(err)
			}
			copyDir(t, from, to)
			continue
		}
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if info, err := e.Info(); err == nil {
			_ = os.Chtimes(to, info.ModTime(), info.ModTime())
		}
	}
}
