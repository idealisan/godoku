package api

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// Audit round 4 regressions, all verified against the PHP reference.
func TestAuditRound4Regressions(t *testing.T) {
	// F-01: useacl=1 returns a bool; useacl=0 returns int 0.
	s := testServer(t)
	s.Config.UseACL = true
	s.Auth = &authStub{}
	ctx := withServer(context.Background(), s)
	var v Value
	var err error
	for _, method := range []string{"core.login", "dokuwiki.login"} {
		v, err = s.call(ctx, method, []Value{String("john"), String("secret")})
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		if v.kind != kindBool || !v.Bool() {
			t.Errorf("%s: success result = %v, want bool true", method, v)
		}
	}
	v, err = s.call(ctx, "core.login", []Value{String("john"), String("wrong")})
	if err != nil || v.kind != kindBool || v.Bool() {
		t.Errorf("core.login failure = %v, %v, want bool false", v, err)
	}
	s.Config.UseACL = false
	v, err = s.call(ctx, "core.login", []Value{String("john"), String("secret")})
	if err != nil || v.kind != kindInt || v.phpInt() != 0 {
		t.Errorf("core.login noacl = %v, %v, want int 0", v, err)
	}
	wire := doXML(t, s, xmlRequest(t, "core.login", String("john"), String("secret")))
	if !strings.Contains(wire.Body.String(), "<int>0</int>") {
		t.Errorf("noacl XML result: %s", wire.Body.String())
	}
	s.Config.UseACL = true
	s.Auth = &authStub{}
	wire = doXML(t, s, xmlRequest(t, "core.login", String("john"), String("secret")))
	if !strings.Contains(wire.Body.String(), "<boolean>1</boolean>") {
		t.Errorf("login XML result: %s", wire.Body.String())
	}
	jsonRec := doJSON(t, s, `{"jsonrpc":"2.0","method":"core.login","params":["john","secret"],"id":1}`, "/lib/exe/jsonrpc.php")
	if !strings.Contains(jsonRec.Body.String(), `"result":true`) {
		t.Errorf("login JSON result: %s", jsonRec.Body.String())
	}

	// F-03: PHP does not trim the Content-Type before comparing.
	ctReq := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php",
		strings.NewReader(xmlRequest(t, "wiki.getRPCVersionSupported")))
	ctReq.Header.Set("Content-Type", " text/xml ")
	ctRec := httptest.NewRecorder()
	s.ServeHTTP(ctRec, ctReq)
	if !strings.Contains(ctRec.Body.String(), "-32606") {
		t.Errorf("untrimmed Content-Type fault: %s", ctRec.Body.String())
	}
	ctReq = httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php",
		strings.NewReader(xmlRequest(t, "wiki.getRPCVersionSupported")))
	ctReq.Header.Set("Content-Type", "text/xml; charset=UTF-8")
	ctRec = httptest.NewRecorder()
	s.ServeHTTP(ctRec, ctReq)
	if strings.Contains(ctRec.Body.String(), "-32606") {
		t.Errorf("charset Content-Type rejected: %s", ctRec.Body.String())
	}

	// F-04: a methodResponse root is -32600, genuine bad XML is -32700.
	for _, tc := range []struct{ body, code string }{
		{`<?xml version="1.0"?><methodResponse><params><param><value><string>x</string></value></param></params></methodResponse>`, "-32600"},
		{`<?xml version="1.0"?><fault><value><struct/></value></fault>`, "-32600"},
		{`<?xml version="1.0"?><methodCall><methodName>x</methodName>`, "-32700"},
		{`<?xml version="1.0"?><foo/>`, "-32700"},
	} {
		rec := doXML(t, s, tc.body)
		if !strings.Contains(rec.Body.String(), tc.code) {
			t.Errorf("root %q: want %s, got %s", tc.body[:40], tc.code, rec.Body.String())
		}
	}

	// F-05: ArgumentCountError uses the PHP method name spelling.
	_, err = s.call(ctx, "wiki.getAttachmentInfo", nil)
	if re, ok := err.(*RemoteError); !ok || re.Code != faultBadParams ||
		!strings.Contains(re.Message, "legacygetAttachmentInfo()") {
		t.Errorf("getAttachmentInfo missing args = %v", err)
	}

	// F-06: PHP appends charset=UTF-8 to text/* response headers.
	rec := doXML(t, s, xmlRequest(t, "wiki.getRPCVersionSupported"))
	if got := rec.Header().Get("Content-Type"); got != "text/xml;charset=UTF-8" {
		t.Errorf("XML-RPC Content-Type = %q", got)
	}
	jrec := doJSON(t, s, `{"jsonrpc":"2.0","method":"wiki.getRPCVersionSupported","id":1}`, "/lib/exe/jsonrpc.php")
	if got := jrec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("JSON-RPC Content-Type = %q", got)
	}

	// D#11: wiki.listLinks reproduces PHP's fault.
	_, err = s.call(ctx, "wiki.listLinks", []Value{String("wiki:syntax")})
	if re, ok := err.(*RemoteError); !ok || re.Code != faultInternal ||
		re.Message != "Cannot use object of type dokuwiki\\Remote\\Response\\Link as array" {
		t.Errorf("listLinks error = %v", err)
	}
}

