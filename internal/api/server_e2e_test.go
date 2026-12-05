package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/server"
	"github.com/idealisan/godoku/internal/site"
)

// TestServerEndToEnd wires the real server.NewServer (real storage, real auth,
// real renderer) and exercises the API through HTTP: admin gate, login and
// group propagation, with no test stubs in the request path.
func TestServerEndToEnd(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"pages", "meta", "attic", "index", "locks", "media", "media_attic", "media_meta", "cache", "tmp", "log"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	userFile := filepath.Join(dir, "..", "users.auth.php")
	if err := os.WriteFile(userFile, []byte("# users.auth.php\n# <?php exit()?>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := site.Default()
	cfg.DataDir = dir
	// site.Default() matches PHP's remote=0; the RPC test must opt in.
	cfg.Remote = true
	cfg.RemoteUser = ""
	cfg.UseACL = true
	cfg.Superuser = "admin"
	cfg.UsersFile = userFile
	cfg.Version = "test"
	srv, err := server.NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Auth.(interface {
		CreateUser(context.Context, string, string, string, string, string) error
	}).CreateUser(context.Background(), "admin", "secret", "Admin", "admin@example.com", "user"); err != nil {
		t.Fatal(err)
	}

	call := func(user, method string, params any) (map[string]any, int, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "method": method, "params": params, "id": 1,
		})
		req := httptest.NewRequest(http.MethodPost, "/lib/exe/jsonrpc.php", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("REMOTE_USER", user)
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, req)
		var resp map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return resp, rec.Code, rec.Body.String()
	}

	// Admin can create a user through the real server.
	userStruct := map[string]any{
		"user": "apiuser", "password": "pw", "name": "API User",
		"mail": "api@example.com", "groups": []string{"user", "editor"},
	}
	resp, status, raw := call("admin", "dokuwiki.createUser", map[string]any{"userStruct": userStruct})
	_ = status
	if result, ok := resp["result"].(bool); !ok || !result {
		t.Fatalf("createUser = %v (raw %s)", resp, raw)
	}

	// The created user's groups and profile reach whoAmI through the real
	// auth backend.
	body := `{"jsonrpc":"2.0","method":"core.whoAmI","id":2}`
	req := httptest.NewRequest(http.MethodPost, "/lib/exe/jsonrpc.php", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("REMOTE_USER", "apiuser")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	var who map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &who); err != nil {
		t.Fatal(err)
	}
	result, ok := who["result"].(map[string]any)
	if !ok {
		t.Fatalf("whoAmI response = %s", rec.Body.String())
	}
	if result["login"] != "apiuser" || result["name"] != "API User" || result["mail"] != "api@example.com" {
		t.Errorf("whoAmI = %v", result)
	}
	groups, _ := result["groups"].([]any)
	if len(groups) < 2 {
		t.Errorf("whoAmI groups = %v, want user,editor", groups)
	}
}

