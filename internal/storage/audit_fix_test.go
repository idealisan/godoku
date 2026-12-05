package storage

import (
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