// D#3: getPageHTML output matches the PHP reference byte for byte (golden
// captured via the real wiki.getPageHTML call with matching base URLs).
func TestGetPageHTMLPHPGolden(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "php_getpagehtml.txt"))
	if err != nil {
		t.Fatal(err)
	}
	dir := refDataDir(t)
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(parser.DefaultConfig())
	rc := wiki.DefaultRenderContext()
	rc.PageID = "wiki:dokuwiki"
	const base = "/private/var/folders/9t/jm7npmm14xv53q_d_ctxpzh00000gn/T/opencode/"
	rc.BaseURL = base
	rc.SiteURL = base
	rc.PageExists = func(id wiki.PageID) bool { ok, _ := store.PageExists(context.Background(), id, 0); return ok }
	text, err := store.ReadPage(context.Background(), "wiki:dokuwiki", 0)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := p.Render(context.Background(), rc, text)
	if err != nil {
		t.Fatal(err)
	}
	got := apiPageHTML(rendered.Body)
	if got != string(want) {
		t.Errorf("getPageHTML mismatch: got %d bytes, want %d bytes", len(got), len(want))
		for i := 0; i < len(got) && i < len(want); i++ {
			if got[i] != want[i] {
				t.Errorf("first diff at %d: got %q want %q", i, got[i:min(i+160, len(got))], want[i:min(i+160, len(want))])
				break
			}
		}
		if len(got) > len(want) {
			t.Errorf("extra tail: %q", got[len(want):min(len(got), len(want)+200)])
		}
	}
}

// F02 / D-9: missing required parameters must produce a -32602 fault with
// PHP's ArgumentCountError message on both transports.
func TestTooFewArgumentsPHPMessage(t *testing.T) {
	s := testServer(t)
	ctx := withServer(context.Background(), s)
	methodsToCheck := []struct {
		name, class, funcName string
		passed, expected      int
		exact                 bool
	}{
		{"wiki.getPage", phpLegacyClassName, "legacyGetPage", 0, 1, true},
		{"wiki.putPage", phpLegacyClassName, "legacyPutPage", 0, 2, false},
		{"dokuwiki.appendPage", phpLegacyClassName, "legacyAppendPage", 0, 2, false},
		{"wiki.putAttachment", phpLegacyClassName, "legacyPutAttachment", 0, 2, false},
		{"wiki.getPageInfoVersion", phpLegacyClassName, "legacyGetPageInfoVersion", 0, 1, false},
		{"wiki.aclCheck", phpLegacyClassName, "legacyAclCheck", 0, 1, false},
		{"core.getPage", phpCoreClassName, "getPage", 0, 1, false},
	}
	for _, tc := range methodsToCheck {
		_, err := s.call(ctx, tc.name, nil)
		re, ok := err.(*RemoteError)
		if !ok || re.Code != faultBadParams {
			t.Fatalf("%s: error = %#v, want -32602", tc.name, err)
		}
		want := "Too few arguments to function " + tc.class + "::" + tc.funcName +
			"(), 0 passed and "
		if tc.exact {
			want += "exactly "
		} else {
			want += "at least "
		}
		want += intStr(tc.expected) + " expected"
		if re.Message != want {
			t.Errorf("%s: message = %q, want %q", tc.name, re.Message, want)
		}
	}
	// XML-RPC and JSON-RPC both go through s.call.
	xmlRec := doXML(t, s, xmlRequest(t, "wiki.getPage"))
	if !strings.Contains(xmlRec.Body.String(), "Too few arguments to function") ||
		!strings.Contains(xmlRec.Body.String(), "-32602") {
		t.Errorf("XML-RPC fault = %s", xmlRec.Body.String())
	}
	jsonRec := doJSON(t, s, `{"jsonrpc":"2.0","method":"wiki.getPage","id":1}`, "/lib/exe/jsonrpc.php")
	if !strings.Contains(jsonRec.Body.String(), "Too few arguments to function") ||
		!strings.Contains(jsonRec.Body.String(), "-32602") {
		t.Errorf("JSON-RPC fault = %s", jsonRec.Body.String())
	}
}

