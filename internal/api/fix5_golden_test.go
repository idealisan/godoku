package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/phpcompat"
	"github.com/idealisan/godoku/internal/storage"
)

// fix5GoldenCase mirrors a single entry of the PHP-generated golden files.
type fix5GoldenCase struct {
	Method string            `json:"method"`
	Args   []json.RawMessage `json:"args"`
	Value  json.RawMessage   `json:"value"`
}

func loadFix5Golden(t *testing.T, name string) []fix5GoldenCase {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var cases []fix5GoldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func compareFix5Golden(t *testing.T, s *Server, cases []fix5GoldenCase) {
	t.Helper()
	ctx := withServer(context.Background(), s)
	for _, tc := range cases {
		got, err := s.call(ctx, tc.Method, rawArgsToValues(t, tc.Args))
		if err != nil {
			t.Fatalf("%s %s: %v", tc.Method, mustJSON(tc.Args), err)
		}
		var wantStr string
		if err := json.Unmarshal(tc.Value, &wantStr); err != nil {
			t.Fatal(err)
		}
		gotJSON, _ := phpcompat.EncodeJSON(goldenValue(got).toInterface())
		var wantAny, gotAny any
		if err := json.Unmarshal([]byte(wantStr), &wantAny); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(gotJSON, &gotAny); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(wantAny, gotAny) {
			t.Errorf("%s %s: mismatch\n got: %s\nwant: %s", tc.Method, mustJSON(tc.Args), gotJSON, wantStr)
		}
	}
}

// TestPHPRecentChangesOrder compares recent-changes ordering against a real
// PHP capture with multiple pages and multiple timestamp filters.
func TestPHPRecentChangesOrder(t *testing.T) {
	dir := newFix5DataDir(t)
	pages := map[string]string{
		"wiki:welcome":     "Welcome\n",
		"x":                "xy\n",
		"wiki:simple":      "simple\n",
		"auditmeta:golden": "audit\n",
		"test:meta":        "meta\n",
		"test:golden":      "golden\n",
	}
	for id, text := range pages {
		path := filepath.Join(dir, "pages", filepath.FromSlash(strings.ReplaceAll(id, ":", "/"))+".txt")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	changes := []string{
		"1796396797\t127.0.0.1\tC\twiki:welcome\t\tcreated - external edit\t\t1705",
		"1796402130\t127.0.0.1\tC\tx\t\tcreated\t\t1",
		"1796402385\t127.0.0.1\tE\tx\t\t\t\t1",
		"1796434049\t0.0.0.0\tC\twiki:simple\t\tcreated - external edit\t\t78",
		"1796434067\t0.0.0.0\tC\twiki:simple\t\tcreated - external edit\t\t78",
		"1796434139\t0.0.0.0\tC\ttest:golden\t\tcreated - external edit\t\t15",
		"1796434140\t0.0.0.0\tE\ttest:golden\t\ta small edit\t\t1",
		"1796435992\t0.0.0.0\tC\tauditmeta:golden\t\tcreated - external edit\t\t14",
		"1796435993\t0.0.0.0\tE\tauditmeta:golden\t\ta small edit\t\t1",
		"1796436851\t0.0.0.0\tC\ttest:meta\t\tcreated - external edit\t\t14",
		"1796436852\t0.0.0.0\tE\ttest:meta\t\ta small edit\t\t1",
		"1796437713\t0.0.0.0\tC\ttest:golden\t\tcreated - external edit\t\t14",
		"1796437714\t0.0.0.0\tE\ttest:golden\t\ta small edit\t\t1",
	}
	if err := os.WriteFile(filepath.Join(dir, "meta", "_dokuwiki.changes"), []byte(strings.Join(changes, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Remote = true
	cfg.RemoteUser = ""
	s := &Server{Config: cfg, Store: store}
	compareFix5Golden(t, s, loadFix5Golden(t, "php_recent_changes_order.json"))
}

// TestPHPListMediaDepth compares listMedia's depth semantics against a real
// PHP capture for a nested media tree (root.txt, a/one.txt, a/b/two.txt,
// a/b/c/three.txt).
func TestPHPListMediaDepth(t *testing.T) {
	dir := newFix5DataDir(t)
	files := map[string]string{
		"root.txt":        "root",
		"a/one.txt":       "one",
		"a/b/two.txt":     "two",
		"a/b/c/three.txt": "three",
	}
	for rel, text := range files {
		path := filepath.Join(dir, "media", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		// The PHP golden normalises mtimes to 1700000000.
		fixed := time.Unix(1700000000, 0)
		if err := os.Chtimes(path, fixed, fixed); err != nil {
			t.Fatal(err)
		}
	}
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Remote = true
	cfg.RemoteUser = ""
	s := &Server{Config: cfg, Store: store}
	compareFix5Golden(t, s, loadFix5Golden(t, "php_list_media_depth.json"))
}

func newFix5DataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"pages", "meta", "attic", "media", "media_meta", "media_attic", "cache", "tmp", "log", "index", "locks"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func newFix5Store(t *testing.T, dir string) *storage.Store {
	t.Helper()
	store, err := storage.NewStoreWithConfig(dir, storage.IDConfig{
		SepChar: ':',
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}
