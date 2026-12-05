package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// TestMediaRevisionGolden verifies getMedia/getMediaInfo against the media
// revision values captured from PHP. The generated data dir is used when
// available; otherwise the same assertions run against an in-memory store.
func TestMediaRevision(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	base := filepath.Dir(thisFile)
	goldenPath := filepath.Join(base, "testdata", "media_rev_golden.json")
	dir := tempGoldenData(t)
	data, gerr := os.ReadFile(goldenPath)
	if gerr != nil {
		t.Fatalf("committed media revision golden missing: %v", gerr)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "media_attic", "wiki", "test-upload.*.png"))
	if len(matches) == 0 {
		t.Fatal("committed media attic golden data missing")
	}
	var golden struct {
		Info        map[string]any `json:"info"`
		OldInfo     map[string]any `json:"old_info"`
		OldRevision int64          `json:"old_revision"`
		OldBase64   string         `json:"old_base64"`
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.RemoteUser = ""
	s := &Server{Config: cfg, Store: store}
	ctx := withServer(context.Background(), s)
	old, err := s.call(ctx, "core.getMedia", []Value{
		String("wiki:test-upload.png"), Int(golden.OldRevision),
	})
	if err != nil {
		t.Fatal(err)
	}
	if old.phpString() != golden.OldBase64 {
		t.Errorf("old media content mismatch: got %d bytes, want %d", len(old.phpString()), len(golden.OldBase64))
	}
	info, err := s.call(ctx, "core.getMediaInfo", []Value{
		String("wiki:test-upload.png"), Int(golden.OldRevision), Bool(false), Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	gotRev, _ := info.Get("revision")
	size, _ := info.Get("size")
	if gotRev.phpInt() != golden.OldRevision {
		t.Errorf("revision = %d, want %d", gotRev.phpInt(), golden.OldRevision)
	}
	if wantSize, ok := golden.OldInfo["size"].(float64); ok && size.phpInt() != int64(wantSize) {
		t.Errorf("size = %d, want %v", size.phpInt(), wantSize)
	}
	hash, _ := info.Get("hash")
	if hash.phpString() == "" {
		t.Error("hash is empty for revision")
	}
}

func TestMediaUploadRules(t *testing.T) {
	s := testServer(t)
	ctx := withServer(context.Background(), s)
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 1, 2, 3}
	enc := base64.StdEncoding.EncodeToString(png)
	cases := []struct {
		name, id, data string
		code           int
	}{
		{"forbidden extension", "wiki:evil.exe", enc, 236},
		{"invalid image content", "wiki:bad.png", base64.StdEncoding.EncodeToString([]byte("not png")), 236},
		{"empty file", "wiki:empty.png", "", 235},
		{"invalid base64", "wiki:bad.png", "!!!", 234},
		{"xss payload", "wiki:xss.svg", base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>")), 236},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.call(ctx, "core.saveMedia", []Value{String(tc.id), String(tc.data), Bool(false)})
			if err == nil {
				t.Fatalf("expected error %d", tc.code)
			}
			if re, ok := err.(*RemoteError); !ok || re.Code != tc.code {
				t.Errorf("error = %v, want code %d", err, tc.code)
			}
		})
	}
	if _, err := s.call(ctx, "core.saveMedia", []Value{String("wiki:ok.png"), String(enc), Bool(false)}); err != nil {
		t.Fatalf("valid PNG rejected: %v", err)
	}
	if _, err := s.call(ctx, "core.saveMedia", []Value{String("wiki:ok.png"), String(enc), Bool(false)}); err == nil {
		t.Error("overwrite without flag should fail like PHP")
	}
}

func TestCrossRequestLocks(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := storage.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WritePage(ctx, "locked:page", "text", wiki.PageEdit{}); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.RemoteUser = ""
	s := &Server{Config: cfg, Store: store}
	callCtx := withServer(ctx, s)
	locked, err := s.call(callCtx, "core.lockPages", []Value{Array(String("locked:page"))})
	if err != nil {
		t.Fatal(err)
	}
	if len(locked.List()) != 1 {
		t.Fatalf("locked = %v", locked.List())
	}
	// A second lock attempt must skip the already locked page.
	again, err := s.call(callCtx, "core.lockPages", []Value{Array(String("locked:page"))})
	if err != nil || len(again.List()) != 0 {
		t.Errorf("second lock = %v, %v", again.List(), err)
	}
	unlocked, err := s.call(callCtx, "core.unlockPages", []Value{Array(String("locked:page"))})
	if err != nil || len(unlocked.List()) != 1 {
		t.Errorf("unlock = %v, %v", unlocked.List(), err)
	}
	if is, _ := store.IsLocked(ctx, "locked:page"); is {
		t.Error("page still locked after unlockPages")
	}
}

