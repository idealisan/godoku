package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPHeaders(t *testing.T) {
	s := testServer(t)
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php",
		strings.NewReader(xmlRequest(t, "wiki.getRPCVersionSupported")))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	for _, h := range []string{"Content-Type", "Content-Length", "Date", "Connection"} {
		if rec.Header().Get(h) == "" {
			t.Errorf("missing header %s", h)
		}
	}
	if rec.Header().Get("Connection") != "close" {
		t.Errorf("Connection = %q", rec.Header().Get("Connection"))
	}
}

func TestXMLRPCDisabledFault(t *testing.T) {
	s := testServer(t)
	s.Config.Remote = false
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php",
		strings.NewReader(xmlRequest(t, "wiki.getRPCVersionSupported")))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "-32605") {
		t.Errorf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestXMLRPCElementLimit(t *testing.T) {
	s := testServer(t)
	body := `<?xml version="1.0"?><methodCall><methodName>x</methodName>` + strings.Repeat("<x/>", 2*ixrElementLimit+1) + `</methodCall>`
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "-32700") {
		t.Errorf("element limit fault missing: %s", rec.Body.String())
	}
}

func TestPHPBoolTrim(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"0", false}, {" 0 ", false}, {"", false}, {"   ", false},
		{"1", true}, {" false ", true}, {"\t0\n", false},
	} {
		if got := String(tc.s).phpBool(); got != tc.want {
			t.Errorf("phpBool(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}

func TestCleanIDUnicode(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"Äpfel", "aepfel"},
		{"Straße", "strasse"},
		{"Foo;Bar/Baz", "foo:bar_baz"},
		{"  :Page:  ", "page"},
	} {
		if got := cleanID(tc.in); got != tc.want {
			t.Errorf("cleanID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSystemListMethodsMissing(t *testing.T) {
	s := testServer(t)
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php",
		strings.NewReader(xmlRequest(t, "system.listMethods")))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "-32601") {
		t.Errorf("system.listMethods should fault -32601, got %s", rec.Body.String())
	}
}
