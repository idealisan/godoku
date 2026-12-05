package web

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/adapters"
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/site"
	"github.com/idealisan/godoku/internal/storage"
)

// TestStrictPHPParity compares godoku's HTML against the real PHP DokuWiki
// byte-for-byte, with NO normalization: any difference in whitespace,
// ordering, escaping, seeds, classes or content fails the test.
//
// Each page uses a fresh PHP process (resetting PHP's static footnote counter)
// and a matching fresh godoku handler, with identical Host, salt, site URL
// and real clock. It is skipped unless both GODOKU_REF_ROOT and GODOKU_REF_DATA
// are set; CI must provide them so the test genuinely runs.
//
// wiki:syntax is excluded: it embeds a live RSS feed that PHP itself
// re-fetches on each request, producing different bytes across two requests.
func TestStrictPHPParity(t *testing.T) {
	root := os.Getenv("GODOKU_REF_ROOT")
	data := os.Getenv("GODOKU_REF_DATA")
	if root == "" && data == "" {
		t.Skip("strict parity requires GODOKU_REF_ROOT and GODOKU_REF_DATA")
	}
	if root == "" || data == "" {
		t.Fatal("GODOKU_REF_ROOT and GODOKU_REF_DATA must both be set")
	}
	if _, err := os.Stat(filepath.Join(data, "pages", "wiki", "welcome.txt")); err != nil {
		t.Fatalf("reference data dir invalid: %v", err)
	}
	php, err := exec.LookPath("php")
	if err != nil {
		t.Fatalf("php not found: %v", err)
	}

	for _, id := range []string{"wiki:welcome", "wiki:dokuwiki", "no:such:page", "start"} {
		t.Run(id, func(t *testing.T) {
			// PHP caches rendered XHTML (including absolute URLs) in data/cache;
			// clear it so it renders fresh for this server's address.
			cacheDir := filepath.Join(data, "cache")
			if err := os.RemoveAll(cacheDir); err != nil {
				t.Fatal(err)
			}
			_ = os.MkdirAll(cacheDir, 0o777)
			addr := startPHPServer(t, php, root)
			want := fetchPage(t, addr, id)
			got := godokuPageHTML(t, root, data, addr, id, phpPageTime(want))
			if got != want {
				t.Errorf("HTML not byte-identical for %s (PHP=%d bytes, Go=%d bytes)\n%s",
					id, len(want), len(got), firstDiff(want, got))
			}
		})
	}
}

func startPHPServer(t *testing.T, php, root string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	cmd := exec.Command(php, "-S", addr, "-t", root, filepath.Join(root, "index.php"))
	cmd.Dir = root
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for i := 0; i < 50; i++ {
		if c, e := net.DialTimeout("tcp", addr, 100*time.Millisecond); e == nil {
			_ = c.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return addr
}

func fetchPage(t *testing.T, addr, id string) string {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/doku.php?id=" + urlQueryEscape(id))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func godokuPageHTML(t *testing.T, root, data, addr, id string, frozenNow time.Time) string {
	t.Helper()
	cfg := site.Default()
	cfg.DataDir = data
	cfg.AssetsDir = root
	cfg.ConfDir = filepath.Join(root, "conf")
	cfg.SiteURL = "http://" + addr + "/"
	cfg.StartPage = "start"
	cfg.SecuritySalt = readSalt(data)

	store, err := storage.NewStore(data)
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(parser.DefaultConfig())
	renderer := &adapters.ParserRenderer{Parser: p, Site: cfg, Store: store, WithTOC: true}
	h, err := NewHandler(Config{
		Store:     store,
		Renderer:  renderer,
		AssetsDir: root,
		ConfDir:   filepath.Join(root, "conf"),
		BasePath:  "/",
		SiteURL:   cfg.SiteURL,
		Title:     cfg.Title,
		Lang:      cfg.Lang,
		Direction: cfg.Direction,
		Template:  cfg.Template,
		StartPage: cfg.StartPage,
		MediaSalt: cfg.SecuritySalt,
		Now:       func() time.Time { return frozenNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/doku.php?id="+id, nil)
	req.Host = addr
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Body.String()
}

// phpPageTime extracts the taskrunner web-bug timestamp from a PHP page. It
// lets the Go side use a frozen clock equal to PHP's request time, avoiding
// cross-second flakiness in strict byte-for-byte parity (F-11).
func phpPageTime(page string) time.Time {
	i := strings.Index(page, "taskrunner.php?id=")
	if i < 0 {
		return time.Now()
	}
	rest := page[i:]
	j := strings.IndexByte(rest, '&')
	if j < 0 {
		return time.Now()
	}
	rest = rest[j+1:]
	rest = strings.TrimPrefix(rest, "amp;")
	if k := strings.IndexAny(rest, "\"' "); k >= 0 {
		rest = rest[:k]
	}
	n, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return time.Now()
	}
	return time.Unix(n, 0).UTC()
}

func readSalt(data string) string {
	b, err := os.ReadFile(filepath.Join(data, "meta", "_htcookiesalt2"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func urlQueryEscape(s string) string {
	var b strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == ':' || c == '-' || c == '_' {
			b.WriteRune(c)
		} else {
			b.WriteByte('%')
			hex := "0123456789ABCDEF"
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xf])
		}
	}
	return b.String()
}

func firstDiff(a, b string) string {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			lo := i - 40
			if lo < 0 {
				lo = 0
			}
			hi := i + 40
			if hi > n {
				hi = n
			}
			return "at byte " + strconv.Itoa(i) + "\nPHP: " + a[lo:hi] + "\nGo : " + b[lo:hi]
		}
	}
	return ""
}
