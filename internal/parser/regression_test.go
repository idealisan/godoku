package parser

import (
	"context"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

func TestBareWWWLinkNameNoRecursion(t *testing.T) {
	// A bare www URL as an external link name used to be re-classified as
	// another external link whose name was again parsed as a www URL, causing
	// infinite recursion / stack overflow (audit gap #1).
	cfg := DefaultConfig()
	out, _ := New(cfg).RenderText("[[http://example.com|www.example.com/path]]")
	if !strings.Contains(out, `>www.example.com/path</a>`) {
		t.Fatalf("unexpected output: %s", out)
	}
	out2, _ := New(cfg).RenderText("See www.example.com/path now.")
	if !strings.Contains(out2, `href="http://www.example.com/path"`) {
		t.Fatalf("bare www autolink broken: %s", out2)
	}
}

func TestCleanIDDeaccentAndSpecialChars(t *testing.T) {
	cfg := DefaultConfig()
	for in, want := range map[string]string{
		"héllo":               "hello",
		"wörld":               "woerld",
		"a/b:c.d":             "a_b:c.d",
		"javascript:alert(1)": "javascript:alert_1",
	} {
		if got := cleanID(in, cfg); got != want {
			t.Errorf("cleanID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestListDepthClampAndMixedMarkers(t *testing.T) {
	out, _ := New(DefaultConfig()).RenderText("  * a\n      * c\n  * d\n  - e\n    * f")
	if !strings.Contains(out, `<li class="level2">`) {
		t.Errorf("skipped list level was not clamped: %s", out)
	}
	if strings.Count(out, "<ul>") < 1 || !strings.Contains(out, "<ol>") {
		t.Errorf("mixed markers did not split lists: %s", out)
	}
}

func TestTableSpansAndRowFill(t *testing.T) {
	out, _ := New(DefaultConfig()).RenderText("^ H ^\n| a | b |\n| c ||\n| ::: | d |\n| e | f |")
	if !strings.Contains(out, `colspan="2"`) || !strings.Contains(out, `rowspan="2"`) {
		t.Errorf("colspan/rowspan missing: %s", out)
	}

}

func TestCrossLineNowikiAndCode(t *testing.T) {
	out, _ := New(DefaultConfig()).RenderText("<nowiki>\nline1 **bold**\nline2 http://example.com\n</nowiki>\nAfter")
	if strings.Contains(out, "<strong>") || strings.Contains(out, `class="urlextern"`) {
		t.Errorf("nowiki content was formatted: %s", out)
	}
	if !strings.Contains(out, "line1 **bold**\nline2 http://example.com") {
		t.Errorf("cross-line nowiki content lost: %s", out)
	}
}

func TestGeSHiAndFootnoteStaticID(t *testing.T) {
	cfg := DefaultConfig()
	out, _ := New(cfg).RenderText("<code php>\n<?php echo \"hi\"; ?>\n</code>")
	if !strings.Contains(out, `<span class="kw2">`) || !strings.Contains(out, `<span class="st0">`) {
		t.Errorf("GeSHi spans missing: %s", out)
	}
	// PHP's static footnote counter continues across renders in one process.
	p := New(cfg)
	_, _ = p.RenderText("one((a))")
	out2, _ := p.RenderText("two((b))")
	if !strings.Contains(out2, `#fn__2`) {
		t.Errorf("footnote counter did not advance: %s", out2)
	}
}

func TestPageExistsInjection(t *testing.T) {
	p := New(DefaultConfig())
	p.SetPageExists(func(id wiki.PageID) bool { return id == "exists:page" })
	out, _ := p.RenderText("[[exists:page]] [[missing:page]]")
	if !strings.Contains(out, `class="wikilink1" rel=`) && !strings.Contains(out, `class="wikilink1"`) {
		t.Errorf("existing page not wikilink1: %s", out)
	}
	if !strings.Contains(out, `rel="nofollow"`) {
		t.Errorf("missing page not nofollow: %s", out)
	}
}

func TestRenderContextMediaSaltAndTOC(t *testing.T) {
	p := New(DefaultConfig())
	rc := wiki.RenderContext{
		PageID: "docs:page", BaseURL: "/w/", SiteURL: "https://w.example/",
		MediaSalt: "salt", TOPTocLevel: 2, MaxTocLevel: 3, TocMinHeads: 3,
	}
	page, err := p.Render(context.Background(), rc, "====== A ======\n\n===== B =====\n\n===== C =====\n\n===== D =====\n\n{{img.png?50}}")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.Body, "img.png") || page.TOC == "" {
		t.Errorf("unexpected render: %#v", page)
	}
}

func TestUnclosedFormattingDropped(t *testing.T) {
	out, _ := New(DefaultConfig()).RenderText("this is **bold and //italic")
	if strings.Contains(out, "<strong>") || strings.Contains(out, "<em>") {
		t.Errorf("unclosed markers emitted: %s", out)
	}
}

func TestMailtoAndLocalLink(t *testing.T) {
	out, _ := New(DefaultConfig()).RenderText("[[mailto:foo@example.com|mail]] [[#anchor]]")
	if !strings.Contains(out, `href="mailto:&#`) || !strings.Contains(out, `href="#anchor"`) {
		t.Errorf("mailto/locallink broken: %s", out)
	}
}
