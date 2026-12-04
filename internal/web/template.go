package web

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// templateModel carries the data needed to render the default dokuwiki
// template's outer HTML.
type templateModel struct {
	cfg      Config
	pageID   string
	title    string
	body     string
	toc      string
	exists   bool
	modified time.Time
	editor   string
	filePath string
	crumbs   []string
	now      time.Time
	cssSeed  string
	jqSeed   string
}

const (
	defaultCSSSeed = "00000000000000000000000000000000"
	defaultJQSeed  = "00000000000000000000000000000000"
)

func (h *Handler) render(model templateModel) []byte {
	var b strings.Builder
	b.Grow(len(model.body) + 8000)

	base := h.basePath()
	q := func(s string) string { return hsc(s) }
	wl := func(id, do string) string {
		u := base + "doku.php?id=" + q(id)
		if do != "" {
			u += "&amp;do=" + q(do)
		}
		return u
	}

	b.WriteString("<!DOCTYPE html>\n")
	fmt.Fprintf(&b, "<html lang=\"%s\" dir=\"%s\" class=\"no-js\">\n<head>\n", q(model.cfg.Lang), q(model.cfg.Direction))
	fmt.Fprintf(&b, "    <meta charset=\"utf-8\" />\n    <title>%s [%s]</title>\n", q(model.title), stripTags(model.cfg.Title))

	// tpl_metaheaders() — order is significant, see inc/template.php.
	fmt.Fprintf(&b, "    <meta name=\"generator\" content=\"DokuWiki\"/>\n")
	fmt.Fprintf(&b, "<meta name=\"theme-color\" content=\"%s\"/>\n", q(model.cfg.ThemeColor))
	robots := "noindex,nofollow"
	if model.exists {
		robots = "noindex,nofollow" // indexdelay default keeps newly edited pages unindexed
	} else {
		robots = "noindex,follow"
	}
	fmt.Fprintf(&b, "<meta name=\"robots\" content=\"%s\"/>\n", robots)
	keywords := strings.ReplaceAll(model.pageID, ":", ",")
	fmt.Fprintf(&b, "<meta name=\"keywords\" content=\"%s\"/>\n", q(keywords))
	fmt.Fprintf(&b, "<link rel=\"search\" type=\"application/opensearchdescription+xml\" href=\"%slib/exe/opensearch.php\" title=\"%s\"/>\n", base, q(model.cfg.Title))
	fmt.Fprintf(&b, "<link rel=\"start\" href=\"%s\"/>\n", base)
	fmt.Fprintf(&b, "<link rel=\"contents\" href=\"%s\" title=\"Sitemap\"/>\n", wl(model.pageID, "index"))
	fmt.Fprintf(&b, "<link rel=\"manifest\" href=\"%slib/exe/manifest.php\" crossorigin=\"use-credentials\"/>\n", base)
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"application/rss+xml\" title=\"Recent Changes\" href=\"%sfeed.php\"/>\n", base)
	fmt.Fprintf(&b, "<link rel=\"edit\" title=\"Edit this page\" href=\"%s\"/>\n", wl(model.pageID, "edit"))
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"text/html\" title=\"Plain HTML\" href=\"%sdoku.php?do=export_xhtml&amp;id=%s\"/>\n", base, q(model.pageID))
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"text/plain\" title=\"Wiki Markup\" href=\"%sdoku.php?do=export_raw&amp;id=%s\"/>\n", base, q(model.pageID))
	if model.exists {
		fmt.Fprintf(&b, "<link rel=\"canonical\" href=\"http://127.0.0.1:8899/doku.php?id=%s\"/>\n", q(model.pageID))
	}
	fmt.Fprintf(&b, "<link rel=\"stylesheet\" href=\"%slib/exe/css.php?t=%s&amp;tseed=%s\"/>\n", base, q(model.cfg.Template), q(model.cssSeed))

	// Inline script: NS, JSINFO and the no-js -> js replacement.
	ns := getNS(model.pageID)
	fmt.Fprintf(&b, "<script >var NS='%s';", ns)
	js := h.jsInfo(model)
	fmt.Fprintf(&b, "var JSINFO = %s;", js)
	b.WriteString("(function(H){H.className=H.className.replace(/\\bno-js\\b/,'js')})(document.documentElement);</script>\n")
	fmt.Fprintf(&b, "<script src=\"%slib/exe/jquery.php?tseed=%s\" defer=\"defer\"></script>\n", base, q(model.jqSeed))
	fmt.Fprintf(&b, "<script src=\"%slib/exe/js.php?t=%s&amp;tseed=%s\" defer=\"defer\"></script>\n", base, q(model.cfg.Template), q(model.cssSeed))

	b.WriteString("    <meta name=\"viewport\" content=\"width=device-width,initial-scale=1\" />\n")
	fmt.Fprintf(&b, "    <link rel=\"shortcut icon\" href=\"%slib/tpl/%s/images/favicon.ico\" />\n", base, model.cfg.Template)
	fmt.Fprintf(&b, "<link rel=\"apple-touch-icon\" href=\"%slib/tpl/%s/images/apple-touch-icon.png\" />\n", base, model.cfg.Template)
	b.WriteString("    </head>\n\n<body>\n")

	// #dokuwiki__site / #dokuwiki__top — classes come from tpl_classes().
	// The five spaces after tpl_dokuwiki are the three empty slots
	// (loggedIn, home, ...) plus the showSidebar/hasSidebar slots.
	classes := "dokuwiki mode_show tpl_" + model.cfg.Template + "     "
	if !model.exists {
		classes = "dokuwiki mode_show tpl_" + model.cfg.Template + "  notFound   "
	}
	fmt.Fprintf(&b, "    <div id=\"dokuwiki__site\"><div id=\"dokuwiki__top\" class=\"site %s\">\n\n", classes)

	// HEADER
	b.WriteString("        \n<!-- ********** HEADER ********** -->\n<header id=\"dokuwiki__header\"><div class=\"pad group\">\n\n    \n")
	b.WriteString("    <div class=\"headings group\">\n        <ul class=\"a11y skip\">\n            <li><a href=\"#dokuwiki__content\">skip to content</a></li>\n        </ul>\n\n")
	fmt.Fprintf(&b, "        <h1 class=\"logo\"><a href=\"%s\"  accesskey=\"h\" title=\"Home [h]\"><img src=\"%slib/tpl/%s/images/logo.svg\" width=\"1024\" height=\"1024\" alt=\"\" /><span>%s</span></a></h1>\n            </div>\n", wl(model.cfg.StartPage, ""), base, model.cfg.Template, model.cfg.Title)

	b.WriteString("\n    <div class=\"tools group\">\n        <!-- USER TOOLS -->\n        \n        <!-- SITE TOOLS -->\n        <div id=\"dokuwiki__sitetools\">\n            <h3 class=\"a11y\">Site Tools</h3>\n")
	// tpl_searchform()
	fmt.Fprintf(&b, "            <form action=\"%s\" method=\"get\" role=\"search\" class=\"search doku_form\" id=\"dw__search\" accept-charset=\"utf-8\"><input type=\"hidden\" name=\"do\" value=\"search\" /><input type=\"hidden\" name=\"id\" value=\"%s\" /><div class=\"no\"><input name=\"q\" type=\"text\" class=\"edit\" title=\"[F]\" accesskey=\"f\" placeholder=\"Search\" autocomplete=\"on\" id=\"qsearch__in\" value=\"\" /><button value=\"1\" type=\"submit\" title=\"Search\">Search</button><div id=\"qsearch__out\" class=\"ajax_qsearch JSpopup\"></div></div></form>", wl(model.cfg.StartPage, ""), q(model.pageID))
	b.WriteString("            <div class=\"mobileTools\">\n")
	createLabel := "Edit this page"
	if !model.exists {
		createLabel = "Create this page"
	}
	fmt.Fprintf(&b, "                <form action=\"%sdoku.php\" method=\"get\" accept-charset=\"utf-8\"><div class=\"no\"><input type=\"hidden\" name=\"id\" value=\"%s\" /><select name=\"do\" class=\"edit quickselect\" title=\"Tools\"><option value=\"\">Tools</option><optgroup label=\"Page Tools\"><option value=\"edit\">%s</option><option value=\"revisions\">Old revisions</option><option value=\"backlink\">Backlinks</option></optgroup><optgroup label=\"Site Tools\"><option value=\"recent\">Recent Changes</option><option value=\"media\">Media Manager</option><option value=\"index\">Sitemap</option></optgroup></select><button type=\"submit\">&gt;</button></div></form>", base, q(model.pageID), createLabel)
	b.WriteString("            </div>\n            <ul>\n")
	fmt.Fprintf(&b, "                <li class=\"action recent\"><a href=\"%s\" title=\"Recent Changes [r]\" rel=\"nofollow\" accesskey=\"r\">Recent Changes</a></li>", wl(model.pageID, "recent"))
	mediaNS := strings.ReplaceAll(escapeAttr(ns), ":", "%3A")
	fmt.Fprintf(&b, "<li class=\"action media\"><a href=\"%sdoku.php?id=%s&amp;do=media&amp;ns=%s\" title=\"Media Manager\" rel=\"nofollow\">Media Manager</a></li>", base, q(model.pageID), mediaNS)
	fmt.Fprintf(&b, "<li class=\"action index\"><a href=\"%s\" title=\"Sitemap [x]\" rel=\"nofollow\" accesskey=\"x\">Sitemap</a></li>            </ul>\n", wl(model.pageID, "index"))
	b.WriteString("        </div>\n\n    </div>\n\n    <!-- BREADCRUMBS -->\n            <div class=\"breadcrumbs\">\n                                        <div class=\"trace\">")
	if len(model.crumbs) > 0 {
		b.WriteString("<span class=\"bchead\">Trace:</span>")
		for i, crumb := range model.crumbs {
			b.WriteString(" <span class=\"bcsep\">•</span> ")
			last := i == len(model.crumbs)-1
			if last {
				b.WriteString("<span class=\"curid\">")
			}
			fmt.Fprintf(&b, "<bdi><a href=\"%s\"  class=\"breadcrumbs\" title=\"%s\">%s</a></bdi>", wl(crumb, ""), q(crumb), q(noNSorNS(crumb)))
			if last {
				b.WriteString("</span>")
			}
		}
	} else {
		b.WriteString("<span class=\"bchead\">Trace:</span>")
	}
	b.WriteString("</div>\n                    </div>\n    \n    <hr class=\"a11y\" />\n</div></header><!-- /header -->\n\n")

	// WRAPPER / CONTENT
	b.WriteString("        <div class=\"wrapper group\">\n\n            \n            <!-- ********** CONTENT ********** -->\n            <main id=\"dokuwiki__content\"><div class=\"pad group\">\n                \n")
	fmt.Fprintf(&b, "                <div class=\"pageId\"><span>%s</span></div>\n\n", q(model.pageID))
	b.WriteString("                <div class=\"page group\">\n                                                            <!-- wikipage start -->")
	b.WriteString(model.body)
	b.WriteString("                    <!-- wikipage stop -->\n                                    </div>\n\n")

	// docInfo (tpl_pageinfo)
	b.WriteString("                <div class=\"docInfo\">")
	if model.exists {
		fmt.Fprintf(&b, "<bdi>%s</bdi> · Last modified: <time datetime=\"%s\">%s</time> by <bdi>%s</bdi>", q(model.filePath), iso8601(model.modified), dateFormat(model.modified), q(model.editor))
	}
	b.WriteString("</div>\n\n                \n                <hr class=\"a11y\" />\n            </div></main><!-- /content -->\n\n")

	// PAGE TOOLS
	b.WriteString("            <!-- PAGE ACTIONS -->\n            <nav id=\"dokuwiki__pagetools\" aria-labelledby=\"dokuwiki__pagetools__heading\">\n                <h3 class=\"a11y\" id=\"dokuwiki__pagetools__heading\">Page Tools</h3>\n                <div class=\"tools\">\n                    <ul>\n")
	b.WriteString(pageTools(model, wl))
	b.WriteString("                    </ul>\n                </div>\n            </nav>\n        </div><!-- /wrapper -->\n\n")

	// FOOTER
	b.WriteString("        \n<!-- ********** FOOTER ********** -->\n<footer id=\"dokuwiki__footer\"><div class=\"pad\">\n")
	b.WriteString("    <div class=\"license\">Except where otherwise noted, content on this wiki is licensed under the following license: <bdi><a href=\"https://creativecommons.org/licenses/by-nc-sa/4.0/deed.en\" rel=\"license\" class=\"urlextern\">CC Attribution-Noncommercial-Share Alike 4.0 International</a></bdi></div>\n")
	b.WriteString("    <div class=\"buttons\">\n")
	b.WriteString("        <a href=\"https://creativecommons.org/licenses/by-nc-sa/4.0/deed.en\" rel=\"license\"><img src=\"/lib/images/license/button/cc-by-nc-sa.png\" alt=\"CC Attribution-Noncommercial-Share Alike 4.0 International\" /></a>")
	for _, btn := range []struct{ href, src, alt, title, wh string }{
		{"https://www.dokuwiki.org/donate", "/lib/tpl/dokuwiki/images/button-donate.gif", "Donate", "Donate", "width=\"80\" height=\"15\""},
		{"https://php.net", "/lib/tpl/dokuwiki/images/button-php.gif", "Powered by PHP", "Powered by PHP", "width=\"80\" height=\"15\""},
		{"//validator.w3.org/check/referer", "/lib/tpl/dokuwiki/images/button-html5.png", "Valid HTML5", "Valid HTML5", "width=\"80\" height=\"15\""},
		{"//jigsaw.w3.org/css-validator/check/referer?profile=css3", "/lib/tpl/dokuwiki/images/button-css.png", "Valid CSS", "Valid CSS", "width=\"80\" height=\"15\""},
		{"https://dokuwiki.org/", "/lib/tpl/dokuwiki/images/button-dw.png", "Driven by DokuWiki", "Driven by DokuWiki", "width=\"80\" height=\"15\""},
	} {
		_ = btn.wh
		if strings.Contains(btn.src, "button-dw") {
			fmt.Fprintf(&b, "        <a href=\"%s\" title=\"%s\" ><img\n            src=\"%s\" %s\n            alt=\"%s\" /></a>\n", btn.href, btn.title, base+strings.TrimPrefix(btn.src, "/"), btn.wh, btn.alt)
		} else {
			fmt.Fprintf(&b, "        <a href=\"%s\" title=\"%s\" ><img\n            src=\"%s\" %s alt=\"%s\" /></a>\n", btn.href, btn.title, base+strings.TrimPrefix(btn.src, "/"), btn.wh, btn.alt)
		}
	}
	b.WriteString("    </div>\n\n    </div></footer><!-- /footer -->\n    </div></div><!-- /site -->\n\n")

	// Indexer web bug + screen mode helper
	fmt.Fprintf(&b, "    <div class=\"no\"><img src=\"%slib/exe/taskrunner.php?id=%s&amp;%d\" width=\"2\" height=\"1\" alt=\"\" /></div>\n", base, rawurlencodePath(model.pageID), model.now.Unix())
	b.WriteString("    <div id=\"screen__mode\" class=\"no\"></div></body>\n</html>\n")
	return []byte(b.String())
}

