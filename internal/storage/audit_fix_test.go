package storage

import (
	"bytes"
	"os"
	"testing"
)

func TestTmpGetWordsCJK(t *testing.T) {
	cases := []struct{ in string; want []string }{
		{"诗意地栖居在大地上", []string{"诗","意","地","栖","居","在","大","地","上"}},
		{"中文ABC english混合", []string{"中","文","abc","english","混","合"}},
		{"İstanbul İzmir", []string{"i̇stanbul","i̇zmir"}},
	}
	for _, c := range cases {
		got := getWords(c.in)
		if len(got) != len(c.want) { t.Errorf("getWords(%q) = %q want %q", c.in, got, c.want); continue }
		for i := range got { if got[i] != c.want[i] { t.Errorf("getWords(%q)[%d] = %q want %q", c.in, i, got[i], c.want[i]) } }
	}
}

func TestTmpSnippetUnicode(t *testing.T) {
	text := "Visit İstanbul then İzmir for a holiday.\n"
	got := buildSnippet(text, []string{"İstanbul", "İzmir"})
	want := "Visit <strong class=\"search_hit\">İstanbul</strong> then <strong class=\"search_hit\">İzmir</strong> for a holiday.\n"
	if got != want { t.Errorf("snippet:\n got %q\nwant %q", got, want) }
}

func TestTmpGzipGolden(t *testing.T) {
	src, err := os.ReadFile("testdata/reference/pages/wiki/syntax.txt")
	if err != nil { t.Fatal(err) }
	got, err := phpGzipCompress(src)
	if err != nil { t.Fatal(err) }
	want, err := os.ReadFile("testdata/reference/attic/wiki/syntax.1796396797.txt.gz")
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, want) { t.Errorf("gzip bytes differ: got %d want %d, first diff at %d", len(got), len(want), firstDiff(got, want)) }
}
func firstDiff(a, b []byte) int { for i:=0;i<len(a)&&i<len(b);i++ { if a[i]!=b[i] { return i } }; return -1 }
