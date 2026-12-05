package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/wiki"
)

func TestWiringXMLRPCRejectsNonPOST(t *testing.T) {
	s := testServer(t)
	req := httptest.NewRequest(http.MethodGet, "/lib/exe/xmlrpc.php", nil)
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<int>1</int>") ||
		!strings.Contains(rec.Body.String(), "XML-RPC server accepts POST requests only.") {
		t.Fatalf("fault body = %s", rec.Body.String())
	}
}

func TestWiringRPCDateHeaderUsesPHPFormat(t *testing.T) {
	old := timeNow
	timeNow = func() time.Time { return time.Date(2026, 12, 5, 12, 34, 56, 0, time.UTC) }
	defer func() { timeNow = old }()
	s := testServer(t)
	rec := doXML(t, s, xmlRequest(t, "wiki.getRPCVersionSupported"))
	if got, want := rec.Header().Get("Date"), "Sat, 05 Dec 2026 12:34:56 +0000"; got != want {
		t.Errorf("Date = %q, want %q", got, want)
	}
}

func TestWiringJSONRPCNumericVersionEcho(t *testing.T) {
	s := testServer(t)
	body := `{"method":"wiki.getRPCVersionSupported","version":1.1,"jsonrpc":2.0,"id":2}`
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/jsonrpc.php", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"version":1.1`) {
		t.Errorf("numeric version was not echoed: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"jsonrpc":2`) {
		t.Errorf("numeric jsonrpc was not echoed: %s", rec.Body.String())
	}
}

func TestWiringJSONRPCSimplifiedArrayArgs(t *testing.T) {
	s := testServer(t)
	_ = s.Store.WritePage(context.Background(), wiki.PageID("wiki:syntax"), "page text", wiki.PageEdit{})
	body := `["wiki:syntax"]`
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/jsonrpc.php/wiki.getPage", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"result":"page text"`) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestWiringACLCheckUsesTargetUser(t *testing.T) {
	dir := t.TempDir()
	aclFile := filepath.Join(dir, "acl.auth.php")
	if err := os.WriteFile(aclFile, []byte("* @ALL 0\nwiki:syntax @restricted 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(auth.Config{
		UseACL:        true,
		Superuser:     "admin",
		CaseSensitive: true,
		ACLFile:       aclFile,
		Users: map[string]auth.UserInfo{
			"admin": {Name: "Admin", Groups: []string{"admin"}},
			"bob":   {Name: "Bob", Groups: []string{"restricted"}},
		},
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
	ctx = auth.WithPrincipal(ctx, wiki.Principal{User: "admin", Groups: []string{"admin"}})
	v, err := s.call(ctx, "core.aclCheck", []Value{String("wiki:syntax"), String("bob")})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.phpInt(); got != 1 {
		t.Errorf("bob's ACL for wiki:syntax = %d, want 1 (target groups), not the caller's admin 255", got)
	}
}

func TestWiringPluginMethodsGate(t *testing.T) {
	s := testServer(t)
	ctx := withServer(context.Background(), s)
	_, err := s.call(ctx, "plugin.acl.listAcls", nil)
	ae, ok := err.(*AccessDeniedError)
	if !ok || ae.Code != 114 {
		t.Fatalf("non-admin plugin call error = %#v, want code 114", err)
	}
	_, err = s.call(ctx, "plugin.doesNotExist", nil)
	if re, ok := err.(*RemoteError); !ok || re.Code != faultNoMethod {
		t.Fatalf("unknown plugin error = %#v, want -32601", err)
	}
	for _, name := range []string{
		"plugin.acl.listAcls", "plugin.acl.addAcl", "plugin.acl.delAcl",
		"plugin.usermanager.createUser", "plugin.usermanager.deleteUser",
		"plugin.extension.list", "plugin.extension.search", "plugin.extension.enable",
		"plugin.extension.disable", "plugin.extension.install", "plugin.extension.uninstall",
	} {
		if _, ok := lookupMethod(name); !ok {
			t.Errorf("plugin method %s is not dispatchable", name)
		}
	}
	// As admin the ACL plugin returns the parsed ACL file rather than a fault.
	aclFile := filepath.Join(t.TempDir(), "acl.auth.php")
	if err := os.WriteFile(aclFile, []byte("* @ALL 1\nwiki:syntax john 8\n"), 0644); err != nil {
		t.Fatal(err)
	}
	s.Config.ACLFile = aclFile
	s.Config.IsAdmin = true
	v, err := s.call(ctx, "plugin.acl.listAcls", nil)
	if err != nil {
		t.Fatal(err)
	}
	foundScope, foundUser := false, false
	for _, m := range v.Members() {
		if m.Name == "wiki:syntax" {
			foundScope = true
			for _, inner := range m.Value.Members() {
				if inner.Name == "john" {
					foundUser = true
				}
			}
		}
	}
	if !foundScope || !foundUser {
		t.Errorf("listAcls = %v, want the parsed ACL struct", v.Members())
	}
}

func TestWiringBacklinksWithoutIndexedMarkers(t *testing.T) {
	s := testServer(t)
	ctx := context.Background()
	_ = s.Store.WritePage(ctx, wiki.PageID("wiki:target"), "target", wiki.PageEdit{})
	_ = s.Store.WritePage(ctx, wiki.PageID("wiki:source"), "[[wiki:target|link]]", wiki.PageEdit{})
	v, err := s.call(withServer(ctx, s), "wiki.getBackLinks", []Value{String("wiki:target")})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range v.List() {
		if item.phpString() == "wiki:source" {
			found = true
		}
	}
	if !found {
		t.Errorf("backlinks = %v, want wiki:source (no .indexed marker required)", v.List())
	}
}
