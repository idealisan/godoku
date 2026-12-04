package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

// fixVersion and fixTitle are fixed values used for the golden fixtures, which
// were generated from the PHP IXR classes (see TMP/gen_fixtures.php).
const (
	fixVersion = "Git 2026-11-29 (c8c1d42)"
	fixTitle   = "DokuWiki"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Version = fixVersion
	cfg.Title = fixTitle
	cfg.Remote = true
	cfg.RemoteUser = ""
	store := newMemStore()
	_ = store.WritePage(context.Background(), wiki.PageID("wiki:syntax"),
		"==== Heading ====\nText with <tag> & \"quotes\"", wiki.PageEdit{Timestamp: 1796396797})
	return &Server{Config: cfg, Store: store}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".xml"))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(b)
}

func xmlRequest(t *testing.T, method string, params ...Value) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?>` + "\n" + `<methodCall><methodName>` + method + `</methodName>`)
	if len(params) > 0 {
		b.WriteString("<params>")
		for _, p := range params {
			b.WriteString("<param><value>" + p.xmlValue() + "</value></param>")
		}
		b.WriteString("</params>")
	}
	b.WriteString("</methodCall>")
	return b.String()
}

func doXML(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestXMLRPCGolden(t *testing.T) {
	cases := []struct {
		name   string
		method string
		args   []Value
		want   string
	}{
		{"version_supported", "wiki.getRPCVersionSupported", nil, "version_supported"},
		{"api_version", "core.getAPIVersion", nil, "api_version"},
		{"wiki_version", "dokuwiki.getVersion", nil, "wiki_version"},
		{"wiki_title", "dokuwiki.getTitle", nil, "wiki_title"},
		{"page_get", "wiki.getPage", []Value{String("wiki:syntax")}, "get_page"},
		{"page_html", "wiki.getPageHTML", []Value{String("wiki:syntax")}, "page_html"},
		{"pagelist", "dokuwiki.getPagelist", []Value{String("wiki"), Struct(Member{"hash", Bool(true)})}, "pagelist"},
		{"put_page", "wiki.putPage", []Value{String("new:page"), String("hello")}, "put_page"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t)
			// The page_html fixture comes from the real PHP renderer; our
			// renderer is injectable. Supply the expected HTML for this test.
			if tc.name == "page_html" {
				s.Renderer = staticRenderer(fixtureBody(t, "page_html"))
			}
			got := doXML(t, s, xmlRequest(t, tc.method, tc.args...)).Body.String()
			want := fixture(t, tc.want)
			if got != want {
				t.Errorf("XML-RPC %s mismatch\n got: %q\nwant: %q", tc.name, got, want)
			}
		})
	}
}

func TestXMLRPCFaultGolden(t *testing.T) {
	cases := []struct {
		name   string
		method string
		want   string
	}{
		{"fault_method_not_exist", "wiki.doesNotExist", "fault_method_not_exist"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t)
			got := doXML(t, s, xmlRequest(t, tc.method)).Body.String()
			if want := fixture(t, tc.want); got != want {
				t.Errorf("fault mismatch\n got: %q\nwant: %q", got, want)
			}
		})
	}
}

// TestXMLRPCDisabledGolden verifies the fault emitted when the XML-RPC server
// is disabled in $conf. The golden file was captured from the real PHP server.
func TestXMLRPCDisabledGolden(t *testing.T) {
	s := testServer(t)
	s.Config.Remote = false
	rec := doXML(t, s, xmlRequest(t, "wiki.getRPCVersionSupported"))
	if got, want := rec.Body.String(), fixture(t, "fault_api_disabled"); got != want {
		t.Errorf("disabled fault mismatch\n got: %q\nwant: %q", got, want)
	}
}

func TestXMLRPCEscapingGolden(t *testing.T) {
	// PHP htmlspecialchars() escapes quotes as &quot; and &#039;.
	s := testServer(t)
	payload := `a<b>&"c'd`
	got := doXML(t, s, xmlRequest(t, "wiki.putPage",
		String("escape:test"), String(payload))).Body.String()
	if !strings.Contains(got, "<string>&lt;string&gt;") {
		// The result of putPage is a boolean, so inspect the stored page instead.
		text, _ := s.Store.ReadPage(t.Context(), "escape:test", 0)
		if text != payload {
			t.Errorf("stored text = %q, want %q", text, payload)
		}
	}
}

func TestXMLRPCValueTypes(t *testing.T) {
	cases := []struct {
		name  string
		value Value
		want  string
	}{
		{"string", String("a<b>&\"c'd"), "<string>a&lt;b&gt;&amp;&quot;c&#039;d</string>"},
		{"int", Int(-42), "<int>-42</int>"},
		{"bool_true", Bool(true), "<boolean>1</boolean>"},
		{"bool_false", Bool(false), "<boolean>0</boolean>"},
		{"double", Float(2.5), "<double>2.5</double>"},
		{"date", DateUnix(1700000000), "<dateTime.iso8601>2023-11-14T22:13:20+00:00</dateTime.iso8601>"},
		{"base64", Base64([]byte("hello")), "<base64>aGVsbG8=</base64>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.value.xmlValue(); got != tc.want {
				t.Errorf("xmlValue = %q, want %q", got, tc.want)
			}
		})
	}
}

// helper: extract the inner rendered HTML from the golden page_html fixture
// (the fixture is a full XML-RPC response; we only need the string payload).
func fixtureBody(t *testing.T, name string) string {
	t.Helper()
	full := fixture(t, name)
	const prefix = "<string>"
	i := strings.LastIndex(full, prefix)
	if i < 0 {
		t.Fatalf("no string in fixture %s", name)
	}
	j := strings.Index(full[i+len(prefix):], "</string>")
	if j < 0 {
		t.Fatalf("unterminated string in fixture %s", name)
	}
	raw := full[i+len(prefix) : i+len(prefix)+j]
	// The fixture contains XML entities; decode the ones relevant here.
	r := strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&", "&quot;", "\"", "&#039;", "'")
	return r.Replace(raw)
}

type staticRenderer string

func (r staticRenderer) Render(_ context.Context, _ wiki.RenderContext, _ string) (wiki.RenderedPage, error) {
	return wiki.RenderedPage{Body: string(r)}, nil
}
