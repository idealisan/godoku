package auth

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// PHP's auth_encrypt() output must be decryptable by Go.
func TestPHPEncryptedCookieDecryptsInGo(t *testing.T) {
	b, err := base64.StdEncoding.DecodeString("jEOsdIJRiDm+Ecvm9h4lwosEVTxME2ELBU6SSx0+wvQ=")
	if err != nil {
		t.Fatal(err)
	}
	if got := authDecrypt(b, "cookie-secret"); string(got) != "s3cr3t" {
		t.Fatalf("decrypted = %q, want s3cr3t", got)
	}
}

// Go's auth_encrypt() output must be decryptable by PHP's auth_decrypt().
func TestGoEncryptedCookieDecryptsInPHP(t *testing.T) {
	ref := os.Getenv("GODOKU_PHP_REF")
	if ref == "" {
		ref = "/Users/songcheng/Developer/dokuwiki-reference"
	}
	if _, err := os.Stat(filepath.Join(ref, "vendor", "autoload.php")); err != nil {
		t.Skipf("PHP vendor autoload not available: %v", err)
	}
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php not installed")
	}
	encrypted := authEncrypt([]byte("s3cr3t"), "cookie-secret")
	script := `require ` + strconvQuote(filepath.Join(ref, "vendor", "autoload.php")) + `;
$c = new phpseclib3\Crypt\AES('cbc');
$ct = base64_decode('` + base64.StdEncoding.EncodeToString(encrypted) + `');
$c->setPassword('cookie-secret', 'pbkdf2', 'sha1', 'phpseclib');
$c->setIV(substr($ct, 0, 16));
echo $c->decrypt(substr($ct, 16));`
	out, err := exec.Command("php", "-r", script).Output()
	if err != nil {
		t.Fatalf("PHP decrypt failed: %v, output: %s", err, out)
	}
	if strings.TrimSpace(string(out)) != "s3cr3t" {
		t.Fatalf("PHP decrypted = %q", out)
	}
}
