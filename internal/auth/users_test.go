package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

func testUserFile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "users.auth.php")
	header := "# users.auth.php\n# <?php exit()?>\n# Don't modify the lines above\n#\n"
	if err := os.WriteFile(path, []byte(header), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestAuth(t *testing.T, path string) *Auth {
	t.Helper()
	a, err := New(Config{
		UseACL:       true,
		UsersFile:    path,
		DefaultGroup: "user",
		Passcrypt:    "bcrypt",
		RememberMe:   true,
		CookieSalt:   "test-salt",
		BasePath:     "/",
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCreateLoginDeleteRoundTrip(t *testing.T) {
	path := testUserFile(t)
	a := newTestAuth(t, path)
	ctx := context.Background()

	if err := a.CreateUser(ctx, "alice", "s3cr3t", "Alice", "alice@example.com", "admin,user"); err != nil {
		t.Fatal(err)
	}
	// Duplicate user must be rejected.
	if err := a.CreateUser(ctx, "alice", "other", "Alice", "alice@example.com", "user"); err != ErrUserExists {
		t.Fatalf("duplicate: got %v, want ErrUserExists", err)
	}
	// Login with the right and wrong password.
	ok, err := a.Login(ctx, "alice", "s3cr3t")
	if err != nil || !ok {
		t.Fatalf("Login good = %v, %v", ok, err)
	}
	ok, err = a.Login(ctx, "alice", "wrong")
	if err != nil || ok {
		t.Fatalf("Login bad = %v, %v", ok, err)
	}
	// Verify the file layout and escaping.
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	line := ""
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "alice:") {
			line = l
		}
	}
	if !strings.HasSuffix(line, ":Alice:alice@example.com:admin,user") {
		t.Fatalf("user line = %q", line)
	}
	if !strings.HasPrefix(line, "alice:$2y$12$") {
		t.Fatalf("bcrypt hash prefix = %q", line)
	}
	// Delete and confirm the user can no longer log in.
	deleted, err := a.DeleteUsers(ctx, []string{"alice", "nobody"})
	if err != nil || len(deleted) != 1 || deleted[0] != "alice" {
		t.Fatalf("DeleteUsers = %v, %v", deleted, err)
	}
	if ok, _ := a.Login(ctx, "alice", "s3cr3t"); ok {
		t.Fatal("login after delete succeeded")
	}
}

func TestCreateUserValidation(t *testing.T) {
	a := newTestAuth(t, testUserFile(t))
	ctx := context.Background()
	cases := []struct {
		user, pass, name, mail, group string
		want                          error
	}{
		{"", "p", "Name", "a@b.com", "user", ErrInvalidUser},
		{"bob", "p", "", "a@b.com", "user", ErrInvalidName},
		{"bob", "p", "Bob", "not-an-email", "user", ErrInvalidMail},
	}
	for _, tc := range cases {
		if err := a.CreateUser(ctx, tc.user, tc.pass, tc.name, tc.mail, tc.group); err != tc.want {
			t.Errorf("CreateUser(%q,...) = %v, want %v", tc.user, err, tc.want)
		}
	}
}

func TestNoUserFileLoginReturnsFalse(t *testing.T) {
	a, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := a.Login(context.Background(), "alice", "secret"); err != nil || ok {
		t.Fatalf("Login without backend = %v, %v", ok, err)
	}
}

func TestCookieRoundTrip(t *testing.T) {
	secret := "cookie-secret"
	encrypted := authEncrypt([]byte("s3cr3t"), secret)
	decrypted := authDecrypt(encrypted, secret)
	if string(decrypted) != "s3cr3t" {
		t.Fatalf("authDecrypt = %q", decrypted)
	}
}

func TestLoginSetsCookie(t *testing.T) {
	path := testUserFile(t)
	a := newTestAuth(t, path)
	ctx := context.Background()
	if err := a.CreateUser(ctx, "bob", "pw", "Bob", "bob@example.com", "user"); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/lib/exe/xmlrpc.php", nil)
	ctx = WithHTTPContext(ctx, w, r)
	if ok, err := a.Login(ctx, "bob", "pw"); err != nil || !ok {
		t.Fatalf("Login = %v, %v", ok, err)
	}
	cookies := w.Result().Cookies()
	found := false
	for _, c := range cookies {
		if strings.HasPrefix(c.Name, "DW") && c.Value != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no auth cookie set: %v", cookies)
	}
	if err := a.Logoff(ctx); err != nil {
		t.Fatal(err)
	}
	cleared := false
	for _, h := range w.Header().Values("Set-Cookie") {
		if strings.HasPrefix(h, "DW") && (strings.Contains(h, "Max-Age=0") || strings.Contains(h, "Jan 1970")) {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("auth cookie not cleared: %v", w.Header().Values("Set-Cookie"))
	}
}

// TestPHPVerifiesGoHash writes a user with Go and asks the PHP reference to
// verify the stored hash. This is the strongest cross-language compatibility
// check for the CreateUser path.
func TestPHPVerifiesGoHash(t *testing.T) {
	ref := os.Getenv("GODOKU_PHP_REF")
	if ref == "" {
		ref = "/Users/songcheng/Developer/dokuwiki-reference"
	}
	if _, err := os.Stat(filepath.Join(ref, "inc", "PassHash.php")); err != nil {
		t.Skipf("PHP reference not available: %v", err)
	}
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php not installed")
	}

	path := testUserFile(t)
	a := newTestAuth(t, path)
	ctx := context.Background()
	if err := a.CreateUser(ctx, "phpuser", "cross-language", "PHP User", "php@example.com", "user"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hash := ""
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "phpuser:") {
			hash = strings.Split(line, ":")[1]
		}
	}
	if hash == "" {
		t.Fatal("no hash written")
	}

	script := `require ` + strconvQuote(filepath.Join(ref, "inc", "PassHash.php")) + `;
$p = new dokuwiki\PassHash();
exit($p->verify_hash("cross-language", ` + strconvQuote(hash) + `) ? 0 : 1);`
	if runtime.GOOS == "windows" {
		t.Skip("PHP probe not supported on Windows")
	}
	cmd := exec.Command("php", "-r", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("PHP verify_hash failed: %v, output: %s", err, out)
	}
}

// TestGoVerifiesPHPHash asks PHP to generate a hash and verifies it in Go.
func TestGoVerifiesPHPHash(t *testing.T) {
	ref := os.Getenv("GODOKU_PHP_REF")
	if ref == "" {
		ref = "/Users/songcheng/Developer/dokuwiki-reference"
	}
	if _, err := os.Stat(filepath.Join(ref, "inc", "PassHash.php")); err != nil {
		t.Skipf("PHP reference not available: %v", err)
	}
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php not installed")
	}
	script := `require ` + strconvQuote(filepath.Join(ref, "inc", "PassHash.php")) + `;
$p = new dokuwiki\PassHash();
echo $p->hash_bcrypt("php-generated");`
	out, err := exec.Command("php", "-r", script).Output()
	if err != nil {
		t.Fatalf("PHP hash generation failed: %v", err)
	}
	hash := strings.TrimSpace(string(out))
	if !verifyPassword("php-generated", hash) {
		t.Fatalf("Go could not verify PHP hash %q", hash)
	}
	if verifyPassword("wrong", hash) {
		t.Fatal("Go accepted wrong password")
	}
}

func strconvQuote(s string) string {
	return `'` + strings.ReplaceAll(s, `\`, `\\`) + `'`
}

var _ wiki.Auth = (*Auth)(nil)
