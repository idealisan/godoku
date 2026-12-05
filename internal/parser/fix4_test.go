package parser

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

// D#1: production Render must start footnotes at 1 for every request, even
// when the same Parser instance renders the same page repeatedly.
func TestRenderFootnoteIDsResetPerRequest(t *testing.T) {
	cfg := DefaultConfig()
	cfg.PageExists = nil
	p := New(cfg)
	rc := wiki.DefaultRenderContext()
	const input = "First((note)) again((note))."
	re := regexp.MustCompile(`id="fnt__(\d+)"`)
	var first string
	for i := 0; i < 3; i++ {
		page, err := p.Render(context.Background(), rc, input)
		if err != nil {
			t.Fatal(err)
		}
		ids := re.FindAllStringSubmatch(page.Body, -1)
		if len(ids) == 0 {
			t.Fatalf("render %d: no footnote IDs in %s", i, page.Body)
		}
		// Two distinct footnotes: first must be 1, second must be 2. A
		// drifting global counter would show 3/4, 5/6 on later renders.
		if ids[0][1] != "1" || ids[1][1] != "2" {
			t.Errorf("render %d: footnote IDs %s/%s, want 1/2 (got: %s)", i, ids[0][1], ids[1][1], page.Body)
		}
		if i == 0 {
			first = page.Body
		} else if page.Body != first {
			t.Errorf("render %d differs from the first render:\n%s\n---\n%s", i, first, page.Body)
		}
	}
}

// D#8: RSS 2.0 (<rss><channel><item>) must parse and render byte-for-byte
// like the PHP reference renderer. The golden was captured from a local
// php -S served copy of rss2_fixture.xml rendered via p_render('xhtml', ...).
func TestRSS2FixtureMatchesPHP(t *testing.T) {
	feed, err := os.ReadFile(filepath.Join("testdata", "rss2_fixture.xml"))
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile(filepath.Join("testdata", "rss2_golden.html"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.FeedFetch = func(string) ([]byte, error) { return feed, nil }
	cfg.Lang = "en"
	out, _ := New(cfg).RenderText("{{rss>http://example.com/feed 3 author date}}")
	if out != string(golden) {
		t.Errorf("RSS 2.0 output differs from PHP golden\n--- got ---\n%s\n--- want ---\n%s", out, golden)
	}
}

// D#8: parseFeed must handle all three feed shapes.
func TestParseFeedFormats(t *testing.T) {
	rss2 := []byte(`<rss version="2.0"><channel><item><title>A</title><link>https://example.com/a</link><pubDate>Wed, 04 Dec 2026 11:00:00 +0000</pubDate></item></channel></rss>`)
	rdf := []byte(`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><item><title>B</title><link>https://example.com/b</link></item></rdf:RDF>`)
	atom := []byte(`<feed xmlns="http://www.w3.org/2005/Atom"><entry><title>C</title><link href="https://example.com/c"/><updated>2026-12-04T11:00:00Z</updated></entry></feed>`)
	for name, data := range map[string][]byte{"rss2": rss2, "rdf": rdf, "atom": atom} {
		items := parseFeed(data)
		if len(items) != 1 {
			t.Errorf("%s: got %d items, want 1", name, len(items))
		}
	}
}

// A F5: RSS failure text must be PHP's $lang['rssfailed'], not "rss failed".
func TestRSSFailureMessage(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Lang = "en"
	cfg.FeedFetch = func(string) ([]byte, error) { return nil, errBadFeed }
	out, _ := New(cfg).RenderText("{{rss>http://example.com/missing}}")
	if !strings.Contains(out, "<em>An error occurred while fetching this feed: </em>") {
		t.Errorf("missing PHP rssfailed text: %s", out)
	}
	if strings.Contains(out, "rss failed") {
		t.Errorf("old hardcoded failure text leaked: %s", out)
	}
	cfg.Lang = "de"
	out, _ = New(cfg).RenderText("{{rss>http://example.com/missing}}")
	if !strings.Contains(out, "<em>Es ist ein Fehler beim Laden des Feeds aufgetreten: </em>") {
		t.Errorf("missing localized rssfailed text: %s", out)
	}
}

// D#4: Render must inherit Config.PluginDir so ~~INFO:syntaxplugins~~ can
// list real plugins on the production path.
func TestRenderInheritsPluginDir(t *testing.T) {
	dir := t.TempDir()
	pluginDir := filepath.Join(dir, "plugins")
	plugin := filepath.Join(pluginDir, "demo")
	if err := os.MkdirAll(plugin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugin, "syntax.php"), []byte("<?php\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info := "base   demo\nauthor Demo Author\nemail  demo@example.com\ndate   2024-01-02\nname   Demo Plugin\ndesc   Demo description\nurl    https://example.com/demo\n"
	if err := os.WriteFile(filepath.Join(plugin, "plugin.info.txt"), []byte(info), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.PluginDir = pluginDir
	p := New(cfg)
	page, err := p.Render(context.Background(), wiki.DefaultRenderContext(), "~~INFO:syntaxplugins~~")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.Body, "Demo Plugin") {
		t.Errorf("PluginDir not inherited into Render: %s", page.Body)
	}
}

// D#6: Render must not overwrite Config.FootnoteStart with the zero value of
// an unset SetFootnoteStart.
func TestRenderKeepsConfigFootnoteStart(t *testing.T) {
	cfg := DefaultConfig()
	cfg.FootnoteStart = 10
	p := New(cfg)
	page, err := p.Render(context.Background(), wiki.DefaultRenderContext(), "a((note))")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.Body, `id="fnt__10"`) {
		t.Errorf("Config.FootnoteStart was overwritten: %s", page.Body)
	}

	// An explicit SetFootnoteStart still wins.
	p.SetFootnoteStart(20)
	page, err = p.Render(context.Background(), wiki.DefaultRenderContext(), "a((note))")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.Body, `id="fnt__20"`) {
		t.Errorf("SetFootnoteStart did not override: %s", page.Body)
	}
}