func TestTimeMethodsUseInjectableClock(t *testing.T) {
	s := testServer(t)
	ctx := withServer(context.Background(), s)
	old := timeNow
	timeNow = func() time.Time { return time.Unix(1700000000, 0) }
	defer func() { timeNow = old }()
	for _, method := range []string{"core.getWikiTime", "dokuwiki.getTime"} {
		v, err := s.call(ctx, method, nil)
		if err != nil {
			t.Fatal(err)
		}
		if v.phpInt() != 1700000000 {
			t.Errorf("%s = %d", method, v.phpInt())
		}
	}
}

func TestUserManagementAdmin(t *testing.T) {
	s := testServer(t)
	s.Config.IsAdmin = true
	a := &authStub{user: "admin", admin: true}
	s.Auth = a
	ctx := withServer(context.Background(), s)
	v, err := s.call(ctx, "dokuwiki.createUser", []Value{Struct(
		Member{"user", String("alice")},
		Member{"password", String("secret")},
		Member{"name", String("Alice")},
		Member{"mail", String("alice@example.com")},
		Member{"groups", Array(String("user"))},
	)})
	if err != nil || !v.phpBool() {
		t.Fatalf("createUser = %v, %v", v, err)
	}
	v, err = s.call(ctx, "dokuwiki.deleteUsers", []Value{Array(String("alice"))})
	if err != nil || !v.phpBool() {
		t.Fatalf("deleteUsers = %v, %v", v, err)
	}
	// Non-admins still get PHP's error 114.
	s.Config.IsAdmin = false
	s.Auth = &authStub{user: "john"}
	_, err = s.call(ctx, "dokuwiki.createUser", []Value{Struct()})
	if re, ok := err.(*AccessDeniedError); !ok || re.Code != 114 {
		t.Errorf("non-admin createUser error = %v", err)
	}
}

// TestJSONRPCArrayStructIsPositional verifies the PHP semantics confirmed
// against the reference server: only an object `params` is treated as a named
// argument set by ApiCall::__invoke(); an array containing one struct is one
// positional struct argument.
func TestJSONRPCArrayStructIsPositional(t *testing.T) {
	s := testServer(t)
	s.Config.IsAdmin = true
	s.Auth = &authStub{user: "admin", admin: true}
	payload := `{"jsonrpc":"2.0","method":"dokuwiki.createUser","params":[` +
		`{"user":"x","password":"pw","name":"X","mail":"x@example.com","groups":["user"]}],"id":1}`
	rec := doJSON(t, s, payload, "/lib/exe/jsonrpc.php")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"result":true`) {
		t.Fatalf("array struct params: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Object params still work as PHP's named-argument shortcut.
	payload = `{"jsonrpc":"2.0","method":"dokuwiki.createUser","params":{"userStruct":` +
		`{"user":"y","password":"pw","name":"Y","mail":"y@example.com","groups":["user"]}},"id":2}`
	rec = doJSON(t, s, payload, "/lib/exe/jsonrpc.php")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"result":true`) {
		t.Fatalf("object params: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// An array containing a wrapper struct is NOT named; the handler sees a
	// struct without a "user" key and returns PHP's createUser error 401.
	payload = `{"jsonrpc":"2.0","method":"dokuwiki.createUser","params":[` +
		`{"userStruct":{"user":"z","password":"pw","name":"Z","mail":"z@example.com","groups":["user"]}}],"id":3}`
	rec = doJSON(t, s, payload, "/lib/exe/jsonrpc.php")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":401`) {
		t.Fatalf("array wrapper params: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuthBackendUserRoundTrip(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "users.auth.php")
	if err := os.WriteFile(file, []byte("# users.auth.php\n# <?php exit()?>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(auth.Config{UseACL: true, UsersFile: file})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := a.CreateUser(ctx, "alice", "secret", "Alice", "alice@example.com", "user"); err != nil {
		t.Fatal(err)
	}
	ok, err := a.Login(ctx, "alice", "secret")
	if err != nil || !ok {
		t.Fatalf("Login = %v, %v", ok, err)
	}
	ok, err = a.Login(ctx, "alice", "wrong")
	if err != nil || ok {
		t.Fatalf("bad Login = %v, %v", ok, err)
	}
	deleted, err := a.DeleteUsers(ctx, []string{"alice"})
	if err != nil || len(deleted) != 1 {
		t.Fatalf("DeleteUsers = %v, %v", deleted, err)
	}
}