func intStr(n int) string {
	if n == 0 {
		return "0"
	}
	out := ""
	for n > 0 {
		out = string(rune('0'+n%10)) + out
		n /= 10
	}
	return out
}

// F01 / F04: whoAmI uses Auth.UserInfo/IsAdmin/IsManager; admin gate uses
// Auth.IsAdmin instead of Config.Superuser.
func TestWhoAmIAndAdminGateUseAuth(t *testing.T) {
	dir := t.TempDir()
	userFile := filepath.Join(dir, "users.auth.php")
	if err := os.WriteFile(userFile, []byte("# users.auth.php\n# <?php exit()?>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(auth.Config{
		UseACL: true, UsersFile: userFile, DefaultGroup: "user",
		Superuser: "boss", Manager: "boss,@manager", Passcrypt: "bcrypt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.CreateUser(context.Background(), "boss", "pw", "The Boss", "boss@example.com", "manager"); err != nil {
		t.Fatal(err)
	}
	s := &Server{Config: DefaultConfig(), Store: newMemStore(), Auth: a}
	s.Config.UseACL = true
	s.Config.RemoteUser = ""
	// Config.Superuser stays empty: the admin gate must still use Auth.IsAdmin.
	ctx := withServer(context.Background(), s)
	ctx = withRequest(ctx, "boss", true)
	v, err := s.call(ctx, "core.whoAmI", nil)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"login": "boss", "name": "The Boss", "mail": "boss@example.com",
	} {
		got, _ := v.Get(key)
		if got.phpString() != want {
			t.Errorf("whoAmI %s = %q, want %q", key, got.phpString(), want)
		}
	}
	isadmin, _ := v.Get("isadmin")
	ismanager, _ := v.Get("ismanager")
	if !isadmin.Bool() || !ismanager.Bool() {
		t.Errorf("whoAmI admin/manager = %v/%v, want true/true", isadmin.Bool(), ismanager.Bool())
	}
	groups, _ := v.Get("groups")
	if len(groups.List()) == 0 {
		t.Error("whoAmI groups empty")
	}
	// The admin gate works even with Config.Superuser empty.
	if _, err := s.call(ctx, "dokuwiki.createUser", []Value{Struct(
		Member{"user", String("u2")}, Member{"password", String("p")},
		Member{"name", String("U Two")}, Member{"mail", String("u2@example.com")},
	)}); err != nil {
		t.Errorf("admin createUser failed: %v", err)
	}
	// A non-admin is denied.
	nonAdmin := withRequest(withServer(context.Background(), s), "nobody", true)
	if _, err := s.call(nonAdmin, "dokuwiki.createUser", []Value{Struct()}); err == nil {
		t.Error("non-admin createUser succeeded")
	}
}

