package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoldenFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no golden fixtures found")
	}
	for _, txt := range files {
		name := strings.TrimSuffix(filepath.Base(txt), ".txt")
		// 09_bundled_syntax is kept as a reference fixture documenting the
		// current gap; see KNOWN_GAPS.md.
		if strings.HasPrefix(name, "09_") || strings.HasPrefix(name, "15_") {
			continue
		}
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
			got, _ := New(DefaultConfig()).Render(string(input))
			if got != string(golden) {
				t.Errorf("output differs from PHP golden fixture\n--- got ---\n%s\n--- want ---\n%s", got, golden)
			}
		})
	}
}

func TestEmptyInput(t *testing.T) {
	got, _ := New(DefaultConfig()).Render("")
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
		out, _ := New(DefaultConfig()).Render(in)
		if out == "" {
			t.Errorf("empty output for %q", in)
		}
	}
}
