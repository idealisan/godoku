package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

func jsonFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(b)
}

func doJSON(t *testing.T, s *Server, body string, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestJSONRPCGolden(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		body   string
		want   string
		status int
	}{
		{
			"v0_simplified",
			"/lib/exe/jsonrpc.php/wiki.getRPCVersionSupported",
			`{}`,
			"json_v0_version",
			http.StatusOK,
		},
		{
			"v1_version",
			"/lib/exe/jsonrpc.php",
			`{"method":"wiki.getRPCVersionSupported","id":1}`,
			"json_v1_version",
			http.StatusOK,
		},
		{
			"v2_version",
			"/lib/exe/jsonrpc.php",
			`{"jsonrpc":"2.0","method":"wiki.getRPCVersionSupported","id":7}`,
			"json_v2_version",
			http.StatusOK,
		},
		{
			"v2_getpage",
			"/lib/exe/jsonrpc.php",
			`{"jsonrpc":"2.0","method":"wiki.getPage","params":["wiki:syntax"],"id":3}`,
			"json_v2_getpage",
			http.StatusOK,
		},
		{
			"v2_error",
			"/lib/exe/jsonrpc.php",
			`{"jsonrpc":"2.0","method":"wiki.doesNotExist","id":9}`,
			"json_v2_error",
			http.StatusBadRequest,
		},
		{
			"v1_error",
			"/lib/exe/jsonrpc.php",
			`{"method":"wiki.doesNotExist","id":9}`,
			"json_v1_error",
			http.StatusBadRequest,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t)
			// The v2 getpage fixture was generated from PHP with a stub page
			// containing "page text"; match that here.
			if tc.name == "v2_getpage" {
				s.Store = newMemStore()
				_ = s.Store.WritePage(t.Context(), wiki.PageID("wiki:syntax"), "page text", wiki.PageEdit{})
			}
			rec := doJSON(t, s, tc.body, tc.path)
			if rec.Code != tc.status {
				t.Errorf("status = %d, want %d", rec.Code, tc.status)
			}
			if got, want := rec.Body.String(), jsonFixture(t, tc.want); got != want {
				t.Errorf("JSON-RPC %s mismatch\n got: %q\nwant: %q", tc.name, got, want)
			}
		})
	}
}
