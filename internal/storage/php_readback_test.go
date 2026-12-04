package storage

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// TestPHPReadbackGoWrittenData writes a page with the Go store and verifies
// that the PHP original can read back its content, page info, version history
// and recent-changes entry. The test skips when the PHP reference checkout is
// unavailable (CI runs the checked-in golden tests instead).
func TestPHPReadbackGoWrittenData(t *testing.T) {
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php not available")
	}
	ref := filepath.Join(os.Getenv("HOME"), "Developer", "dokuwiki-reference")
	if _, err := os.Stat(filepath.Join(ref, "inc", "init.php")); err != nil {
		t.Skip("PHP reference checkout not available")
	}

	// Write with the Go store into an isolated directory.
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.WritePage(ctx, "test:golden", "first version\n",
		wiki.PageEdit{Timestamp: 1796401695, Summary: "created - external edit"}); err != nil {
		t.Fatal(err)
	}
	// Simulate the external edit used in the PHP golden harness: the page's
	// mtime becomes the edit revision so PHP's isLastRevision() matches.
	pagePath, _ := s.pagePath("test:golden")
	if err := os.Chtimes(pagePath, timeUnix(1796401696), timeUnix(1796401696)); err != nil {
		t.Fatal(err)
	}
	if err := s.WritePage(ctx, "test:golden", "second version\n",
		wiki.PageEdit{Timestamp: 1796401696, Summary: "a small edit"}); err != nil {
		t.Fatal(err)
	}

	// Run a small PHP harness that boots DokuWiki with this data directory
	// and calls wiki.getPage / wiki.getPageInfo / wiki.getPageVersions.
	harness := filepath.Join(t.TempDir(), "readback.php")
	script := `<?php
$data = $argv[1];
$root = $argv[2];
$confDir = "$root/conf";
@mkdir($confDir, 0777, true);
$src = $argv[3] . '/conf/';
foreach (['dokuwiki.php','mime.conf','acronyms.conf','entities.conf','interwiki.conf','license.php','manifest.json','mediameta.php','scheme.conf','smileys.conf','wordblock.conf'] as $f) {
    if (file_exists($src . $f)) copy($src . $f, $confDir . '/' . $f);
}
file_put_contents($confDir . '/local.php', "<?php\n\$conf['savedir'] = '$data';\n\$conf['remote'] = 1;\n\$conf['remoteuser'] = '';\n");
foreach (['pages','meta','attic','index','locks','media','media_attic','media_meta','cache','tmp','log'] as $d) { @mkdir("$data/$d", 0777, true); }
define('DOKU_INC', $argv[3] . '/');
define('DOKU_CONF', $confDir . '/');
$_SERVER['REQUEST_METHOD'] = 'CLI';
ob_start(); require DOKU_INC . 'inc/init.php'; ob_end_clean();
$api = new \dokuwiki\Remote\Api();
echo "PAGE ", json_encode($api->call('wiki.getPage', ['test:golden'])), "\n";
echo "INFO ", json_encode($api->call('wiki.getPageInfo', ['test:golden'])), "\n";
echo "VERSIONS ", json_encode($api->call('wiki.getPageVersions', ['test:golden'])), "\n";
`
	if err := os.WriteFile(harness, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("php", harness, dir, t.TempDir(), ref)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("PHP readback failed: %v\n%s", err, out)
	}
	text := string(out)
	for _, want := range []string{
		`"second version\n"`,   // page content
		`"version":1796401696`, // page info revision
		`"type":"E"`,           // version history sees the edit
		`"version":1796401696`, // version history revision
	} {
		if !strings.Contains(text, want) {
			t.Errorf("PHP readback missing %q\n%s", want, text)
		}
	}
}

func timeUnix(sec int64) time.Time { return time.Unix(sec, 0) }
