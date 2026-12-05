package parser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

// Audit A #1: per-request PageExists must override the hardcoded golden set.
func TestRenderContextPageExistsInjection(t *testing.T) {
	p := New(DefaultConfig())
	rc := wiki.DefaultRenderContext()
	rc.PageExists = func(id wiki.PageID) bool { return id == "exists:page" }
	page, err := p.Render(context.Background(), rc, "[[exists:page]] [[wiki:dokuwiki]]")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.Body, `href="/doku.php?id=exists:page" class="wikilink1"`) {
		t.Errorf("rc.PageExists did not mark page as existing: %s", page.Body)
	}
	// The golden-only page must now be treated as missing.
	if !strings.Contains(page.Body, `class="wikilink2" title="wiki:dokuwiki"`) {
		t.Errorf("hardcoded golden page set leaked into production path: %s", page.Body)
	}
}

// Audit A #2: 20 concurrent renders must produce unique footnote IDs and be
// race-free (go test -race).
func TestConcurrentFootnoteIDs(t *testing.T) {
	resetFootnoteCounter()
	const goroutines = 20
	var wg sync.WaitGroup
	results := make([]string, goroutines)
	errs := make([]error, goroutines)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cfg := DefaultConfig()
			cfg.FootnoteStart = 0
			out, _ := New(cfg).RenderText("a((note))")
			results[i] = out
			if !strings.Contains(out, `class="fn_top"`) {
				errs[i] = fmt.Errorf("no footnote in output: %s", out)
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("goroutine %d: %v", i, err)
		}
	}
	re := regexp.MustCompile(`id="fnt__(\d+)"`)
	seen := make(map[string]bool)
	for i, out := range results {
		m := re.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("goroutine %d: no footnote ID: %s", i, out)
		}
		if seen[m[1]] {
			t.Errorf("duplicate footnote ID %s from goroutine %d", m[1], i)
		}
		seen[m[1]] = true
	}
	if len(seen) != goroutines {
		t.Errorf("got %d unique footnote IDs, want %d", len(seen), goroutines)
	}
}

// Audit A #3: injected MediaExists drives the wikilink2 class; the hardcoded
// media map must not be consulted when a resolver is provided.
func TestMediaExistsInjection(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MediaExists = func(id string) bool { return id == "docs:known.pdf" }
	p := New(cfg)
	known, _ := p.RenderText("{{docs:known.pdf}}")
	if strings.Contains(known, "wikilink2") {
		t.Errorf("injected existing media marked missing: %s", known)
	}
	missing, _ := p.RenderText("{{wiki:dokuwiki-128.png?linkonly}}")
	if !strings.Contains(missing, "wikilink2") {
		t.Errorf("hardcoded media overrode injected resolver: %s", missing)
	}
	if strings.Contains(missing, "7.7") {
		t.Errorf("hardcoded media size leaked with injected resolver: %s", missing)
	}
}

// Audit A #9: ~~INFO:syntaxplugins~~ must be rendered from plugin.info.txt
// files, not from a constant snapshot.
func TestInfoSyntaxPluginsRealOutput(t *testing.T) {
	dir := t.TempDir()
	writePlugin := func(name, file, info string) {
		t.Helper()
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, file), []byte("<?php\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "plugin.info.txt"), []byte(info), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writePlugin("zeta", "syntax.php", "base   zeta\nauthor Zed Author\nemail  z@example.com\ndate   2024-01-02\nname   Zeta Plugin\ndesc   Zeta description\nurl    https://example.com/zeta\n")
	writePlugin("alpha", "syntax.php", "base   alpha\nauthor Ann Author\nemail  a@example.com\ndate   2023-03-04\nname   Alpha Plugin\ndesc   Alpha description\nurl    https://example.com/alpha\n")
	// A helper plugin must not appear in the syntax plugin list.
	writePlugin("helperonly", "helper.php", "base   helperonly\nname   Helper Only\ndesc   Not a syntax plugin\nurl    https://example.com/helper\n")
	// A disabled syntax plugin must be skipped, as in PHP's plugin_list().
	writePlugin("disabled", "syntax.php", "base   disabled\nname   Disabled Plugin\ndesc   Should not appear\nurl    https://example.com/disabled\n")
	confDir := filepath.Join(filepath.Dir(dir), "conf")
	if err := os.MkdirAll(confDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confDir, "plugins.local.php"), []byte("<?php\n$plugins['disabled'] = 0;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig()
	cfg.PluginDir = dir
	out, _ := New(cfg).RenderText("~~INFO:syntaxplugins~~")
	if strings.Contains(out, "Info Plugin") {
		t.Errorf("plugin list came from snapshot: %s", out)
	}
	iAlpha, iZeta := strings.Index(out, "Alpha Plugin"), strings.Index(out, "Zeta Plugin")
	if iAlpha < 0 || iZeta < 0 || iAlpha > iZeta {
		t.Errorf("plugins missing or not sorted: %s", out)
	}
	if strings.Contains(out, "Helper Only") {
		t.Errorf("non-syntax plugin listed: %s", out)
	}
	if strings.Contains(out, "Disabled Plugin") {
		t.Errorf("disabled plugin listed: %s", out)
	}
	for _, want := range []string{"Zeta description", "Alpha description", `href="mailto:&#122;&#64;&#101;&#120;&#97;&#109;&#112;&#108;&#101;&#46;&#99;&#111;&#109;"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output: %s", want, out)
		}
	}
}

func TestInfoMacroWithoutPluginDir(t *testing.T) {
	cfg := DefaultConfig()
	out, _ := New(cfg).RenderText("~~INFO:syntaxplugins~~")
	if !strings.Contains(out, "no info about syntaxplugins") {
		t.Errorf("missing fallback without plugin dir: %s", out)
	}
	out, _ = New(cfg).RenderText("~~INFO:unknown~~")
	if !strings.Contains(out, "no info about unknown") {
		t.Errorf("missing PHP default branch: %s", out)
	}
}

// Audit A #12: TOC label follows rc.Lang.
func TestTOCLocalized(t *testing.T) {
	cfg := DefaultConfig()
	p := New(cfg)
	for lang, want := range map[string]string{
		"de": "Inhaltsverzeichnis", "fr": "Table des matières", "zh": "目录", "ja": "目次",
	} {
		rc := wiki.DefaultRenderContext()
		rc.Lang = lang
		page, err := p.Render(context.Background(), rc, "====== A ======\n\n====== B ======\n\n====== C ======")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(page.Body, "<h3 class=\"toggle\">"+want+"</h3>") {
			t.Errorf("lang %s: missing label %q: %s", lang, want, page.Body)
		}
	}
}
