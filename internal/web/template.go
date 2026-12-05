package web

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// templateModel carries the data needed to render the default dokuwiki
// template's outer HTML.
type templateModel struct {
	cfg         Config
	baseURL     string // absolute base URL (for canonical links)
	siteURL     string // absolute wiki root (for the start page canonical link)
	act         string // the cleaned action name (mode_xxx class)
	pageID      string
	title       string
	body        string
	exists      bool
	isHome      bool
	hasSidebar  bool
	showSidebar bool
	sidebarBody string
	modified    time.Time
	editor      string
	filePath    string
	lockedBy    string // lock owner shown in docInfo (PHP tpl_pageinfo)
	crumbs      []string
	now         time.Time
	cssSeed     string
	jqSeed      string
	loggedIn    bool
	principal   wiki.Principal
	sectok      string // security token for user-tools logout form
	rev         string // request revision ($REV); canonical is omitted when set
	messages    []templateMsg
	// titleID overrides the page id used for the <title>. The media detail
	// template (lib/tpl/dokuwiki/detail.php) uses the media id there, while
	// the rest of the page keeps the referring page id.
	titleID string
	// searchQuery is the raw search query ($QUERY). It fills the qsearch
	// input, the feed.php?mode=search alternate link and is used by
	// tpl_pagetitle() for the search action.
	searchQuery string
	// detailModel carries the media detail template's data when act=="detail".
	// PHP's lib/tpl/dokuwiki/detail.php replaces the normal wikipage block
	// with the image, its metadata list and the DetailMenu.
	detailModel *detailModel
	// exportShell selects the export_xhtml document wrapper: PHP's Export
	// action emits a bare <!DOCTYPE html> shell around the rendered page
	// (no sidebar, breadcrumbs, user tools or taskrunner web-bug).
	exportShell bool
}

type templateMsg struct {
	kind string // info, error, success, notify
	text string
}

// detailModel holds the media fields rendered by lib/tpl/dokuwiki/detail.php.
type detailModel struct {
	mediaID    string // clean media id ($IMG), used for the pageId/title
	fileName   string // basename of the media file
	format     string // human-readable format (PNG, JPEG, ...)
	niceSize   string // PHP's File.NiceSize (e.g. "8KB")
	width      int
	height     int
	date       time.Time
	origURL    string   // ml($IMG, ['cache'=>...]) link to the original
	scaledURL  string   // ml($IMG, w=900&h=700&fit=1&tok=...) resized src
	references []string // page ids that reference the media (may be empty)
	error      string   // localized error message, empty on success
}

