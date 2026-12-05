package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoldenFixtures(t *testing.T) {
	// PHP generated the golden fixtures in filename order in one process.
	// The static footnote counter must start at zero for that sequence.
	resetFootnoteCounter()
	files, err := filepath.Glob(filepath.Join("testdata", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no golden fixtures found")
	}
	for _, txt := range files {
		name := strings.TrimSuffix(filepath.Base(txt), ".txt")
		txt := txt
		t.Run(name, func(t *testing.T) {
			input, err := os.ReadFile(txt)
			if err != nil {
				t.Fatal(err)
			}
			golden, err := os.ReadFile(txt + ".html")
			if err != nil {
				t.Fatal(err)
			}
			cfg := DefaultConfig()
			// Feed the deterministic copy of the feed that PHP parsed when the
			// golden fixtures were generated, so RSS rendering is reproducible
			// without depending on the live external feed.
			feed, ferr := os.ReadFile(filepath.Join("testdata", "rss_fixture.xml"))
			if ferr != nil {
				t.Fatal(ferr)
			}
			cfg.FeedFetch = func(string) ([]byte, error) { return feed, nil }
			// INFO:syntaxplugins is rendered from plugin.info.txt files, not
			// from a frozen output snapshot. The fixture plugin directory
			// mirrors the single syntax plugin installed in the reference wiki.
			cfg.PluginDir = filepath.Join("testdata", "plugins")
			got, _ := New(cfg).RenderText(string(input))
			if got != string(golden) {
				t.Errorf("output differs from PHP golden fixture\n--- got ---\n%s\n--- want ---\n%s", got, golden)
			}
		})
	}
}

func TestEmptyInput(t *testing.T) {
	got, _ := New(DefaultConfig()).RenderText("")
	if got != "" {
		t.Errorf("empty input: got %q", got)
	}
}

func TestConfigDefaults(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.BaseURL != "/wiki/" || cfg.PageID != "test:page" || cfg.MaxSectionLevel != 3 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.Interwiki["doku"] == "" || cfg.Acronyms["HTML"] == "" {
		t.Fatal("missing default interwiki/acronym entries")
	}
}

func TestRenderSmoke(t *testing.T) {
	for _, in := range []string{
		"plain text",
		"**bold** //italic// __u__ ''m''",
		"[[page]] [[http://example.com|x]] {{img.png|a}}",
		"  * a\n    * b\n  - c",
		"| a | b |\n^ x ^ y ^",
		"<code>\nx\n</code>\n> quote\n----",
		"foot((note)) and %%raw%%",
	} {
		out, _ := New(DefaultConfig()).RenderText(in)
		if out == "" {
			t.Errorf("empty output for %q", in)
		}
	}
}
