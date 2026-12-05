// Command godoku serves DokuWiki-compatible HTTP endpoints using Go
// implementations of the storage, parser, web template, auth and remote API
// layers.
package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/idealisan/godoku/internal/server"
	"github.com/idealisan/godoku/internal/site"
)

func main() {
	cfg := site.Default()

	// Flags mirror the DokuWiki configuration keys that affect serving.
	addr := flag.String("addr", ":8080", "listen address")
	flag.StringVar(&cfg.DataDir, "data", "data", "DokuWiki data directory (contains pages/, meta/, media/)")
	flag.StringVar(&cfg.AssetsDir, "assets", "", "path to DokuWiki lib/ assets dir (default: embedded testdata)")
	flag.StringVar(&cfg.PluginDir, "plugins", "", "path to lib/plugins for ~~INFO:syntaxplugins~~ (default: <assets>/lib/plugins)")
	flag.StringVar(&cfg.Title, "title", cfg.Title, "wiki title")
	flag.StringVar(&cfg.Version, "version", cfg.Version, "DokuWiki version string reported by the API")
	flag.StringVar(&cfg.BaseURL, "base-url", cfg.BaseURL, "URL prefix of the wiki (DOKU_BASE)")
	flag.StringVar(&cfg.SiteURL, "site-url", cfg.SiteURL, "absolute base URL of the wiki (DOKU_URL)")
	flag.StringVar(&cfg.StartPage, "start", cfg.StartPage, "start page id")
	flag.StringVar(&cfg.Lang, "lang", cfg.Lang, "wiki language")
	flag.StringVar(&cfg.Direction, "direction", cfg.Direction, "HTML text direction (ltr or rtl)")
	flag.StringVar(&cfg.Template, "template", cfg.Template, "wiki template")
	flag.StringVar(&cfg.SecuritySalt, "salt", cfg.SecuritySalt, "security salt used for media tokens (default: read data/meta/_htcookiesalt2)")
	flag.StringVar(&cfg.MetaDir, "metadir", "", "data/meta directory containing _htcookiesalt2 (default: <data>/meta)")
	flag.BoolVar(&cfg.UseACL, "useacl", cfg.UseACL, "enable ACL checks")
	flag.StringVar(&cfg.Superuser, "superuser", cfg.Superuser, "comma separated superuser rules")
	flag.StringVar(&cfg.Manager, "manager", cfg.Manager, "comma separated manager rules")
	flag.StringVar(&cfg.ACLFile, "acl", "", "path to conf/acl.auth.php")
	flag.StringVar(&cfg.UsersFile, "users", "", "path to conf/users.auth.php")
	flag.StringVar(&cfg.ConfDir, "conf", "", "path to DokuWiki conf/ directory")
	flag.StringVar(&cfg.SMTPServer, "smtp", "", "SMTP server for account mails")
	flag.IntVar(&cfg.SMTPPort, "smtp-port", 25, "SMTP port")
	flag.StringVar(&cfg.SMTPUser, "smtp-user", "", "SMTP user")
	flag.StringVar(&cfg.SMTPPassword, "smtp-password", "", "SMTP password")
	flag.BoolVar(&cfg.SMTPTLS, "smtp-tls", false, "use TLS for SMTP")
	flag.StringVar(&cfg.Sendmail, "sendmail", "", "sendmail binary path")
	flag.StringVar(&cfg.MailFrom, "mail-from", "", "From address for account mails")
	flag.BoolVar(&cfg.CaseSensitive, "case-sensitive", true, "whether user/group names are case sensitive")
	flag.BoolVar(&cfg.Remote, "remote", cfg.Remote, "enable XML-RPC / JSON-RPC endpoints")
	flag.StringVar(&cfg.RemoteUser, "remote-user", cfg.RemoteUser, "remote API access rule (PHP $conf['remoteuser']; empty enables all)")
	flag.StringVar(&cfg.FNEncode, "fnencode", cfg.FNEncode, "file name encoding (url, safe or utf-8)")
	flag.BoolVar(&cfg.UseSlash, "useslash", false, "use '/' as namespace separator in URLs")
	flag.IntVar(&cfg.Deaccent, "deaccent", 0, "deaccent mode (-1 keep, 0 default, 1 deaccent, 2 romanize)")
	flag.IntVar(&cfg.TOPTocLevel, "toptoclevel", cfg.TOPTocLevel, "TOC top level")
	flag.IntVar(&cfg.MaxTocLevel, "maxtoclevel", cfg.MaxTocLevel, "TOC max level")
	flag.IntVar(&cfg.TocMinHeads, "tocminheads", cfg.TocMinHeads, "minimum headings to build a TOC")
	flag.IntVar(&cfg.Recent, "recent", cfg.Recent, "number of recent changes shown (PHP $conf['recent'])")
	flag.BoolVar(&cfg.UseHeading, "useheading", cfg.UseHeading, "use a page's first heading as its display name (PHP $conf['useheading'])")
	flag.IntVar(&cfg.Sitemap, "sitemap", cfg.Sitemap, "sitemap generation interval in days, 0 disables (PHP $conf['sitemap'])")
	flag.StringVar(&cfg.FeedType, "feed-type", cfg.FeedType, "feed type for feed.php (rss, rss1, rss2, atom, atom1)")
	flag.Parse()

	if *addr == "" {
		log.Fatal("empty listen address")
	}
	if err := cfg.LoadUsers(); err != nil {
		log.Fatalf("load users: %v", err)
	}

	srv, err := server.NewServer(cfg)
	if err != nil {
		log.Fatalf("configuration error: %v", err)
	}

	log.Printf("godoku listening on %s (data=%s, title=%q, start=%q, acl=%t, remote=%t)",
		*addr, cfg.DataDir, cfg.Title, cfg.StartPage, cfg.UseACL, cfg.Remote)
	if err := http.ListenAndServe(*addr, srv.Handler); err != nil {
		log.Fatal(err)
	}
}