func (h *Handler) render(model templateModel) []byte {
	var b strings.Builder
	b.Grow(len(model.body) + 8000)

	base := h.basePath()
	q := hsc
	wl := func(id, do string) string { return h.wl(id, do, "&amp;") }
	act := model.act
	if act == "" {
		act = "show"
	}
	isDetail := act == "detail"

	b.WriteString("<!DOCTYPE html>\n")
	if model.exportShell {
		// inc/Action/Export.php: export_xhtml wraps the rendered page in a
		// minimal document. The head is tpl_metaheaders() output; the body
		// is a single <div class="dokuwiki export"> around the wikipage and
		// its TOC (the caller supplies both in model.body).
		fmt.Fprintf(&b, "<html lang=\"%s\" dir=\"%s\">\n<head>\n", q(model.cfg.Lang), q(model.cfg.Direction))
		fmt.Fprintf(&b, "  <meta charset=\"utf-8\" />\n")
		fmt.Fprintf(&b, "  <title>%s</title>\n", q(model.pageID))
		b.WriteString(h.exportMetaHeaders(model, act))
		b.WriteString("</head>\n<body>\n<div class=\"dokuwiki export\">\n")
		// PHP's tpl_toc(true) starts directly with "<!-- TOC START -->";
		// the parser renderer adds template indentation whitespace.
		b.WriteString(strings.TrimLeft(model.body, " \t\n"))
		b.WriteString("</div>\n</body>\n</html>\n")
		return []byte(b.String())
	}
	fmt.Fprintf(&b, "<html lang=\"%s\" dir=\"%s\" class=\"no-js\">\n<head>\n", q(model.cfg.Lang), q(model.cfg.Direction))
	fmt.Fprintf(&b, "    <meta charset=\"utf-8\" />\n")
	// tpl_pagetitle() prepends a pencil to edit titles and uses action labels
	// for recent/index/backlink/search. See inc/template.php.
	title := model.title
	switch act {
	case "edit", "preview":
		title = "✎ " + model.pageID
	case "recent":
		title = model.pageID + " - Recent Changes"
	case "backlink":
		title = model.pageID + " - Backlinks"
	case "index", "sitemap":
		title = "Sitemap"
	case "search":
		title = "Search"
	}
	if isDetail {
		// lib/tpl/dokuwiki/detail.php uses a multi-line <title> with the
		// media headline and indented [WikiTitle] on its own line. The
		// headline is the media id, not the referring page id.
		detailTitle := title
		if model.titleID != "" {
			detailTitle = model.titleID
		}
		fmt.Fprintf(&b, "    <title>\n        %s        [%s]\n    </title>\n", q(detailTitle), stripTags(model.cfg.Title))
	} else {
		fmt.Fprintf(&b, "    <title>%s [%s]</title>\n", q(title), stripTags(model.cfg.Title))
	}

	// tpl_metaheaders() — order is significant, see inc/template.php.
	fmt.Fprintf(&b, "    <meta name=\"generator\" content=\"DokuWiki\"/>\n")
	fmt.Fprintf(&b, "<meta name=\"theme-color\" content=\"%s\"/>\n", q(model.cfg.ThemeColor))
	// PHP: robots are index,follow only for an old enough, visible "show"
	// page (or the media detail view). A missing "show" page uses
	// noindex,follow; every other action is noindex,nofollow.
	robots := "noindex,nofollow"
	if isDetail {
		// tpl_metaheaders(): DOKU_MEDIADETAIL forces index,follow.
		robots = "index,follow"
	} else if act == "show" && model.exists {
		if time.Since(model.modified) >= model.cfg.IndexDelay {
			robots = "index,follow"
		}
	} else if act == "show" && !model.exists {
		robots = "noindex,follow"
	}
	fmt.Fprintf(&b, "<meta name=\"robots\" content=\"%s\"/>\n", robots)
	// keywords are emitted for show/export_xhtml, including a missing show
	// page (PHP str_replace(':', ',', $ID) needs no existing metadata).
	// detail and every other action omit them entirely.
	if (act == "show" || act == "export_xhtml") && !isDetail {
		keywords := strings.ReplaceAll(model.pageID, ":", ",")
		fmt.Fprintf(&b, "<meta name=\"keywords\" content=\"%s\"/>\n", q(keywords))
	}
	fmt.Fprintf(&b, "<link rel=\"search\" type=\"application/opensearchdescription+xml\" href=\"%slib/exe/opensearch.php\" title=\"%s\"/>\n", base, q(model.cfg.Title))
	fmt.Fprintf(&b, "<link rel=\"start\" href=\"%s\"/>\n", base)
	fmt.Fprintf(&b, "<link rel=\"contents\" href=\"%s\" title=\"Sitemap\"/>\n", wl(model.pageID, "index"))
	fmt.Fprintf(&b, "<link rel=\"manifest\" href=\"%slib/exe/manifest.php\" crossorigin=\"use-credentials\"/>\n", base)
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"application/rss+xml\" title=\"Recent Changes\" href=\"%sfeed.php\"/>\n", base)
	// PHP emits the "edit this page" alternate on show/search actions when
	// $INFO['writable'] is set. With ACL disabled auth_quickaclcheck() returns
	// AUTH_UPLOAD, so even a missing page is writable (and its permalink is
	// still editable).
	if act == "show" || act == "search" {
		writable := model.exists || model.cfg.Auth == nil
		if !writable && model.cfg.Auth != nil {
			writable = model.cfg.Auth.CheckAccess(context.Background(), wiki.PageID(model.pageID), wiki.Principal{}) >= 2
		}
		if writable {
			fmt.Fprintf(&b, "<link rel=\"edit\" title=\"Edit this page\" href=\"%s\"/>\n", wl(model.pageID, "edit"))
		}
	}
	// tpl_metaheaders(): search results expose an RSS feed for the query.
	if act == "search" {
		fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"application/rss+xml\" title=\"Search Result\" href=\"%sfeed.php?mode=search&amp;q=%s\"/>\n", base, q(model.searchQuery))
	}
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"text/html\" title=\"Plain HTML\" href=\"%sdoku.php?do=export_xhtml&amp;id=%s\"/>\n", base, q(model.pageID))
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"text/plain\" title=\"Wiki Markup\" href=\"%sdoku.php?do=export_raw&amp;id=%s\"/>\n", base, q(model.pageID))
	// PHP emits canonical in the same block as the robots rules:
	// ($ACT=='show'||$ACT=='export_xhtml') && !$REV && $INFO['exists'].
	if (act == "show" || act == "export_xhtml") && model.rev == "" && model.exists {
		canonical := h.baseURL + "doku.php?id=" + wlEncode(model.pageID)
		if model.pageID == model.cfg.StartPage {
			canonical = model.siteURL
		}
		fmt.Fprintf(&b, "<link rel=\"canonical\" href=\"%s\"/>\n", q(canonical))
	}
	cssSeed := model.cssSeed
	if isDetail && h.cfg.TCSSeed == "" {
		// lib/exe/detail.php does not include doku.php, so $updateVersion is
		// undefined and PHP concatenates an empty string before the mtimes.
		cssSeed = h.phpDetailTseed()
	}
	fmt.Fprintf(&b, "<link rel=\"stylesheet\" href=\"%slib/exe/css.php?t=%s&amp;tseed=%s\"/>\n", base, q(model.cfg.Template), q(cssSeed))

	// Inline script: NS, JSINFO and the no-js -> js replacement.
	ns := getNS(model.pageID)
	// lib/exe/detail.php sets $ACT='show' and $INFO['namespace']='' through
	// mediainfo() (the global $NS is unset), so the head script uses those
	// values even though the body renders the detail template.
	headNS := ns
	headAct := act
	if isDetail {
		headNS = ""
		headAct = "show"
	}
	fmt.Fprintf(&b, "<script >var NS='%s';", headNS)
	// PHP tpl_metaheaders() emits var SIG with the toolbar signature when a
	// user is logged in via REMOTE_USER (inc/toolbar.php:toolbar_signature).
	if model.loggedIn && model.principal.User != "" {
		fmt.Fprintf(&b, "var SIG=%s;", toolbarSignature(model.principal))
	}
	js := h.jsInfo(model, headAct)
	fmt.Fprintf(&b, "var JSINFO = %s;", js)
	b.WriteString("(function(H){H.className=H.className.replace(/\\bno-js\\b/,'js')})(document.documentElement);</script>\n")
	fmt.Fprintf(&b, "<script src=\"%slib/exe/jquery.php?tseed=%s\" defer=\"defer\"></script>\n", base, q(model.jqSeed))
	fmt.Fprintf(&b, "<script src=\"%slib/exe/js.php?t=%s&amp;tseed=%s\" defer=\"defer\"></script>\n", base, q(model.cfg.Template), q(cssSeed))

	fmt.Fprintf(&b, "    <meta name=\"viewport\" content=\"width=device-width,initial-scale=1\" />\n")
	// tpl_favicon / tpl_includeFile: scanning order matches inc/template.php.
	favicon := h.assetLookup("favicon.ico")
	apple := h.assetLookup("apple-touch-icon.png")
	fmt.Fprintf(&b, "    <link rel=\"shortcut icon\" href=\"%s\" />\n", favicon)
	fmt.Fprintf(&b, "<link rel=\"apple-touch-icon\" href=\"%s\" />\n", apple)
	b.WriteString("    </head>\n\n<body>\n")

	// lib/tpl/dokuwiki/detail.php uses a different wrapper (with an id) and
	// separates the content from the page tools with an <hr class="a11y" />.
	detail := model.detailModel != nil
	// #dokuwiki__site / #dokuwiki__top — classes come from tpl_classes()
	// (six space-separated slots: loggedIn, notFound, home) followed by
	// the two sidebar slots added by the default template.
	loggedIn := ""
	if model.loggedIn {
		loggedIn = "loggedIn"
	}
	notFound := ""
	home := ""
	if !model.exists {
		notFound = "notFound"
	}
	if model.isHome {
		home = "home"
	}
	// tpl_classes() uses implode(' ', [...]) with no trailing space.
	classes := "dokuwiki mode_" + act + " tpl_" + model.cfg.Template + " " +
		loggedIn + " " + notFound + " " + home
	if model.showSidebar {
		classes += "showSidebar "
	} else {
		classes += " "
	}
	if model.hasSidebar {
		classes += "hasSidebar "
	} else {
		classes += " "
	}
	if detail {
		// PHP detail.php does not call tpl_classes(): it hardcodes the class
		// string with an empty $ACT slot.
		classes = "dokuwiki mode_ tpl_" + model.cfg.Template + "   "
	}
	fmt.Fprintf(&b, "    <div id=\"dokuwiki__site\"><div id=\"dokuwiki__top\" class=\"site %s\">\n\n", classes)

	// HEADER
	b.WriteString("        \n<!-- ********** HEADER ********** -->\n<header id=\"dokuwiki__header\"><div class=\"pad group\">\n\n    \n")
	b.WriteString("    <div class=\"headings group\">\n        <ul class=\"a11y skip\">\n            <li><a href=\"#dokuwiki__content\">skip to content</a></li>\n        </ul>\n\n")
	logo := h.logo()
	fmt.Fprintf(&b, "        <h1 class=\"logo\"><a href=\"%s\"  accesskey=\"h\" title=\"Home [h]\"><img src=\"%s\" width=\"1024\" height=\"1024\" alt=\"\" /><span>%s</span></a></h1>\n            </div>\n", wl(model.cfg.StartPage, ""), logo, q(model.cfg.Title))
	if model.cfg.Tagline != "" {
		fmt.Fprintf(&b, "        <p class=\"claim\">%s</p>\n", q(model.cfg.Tagline))
	}

	b.WriteString("\n    <div class=\"tools group\">\n        <!-- USER TOOLS -->\n")
	if model.cfg.UseACL || model.loggedIn {
		// PHP's UserMenu (Profile/Admin/Register/Login) with the inline SVG
		// icons from lib/images/menu and a sectok-protected logout link.
		b.WriteString("            <div id=\"dokuwiki__usertools\">\n                <h3 class=\"a11y\">User Tools</h3>\n                <ul>\n")
		if model.loggedIn && model.principal.User != "" {
			name := model.principal.Name
			user := model.principal.User
			if name == "" {
				fmt.Fprintf(&b, "                    <li class=\"user\">Logged in as: <bdi>%s</bdi></li>\n", q(user))
			} else {
				fmt.Fprintf(&b, "                    <li class=\"user\">Logged in as: <bdi>%s</bdi> (<bdi>%s</bdi>)</li>\n", q(name), q(user))
			}
			fmt.Fprintf(&b, "                    <li class=\"action profile\"><a href=\"%s\" title=\"Update Profile\" rel=\"nofollow\" accesskey=\"p\"><span>Update Profile</span>%s</a></li>\n", wl(model.pageID, "profile"), svgUserProfile)
			if model.principal.Admin {
				fmt.Fprintf(&b, "                    <li class=\"action admin\"><a href=\"%s\" title=\"Admin\" rel=\"nofollow\"><span>Admin</span>%s</a></li>\n", wl(model.pageID, "admin"), svgUserAdmin)
			}
			// tpl_usertools(): a plain <a href=...&do=logout&sectok=...>.
			fmt.Fprintf(&b, "                    <li class=\"action logout\"><a href=\"%s&amp;sectok=%s\" title=\"Log Out\" rel=\"nofollow\"><span>Log Out</span>%s</a></li>\n",
				wl(model.pageID, "logout"), q(model.sectok), svgUserLogout)
		} else {
			if model.cfg.actionOK("register") {
				fmt.Fprintf(&b, "                    <li class=\"action register\"><a href=\"%s\" title=\"Register\" rel=\"nofollow\"><span>Register</span>%s</a></li>\n", wl(model.pageID, "register"), svgUserRegister)
			}
			fmt.Fprintf(&b, "                    <li class=\"action login\"><a href=\"%s&amp;sectok=%s\" title=\"Log In\" rel=\"nofollow\"><span>Log In</span>%s</a></li>\n", wl(model.pageID, "login"), q(model.sectok), svgUserLogin)
		}
		b.WriteString("                </ul>\n            </div>\n")
	} else {
		b.WriteString("        \n")
	}
	b.WriteString("        <!-- SITE TOOLS -->\n        <div id=\"dokuwiki__sitetools\">\n            <h3 class=\"a11y\">Site Tools</h3>\n")
	// tpl_searchform()
	fmt.Fprintf(&b, "            <form action=\"%s\" method=\"get\" role=\"search\" class=\"search doku_form\" id=\"dw__search\" accept-charset=\"utf-8\"><input type=\"hidden\" name=\"do\" value=\"search\" /><input type=\"hidden\" name=\"id\" value=\"%s\" /><div class=\"no\"><input name=\"q\" type=\"text\" class=\"edit\" title=\"[F]\" accesskey=\"f\" placeholder=\"Search\" autocomplete=\"on\" id=\"qsearch__in\" value=\"%s\" /><button value=\"1\" type=\"submit\" title=\"Search\">Search</button><div id=\"qsearch__out\" class=\"ajax_qsearch JSpopup\"></div></div></form>", wl(model.cfg.StartPage, ""), q(model.pageID), q(model.searchQuery))
	b.WriteString("            <div class=\"mobileTools\">\n")
	editLabel := "Edit this page"
	if !model.exists {
		editLabel = "Create this page"
	}
	fmt.Fprintf(&b, "                <form action=\"%sdoku.php\" method=\"get\" accept-charset=\"utf-8\"><div class=\"no\"><input type=\"hidden\" name=\"id\" value=\"%s\" />", base, q(model.pageID))
	if model.sectok != "" {
		fmt.Fprintf(&b, "<input type=\"hidden\" name=\"sectok\" value=\"%s\" />", q(model.sectok))
	}
	// MobileMenu groups items in Page, Site, User order (inc/Menu/MobileMenu.php).
	fmt.Fprintf(&b, "<select name=\"do\" class=\"edit quickselect\" title=\"Tools\"><option value=\"\">Tools</option><optgroup label=\"Page Tools\">")
	if model.act != "show" && model.act != "" {
		b.WriteString(`<option value="">Show page</option>`)
	} else {
		fmt.Fprintf(&b, `<option value="edit">%s</option>`, editLabel)
	}
	fmt.Fprintf(&b, "<option value=\"revisions\">Old revisions</option><option value=\"backlink\">Backlinks</option></optgroup>")
	fmt.Fprintf(&b, `<optgroup label="Site Tools"><option value="recent">Recent Changes</option><option value="media">Media Manager</option><option value="index">Sitemap</option></optgroup>`)
	if model.cfg.UseACL || model.loggedIn {
		b.WriteString(`<optgroup label="User Tools">`)
		if model.loggedIn {
			b.WriteString(`<option value="profile">Update Profile</option>`)
			if model.principal.Admin {
				b.WriteString(`<option value="admin">Admin</option>`)
			}
			b.WriteString(`<option value="logout">Log Out</option>`)
		} else {
			if model.cfg.actionOK("register") {
				b.WriteString(`<option value="register">Register</option>`)
			}
			b.WriteString(`<option value="login">Log In</option>`)
		}
		b.WriteString(`</optgroup>`)
	}
	b.WriteString(`</select><button type="submit">&gt;</button></div></form>`)
	b.WriteString("            </div>\n            <ul>\n")
	fmt.Fprintf(&b, "                <li class=\"action recent\"><a href=\"%s\" title=\"Recent Changes [r]\" rel=\"nofollow\" accesskey=\"r\">Recent Changes</a></li>", wl(model.pageID, "recent"))
	mediaNS := rawurlencodePath(ns)
	fmt.Fprintf(&b, "<li class=\"action media\"><a href=\"%sdoku.php?id=%s&amp;do=media&amp;ns=%s\" title=\"Media Manager\" rel=\"nofollow\">Media Manager</a></li>", base, q(model.pageID), mediaNS)
	// PHP Menu\Item\Index: nofollow is omitted on the start page when no
	// sitemap.xml is generated ($conf['sitemap'] = 0 by default).
	indexRel := ` rel="nofollow"`
	if model.isHome && model.cfg.Sitemap == 0 {
		indexRel = ""
	}
	fmt.Fprintf(&b, "<li class=\"action index\"><a href=\"%s\" title=\"Sitemap [x]\"%s accesskey=\"x\">Sitemap</a></li>            </ul>\n", wl(model.pageID, "index"), indexRel)
	b.WriteString("        </div>\n\n    </div>\n\n    <!-- BREADCRUMBS -->\n            <div class=\"breadcrumbs\">\n                                        <div class=\"trace\">")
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
	b.WriteString("</div>\n                    </div>\n    \n    <hr class=\"a11y\" />\n</div></header><!-- /header -->\n\n")

	// WRAPPER / CONTENT
	if detail {
		b.WriteString("        <div class=\"wrapper group\" id=\"dokuwiki__detail\">\n\n")
	} else {
		b.WriteString("        <div class=\"wrapper group\">\n\n")
	}
	if model.showSidebar {
		b.WriteString("            <!-- ********** ASIDE ********** -->\n<nav id=\"dokuwiki__aside\" aria-label=\"Sidebar\"><div class=\"pad aside include group\">\n                    <h3 class=\"toggle\">Sidebar</h3>\n                    <div class=\"content\"><div class=\"group\">\n")
		b.WriteString(model.sidebarBody)
		b.WriteString("</div></div>\n                </div></nav><!-- /aside -->\n")
	}
	if !detail {
		b.WriteString("            \n            <!-- ********** CONTENT ********** -->\n            <main id=\"dokuwiki__content\"><div class=\"pad group\">\n                \n")
	} else {
		b.WriteString("            <!-- ********** CONTENT ********** -->\n            <main id=\"dokuwiki__content\"><div class=\"pad group\">\n                \n")
	}
	if len(model.messages) > 0 {
		b.WriteString("                <div class=\"msgarea\">")
		for _, m := range model.messages {
			b.WriteString(msgArea(m.kind, m.text))
		}
		b.WriteString("</div>\n")
	}
	if detail {
		b.WriteString(renderDetailContent(h, model, wl))
	} else {
		fmt.Fprintf(&b, "                <div class=\"pageId\"><span>%s</span></div>\n\n", q(model.pageID))
		b.WriteString("                <div class=\"page group\">\n")
		b.WriteString(h.includeFile("pageheader.html"))
		b.WriteString("                                                            <!-- wikipage start -->")
		b.WriteString(model.body)
		b.WriteString(h.includeFile("pagefooter.html"))
		b.WriteString("                    <!-- wikipage stop -->\n                                    </div>\n\n")

		// docInfo (tpl_pageinfo)
		b.WriteString("                <div class=\"docInfo\">")
		if model.exists {
			fmt.Fprintf(&b, "<bdi>%s</bdi> · Last modified: <time datetime=\"%s\">%s</time>", q(model.filePath), iso8601(model.modified), dateFormat(model.modified))
			if model.editor == "(external edit)" || model.editor == "" {
				b.WriteString(" (external edit)")
			} else {
				fmt.Fprintf(&b, " by <bdi>%s</bdi>", q(model.editor))
			}
			if model.lockedBy != "" {
				fmt.Fprintf(&b, " · Currently locked by: <bdi>%s</bdi>", q(model.lockedBy))
			}
		}
		b.WriteString("</div>\n\n                \n                <hr class=\"a11y\" />\n            </div></main><!-- /content -->\n\n")
	}

	// PAGE TOOLS
	if detail {
		b.WriteString("            <hr class=\"a11y\" />\n\n            <!-- PAGE ACTIONS -->\n")
		if model.detailModel.error == "" {
			b.WriteString("                            <nav id=\"dokuwiki__pagetools\" aria-labelledby=\"dokuwiki__pagetools__heading\">\n                    <h3 class=\"a11y\" id=\"dokuwiki__pagetools__heading\">Page Tools</h3>\n                    <div class=\"tools\">\n                        <ul>\n")
			b.WriteString(detailMenu(model, wl))
			b.WriteString("                        </ul>\n                    </div>\n                </nav>\n")
		}
		b.WriteString("                    </div><!-- /wrapper -->\n\n")
	} else {
		b.WriteString("            <!-- PAGE ACTIONS -->\n            <nav id=\"dokuwiki__pagetools\" aria-labelledby=\"dokuwiki__pagetools__heading\">\n                <h3 class=\"a11y\" id=\"dokuwiki__pagetools__heading\">Page Tools</h3>\n                <div class=\"tools\">\n                    <ul>\n")
		b.WriteString(pageTools(model, wl))
		b.WriteString("                    </ul>\n                </div>\n            </nav>\n        </div><!-- /wrapper -->\n\n")
	}

	// FOOTER
	b.WriteString("        \n<!-- ********** FOOTER ********** -->\n<footer id=\"dokuwiki__footer\"><div class=\"pad\">\n")
	license := h.licenseInfo()
	fmt.Fprintf(&b, "    <div class=\"license\">Except where otherwise noted, content on this wiki is licensed under the following license: <bdi><a href=\"%s\" rel=\"license\" class=\"urlextern\">%s</a></bdi></div>\n", q(license.URL), q(license.Name))
	b.WriteString("    <div class=\"buttons\">\n")
	fmt.Fprintf(&b, "        <a href=\"%s\" rel=\"license\"><img src=\"%slib/images/license/button/cc-by-nc-sa.png\" alt=\"%s\" /></a>", q(license.URL), base, q(license.Name))
	for _, btn := range []struct{ href, src, alt, title, wh string }{
		{"https://www.dokuwiki.org/donate", "/lib/tpl/dokuwiki/images/button-donate.gif", "Donate", "Donate", "width=\"80\" height=\"15\""},
		{"https://php.net", "/lib/tpl/dokuwiki/images/button-php.gif", "Powered by PHP", "Powered by PHP", "width=\"80\" height=\"15\""},
		{"//validator.w3.org/check/referer", "/lib/tpl/dokuwiki/images/button-html5.png", "Valid HTML5", "Valid HTML5", "width=\"80\" height=\"15\""},
		{"//jigsaw.w3.org/css-validator/check/referer?profile=css3", "/lib/tpl/dokuwiki/images/button-css.png", "Valid CSS", "Valid CSS", "width=\"80\" height=\"15\""},
		{"https://dokuwiki.org/", "/lib/tpl/dokuwiki/images/button-dw.png", "Driven by DokuWiki", "Driven by DokuWiki", "width=\"80\" height=\"15\""},
	} {
		if strings.Contains(btn.src, "button-dw") {
			fmt.Fprintf(&b, "        <a href=\"%s\" title=\"%s\" ><img\n            src=\"%s\" %s\n            alt=\"%s\" /></a>\n", btn.href, btn.title, base+strings.TrimPrefix(btn.src, "/"), btn.wh, btn.alt)
		} else {
			fmt.Fprintf(&b, "        <a href=\"%s\" title=\"%s\" ><img\n            src=\"%s\" %s alt=\"%s\" /></a>\n", btn.href, btn.title, base+strings.TrimPrefix(btn.src, "/"), btn.wh, btn.alt)
		}
	}
	b.WriteString("    </div>\n\n    </div></footer><!-- /footer -->\n    </div></div><!-- /site -->\n")
	if !detail {
		b.WriteString("\n")
	}

	if !detail {
		fmt.Fprintf(&b, "    <div class=\"no\"><img src=\"%slib/exe/taskrunner.php?id=%s&amp;%d\" width=\"2\" height=\"1\" alt=\"\" /></div>\n", base, rawurlencodePath(model.pageID), model.now.Unix())
		b.WriteString("    <div id=\"screen__mode\" class=\"no\"></div>")
	}
	b.WriteString("</body>\n</html>\n")
	return []byte(b.String())
}

