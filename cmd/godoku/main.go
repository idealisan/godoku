// Command godoku serves DokuWiki-compatible HTTP endpoints using Go
// implementations of the storage, parser, web template and remote API layers.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"

	"github.com/idealisan/godoku/internal/adapters"
	"github.com/idealisan/godoku/internal/api"
	"github.com/idealisan/godoku/internal/parser"
	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/web"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dataDir := flag.String("data", "data", "DokuWiki data directory (contains pages/, meta/, media/)")
	title := flag.String("title", "DokuWiki", "wiki title")
	version := flag.String("version", "Git unknown", "DokuWiki version string reported by the API")
	baseURL := flag.String("base-url", "/", "URL prefix of the wiki")
	siteURL := flag.String("site-url", "http://localhost:8080/", "absolute base URL of the wiki")
	startPage := flag.String("start", "start", "start page id")
	assetsDir := flag.String("assets", "", "path to DokuWiki lib/ assets dir (default: embedded testdata)")
	remoteUser := flag.String("remote-user", "!!not set!!", "remote API access rule (PHP $conf['remoteuser']; empty enables all)")
	flag.Parse()

	if *addr == "" {
		log.Fatal("empty listen address")
	}

	store, err := storage.NewStore(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}

	p := parser.New(parser.Config{
		BaseURL:         *baseURL,
		SiteURL:         *siteURL,
		PageID:          *startPage,
		MediaSalt:       "godoku",
		Interwiki:       parser.DefaultConfig().Interwiki,
		Acronyms:        parser.DefaultConfig().Acronyms,
		MaxSectionLevel: 3,
		RelNofollow:     true,
	})
	renderer := &adapters.ParserRenderer{Parser: p, WithTOC: true}

	webHandler, err := web.NewHandler(web.Config{
		Store:     store,
		Renderer:  renderer,
		AssetsDir: *assetsDir,
		BasePath:  *baseURL,
		BaseURL:   *siteURL,
		SiteURL:   *siteURL,
		Title:     *title,
		StartPage: *startPage,
		HandlerError: func(_ http.ResponseWriter, _ *http.Request, err error) {
			log.Printf("web: %v", err)
		},
	})
	if err != nil {
		log.Fatalf("web handler: %v", err)
	}

	apiConfig := api.DefaultConfig()
	apiConfig.Title = *title
	apiConfig.Version = *version
	apiConfig.Remote = true
	apiConfig.RemoteUser = *remoteUser
	apiConfig.RemoteUserGroup = os.Getenv("REMOTE_USER")
	apiServer := &api.Server{Config: apiConfig, Store: store, Renderer: &adapters.APIRenderer{Renderer: renderer}}

	// The API server handles /lib/exe/{xmlrpc,jsonrpc}.php; everything else
	// falls through to the web handler (page views and /lib/ static assets).
	mux := http.NewServeMux()
	mux.Handle("/lib/exe/xmlrpc.php", apiServer)
	mux.Handle("/lib/exe/jsonrpc.php", apiServer)
	mux.Handle("/", webHandler)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("REMOTE_USER") == "" {
			r.Header.Set("REMOTE_USER", os.Getenv("REMOTE_USER"))
		}
		mux.ServeHTTP(w, r)
	})

	log.Printf("godoku listening on %s (data=%s)", *addr, store.DataDir())
	if err := http.ListenAndServe(*addr, handler); err != nil {
		log.Fatal(err)
	}
}
