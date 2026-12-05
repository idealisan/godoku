package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/adapters"
	"github.com/idealisan/godoku/internal/api"
	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/wiki"
)

func testSiteConfig(t *testing.T) site.Config {
	t.Helper()
	cfg := site.Default()
	cfg.DataDir = t.TempDir()
	cfg.Remote = true
	cfg.RemoteUser = ""
	return cfg
}

func TestWiringJSONRPCPathInfoReachesAPI(t *testing.T) {
	srv, err := NewServer(testSiteConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/jsonrpc.php/core.getWikiTitle",
		strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"result":"DokuWiki"`) {
		t.Fatalf("PATH_INFO JSON-RPC: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWiringSaltIsSharedAcrossLayers(t *testing.T) {
	cfg := testSiteConfig(t)
	srv, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(cfg.DataDir, "meta", "_htcookiesalt2"))
	if err != nil {
		t.Fatal(err)
	}
	salt := strings.TrimSpace(string(b))
	if salt == "" {
		t.Fatal("empty _htcookiesalt2")
	}
	if srv.Site.SecuritySalt != salt {
		t.Errorf("site salt = %q, want %q", srv.Site.SecuritySalt, salt)
	}
	apiServer, ok := srv.API.(*api.Server)
	if !ok || apiServer.Config.MediaSalt != salt {
		t.Errorf("API media salt = %v, want %q", srv.API, salt)
	}
	renderer, ok := srv.Renderer.(*adapters.ParserRenderer)
	if !ok || renderer.Site.SecuritySalt != salt {
		t.Errorf("renderer site salt = %v, want %q", srv.Renderer, salt)
	}
	p := NewParser(srv.Site, "wiki:syntax")
	if got := p.Config().MediaSalt; got != salt {
		t.Errorf("parser media salt = %q, want %q", got, salt)
	}
}

func TestWiringDeaccentZeroIsExplicit(t *testing.T) {
	cfg := testSiteConfig(t)
	cfg.Deaccent = 0
	srv, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.WritePage(context.Background(), wiki.PageID("PÄGÖ"), "text", wiki.PageEdit{}); err != nil {
		t.Fatal(err)
	}
	found := ""
	var names []string
	_ = filepath.WalkDir(filepath.Join(cfg.DataDir, "pages"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		names = append(names, d.Name())
		// With fnencode=url, PHP keeps accents as percent-encoded UTF-8.
		if strings.Contains(d.Name(), "%C3%A4") {
			found = path
		}
		return nil
	})
	if found == "" {
		t.Errorf("deaccent=0 was ignored (would produce pago.txt): page files = %v", names)
	}
}