// exportMetaHeaders renders the head fragment tpl_metaheaders() emits for
// export_xhtml. It mirrors the main template's ordering (generator,
// theme-color, robots, keywords, feed/alternate links, canonical, styles,
// scripts) but omits favicons and the no-js replacement wrapper.
func (h *Handler) exportMetaHeaders(model templateModel, act string) string {
	var b strings.Builder
	q := hsc
	base := h.basePath()
	fmt.Fprintf(&b, "<meta name=\"generator\" content=\"DokuWiki\"/>\n")
	fmt.Fprintf(&b, "<meta name=\"theme-color\" content=\"%s\"/>\n", q(model.cfg.ThemeColor))
	robots := "noindex,nofollow"
	if model.exists {
		if time.Since(model.modified) >= model.cfg.IndexDelay {
			robots = "index,follow"
		} else {
			robots = "noindex,nofollow"
		}
	}
	fmt.Fprintf(&b, "<meta name=\"robots\" content=\"%s\"/>\n", robots)
	if model.exists {
		fmt.Fprintf(&b, "<meta name=\"keywords\" content=\"%s\"/>\n", q(strings.ReplaceAll(model.pageID, ":", ",")))
	}
	fmt.Fprintf(&b, "<link rel=\"search\" type=\"application/opensearchdescription+xml\" href=\"%slib/exe/opensearch.php\" title=\"%s\"/>\n", base, q(model.cfg.Title))
	fmt.Fprintf(&b, "<link rel=\"start\" href=\"%s\"/>\n", base)
	fmt.Fprintf(&b, "<link rel=\"contents\" href=\"%s\" title=\"Sitemap\"/>\n", h.wl(model.pageID, "index", "&amp;"))
	fmt.Fprintf(&b, "<link rel=\"manifest\" href=\"%slib/exe/manifest.php\" crossorigin=\"use-credentials\"/>\n", base)
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"application/rss+xml\" title=\"Recent Changes\" href=\"%sfeed.php\"/>\n", base)
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"text/html\" title=\"Plain HTML\" href=\"%sdoku.php?do=export_xhtml&amp;id=%s\"/>\n", base, q(model.pageID))
	fmt.Fprintf(&b, "<link rel=\"alternate\" type=\"text/plain\" title=\"Wiki Markup\" href=\"%sdoku.php?do=export_raw&amp;id=%s\"/>\n", base, q(model.pageID))
	if model.rev == "" && model.exists {
		canonical := h.baseURL + "doku.php?id=" + wlEncode(model.pageID)
		if model.pageID == model.cfg.StartPage {
			canonical = model.siteURL
		}
		fmt.Fprintf(&b, "<link rel=\"canonical\" href=\"%s\"/>\n", q(canonical))
	}
	fmt.Fprintf(&b, "<link rel=\"stylesheet\" href=\"%slib/exe/css.php?t=%s&amp;tseed=%s\"/>\n", base, q(model.cfg.Template), q(model.cssSeed))
	fmt.Fprintf(&b, "<script >var NS='%s';", getNS(model.pageID))
	if model.loggedIn && model.principal.User != "" {
		fmt.Fprintf(&b, "var SIG=%s;", toolbarSignature(model.principal))
	}
	fmt.Fprintf(&b, "var JSINFO = %s;", h.jsInfo(model, act))
	b.WriteString("(function(H){H.className=H.className.replace(/\\bno-js\\b/,'js')})(document.documentElement);</script>\n")
	fmt.Fprintf(&b, "<script src=\"%slib/exe/jquery.php?tseed=%s\" defer=\"defer\"></script>\n", base, q(model.jqSeed))
	fmt.Fprintf(&b, "<script src=\"%slib/exe/js.php?t=%s&amp;tseed=%s\" defer=\"defer\"></script>\n", base, q(model.cfg.Template), q(model.cssSeed))
	return b.String()
}

