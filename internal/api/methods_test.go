package api

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/adapters"
	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// TestAllMethodsDispatchable calls every one of the 61 registered methods and
// verifies that it returns a well-formed response (success or a PHP-shaped
// fault) rather than the generic "Method does not exist".
func TestAllMethodsDispatchable(t *testing.T) {
	s := testServer(t)
	s.Auth = &authStub{user: "john", groups: []string{"user"}}
	ctx := withServer(context.Background(), s)
	for name, m := range methods {
		args := make([]Value, len(m.params))
		for i, p := range m.params {
			args[i] = sampleValue(p.name, p.def)
		}
		_, err := s.call(ctx, name, args)
		if re, ok := err.(*RemoteError); ok && re.Code == faultNoMethod {
			t.Errorf("%s: method not found", name)
		}
	}
}

func sampleValue(name string, def Value) Value {
	switch name {
	case "page", "id", "media", "query", "user", "ns", "namespace":
		return String("wiki:syntax")
	case "text", "base64":
		return String("test")
	case "pages", "usernames", "groups":
		return Array(String("wiki:syntax"))
	case "set", "opts", "options", "params", "userStruct":
		return Struct()
	case "file":
		return String("dGVzdA==")
	default:
		return def
	}
}

func TestLoginLogoffWhoAmI(t *testing.T) {
	s := testServer(t)
	s.Auth = &authStub{user: "john", groups: []string{"user"}}
	ctx := withServer(context.Background(), s)
	for _, name := range []string{"core.login", "dokuwiki.login", "core.logoff", "dokuwiki.logoff"} {
		v, err := s.call(ctx, name, []Value{String("john"), String("secret")})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if v.Kind() != "int" && v.Kind() != "bool" {
			t.Errorf("%s: kind = %s, want int/bool", name, v.Kind())
		}
	}
	v, err := s.call(ctx, "core.whoAmI", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind() != "struct" {
		t.Fatalf("whoAmI kind = %s", v.Kind())
	}
	login, _ := v.Get("login")
	if login.phpString() != "john" {
		t.Errorf("login = %q, want john", login.phpString())
	}
}

func TestACLCheckOtherUserDenied(t *testing.T) {
	s := testServer(t)
	s.Auth = &authStub{user: "john", groups: []string{"user"}}
	s.Config.UseACL = true
	ctx := withServer(context.Background(), s)
	_, err := s.call(ctx, "core.aclCheck", []Value{
		String("wiki:syntax"), String("other"), Array(String("user")),
	})
	ae, ok := err.(*AccessDeniedError)
	if !ok || ae.Code != 114 || ae.Message != "Only admins are allowed to check ACL for other users" {
		t.Fatalf("error = %#v", err)
	}
}

func TestACLCheckAdminOtherUser(t *testing.T) {
	s := testServer(t)
	s.Auth = &authStub{user: "admin", groups: []string{"admin"}, admin: true}
	s.Config.IsAdmin = true
	ctx := withServer(context.Background(), s)
	v, err := s.call(ctx, "core.aclCheck", []Value{
		String("wiki:syntax"), String("other"), Array(String("user")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.phpInt() != 8 {
		t.Errorf("permission = %d, want 8", v.phpInt())
	}
}

func TestIsMemberAll(t *testing.T) {
	for _, tc := range []struct {
		rule string
		want bool
	}{
		{"@ALL", true},
		{"@user,admin", true},
		{"john", true},
		{"other", false},
		{" @USER ", true},
	} {
		if got := authIsMember(tc.rule, "john", []string{"user"}); got != tc.want {
			t.Errorf("authIsMember(%q) = %v, want %v", tc.rule, got, tc.want)
		}
	}
}

func TestPageHTMLWithoutRendererFaults(t *testing.T) {
	s := testServer(t)
	s.Renderer = nil
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php",
		strings.NewReader(xmlRequest(t, "wiki.getPageHTML", String("wiki:syntax"))))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "-32603") {
		t.Errorf("expected -32603 fault, got %s", rec.Body.String())
	}
}

func TestGetPageHTMLWithRealRenderer(t *testing.T) {
	s := testServer(t)
	// The golden page_html fixture is the real PHP rendering of a page with
	// one heading; a static renderer that emits it verifies the wire format.
	s.Renderer = staticRenderer(fixtureBody(t, "page_html"))
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php",
		strings.NewReader(xmlRequest(t, "wiki.getPageHTML", String("wiki:syntax"))))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if got, want := rec.Body.String(), fixture(t, "page_html"); got != want {
		t.Errorf("getPageHTML mismatch\n got: %q\nwant: %q", got, want)
	}
}

func TestRevPassedThrough(t *testing.T) {
	s := testServer(t)
	m := newMemStore()
	_ = m.WritePage(context.Background(), "wiki:syntax", "current text", wiki.PageEdit{Timestamp: 100})
	_ = m.WritePage(context.Background(), "wiki:syntax", "older text", wiki.PageEdit{Timestamp: 50})
	// Seed an explicit revision via ListRevisions-compatible data.
	m.revs["wiki:syntax"] = []wiki.Revision{{Rev: 50, Text: "older text"}}
	s.Store = m
	v, err := s.call(withServer(context.Background(), s), "core.getPage",
		[]Value{String("wiki:syntax"), Int(50)})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.phpString(); got != "older text" {
		t.Errorf("rev 50 text = %q, want older text", got)
	}
}

func TestSaveMediaAndDeleteMedia(t *testing.T) {
	s := testServer(t)
	ctx := withServer(context.Background(), s)
	// Use a minimal valid PNG: PHP rejects image content that does not match
	// the extension (media_contentcheck()).
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0, 1, 2, 3}
	_, err := s.call(ctx, "core.saveMedia", []Value{
		String("test.png"), String(base64.StdEncoding.EncodeToString(png)), Bool(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantB64 := base64.StdEncoding.EncodeToString(png)
	v, err := s.call(ctx, "core.getMedia", []Value{String("test.png")})
	if err != nil || v.phpString() != wantB64 {
		t.Fatalf("getMedia = %q, %v", v.phpString(), err)
	}
	info, err := s.call(ctx, "core.getMediaInfo", []Value{
		String("test.png"), Int(0), Bool(false), Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum(png)
	hash, _ := info.Get("hash")
	if hash.phpString() != hex.EncodeToString(sum[:]) {
		t.Errorf("hash = %q", hash.phpString())
	}
}

func TestFloatFormatting(t *testing.T) {
	if got := doubleString(0.000001); got != "1.0E-6" {
		t.Errorf("doubleString = %q, want 1.0E-6", got)
	}
	if got := doubleString(1e20); got != "1.0E+20" {
		t.Errorf("doubleString = %q, want 1.0E+20", got)
	}
}

func TestJSONEscaping(t *testing.T) {
	v := Struct(Member{"url", String("a/b > c & d")})
	b, _ := phpJSONEncode(v)
	if string(b) != `{"url":"a\/b > c & d"}` {
		t.Errorf("JSON = %s", b)
	}
}

// TestRealRendererNoPlaceholder wires the parser-backed wiki.Renderer into
// the API and verifies getPageHTML returns real XHTML (no placeholder).
func TestRealRendererNoPlaceholder(t *testing.T) {
	dataDir := refDataDir(t)
	store, err := storage.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(parser.Config{
		BaseURL: "/", SiteURL: "http://localhost/", MediaSalt: "test",
		Interwiki:       parser.DefaultConfig().Interwiki,
		Acronyms:        parser.DefaultConfig().Acronyms,
		MaxSectionLevel: 3, RelNofollow: true,
	})
	s := &Server{
		Config: DefaultConfig(), Store: store,
		Renderer: &adapters.ParserRenderer{Parser: p},
	}
	s.Config.RemoteUser = ""
	v, err := s.call(withServer(context.Background(), s), "core.getPageHTML",
		[]Value{String("wiki:syntax")})
	if err != nil {
		t.Fatal(err)
	}
	html := v.phpString()
	if strings.Contains(html, "godoku: renderer not configured") {
		t.Fatal("placeholder HTML returned")
	}
	if !strings.Contains(html, `<h1 class="sectionedit1" id="formatting_syntax">`) {
		t.Errorf("missing section edit heading in %.300q", html)
	}
}

// TestUserManagementMethods exercises createUser/deleteUsers and login/logoff
// through the real auth backend backed by a temporary users.auth.php file.
func TestUserManagementMethods(t *testing.T) {
	dir := t.TempDir()
	userFile := filepath.Join(dir, "users.auth.php")
	header := "# users.auth.php\n# <?php exit()?>\n"
	if err := os.WriteFile(userFile, []byte(header), 0644); err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(auth.Config{
		UseACL: true, UsersFile: userFile, DefaultGroup: "user",
		Passcrypt: "bcrypt", Superuser: "admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	s := testServer(t)
	s.Auth = a
	s.Config.UseACL = true
	s.Config.Superuser = "admin"
	ctx := withServer(context.Background(), s)
	ctx = withRequest(ctx, "admin", true)

	userStruct := Struct(
		Member{"user", String("apiuser")},
		Member{"password", String("apipass")},
		Member{"name", String("API User")},
		Member{"mail", String("api@example.com")},
	)
	v, err := s.call(ctx, "dokuwiki.createUser", []Value{userStruct})
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind() != "bool" || !v.Bool() {
		t.Fatalf("createUser = %v", v)
	}
	// Non-admin cannot create users.
	anonCtx := withServer(context.Background(), s)
	anonCtx = withRequest(anonCtx, "nobody", true)
	_, err = s.call(anonCtx, "dokuwiki.createUser", []Value{userStruct})
	ae, ok := err.(*AccessDeniedError)
	if !ok || ae.Code != 114 {
		t.Fatalf("non-admin createUser error = %#v", err)
	}
	// Login with the created account.
	v, err = s.call(ctx, "core.login", []Value{String("apiuser"), String("apipass")})
	if err != nil {
		t.Fatal(err)
	}
	if v.phpInt() != 1 {
		t.Fatalf("login = %d, want 1", v.phpInt())
	}
	v, err = s.call(ctx, "core.login", []Value{String("apiuser"), String("wrong")})
	if err != nil || v.phpInt() != 0 {
		t.Fatalf("bad login = %v, %v", v, err)
	}
	// Delete the user.
	v, err = s.call(ctx, "dokuwiki.deleteUsers", []Value{Array(String("apiuser"))})
	if err != nil {
		t.Fatal(err)
	}
	if !v.Bool() {
		t.Fatal("deleteUsers = false, want true")
	}
	v, err = s.call(ctx, "core.login", []Value{String("apiuser"), String("apipass")})
	if err != nil || v.phpInt() != 0 {
		t.Fatalf("login after delete = %v, %v", v, err)
	}
}
