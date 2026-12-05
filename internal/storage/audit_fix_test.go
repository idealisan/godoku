package storage

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

func TestGetWordsCJK(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"诗意地栖居在大地上", []string{"诗", "意", "地", "栖", "居", "在", "大", "地", "上"}},
		{"中文ABC english混合", []string{"中", "文", "abc", "english", "混", "合"}},
		{"İstanbul İzmir", []string{"i̇stanbul", "i̇zmir"}},
	}
	for _, c := range cases {
		got := getWords(c.in)
		if len(got) != len(c.want) {
			t.Errorf("getWords(%q) = %q want %q", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("getWords(%q)[%d] = %q want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

func TestSnippetUnicodeBoundaries(t *testing.T) {
	text := "Visit İstanbul then İzmir for a holiday.\n"
	got := buildSnippet(text, []string{"İstanbul", "İzmir"})
	want := "Visit <strong class=\"search_hit\">İstanbul</strong> then <strong class=\"search_hit\">İzmir</strong> for a holiday.\n"
	if got != want {
		t.Errorf("snippet:\n got %q\nwant %q", got, want)
	}
}

func TestAtticGzipPHPBytes(t *testing.T) {
	src, err := os.ReadFile("testdata/reference/pages/wiki/syntax.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := phpGzipCompress(src)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/reference/attic/wiki/syntax.1796396797.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("gzip bytes differ: got %d want %d, first diff at %d", len(got), len(want), firstDiff(got, want))
	}
}

func firstDiff(a, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return -1
}

func TestMediaChangelogPathsAndRevisions(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx := context.Background()
	id := "wiki:pic.png"
	if err := s.WriteMedia(ctx, id, []byte("a"), wiki.PageEdit{Timestamp: 1700000000, User: "alice"}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteMedia(ctx, id, []byte("bb"), wiki.PageEdit{Timestamp: 1700000100, User: "bob"}); err != nil {
		t.Fatal(err)
	}
	base, _ := s.mediaMetaPath(wiki.PageID(id))
	perMedia, err := os.ReadFile(base + ".changes")
	if err != nil {
		t.Fatal(err)
	}
	global, err := os.ReadFile(filepath.Join(dir, "meta", "_media.changes"))
	if err != nil {
		t.Fatal(err)
	}
	if string(perMedia) != string(global) {
		t.Errorf("per-media and global changelogs differ:\n%s\n%s", perMedia, global)
	}
	revs, err := s.ListMediaRevisions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 2 || revs[0].Rev != 1700000100 || revs[0].User != "bob" || revs[1].Rev != 1700000000 {
		t.Errorf("ListMediaRevisions = %+v", revs)
	}
}

func TestSerializeOverflowNoPanic(t *testing.T) {
	inputs := []string{
		`s:9223372036854775807:"x";`,
		`s:18446744073709551615:"x";`,
		`a:9223372036854775807:{`,
		`a:2147483648:{}`,
	}
	for _, in := range inputs {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("DecodePHPSerialize(%q) panicked: %v", in, r)
				}
			}()
			if _, err := DecodePHPSerialize([]byte(in)); err == nil {
				t.Errorf("DecodePHPSerialize(%q) unexpectedly succeeded", in)
			}
		}()
	}
}

func TestRevisionMonotonicAndIP(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	ctx := context.Background()
	const id = wiki.PageID("test:mono")
	for i := 0; i < 3; i++ {
		if err := s.WritePage(ctx, id, "text"+string(rune('a'+i)), wiki.PageEdit{Timestamp: 1700000000, Target: "192.0.2.1"}); err != nil {
			t.Fatal(err)
		}
	}
	revs, err := s.ListRevisions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// PHP archives the just-written content at every revision, so three
	// writes yield three readable revisions (including the current one).
	if len(revs) != 3 {
		t.Fatalf("ListRevisions count = %d, want 3", len(revs))
	}
	// PHP getRevisions() returns newest-first; the API layer consumes this
	// order directly, so lock it down here (D#4).
	for i := 1; i < len(revs); i++ {
		if revs[i-1].Rev <= revs[i].Rev {
			t.Errorf("revisions not newest-first at %d: %+v", i, revs)
		}
	}
	if revs[0].IP != "192.0.2.1" {
		t.Errorf("revision IP = %q, want 192.0.2.1", revs[0].IP)
	}
}