type licenseInfo struct{ URL, Name string }

func (h *Handler) licenseInfo() licenseInfo {
	switch h.cfg.License {
	case "cc-by-sa":
		return licenseInfo{"https://creativecommons.org/licenses/by-sa/4.0/deed.en", "CC Attribution-Share Alike 4.0 International"}
	case "cc-by":
		return licenseInfo{"https://creativecommons.org/licenses/by/4.0/deed.en", "CC Attribution 4.0 International"}
	case "publicdomain":
		return licenseInfo{"https://creativecommons.org/publicdomain/zero/1.0/", "Public Domain Dedication"}
	default:
		return licenseInfo{"https://creativecommons.org/licenses/by-nc-sa/4.0/deed.en", "CC Attribution-Noncommercial-Share Alike 4.0 International"}
	}
}

// assetLookup returns the first existing asset from the PHP lookup order:
// lib/tpl/<template>/images/<name>, lib/tpl/<template>/<name>,
// lib/images/<name>.
func (h *Handler) assetLookup(name string) string {
	base := h.basePath()
	for _, rel := range []string{
		"lib/tpl/" + h.cfg.Template + "/images/" + name,
		"lib/tpl/" + h.cfg.Template + "/" + name,
		"lib/images/" + name,
	} {
		if h.assetExists(rel) {
			return base + rel
		}
	}
	return base + "lib/tpl/" + h.cfg.Template + "/images/" + name
}