// F06: groups array is joined with commas; string is preserved.
func TestCreateUserGroupsArray(t *testing.T) {
	dir := t.TempDir()
	userFile := filepath.Join(dir, "users.auth.php")
	if err := os.WriteFile(userFile, []byte("# users.auth.php\n# <?php exit()?>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(auth.Config{UseACL: true, UsersFile: userFile, DefaultGroup: "user", Superuser: "admin", Passcrypt: "bcrypt"})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Config: DefaultConfig(), Store: newMemStore(), Auth: a}
	s.Config.UseACL = true
	s.Config.RemoteUser = ""
	ctx := withRequest(withServer(context.Background(), s), "admin", true)
	payload := Struct(
		Member{"user", String("groupuser")}, Member{"password", String("p")},
		Member{"name", String("Group User")}, Member{"mail", String("g@example.com")},
		Member{"groups", Array(String("user"), String("editor"))},
	)
	if _, err := s.call(ctx, "dokuwiki.createUser", []Value{payload}); err != nil {
		t.Fatal(err)
	}
	p, ok := a.UserInfo(context.Background(), "groupuser")
	if !ok {
		t.Fatal("user not created")
	}
	if strings.Join(p.Groups, ",") != "user,editor" {
		t.Errorf("groups = %v, want user,editor", p.Groups)
	}
}

// F05: headers must be present on the real HTTP response.
func TestRPCResponseHeaders(t *testing.T) {
	s := testServer(t)
	ts := httptest.NewServer(s)
	defer ts.Close()
	for _, tc := range []struct {
		path, body, contentType string
	}{
		{"/lib/exe/xmlrpc.php", xmlRequest(t, "wiki.getPage", String("wiki:syntax")), "text/xml"},
		{"/lib/exe/jsonrpc.php", `{"jsonrpc":"2.0","method":"wiki.getPage","params":["wiki:syntax"],"id":1}`, "application/json"},
	} {
		// Use a raw socket: Go's http.Client strips hop-by-hop headers such
		// as Connection from Response.Header, so only the wire shows them.
		addr := strings.TrimPrefix(ts.URL, "http://")
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		req := "POST " + tc.path + " HTTP/1.1\r\nHost: " + addr + "\r\nContent-Type: " + tc.contentType +
			"\r\nContent-Length: " + intStr(len(tc.body)) + "\r\nConnection: close\r\n\r\n" + tc.body
		if _, err := io.WriteString(conn, req); err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(conn)
		conn.Close()
		if err != nil {
			t.Fatal(err)
		}
		headers := string(raw)
		head := headers
		if i := strings.Index(head, "\r\n\r\n"); i >= 0 {
			head = head[:i]
		}
		for _, expected := range []string{
			"Connection: close", "Content-Type: " + tc.contentType, "Date: ", "Content-Length: ",
		} {
			if !strings.Contains(head, expected) {
				t.Errorf("%s: header %q missing from:\n%s", tc.path, expected, head)
			}
		}
	}
}

// F07: getMediaHistory returns real MediaChange entries.
func TestGetMediaHistoryRealEntries(t *testing.T) {
	s := testServer(t)
	m := newMemStore()
	_ = m.WriteMedia(context.Background(), "wiki:file.png", []byte("old"), wiki.PageEdit{Timestamp: 100})
	_ = m.WriteMedia(context.Background(), "wiki:file.png", []byte("new"), wiki.PageEdit{Timestamp: 200})
	s.Store = m
	ctx := withServer(context.Background(), s)
	v, err := s.call(ctx, "core.getMediaHistory", []Value{String("wiki:file.png")})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.List()) == 0 {
		t.Fatal("getMediaHistory returned no entries")
	}
	for _, item := range v.List() {
		if _, ok := item.Get("sizechange"); !ok {
			t.Error("MediaChange missing sizechange")
		}
		if _, ok := item.Get("revision"); !ok {
			t.Error("MediaChange missing revision")
		}
	}
	// first=1 skips the newest entry.
	v2, err := s.call(ctx, "core.getMediaHistory", []Value{String("wiki:file.png"), Int(1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(v2.List()) >= len(v.List()) {
		t.Errorf("first=1 returned %d, first=0 returned %d", len(v2.List()), len(v.List()))
	}
}

// F08: getPageHistory honours first.
func TestGetPageHistoryFirst(t *testing.T) {
	s := testServer(t)
	m := newMemStore()
	for i := 0; i < 4; i++ {
		_ = m.WritePage(context.Background(), "wiki:hist", "v"+intStr(i), wiki.PageEdit{Timestamp: int64(100 + i)})
	}
	s.Store = m
	ctx := withServer(context.Background(), s)
	all, err := s.call(ctx, "core.getPageHistory", []Value{String("wiki:hist")})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.call(ctx, "core.getPageHistory", []Value{String("wiki:hist"), Int(2)})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.List()) != len(all.List())-2 {
		t.Errorf("first=2 returned %d, all %d", len(first.List()), len(all.List()))
	}
}

// F09: missing pages return the PHP page template (empty by default).
func TestGetPageMissingReturnsTemplate(t *testing.T) {
	s := testServer(t)
	ctx := withServer(context.Background(), s)
	v, err := s.call(ctx, "core.getPage", []Value{String("nonexistent:page")})
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind() != "string" {
		t.Fatalf("kind = %s", v.Kind())
	}
	// With no template file in the fixture store the PHP default is "".
	if v.phpString() != "" {
		t.Errorf("missing page text = %q, want empty template", v.phpString())
	}
}

// F11: API auth source is the same as auth.RestorePrincipalFromRequest.
func TestUserFromRequestMatchesAuth(t *testing.T) {
	a, err := auth.New(auth.Config{UseACL: false})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/lib/exe/xmlrpc.php", nil)
	req.Header.Set("REMOTE_USER", "alice")
	p := a.RestorePrincipalFromRequest(req)
	if p.User != "alice" {
		t.Fatalf("RestorePrincipalFromRequest user = %q", p.User)
	}
	user, present := userFromRequest(req)
	if !present || user != p.User {
		t.Errorf("userFromRequest = %q,%v; want alice,true", user, present)
	}
}

// F15: recent changes use real IP/perms/size from the changelog and store.
func TestRecentChangesRealFields(t *testing.T) {
	dir := tempGoldenData(t)
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Config: DefaultConfig(), Store: store}
	s.Config.RemoteUser = ""
	ctx := withServer(context.Background(), s)
	v, err := s.call(ctx, "core.getRecentPageChanges", []Value{Int(0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.List()) == 0 {
		t.Fatal("no recent changes")
	}
	item := v.List()[0]
	ip, _ := item.Get("ip")
	if ip.phpString() == "" {
		t.Error("ip is empty; want real changelog IP")
	}
	legacy, err := s.call(ctx, "wiki.getRecentChanges", []Value{Int(0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy.List()) == 0 {
		t.Fatal("no legacy recent changes")
	}
	perms, _ := legacy.List()[0].Get("perms")
	size, _ := legacy.List()[0].Get("size")
	if perms.phpInt() <= 0 || size.phpInt() <= 0 {
		t.Errorf("legacy perms/size = %d/%d, want positive", perms.phpInt(), size.phpInt())
	}
}

// D-3: getPageHTML keeps EDIT comments and drops TOC/secedit buttons.
func TestGetPageHTMLNoTOCNoSecedit(t *testing.T) {
	renderer := &recordingRenderer{body: "\n<!-- TOC START -->\n<div id=\"dw__toc\">TOC</div>\n<!-- TOC END -->\n<h1 class=\"sectionedit1\">H</h1>\n<div class=\"secedit editbutton_section editbutton_1\"><form><div class=\"no\"><input type=\"hidden\" name=\"name\" value=\"H\" /><input type=\"hidden\" name=\"hid\" value=\"h\" /><input type=\"hidden\" name=\"target\" value=\"section\" /><input type=\"hidden\" name=\"range\" value=\"1-2\" /></div></form></div>\n"}
	s := testServer(t)
	s.Renderer = renderer
	ctx := withServer(context.Background(), s)
	v, err := s.call(ctx, "core.getPageHTML", []Value{String("wiki:syntax")})
	if err != nil {
		t.Fatal(err)
	}
	html := v.phpString()
	if strings.Contains(html, "dw__toc") || strings.Contains(html, "TOC START") {
		t.Errorf("HTML contains TOC: %s", html)
	}
	if strings.Contains(html, `class="secedit`) {
		t.Errorf("HTML contains secedit button: %s", html)
	}
	if !strings.Contains(html, "<!-- EDIT{") {
		t.Errorf("HTML missing EDIT comment: %s", html)
	}
}

func TestGetPageHTMLFootnotesStartAtOne(t *testing.T) {
	renderer := &recordingRenderer{body: `ref<sup><a href="#fn__7" id="fnt__7" class="fn_top">7)</a></sup>
<div class="fn"><sup><a href="#fnt__7" id="fn__7" class="fn_bot">7)</a></sup> note</div>
`}
	s := testServer(t)
	s.Renderer = renderer
	v, err := s.call(withServer(context.Background(), s), "core.getPageHTML", []Value{String("wiki:syntax")})
	if err != nil {
		t.Fatal(err)
	}
	html := v.phpString()
	for _, want := range []string{`#fn__1`, `id="fnt__1"`, `>1)</a>`} {
		if !strings.Contains(html, want) {
			t.Errorf("footnote HTML missing %q: %s", want, html)
		}
	}
	if strings.Contains(html, "fn__7") || strings.Contains(html, ">7)</a>") {
		t.Errorf("footnote not renumbered: %s", html)
	}
}

type recordingRenderer struct{ body string }

func (r *recordingRenderer) Render(context.Context, wiki.RenderContext, string) (wiki.RenderedPage, error) {
	return wiki.RenderedPage{Body: r.body}, nil
}

// D-6: depth=0 with empty namespace uses the page index, not a filesystem walk.
func TestGetPagelistDepthZeroUsesIndex(t *testing.T) {
	dir := tempGoldenData(t)
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Config: DefaultConfig(), Store: store}
	s.Config.RemoteUser = ""
	ctx := withServer(context.Background(), s)
	v, err := s.call(ctx, "dokuwiki.getPagelist", []Value{String(""), Struct(Member{"depth", Int(0)})})
	if err != nil {
		t.Fatal(err)
	}
	indexed, err := readPageIndex(s)
	if err != nil {
		t.Fatal(err)
	}
	// The index may contain stale ids; getPagelist skips non-existing pages.
	live := 0
	for _, id := range indexed {
		exists, _ := store.PageExists(context.Background(), id, 0)
		if exists {
			live++
		}
	}
	if len(v.List()) != live {
		t.Errorf("getPagelist depth=0 returned %d pages, index has %d", len(v.List()), len(indexed))
	}
	for _, item := range v.List() {
		id, _ := item.Get("id")
		found := false
		for _, idx := range indexed {
			if string(idx) == id.phpString() {
				found = true
			}
		}
		if !found {
			t.Errorf("page %q is not in the index", id.phpString())
		}
	}
}

// F14: real server wiring (auth + storage) for admin/login/groups.
func TestRealServerWiring(t *testing.T) {
	dir := t.TempDir()
	userFile := filepath.Join(dir, "users.auth.php")
	if err := os.WriteFile(userFile, []byte("# users.auth.php\n# <?php exit()?>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(auth.Config{
		UseACL: true, UsersFile: userFile, DefaultGroup: "user",
		Superuser: "admin", Passcrypt: "bcrypt",
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Config: DefaultConfig(), Store: store, Auth: a}
	s.Config.UseACL = true
	s.Config.RemoteUser = ""
	// Login issues the auth cookie through WithHTTPContext.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php", nil)
	ctx := auth.WithHTTPContext(withServer(context.Background(), s), rec, req)
	v, err := s.call(ctx, "core.login", []Value{String("admin"), String("pw")})
	if err != nil || v.phpInt() != 0 {
		t.Fatalf("login for unknown admin = %v, %v", v, err)
	}
	// Create the admin directly through the backend, then verify login.
	if err := a.CreateUser(context.Background(), "admin", "pw", "Admin", "admin@example.com", "user"); err != nil {
		t.Fatal(err)
	}
	v, err = s.call(ctx, "core.login", []Value{String("admin"), String("pw")})
	if err != nil || v.phpInt() != 1 {
		t.Fatalf("login = %v, %v", v, err)
	}
	// groups flow into whoAmI via the real Auth backend.
	whoCtx := withRequest(withServer(context.Background(), s), "admin", true)
	who, err := s.call(whoCtx, "core.whoAmI", nil)
	if err != nil {
		t.Fatal(err)
	}
	groups, _ := who.Get("groups")
	if len(groups.List()) == 0 {
		t.Error("real Auth groups missing from whoAmI")
	}
}

// F02 regression: no handler may panic on empty args.
func TestNoHandlerPanicsOnEmptyArgs(t *testing.T) {
	s := testServer(t)
	ctx := withServer(context.Background(), s)
	for name := range methods {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s panicked with empty args: %v", name, r)
				}
			}()
			_, _ = s.call(ctx, name, nil)
		}()
	}
}

var _ = base64.StdEncoding
var _ = time.Now
