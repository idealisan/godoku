package storage

import (
	"path/filepath"
	"testing"
)

func TestCleanIDGolden(t *testing.T) {
	for _, tc := range cleanIDGolden {
		if got := CleanID(tc[0]); got != tc[1] {
			t.Errorf("CleanID(%q) = %q, want PHP %q", tc[0], got, tc[1])
		}
	}
}

func TestPagePathGolden(t *testing.T) {
	for _, tc := range pagePathGolden {
		got, err := PagePath(tc[0], IDConfig{})
		if err != nil {
			t.Errorf("PagePath(%q) error: %v", tc[0], err)
			continue
		}
		if got != tc[1] {
			t.Errorf("PagePath(%q) = %q, want PHP %q", tc[0], got, tc[1])
		}
	}
}

func TestResolvePagePath(t *testing.T) {
	tests := []struct {
		name    string
		dataDir string
		id      string
		want    string
	}{
		{"root namespace", "/data", "wiki:syntax", "/data/pages/wiki/syntax.txt"},
		{"top level", "/data", "page", "/data/pages/page.txt"},
		{"unicode", "/data", "日本語", "/data/pages/%E6%97%A5%E6%9C%AC%E8%AA%9E.txt"},
		{"deep namespace", "/data", "a:b:c:d", "/data/pages/a/b/c/d.txt"},
		{"cleaning", "/data", "Foo Bar:Baz", "/data/pages/foo_bar/baz.txt"},
		{"pages dir passed directly", "/data/pages", "wiki:syntax", "/data/pages/wiki/syntax.txt"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolvePagePath(tc.dataDir, PageID(tc.id))
			if err != nil {
				t.Fatalf("ResolvePagePath error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolvePagePathEmpty(t *testing.T) {
	if _, err := ResolvePagePath("", "page"); err == nil {
		t.Fatal("expected error for empty data dir")
	}
}

func TestCleanIDConfig(t *testing.T) {
	tests := []struct {
		name string
		id   string
		cfg  IDConfig
		want string
	}{
		{"separator dash", "pa%ge", IDConfig{SepChar: '-'}, "pa-ge"},
		{"useslash", "page/page", IDConfig{UseSlash: true}, "page:page"},
		{"no slash", "page/page", IDConfig{}, "page_page"},
		{"no deaccent", "pàge", IDConfig{Deaccent: 0, DeaccentSet: true}, "pàge"},
		{"romanize", "PÄGÖ", IDConfig{Deaccent: 2, DeaccentSet: true}, "pago"},
		{"utf8 filenames", "日本語", IDConfig{FNEncode: "utf-8"}, "日本語"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CleanIDWithConfig(tc.id, tc.cfg); got != tc.want {
				t.Errorf("CleanIDWithConfig(%q, %+v) = %q, want %q", tc.id, tc.cfg, got, tc.want)
			}
		})
	}
}

func TestLockPath(t *testing.T) {
	// wikiLockFN('wiki:syntax') = md5('wiki:syntax') . '.lock'
	got, err := LockPath("/data", PageID("wiki:syntax"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("/data", "locks", "d240ab19c92a2a9562e7f6e67429aa6d.lock")
	if got != want {
		t.Errorf("got %q, want PHP wikiLockFN %q", got, want)
	}
}
