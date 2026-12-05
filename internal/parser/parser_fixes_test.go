package parser

import (
	"context"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

// Control macros are special patterns connected to every lexer mode: they
// emit no output and only flip renderer info flags (Notoc.php/Nocache.php,
// renderer.php::notoc/nocache).
func TestControlMacrosInline(t *testing.T) {
	out, info := New(DefaultConfig()).RenderText("before ~~NOTOC~~ ~~NOCACHE~~ after")
	if strings.Contains(out, "~~NOTOC~~") || strings.Contains(out, "~~NOCACHE~~") {
		t.Errorf("control macros leaked as literal text: %s", out)
	}
	if !strings.Contains(out, "before") || !strings.Contains(out, "after") {
		t.Errorf("text around control macros was lost: %s", out)
	}
	if info.TOCEnabled || info.CacheEnabled {
		t.Errorf("macros did not disable info flags: %+v", info)
	}

	_, plain := New(DefaultConfig()).RenderText("plain")
	if !plain.TOCEnabled || !plain.CacheEnabled {
		t.Errorf("default info flags must be enabled: %+v", plain)
	}

	// nowiki content is protected from inline modes.
	nowiki, info := New(DefaultConfig()).RenderText("<nowiki>~~NOTOC~~</nowiki>")
	if !strings.Contains(nowiki, "~~NOTOC~~") || !info.TOCEnabled {
		t.Errorf("nowiki must keep the macro literal and not disable TOC: %s %+v", nowiki, info)
	}
}

func TestNotocSuppressesTOC(t *testing.T) {
	p := New(DefaultConfig())
	rc := wiki.DefaultRenderContext()
	text := "~~NOTOC~~\n\n====== A ======\n\n====== B ======\n\n====== C ======"
	with, err := p.Render(context.Background(), rc, text)
	if err != nil {
		t.Fatal(err)
	}
	if with.TOC != "" || strings.Contains(with.Body, "<!-- TOC START -->") {
		t.Errorf("~~NOTOC~~ did not suppress the TOC: %s", with.Body)
	}
	without, err := p.Render(context.Background(), rc, strings.TrimPrefix(text, "~~NOTOC~~\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if without.TOC == "" {
		t.Errorf("TOC should be present without ~~NOTOC~~")
	}
}

// ~~INFO:key~~ is a substitution plugin with an inline special pattern:
// text before and after it must survive (as separate paragraphs).
func TestInfoMacroInlineAndKeys(t *testing.T) {
	out, _ := New(DefaultConfig()).RenderText("before ~~INFO:unknown~~ after")
	if !strings.Contains(out, "before") || !strings.Contains(out, "after") {
		t.Errorf("text around ~~INFO~~ was lost: %s", out)
	}
	if !strings.Contains(out, "no info about unknown") {
		t.Errorf("missing PHP default branch: %s", out)
	}
	upper, _ := New(DefaultConfig()).RenderText("~~INFO:UNKNOWN~~")
	if !strings.Contains(upper, "no info about unknown") {
		t.Errorf("INFO key was not lowercased: %s", upper)
	}
	for _, key := range []string{"syntaxmodes", "syntaxtypes", "helpermethods", "hooks", "datetime"} {
		got, _ := New(DefaultConfig()).RenderText("~~INFO:" + key + "~~")
		if strings.Contains(got, "no info about "+key) {
			t.Errorf("known INFO key %q fell into the default branch: %s", key, got)
		}
	}
}

// {{rss>...}} is an inline special pattern; the whole line must not be
// replaced (Rss.php:22).
func TestRSSInlinePreservesSurroundingText(t *testing.T) {
	feed := []byte(`<rss version="2.0"><channel><item><title>Story</title><link>https://example.com/story</link></item></channel></rss>`)
	cfg := DefaultConfig()
	cfg.Lang = "en"
	cfg.FeedFetch = func(string) ([]byte, error) { return feed, nil }
	out, _ := New(cfg).RenderText("before {{rss>https://example.com/feed 1}} after")
	if !strings.Contains(out, `class="rss"`) || !strings.Contains(out, "Story") {
		t.Errorf("RSS feed was not rendered: %s", out)
	}
	if !strings.Contains(out, "before") || !strings.Contains(out, "after") {
		t.Errorf("text around RSS was discarded: %s", out)
	}
}

func TestRSSEmptyFeedIsNotAnError(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Lang = "en"
	cfg.FeedFetch = func(string) ([]byte, error) {
		return []byte(`<rss version="2.0"><channel></channel></rss>`), nil
	}
	out, _ := New(cfg).RenderText("{{rss>https://example.com/empty}}")
	if strings.Contains(out, "error occurred") {
		t.Errorf("successful empty feed reported as failure: %s", out)
	}
	if !strings.Contains(out, `<ul class="rss"></ul>`) {
		t.Errorf("empty feed should render an empty list: %s", out)
	}
}

// conf/acronyms.conf contains "TL;DR"; isWordByte must keep ';' inside the
// scanned acronym token.
func TestAcronymWithSemicolon(t *testing.T) {
	out, _ := New(DefaultConfig()).RenderText("TL;DR")
	if !strings.Contains(out, `<abbr title="Too long; didn&#039;t read">TL;DR</abbr>`) {
		t.Errorf("TL;DR was not recognized as an acronym: %s", out)
	}
}