func (h *Handler) basePath() string {
	if h.cfg.BasePath == "" {
		return "/"
	}
	p := h.cfg.BasePath
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p
}

// jsInfo renders the JSINFO object in the same key order as PHP's jsinfo().
func (h *Handler) jsInfo(m templateModel) string {
	ns := getNS(m.pageID)
	return fmt.Sprintf(`{"id":%q,"namespace":%q,"ACT":"show","useHeadingNavigation":0,"useHeadingContent":0}`, m.pageID, ns)
}

func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func escapeAttr(s string) string { return hsc(s) }

func iso8601(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05-0700") }

func dateFormat(t time.Time) string { return t.UTC().Format("2006/01/02 15:04") }

// pageTools emits the four <li> items of the PageMenu in the same order and
// with the same inline SVG icons as the PHP reference.
func pageTools(m templateModel, wl func(id, do string) string) string {
	type item struct {
		class, do, key, label, svg string
	}
	editLabel := "Edit this page"
	if !m.exists {
		editLabel = "Create this page"
	}
	items := []item{
		{"edit", "edit", "e", editLabel, svgEdit},
		{"revs", "revisions", "o", "Old revisions", svgRevs},
		{"backlink", "backlink", "", "Backlinks", svgBacklink},
		{"top", "", "t", "Back to top", svgTop},
	}
	if !m.exists {
		items[0].class = "create"
		items[0].svg = svgCreate
	}
	var b strings.Builder
	for i, it := range items {
		if i == 0 {
			b.WriteString("                        ")
		}
		href := "#dokuwiki__top"
		if it.do != "" {
			href = wl(m.pageID, it.do)
		}
		title := it.label
		if it.class == "top" {
			href = "#dokuwiki__top"
		}
		b.WriteString(`<li class="` + it.class + `"><a href="` + href + `" title="` + title)
		if it.key != "" {
			b.WriteString(" [" + it.key + "]")
		}
		b.WriteString(`" rel="nofollow"`)
		if it.key != "" {
			b.WriteString(` accesskey="` + it.key + `"`)
		}
		b.WriteString("><span>" + it.label + "</span>" + it.svg + "</a></li>")
	}
	return b.String()
}

const (
	svgEdit     = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M20.71 7.04c.39-.39.39-1.04 0-1.41l-2.34-2.34c-.37-.39-1.02-.39-1.41 0l-1.84 1.83 3.75 3.75M3 17.25V21h3.75L17.81 9.93l-3.75-3.75L3 17.25z"/></svg>`
	svgRevs     = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M11 7v5.11l4.71 2.79.79-1.28-4-2.37V7m0-5C8.97 2 5.91 3.92 4.27 6.77L2 4.5V11h6.5L5.75 8.25C6.96 5.73 9.5 4 12.5 4a7.5 7.5 0 0 1 7.5 7.5 7.5 7.5 0 0 1-7.5 7.5c-3.27 0-6.03-2.09-7.06-5h-2.1c1.1 4.03 4.77 7 9.16 7 5.24 0 9.5-4.25 9.5-9.5A9.5 9.5 0 0 0 12.5 2z"/></svg>`
	svgBacklink = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M10.59 13.41c.41.39.41 1.03 0 1.42-.39.39-1.03.39-1.42 0a5.003 5.003 0 0 1 0-7.07l3.54-3.54a5.003 5.003 0 0 1 7.07 0 5.003 5.003 0 0 1 0 7.07l-1.49 1.49c.01-.82-.12-1.64-.4-2.42l.47-.48a2.982 2.982 0 0 0 0-4.24 2.982 2.982 0 0 0-4.24 0l-3.53 3.53a2.982 2.982 0 0 0 0 4.24m2.82-4.24c.39-.39 1.03-.39 1.42 0a5.003 5.003 0 0 1 0 7.07l-3.54 3.54a5.003 5.003 0 0 1-7.07 0 5.003 5.003 0 0 1 0-7.07l1.49-1.49c-.01.82.12 1.64.4 2.43l-.47.47a2.982 2.982 0 0 0 0 4.24 2.982 2.982 0 0 0 4.24 0l3.53-3.53a2.982 2.982 0 0 0 0-4.24.973.973 0 0 1 0-1.42z"/></svg>`
	svgTop      = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M13 20h-2V8l-5.5 5.5-1.42-1.42L12 4.16l7.92 7.92-1.42 1.42L13 8v12z"/></svg>`
	svgCreate   = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" height="24" width="24"><path d="M13.118 16.118h3v-3h2v3h3v2h-3v3h-2v-3h-3zM20.71 7.04c.39-.39.39-1.04 0-1.41l-2.34-2.34c-.37-.39-1.02-.39-1.41 0l-1.84 1.83 3.75 3.75M3 17.25V21h3.75L17.81 9.93l-3.75-3.75z"/></svg>`
)

// sortStrings is used to keep attribute order deterministic when tests
// marshal extra JSINFO fields.
func sortStrings(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
