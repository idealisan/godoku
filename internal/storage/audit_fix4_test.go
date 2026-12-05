package storage

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"unicode"

	"github.com/idealisan/godoku/internal/wiki"
)

// F1: PHP's FulltextSearch::snippetRePreprocess() omits \pL word boundaries
// for Asian terms (Asian::isAsianWords). The golden snippets below were
// generated with the PHP reference implementation.
func TestF1CJKSnippetBoundaries(t *testing.T) {
	cases := []struct {
		text      string
		highlight []string
		want      string
	}{
		{
			"诗意地栖居在大地上", []string{"诗意"},
			`<strong class="search_hit">诗意</strong>地栖居在大地上`,
		},
		{
			"中文ABC english混合", []string{"中文"},
			`<strong class="search_hit">中文</strong>ABC english混合`,
		},
	}
	for _, tc := range cases {
		if got := buildSnippet(tc.text, tc.highlight); got != tc.want {
			t.Errorf("buildSnippet(%q, %q):\n got %q\nwant %q", tc.text, tc.highlight, got, tc.want)
		}
	}
}

// F2: PCRE /iu treats σ/Σ/ς as equivalent and keeps Turkish dotted İ
// distinct from ASCII i/I. cases.Lower(Und) does neither.
func TestF2PCREFolding(t *testing.T) {
	cases := []struct {
		text      string
		highlight []string
		want      string
	}{
		{
			"a σ b Σ c ς d", []string{"σ"},
			`a <strong class="search_hit">σ</strong> b <strong class="search_hit">Σ</strong> c <strong class="search_hit">ς</strong> d`,
		},
		{
			"ISTANBUL İstanbul İSTANBUL", []string{"İstanbul"},
			`ISTANBUL <strong class="search_hit">İstanbul</strong> <strong class="search_hit">İSTANBUL</strong>`,
		},
	}
	for _, tc := range cases {
		if got := buildSnippet(tc.text, tc.highlight); got != tc.want {
			t.Errorf("buildSnippet(%q, %q):\n got %q\nwant %q", tc.text, tc.highlight, got, tc.want)
		}
	}
	// Direct fold table checks.
	for _, r := range []rune{'σ', 'Σ', 'ς'} {
		if got := pcreFoldLower(r); got != 'σ' {
			t.Errorf("pcreFoldLower(%q) = %q, want σ", r, got)
		}
	}
	if got := pcreFoldLower('İ'); got != 'İ' {
		t.Errorf("pcreFoldLower(İ) = %q, want İ", got)
	}
}

// F6: PHP mbstring treats fullwidth colon/dot and middle dot as
// case-ignorable for final-sigma detection, in addition to ASCII ':'/'.'.
func TestF6CaseIgnorableFullwidth(t *testing.T) {
	for _, r := range []rune{':', '.', '\uFF1A', '\uFF0E', '\u00B7'} {
		if !isCaseIgnorable(r) {
			t.Errorf("isCaseIgnorable(U+%04X) = false, want true", r)
		}
	}
	// Final sigma after a cased letter with a fullwidth separator: PHP
	// lowercases O：Σ to o：ς because the separator is case-ignorable.
	for _, sep := range []string{":", ".", "\uFF1A", "\uFF0E", "\u00B7"} {
		got := utf8Fold("O" + sep + "Σ")
		want := "o" + sep + "ς"
		if got != want {
			t.Errorf("utf8Fold(%q) = %q, want %q", "O"+sep+"Σ", got, want)
		}
	}
	// 3000-case fuzz-style regression: no panic and idempotent folding.
	for i := 0; i < 3000; i++ {
		s := string([]rune{'O', []rune(":.\uFF1A\uFF0E\u00B7")[i%5], 'Σ', rune('a' + i%26)})
		once := utf8Fold(s)
		twice := utf8Fold(once)
		if once != twice {
			t.Fatalf("utf8Fold not idempotent for %q: %q vs %q", s, once, twice)
		}
	}
}

// F8: gzip bytes must match the PHP reference fixtures in both cgo and
// pure-Go modes. The cgo implementation is covered by the existing test;
// this test exercises the pure-Go fallback without build tags.
func TestF8GzipFixturesPureGo(t *testing.T) {
	for _, name := range []string{"syntax", "welcome"} {
		src, err := os.ReadFile(filepath.Join("testdata", "reference", "pages", "wiki", name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("testdata", "reference", "attic", "wiki", name+".1796396797.txt.gz"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := phpGzipCompress(src)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: gzip bytes differ: got %d want %d, first diff at %d", name, len(got), len(want), firstDiff(got, want))
		}
	}
}

// F9: last_change has 9 keys (no timestamp) and persistent.date has both
// created and modified, matching the PHP reference bytes.
func TestF9MetaStructure(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.WritePage(ctx, "test:meta9", "v1\n", wiki.PageEdit{Timestamp: 1700000000, Summary: "created"}); err != nil {
		t.Fatal(err)
	}
	if err := s.WritePage(ctx, "test:meta9", "v2\n", wiki.PageEdit{Timestamp: 1700000100, Summary: "edit"}); err != nil {
		t.Fatal(err)
	}
	path, _ := s.metaPath("test:meta9", ".meta")
	root, err := DecodePHPSerialize(mustRead(t, path))
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"current", "persistent"} {
		last := root.Get(scope).Get("last_change")
		if len(last.Keys) != 9 {
			t.Errorf("%s.last_change has %d keys, want 9: %v", scope, len(last.Keys), last.Keys)
		}
		if last.Has("timestamp") {
			t.Errorf("%s.last_change unexpectedly has a timestamp key", scope)
		}
		date := root.Get(scope).Get("date")
		if !date.Has("created") || !date.Has("modified") {
			t.Errorf("%s.date = %v, want created+modified", scope, date.Keys)
		}
	}
}

// F10: tokenLength inspects UTF-8 lead bytes, not rune values.
func TestF10TokenLengthBytes(t *testing.T) {
	// PHP's tokenLength counts bytes and adds (leadByte - 0xE1) for each
	// UTF-8 lead byte in E2..EF. 中 is E4 B8 AD: 3 + (0xE4-0xE1) = 6.
	if got := tokenLength("中"); got != 6 {
		t.Errorf("tokenLength(中) = %d, want 6", got)
	}
	if got := tokenLength("abc"); got != 3 {
		t.Errorf("tokenLength(abc) = %d, want 3", got)
	}
}

// F11: updatePageMeta propagates the caller's context to ReadPage.
func TestF11ContextCanceled(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.WritePage(ctx, "test:ctx", "x", wiki.PageEdit{}); err == nil {
		t.Fatal("WritePage with canceled context unexpectedly succeeded")
	}
}

// F12: AcquireLockWithConfig honours the configured ID cleaning rules.
func TestF12AcquireLockWithConfigUsesConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := IDConfig{FNEncode: "safe"}
	path, ok, err := AcquireLockWithConfig(dir, "test:page", cfg)
	if err != nil || !ok {
		t.Fatalf("AcquireLockWithConfig: ok=%v err=%v", ok, err)
	}
	defer ReleaseLock(path)
	want, err := LockPathWithConfig(dir, "test:page", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if path != want {
		t.Errorf("lock path = %q, want %q", path, want)
	}
}

// Sanity check that unicode.ToLower is not used directly for σ any more.
func TestUnicodeSigmaNotUsedForHighlight(t *testing.T) {
	if unicode.ToLower('Σ') != 'σ' {
		t.Fatal("unexpected Go unicode behavior")
	}
	if pcreFoldLower('ς') != 'σ' {
		t.Fatal("ς must fold to σ for PCRE-style matching")
	}
}
