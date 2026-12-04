// Command godoku serves DokuWiki-compatible HTTP endpoints.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"

	"github.com/idealisan/godoku/internal/api"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	version := flag.String("version", "Git unknown", "DokuWiki version string reported by the API")
	title := flag.String("title", "DokuWiki", "wiki title reported by the API")
	flag.Parse()

	if *addr == "" {
		log.Fatal("empty listen address")
	}
	config := api.DefaultConfig()
	config.Version = *version
	config.Title = *title
	config.Remote = true
	config.RemoteUser = "" // no ACL enforcement until the storage agent lands

	// The API server is constructed with a nil Store until the storage agent
	// lands; methods that need storage return a fault. A full server wiring
	// will be added in the main repository once all agents' packages exist.
	server := &api.Server{Config: config}

	mux := http.NewServeMux()
	mux.Handle("/", server)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Map REMOTE_USER from the CGI-style header used by PHP test setups.
		if r.Header.Get("REMOTE_USER") == "" {
			r.Header.Set("REMOTE_USER", os.Getenv("REMOTE_USER"))
		}
		mux.ServeHTTP(w, r)
	})
	log.Printf("godoku listening on %s", *addr)
	if err := http.ListenAndServe(*addr, handler); err != nil {
		log.Fatal(err)
	}
}
