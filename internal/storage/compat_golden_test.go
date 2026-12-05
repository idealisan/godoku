package storage

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

// sigmaGolden records PHP's mb_strtolower context-sensitive capital sigma
// behaviour, captured with PHP 8.5 (see audit_sigma.php). A Σ at the end of
// a cased word becomes final sigma ς; elsewhere it becomes σ.
var sigmaGolden = [][2]string{
	{"Σ", "σ"},
	{"ΣX", "σx"},
	{"OΣ", "oς"},
	{"ΣΣ", "σς"},
	{"ς", "ς"},
	{"σ", "σ"},
	{"ΣΑ", "σα"},
	{"ΑΣ", "ας"},
	{"ΣΑΣ", "σας"},
	{"OΣ ", "oς"},
	{"Σ-", "σ"},
	{"Σς", "σς"},
	{"Σ́", "σ"},
	{"ΣΣΣ", "σσς"},
}

func TestSigmaGolden(t *testing.T) {
	for _, tc := range sigmaGolden {
		if got := CleanID(tc[0]); got != tc[1] {
			t.Errorf("CleanID(%q) = %q, want PHP %q", tc[0], got, tc[1])
		}
	}
}

// safeFNGolden is captured from PHP SafeFN::encode/decode with
// fnencode=safe (inc/SafeFN.class.php).
var safeFNGolden = [][3]string{
	{"œuvre", "%8j]uvre", "œuvre"},
	{"日本語", "%k3p%kcs%rcu]", "日本語"},
	{"ĳssel", "%7n]ssel", "ĳssel"},
	{"ǆungla", "%bq]ungla", "ǆungla"},
	{"ⅷ", "%6l3]", "ⅷ"},
	{"①", "%75s]", "①"},
	{"ﬀ", "%1dk0]", "ﬀ"},
	{"ä", "%5g]", "ä"},
	{"a%b", "a%]b", "a%b"},
	{"foo-bar", "foo-bar", "foo-bar"},
	{"foo_bar", "foo_bar", "foo_bar"},
	{"x/y", "x/y", "x/y"},
}

func TestSafeFNGolden(t *testing.T) {
	cfg := IDConfig{FNEncode: "safe"}
	for _, tc := range safeFNGolden {
		if got := safeFNEncode(tc[0]); got != tc[1] {
			t.Errorf("safeFNEncode(%q) = %q, want %q", tc[0], got, tc[1])
		}
		decoded, err := safeFNDecode(tc[1])
		if err != nil {
			t.Errorf("safeFNDecode(%q): %v", tc[1], err)
			continue
		}
		if decoded != tc[2] {
			t.Errorf("safeFNDecode(%q) = %q, want %q", tc[1], decoded, tc[2])
		}
		encoded, err := encodeFNSegment(tc[0], cfg.fnEncode())
		if err != nil {
			t.Errorf("encodeFNSegment(%q): %v", tc[0], err)
			continue
		}
		if encoded != tc[1] {
			t.Errorf("encodeFNSegment(%q) = %q, want %q", tc[0], encoded, tc[1])
		}
	}
}

func TestSafeFNListPagesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStoreWithConfig(dir, IDConfig{FNEncode: "safe"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, id := range []wiki.PageID{"œuvre", "日本語", "foo-bar"} {
		if err := s.WritePage(ctx, id, "x", wiki.PageEdit{Timestamp: 1700000000}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ListPages(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []wiki.PageID{"foo-bar", "œuvre", "日本語"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListPages = %v, want %v", got, want)
	}
}

// TestDeaccentModes verifies PHP's $conf['deaccent'] semantics:
// 0 keeps accents, 1 deaccents, 2 romanizes (both tables applied).
func TestDeaccentModes(t *testing.T) {
	tests := []struct {
		mode int
		want string
	}{
		{0, "pägö_faß_σς"},
		{1, "paegoe_fass_σς"},
		{2, "pago_fass_ss"},
	}
	for _, tc := range tests {
		got := CleanIDWithConfig("PÄGÖ Faß Σς", IDConfig{Deaccent: tc.mode, DeaccentSet: true})
		if got != tc.want {
			t.Errorf("deaccent=%d: got %q, want %q", tc.mode, got, tc.want)
		}
	}
	// Zero value must default to PHP's deaccent=1.
	if got := CleanID("PÄGÖ Faß Σς"); got != "paegoe_fass_σς" {
		t.Errorf("default deaccent: got %q", got)
	}
	// Legacy sentinel also disables deaccenting.
	if got := CleanIDWithConfig("pàge", IDConfig{Deaccent: KeepDeaccent, DeaccentSet: true}); got != "pàge" {
		t.Errorf("KeepDeaccent: got %q", got)
	}
}

// TestURLFNencodeGolden checks PHP urlencode() nuances: '~' is encoded as
// %7E and space as %20 (Go's QueryEscape leaves '~' and uses '+').
func TestURLFNencodeGolden(t *testing.T) {
	// Inputs are already-cleaned IDs, mirroring utf8_encodeFN()'s input.
	tests := [][2]string{
		{"a~b", "a%7Eb"},
		{"a b", "a%20b"},
		{"a+b", "a%2Bb"},
		{"a%b", "a%b"}, // '%' is in PHP's safe fast-path regexp
		{"日本語", "%E6%97%A5%E6%9C%AC%E8%AA%9E"},
		{"a/b", "a/b"},
	}
	for _, tc := range tests {
		got, err := encodeFNSegment(tc[0], "url")
		if err != nil {
			t.Fatal(err)
		}
		if got != tc[1] {
			t.Errorf("encodeFNSegment(%q) = %q, want %q", tc[0], got, tc[1])
		}
		decoded, err := decodeFNSegment(tc[1], "url")
		if err != nil || decoded != tc[0] {
			t.Errorf("decodeFNSegment(%q) = %q, %v", tc[1], decoded, err)
		}
	}
}

// TestPHPReadbackGolden verifies that the artifacts Go writes carry the
// same golden bytes as the PHP original for a create + edit sequence.
func TestPHPReadbackGolden(t *testing.T) {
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
	if err := s.WritePage(ctx, "test:golden", "second version\n",
		wiki.PageEdit{Timestamp: 1796401696, Summary: "a small edit"}); err != nil {
		t.Fatal(err)
	}

	// Golden bytes captured from the PHP original with
	// php_golden_harness.php (wiki.putPage twice).
	changes, _ := s.changesPath("test:golden")
	wantChanges := "1796401695\t127.0.0.1\tC\ttest:golden\t\tcreated - external edit\t\t14\n" +
		"1796401696\t127.0.0.1\tE\ttest:golden\t\ta small edit\t\t1\n"
	if got := string(mustRead(t, changes)); got != wantChanges {
		t.Errorf("changes differ\n got: %q\nwant: %q", got, wantChanges)
	}
	global := string(mustRead(t, filepath.Join(dir, "meta", "_dokuwiki.changes")))
	if global != wantChanges {
		t.Errorf("global changes differ\n got: %q\nwant: %q", global, wantChanges)
	}
	attic, _ := s.atticPath("test:golden", 1796401695)
	if data, err := readWikiFile(attic); err != nil || string(data) != "first version\n" {
		t.Errorf("attic = %q, %v", data, err)
	}
	indexed, _ := s.metaPath("test:golden", ".indexed")
	if _, err := os.Stat(indexed); !os.IsNotExist(err) {
		t.Errorf("unexpected .indexed marker: %v", err)
	}

	// The version history must expose the older revisions to PHP's
	// wiki.getPageVersions (which skips the current revision).
	revs, err := s.ListRevisions(ctx, "test:golden")
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 2 || revs[0].Rev != 1796401696 || revs[1].Rev != 1796401695 {
		t.Fatalf("revisions = %+v", revs)
	}
	info, err := s.PageInfo(ctx, "test:golden")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Exists || info.Revision != 1796401696 || info.Size != 15 {
		t.Errorf("PageInfo = %+v", info)
	}
}

// TestEmptyIDRejected: PHP cleanID('..') is empty; writing such an ID must
// not create a ".txt" file in the pages root.
func TestEmptyIDRejected(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	if err := s.WritePage(context.Background(), wiki.PageID(".."), "x", wiki.PageEdit{}); err == nil {
		t.Fatal("WritePage with empty cleaned ID unexpectedly succeeded")
	}
	if _, err := os.Stat(filepath.Join(dir, "pages", ".txt")); !os.IsNotExist(err) {
		t.Error("empty ID created a .txt file")
	}
}

// TestMergeMetaDecodeErrorNotSwallowed: WriteMetaFile must report a corrupt
// existing .meta file instead of silently starting a fresh one.
func TestMergeMetaDecodeErrorNotSwallowed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.meta")
	if err := os.WriteFile(path, []byte("not serialized"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteMetaFile(path, MetaData{Title: "x"}, true); err == nil {
		t.Fatal("WriteMetaFile swallowed corrupt .meta decode error")
	}
}
