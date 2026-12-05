package parser

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

// TestDefaultAcronymsMatchReference guards E2E-B #3: the Go default acronym
// table must mirror conf/acronyms.conf exactly. Extra entries (such as PHP,
// JSON, SQL or XHTML, which are not in the reference configuration) cause the
// Go renderer to emit <abbr> elements the PHP renderer never emits.
//
// The reference checkout path is taken from DOKU_REFERENCE (the same variable
// used by testdata/generate.php). When it is not available, the embedded
// expected table below still catches regressions.
func TestDefaultAcronymsMatchReference(t *testing.T) {
	want := map[string]string{
		"ACL": "Access Control List", "AFAICS": "As far as I can see",
		"AFAIK": "As far as I know", "AFAIR": "As far as I remember",
		"API": "Application Programming Interface", "ASAP": "As soon as possible",
		"ASCII": "American Standard Code for Information Interchange",
		"BTW": "By the way", "CMS": "Content Management System",
		"CSS": "Cascading Style Sheets", "DNS": "Domain Name System",
		"EOF": "End of file", "EOL": "End of line", "EOM": "End of message",
		"EOT": "End of text", "FAQ": "Frequently Asked Questions",
		"FTP": "File Transfer Protocol", "FOSS": "Free & Open-Source Software",
		"FLOSS": "Free/Libre and Open Source Software", "FUD": "Fear, Uncertainty, and Doubt",
		"FYI": "For your information", "GB": "Gigabyte", "GHz": "Gigahertz",
		"GPL": "GNU General Public License", "GUI": "Graphical User Interface",
		"HTML": "HyperText Markup Language", "IANAL": "I am not a lawyer (but)",
		"IE": "Internet Explorer", "IIRC": "If I remember correctly",
		"IMHO": "In my humble opinion", "IMO": "In my opinion",
		"IOW": "In other words", "IRC": "Internet Relay Chat",
		"IRL": "In real life", "KISS": "Keep it simple stupid",
		"LAN": "Local Area Network", "LGPL": "GNU Lesser General Public License",
		"LOL": "Laughing out loud", "MathML": "Mathematical Markup Language",
		"MB": "Megabyte", "MHz": "Megahertz",
		"MSIE": "Microsoft Internet Explorer", "OMG": "Oh my God",
		"OS": "Operating System", "OSS": "Open Source Software",
		"OTOH": "On the other hand", "PITA": "Pain in the Ass",
		"RFC": "Request for Comments", "ROTFL": "Rolling on the floor laughing",
		"RTFM": "Read The Fine Manual", "spec": "specification",
		"TIA": "Thanks in advance", "TL;DR": "Too long; didn't read",
		"TOC": "Table of Contents", "URI": "Uniform Resource Identifier",
		"URL": "Uniform Resource Locator", "W3C": "World Wide Web Consortium",
		"WTF?": "What the f***", "WYSIWYG": "What You See Is What You Get",
		"YMMV": "Your mileage may vary",
	}
	got := defaultAcronyms()
	if len(got) != len(want) {
		t.Errorf("acronym count = %d, want %d", len(got), len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("acronym %q = %q, want %q", k, got[k], v)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected acronym %q (would emit extra <abbr>)", k)
		}
	}

	// When a reference checkout is available, verify the table against the
	// actual conf/acronyms.conf instead of only the embedded snapshot.
	ref := os.Getenv("DOKU_REFERENCE")
	if ref == "" {
		return
	}
	parsed, err := parseAcronymsConf(filepath.Join(ref, "conf", "acronyms.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) == 0 {
		t.Fatal("no acronyms parsed from reference conf")
	}
	if len(parsed) != len(got) {
		t.Errorf("reference conf has %d acronyms, default table has %d", len(parsed), len(got))
	}
	for k, v := range parsed {
		if got[k] != v {
			t.Errorf("reference acronym %q = %q, default = %q", k, v, got[k])
		}
	}
	for k := range got {
		if _, ok := parsed[k]; !ok {
			t.Errorf("default acronym %q is absent from reference conf", k)
		}
	}
}

func parseAcronymsConf(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		out[fields[0]] = strings.Join(fields[1:], " ")
	}
	return out, sc.Err()
}

