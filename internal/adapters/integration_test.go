package adapters

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/api"
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/web"
)

// dataDirFromReference locates the PHP reference data dir used by the
// integration tests. It is optional: tests skip when it is unavailable.
func dataDirFromReference(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("GODOKU_REF_DATA")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), "Developer", "dokuwiki-reference", "data")
	}
	if _, err := os.Stat(filepath.Join(dir, "pages", "wiki", "welcome.txt")); err != nil {
		t.Skipf("reference data dir not available at %s: %v", dir, err)
	}
	return dir
}

func TestStackServesWelcomePage(t *testing.T) {
	dataDir := dataDirFromReference(t)
	store, err := storage.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(parser.Config{
		BaseURL:         "/",
		SiteURL:         "http://localhost:8080/",
		MediaSalt:       "test",
		Interwiki:       parser.DefaultConfig().Interwiki,
		Acronyms:        parser.DefaultConfig().Acronyms,
		MaxSectionLevel: 3,
		RelNofollow:     true,
	})
	renderer := &ParserRenderer{Parser: p, WithTOC: true}
	h, err := web.NewHandler(web.Config{
		Store:     &WebStore{Store: store, DataDir: dataDir},
		Renderer:  renderer,
		BasePath:  "/",
		Title:     "DokuWiki",
		StartPage: "wiki:welcome",
		Now:       func() time.Time { return time.Unix(1796396797, 0).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/doku.php?id=wiki:welcome", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<!DOCTYPE html>",
		"Welcome to your new DokuWiki",
		"id=\"welcome_to_your_new_dokuwiki\"",
		"<!-- TOC START -->",
		"<!-- TOC END -->",
		"<div class=\"page group\">",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page HTML missing %q", want)
		}
	}
}

func TestAPIGetPageWithStorage(t *testing.T) {
	dataDir := dataDirFromReference(t)
	store, err := storage.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	apiConfig := api.DefaultConfig()
	apiConfig.RemoteUser = "" // enable the API
	srv := &api.Server{Config: apiConfig, Store: store}

	requestXML := `<?xml version="1.0"?><methodCall><methodName>wiki.getPage</methodName><params><param><value><string>wiki:welcome</string></value></param></params></methodCall>`
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php", strings.NewReader(requestXML))
	req.Header.Set("Content-Type", "text/xml")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Welcome to your new DokuWiki") {
		t.Errorf("unexpected XML-RPC response: %.500q", rec.Body.String())
	}
}