func (h *Handler) logo() string {
	if logo := h.assetLookup("logo.svg"); logo != "" {
		return logo
	}
	return h.basePath() + "lib/tpl/" + h.cfg.Template + "/images/logo.svg"
}

// includeFile mirrors tpl_includeFile(): local template files are inserted
// verbatim when present under lib/tpl/<template>/<name>.
func (h *Handler) includeFile(name string) string {
	root := h.assetRoot()
	if root != "" {
		data, err := os.ReadFile(filepath.Join(root, "tpl", h.cfg.Template, name))
		if err == nil {
			return string(data)
		}
		return ""
	}
	data, err := bundledAssets.ReadFile("testdata/assets/lib/tpl/" + h.cfg.Template + "/" + name)
	if err != nil {
		return ""
	}
	return string(data)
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

// jsInfo renders the JSINFO object in PHP's key order. Extra Config.JSInfo
// fields are appended in sorted order so output is deterministic.
func (h *Handler) jsInfo(m templateModel, act string) string {
	ns := getNS(m.pageID)
	if m.detailModel != nil {
		// mediainfo() on detail.php leaves $INFO['namespace'] empty.
		ns = ""
	}
	heading := 0
	if h.cfg.UseHeading != 0 {
		heading = 1
	}
	base := fmt.Sprintf(`{"id":%q,"namespace":%q,"ACT":%q,"useHeadingNavigation":%d,"useHeadingContent":%d}`, m.pageID, ns, act, heading, heading)
	if len(m.cfg.JSInfo) > 0 {
		parts := make([]string, 0, len(m.cfg.JSInfo))
		for k, v := range m.cfg.JSInfo {
			parts = append(parts, fmt.Sprintf(`,"%s":%s`, k, phpJSON(v)))
		}
		sortStringsGeneric(parts)
		base = strings.TrimSuffix(base, "}") + strings.Join(parts, "") + "}"
	}
	return base
}

func phpJSON(v any) string {
	switch x := v.(type) {
	case string:
		return fmt.Sprintf("%q", x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", v)
	}
}

func sortStringsGeneric(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// toolbarSignature mirrors inc/toolbar.php:toolbar_signature() for the
// default conf/dokuwiki.php signature. PHP returns json_encode(string), so
// the value already includes its surrounding double quotes.
func toolbarSignature(p wiki.Principal) string {
	sig := " --- [[" + p.Mail + "|" + p.Name + "]] " + dateFormat(time.Now())
	return jsonQuote(sig)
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

func iso8601(t time.Time) string    { return t.UTC().Format("2006-01-02T15:04:05-0700") }
func dateFormat(t time.Time) string { return t.UTC().Format("2006/01/02 15:04") }

// renderDetailContent reproduces lib/tpl/dokuwiki/detail.php's content block.
func renderDetailContent(h *Handler, m templateModel, wl func(id, do string) string) string {
	d := m.detailModel
	var b strings.Builder
	if d.error == "" {
		fmt.Fprintf(&b, "                                    <div class=\"pageId\"><span>%s</span></div>\n                \n", hsc(d.mediaID))
	}
	b.WriteString("                <div class=\"page group\">\n                                                            <!-- detail start -->\n")
	if d.error != "" {
		// PHP's detail.php emits the heading and the closing div on the
		// same line, with no extra indentation between them.
		fmt.Fprintf(&b, "                    <h1>%s</h1>", hsc(d.error))
	} else {
		fmt.Fprintf(&b, "                                                                    <h1>%s</h1>\n\n", hsc(d.fileName))
		fmt.Fprintf(&b, "                        <a href=\"%s\" title=\"View original file\"><img width=\"%d\" height=\"%d\" class=\"img_detail\" alt=\"%s\" title=\"%s\" src=\"%s\"/></a>\n",
			hsc(d.origURL), d.width, d.height, hsc(d.fileName), hsc(d.fileName), hsc(d.scaledURL))
		b.WriteString("                        <div class=\"img_detail\">\n                            <dl>")
		fmt.Fprintf(&b, "<dt>Date:</dt><dd>%s</dd>", dateFormat(d.date))
		fmt.Fprintf(&b, "<dt>Filename:</dt><dd>%s</dd>", hsc(d.fileName))
		fmt.Fprintf(&b, "<dt>Format:</dt><dd>%s</dd>", hsc(d.format))
		fmt.Fprintf(&b, "<dt>Size:</dt><dd>%s</dd>", hsc(d.niceSize))
		fmt.Fprintf(&b, "<dt>Width:</dt><dd>%d</dd>", d.width)
		fmt.Fprintf(&b, "<dt>Height:</dt><dd>%d</dd></dl>", d.height)
		b.WriteString("                            <dl>\n                            <dt>References for:</dt><dd>")
		if len(d.references) == 0 {
			b.WriteString("Nothing was found.")
		} else {
			for i, ref := range d.references {
				if i > 0 {
					b.WriteString(", ")
				}
				fmt.Fprintf(&b, "<a href=\"%s\" class=\"wikilink1\">%s</a>", wl(ref, ""), hsc(ref))
			}
		}
		b.WriteString("</dd>                            </dl>\n")
		b.WriteString("                            <p>This list might not be complete due to ACL restrictions and hidden pages.</p>\n")
		b.WriteString("                        </div>\n")
	}
	if d.error != "" {
		b.WriteString("                </div>\n")
	} else {
		b.WriteString("                                                            </div>\n")
	}
	b.WriteString("                <!-- detail stop -->\n                                \n                \n")
	b.WriteString("            </div></main><!-- /content -->\n\n")
	return b.String()
}

// detailMenu emits the three items of PHP's DetailMenu in the same order.
func detailMenu(m templateModel, wl func(id, do string) string) string {
	d := m.detailModel
	mediaNS := getNS(d.mediaID)
	mediaParam := rawurlencodePath(d.mediaID)
	items := []struct{ class, href, title, key, label, svg string }{
		{
			"mediaManager",
			wl(m.pageID, "") + "&amp;ns=" + hsc(mediaNS) + "&amp;image=" + mediaParam + "&amp;do=media",
			"View in media manager", "", "View in media manager", svgMediaManager,
		},
		{
			"img_backto",
			wl(m.pageID, ""),
			"Back to " + m.pageID + " [b]", "b", "Back to " + m.pageID, svgImgBackto,
		},
		{"top", "#dokuwiki__top", "Back to top [t]", "t", "Back to top", svgTop},
	}
	var b strings.Builder
	for i, it := range items {
		if i == 0 {
			b.WriteString("                            ")
		}
		fmt.Fprintf(&b, `<li class="%s"><a href="%s" title="%s" rel="nofollow"`, it.class, it.href, it.title)
		if it.key != "" {
			fmt.Fprintf(&b, ` accesskey="%s"`, it.key)
		}
		fmt.Fprintf(&b, `><span>%s</span>%s</a></li>`, it.label, it.svg)
	}
	return b.String()
}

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
	// PHP's Edit menu item mutates into "Show page" whenever the current
	// action is not "show"; it is replaced, not prepended.
	if m.act != "show" && m.act != "" {
		items[0] = item{"show", "", "v", "Show page", svgShow}
	}
	if !m.exists && (m.act == "show" || m.act == "") {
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
		} else if it.class == "show" {
			// PHP's mutated Edit item uses ['do' => ''], so wl() emits
			// "?id=…&amp;do=" (with an empty do parameter).
			href = wl(m.pageID, "") + "&amp;do="
		}
		title := it.label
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
	svgShow         = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M13 9h5.5L13 3.5V9M6 2h8l6 6v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4c0-1.11.89-2 2-2m9 16v-2H6v2h9m3-4v-2H6v2h12z"/></svg>`
	svgEdit         = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M20.71 7.04c.39-.39.39-1.04 0-1.41l-2.34-2.34c-.37-.39-1.02-.39-1.41 0l-1.84 1.83 3.75 3.75M3 17.25V21h3.75L17.81 9.93l-3.75-3.75L3 17.25z"/></svg>`
	svgRevs         = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M11 7v5.11l4.71 2.79.79-1.28-4-2.37V7m0-5C8.97 2 5.91 3.92 4.27 6.77L2 4.5V11h6.5L5.75 8.25C6.96 5.73 9.5 4 12.5 4a7.5 7.5 0 0 1 7.5 7.5 7.5 7.5 0 0 1-7.5 7.5c-3.27 0-6.03-2.09-7.06-5h-2.1c1.1 4.03 4.77 7 9.16 7 5.24 0 9.5-4.25 9.5-9.5A9.5 9.5 0 0 0 12.5 2z"/></svg>`
	svgBacklink     = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M10.59 13.41c.41.39.41 1.03 0 1.42-.39.39-1.03.39-1.42 0a5.003 5.003 0 0 1 0-7.07l3.54-3.54a5.003 5.003 0 0 1 7.07 0 5.003 5.003 0 0 1 0 7.07l-1.49 1.49c.01-.82-.12-1.64-.4-2.42l.47-.48a2.982 2.982 0 0 0 0-4.24 2.982 2.982 0 0 0-4.24 0l-3.53 3.53a2.982 2.982 0 0 0 0 4.24m2.82-4.24c.39-.39 1.03-.39 1.42 0a5.003 5.003 0 0 1 0 7.07l-3.54 3.54a5.003 5.003 0 0 1-7.07 0 5.003 5.003 0 0 1 0-7.07l1.49-1.49c-.01.82.12 1.64.4 2.43l-.47.47a2.982 2.982 0 0 0 0 4.24 2.982 2.982 0 0 0 4.24 0l3.53-3.53a2.982 2.982 0 0 0 0-4.24.973.973 0 0 1 0-1.42z"/></svg>`
	svgTop          = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M13 20h-2V8l-5.5 5.5-1.42-1.42L12 4.16l7.92 7.92-1.42 1.42L13 8v12z"/></svg>`
	svgCreate       = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" height="24" width="24"><path d="M13.118 16.118h3v-3h2v3h3v2h-3v3h-2v-3h-3zM20.71 7.04c.39-.39.39-1.04 0-1.41l-2.34-2.34c-.37-.39-1.02-.39-1.41 0l-1.84 1.83 3.75 3.75M3 17.25V21h3.75L17.81 9.93l-3.75-3.75z"/></svg>`
	svgUserProfile  = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" height="24" width="24"><path d="M12 4a4 4 0 0 1 4 4 4 4 0 0 1-4 4 4 4 0 0 1-4-4 4 4 0 0 1 4-4m0 10c4.42 0 8 1.79 8 4v2H4v-2c0-2.21 3.58-4 8-4z"/></svg>`
	svgUserAdmin    = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" height="24" width="24"><path d="M12 2 2 7v6c0 5 4.4 8.6 10 9 5.6-.4 10-4 10-9V7L12 2m0 4.3 6 3v3.5c0 3.3-2.5 5.6-6 6-3.5-.4-6-2.7-6-6V9.3l6-3z"/></svg>`
	svgUserRegister = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" height="24" width="24"><path d="M15 14c2.2 0 4-1.8 4-4s-1.8-4-4-4-4 1.8-4 4 1.8 4 4 4m0 2c-2.7 0-8 1.3-8 4v2h16v-2c0-2.7-5.3-4-8-4M6 8v3H3v2h3v3h2v-3h3v-2H8V8H6z"/></svg>`
	svgUserLogin    = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" height="24" width="24"><path d="M11 7 9.6 8.4 12.2 11H2v2h10.2l-2.6 2.6L11 17l5-5-5-5m8-4h-6v2h6v14h-6v2h6a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2z"/></svg>`
	svgUserLogout   = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" height="24" width="24"><path d="M13 7 15.6 9.4 13 12h10v-2H21V5a2 2 0 0 0-2-2h-6v2h6v14h-6v2h6a2 2 0 0 0 2-2v-5h2v-2H13L15.6 14.6 13 17l-5-5 5-5M2 11h10v2H2z"/></svg>`
	svgMediaManager = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M5 17l4.5-6 3.5 4.5 2.5-3L19 17m1-11h-8l-2-2H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2z"/></svg>`
	svgImgBackto    = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M20 11v2H8l5.5 5.5-1.42 1.42L4.16 12l7.92-7.92L13.5 5.5 8 11h12z"/></svg>`
)