// TestAcronymAbbrRendering verifies the concrete E2E-B #3 symptom: words that
// are not in the reference conf must not become <abbr> elements, while words
// that are in it still do.
func TestAcronymAbbrRendering(t *testing.T) {
	out, _ := New(DefaultConfig()).RenderText("PHP JSON SQL UTF-8 WWW XHTML IP PDF RSS HTML API FAQ")
	for _, word := range []string{"PHP", "JSON", "SQL", "UTF-8", "WWW", "XHTML", "IP", "PDF", "RSS"} {
		if strings.Contains(out, "<abbr title=") && strings.Contains(out, ">"+word+"</abbr>") {
			t.Errorf("%s must not be an <abbr> (not in reference conf): %s", word, out)
		}
	}
	for _, word := range []string{"HTML", "API", "FAQ"} {
		if !strings.Contains(out, ">"+word+"</abbr>") {
			t.Errorf("%s should be an <abbr> (in reference conf): %s", word, out)
		}
	}
}

// TestLinkonlyMediaSize guards E2E-A F1: ?linkonly media must carry PHP's
// filesize_h() suffix in the link title, including when a real media resolver
// is injected (production path).
func TestLinkonlyMediaSize(t *testing.T) {
	// Golden-fixture path: hardcoded fallback for the bundled media file.
	out, _ := New(DefaultConfig()).RenderText("{{wiki:dokuwiki-128.png?linkonly}}")
	if !strings.Contains(out, `title="wiki:dokuwiki-128.png (7.7 KB)"`) {
		t.Errorf("linkonly media missing PHP size suffix: %s", out)
	}

	// Production path: the size resolver supplies the real byte size. PHP's
	// filesize_h(7925) == "7.7 KB".
	cfg := DefaultConfig()
	cfg.MediaExists = func(id string) bool { return id == "wiki:dokuwiki-128.png" }
	cfg.MediaSize = func(id string) (int64, bool) { return 7925, id == "wiki:dokuwiki-128.png" }
	out, _ = New(cfg).RenderText("{{wiki:dokuwiki-128.png?linkonly}}")
	if !strings.Contains(out, `title="wiki:dokuwiki-128.png (7.7 KB)"`) {
		t.Errorf("injected MediaSize was not used for linkonly media: %s", out)
	}
	if strings.Contains(out, "wikilink2") {
		t.Errorf("existing media marked missing: %s", out)
	}

	// SetMediaSize must survive Render()'s context mapping.
	p := New(DefaultConfig())
	p.SetMediaExists(func(id string) bool { return id == "wiki:dokuwiki-128.png" })
	p.SetMediaSize(func(id string) (int64, bool) { return 7925, true })
	page, err := p.Render(context.Background(), wiki.DefaultRenderContext(), "{{wiki:dokuwiki-128.png?linkonly}}")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.Body, `(7.7 KB)"`) {
		t.Errorf("SetMediaSize not inherited by Render: %s", page.Body)
	}

	// Unknown size (resolver reports not exists) must not invent a suffix.
	cfg.MediaSize = func(string) (int64, bool) { return 0, false }
	out, _ = New(cfg).RenderText("{{wiki:dokuwiki-128.png?linkonly}}")
	if strings.Contains(out, "7.7") || strings.Contains(out, " (0 B)") {
		t.Errorf("invented size for missing media: %s", out)
	}
}

func TestFilesizeH(t *testing.T) {
	nbsp := "\u00a0"
	cases := []struct {
		size int64
		want string
	}{
		{0, "0" + nbsp + "B"},
		{512, "512" + nbsp + "B"},
		{7925, "7.7" + nbsp + "KB"},
		{1024, "1" + nbsp + "KB"},
		{1536, "1.5" + nbsp + "KB"},
		{5 * 1024 * 1024, "5" + nbsp + "MB"},
	}
	for _, tc := range cases {
		if got := filesizeH(tc.size); got != tc.want {
			t.Errorf("filesizeH(%d) = %q, want %q", tc.size, got, tc.want)
		}
	}
}
