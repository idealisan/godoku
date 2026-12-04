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
		txt := txt
		name := strings.TrimSuffix(filepath.Base(txt), ".txt")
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
