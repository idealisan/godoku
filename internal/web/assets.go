package web

import (
	"embed"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/idealisan/godoku/internal/phpcompat"
)

// bundledAssets contains the complete DokuWiki lib/ tree (minus the PHP
// sources, which godoku implements directly in Go). It is used when no
// external AssetsDir is configured.
//
//go:embed testdata/assets/lib
//go:embed testdata/assets/inc/lang
//go:embed testdata/assets/data/*.png
var bundledAssets embed.FS

// dontPanicPNG is the exact 6516-byte image PHP ships at
// /data/dont-panic-if-you-see-this-in-your-logs-it-means-your-directory-permissions-are-correct.png
const dontPanicPNG = "testdata/assets/data/dont-panic-if-you-see-this-in-your-logs-it-means-your-directory-permissions-are-correct.png"

// installAsset reads an inc/lang/... file from the configured installation
// root (when present) or from the embedded copy of PHP's language tree. The
// installer needs lang.php for the language selector and install.html for
// the side panel, neither of which lives under lib/.
func installAsset(root, rel string) ([]byte, error) {
	if root != "" {
		return os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	}
	return bundledAssets.ReadFile("testdata/assets/" + rel)
}

// serveDontPanic serves PHP's directory-permission joke image as a real PNG.
// Without this route the URL fell through to the clean-URL page router and
// returned the wiki HTML instead.
func (h *Handler) serveDontPanic(w http.ResponseWriter, r *http.Request) {
	data, err := installAsset(h.cfg.AssetsDir, dontPanicPNG)
	if err != nil {
		data, err = bundledAssets.ReadFile(dontPanicPNG)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
}

var assetMIME = map[string]string{
	".css":   "text/css; charset=utf-8",
	".js":    "application/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".gif":   "image/gif",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".ico":   "image/vnd.microsoft.icon",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".json":  "application/json; charset=utf-8",
	".txt":   "text/plain; charset=utf-8",
	".xml":   "text/xml; charset=utf-8",
}

// assetRoot returns the file-system root of the lib/ tree, or "" when assets
// should be read from the embedded copy.
func (h *Handler) assetRoot() string {
	if h.cfg.AssetsDir == "" {
		return ""
	}
	root := h.cfg.AssetsDir
	if filepath.Base(filepath.Clean(root)) != "lib" {
		root = filepath.Join(root, "lib")
	}
	return root
}

// assetExists reports whether a lib-relative asset path exists.
func (h *Handler) assetExists(rel string) bool {
	root := h.assetRoot()
	if root != "" {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(rel, "lib/"))))
		return err == nil
	}
	_, err := bundledAssets.ReadFile("testdata/assets/" + rel)
	return err == nil
}

// serveAsset serves /lib/... from AssetsDir (or from the embedded copy).
// Only the tpl, scripts, images, styles and plugins trees are exposed,
// matching DokuWiki's public asset layout. Symlinks are resolved and must
// remain inside the asset root.
func (h *Handler) serveAsset(w http.ResponseWriter, r *http.Request) {
	clean := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
	rel := strings.TrimPrefix(clean, "/")
	parts := strings.Split(rel, "/")
	if len(parts) < 2 || parts[0] != "lib" {
		http.NotFound(w, r)
		return
	}
	switch parts[1] {
	case "tpl", "scripts", "images", "styles", "plugins":
	default:
		http.NotFound(w, r)
		return
	}

	var data []byte
	var err error
	root := h.assetRoot()
	fsRel := strings.Join(parts[1:], "/")
	if root != "" {
		full, evalErr := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(fsRel)))
		if evalErr != nil {
			http.NotFound(w, r)
			return
		}
		absRoot, rootErr := filepath.EvalSymlinks(root)
		if rootErr != nil {
			http.NotFound(w, r)
			return
		}
		relPath, relErr := filepath.Rel(absRoot, full)
		if relErr != nil || relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		data, err = os.ReadFile(full)
	} else {
		data, err = bundledAssets.ReadFile("testdata/assets/" + rel)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(filepath.Ext(rel))
	if mime, ok := assetMIME[ext]; ok {
		w.Header().Set("Content-Type", mime)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(data)
}

// serveGenerated implements PHP-style asset generators. css.php/js.php and
// jquery.php are generated dynamically from the active theme, plugins and
// configuration (see assets_gen.go); manifest.php and opensearch.php are
// generated from configuration so absolute URLs follow the request.
// taskrunner.php returns the transparent 1x1 GIF web bug.
func (h *Handler) serveGenerated(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case strings.HasSuffix(path, "/css.php"):
		h.serveCSS(w, r)
	case strings.HasSuffix(path, "/js.php"):
		h.serveJS(w, r)
	case strings.HasSuffix(path, "/jquery.php"):
		h.serveJQuery(w)
	case strings.HasSuffix(path, "/manifest.php"):
		w.Header().Set("Content-Type", "application/manifest+json")
		// PHP json_encode() escapes forward slashes (no JSON_UNESCAPED_SLASHES
		// flag here). phpcompat.EncodeJSON mirrors that rule, so use it for
		// every string value rather than Go's %q.
		jsonStr := func(s string) string { b, _ := phpcompat.EncodeJSON(s); return string(b) }
		manifest := `{"display":"standalone","scope":` + jsonStr(h.basePath()) +
			`,"name":` + jsonStr(h.cfg.Title) +
			`,"short_name":` + jsonStr(h.cfg.Title) +
			`,"description":"","start_url":` + jsonStr(h.basePath()) +
			`,"background_color":"#fff","theme_color":` + jsonStr(h.cfg.ThemeColor) +
			`,"icons":[{"src":` + jsonStr(h.siteURL+"lib/exe/fetch.php?media=wiki:dokuwiki.svg") +
			`,"sizes":"17x17 512x512","type":` + jsonStr("image/svg+xml") + `}]}`
		_, _ = w.Write([]byte(manifest))
	case strings.HasSuffix(path, "/opensearch.php"):
		w.Header().Set("Content-Type", "application/opensearchdescription+xml; charset=utf-8")
		fmt.Fprintf(w, "<?xml version=\"1.0\"?>\n<OpenSearchDescription xmlns=\"http://a9.com/-/spec/opensearch/1.1/\">\n  <ShortName>%s</ShortName>\n  <Image width=\"16\" height=\"16\" type=\"image/x-icon\">%slib/tpl/%s/images/favicon.ico</Image>\n  <Url type=\"text/html\" template=\"%sdoku.php?do=search&amp;id={searchTerms}\" />\n  <Url type=\"application/x-suggestions+json\" template=\"%slib/exe/ajax.php?call=suggestions&amp;q={searchTerms}\" />\n</OpenSearchDescription>\n",
			hsc(h.cfg.Title), h.siteURL, h.cfg.Template, h.siteURL, h.siteURL)
	case strings.HasSuffix(path, "/feed.php"):
		h.serveFeed(w, r)
	case strings.HasSuffix(path, "/taskrunner.php"):
		w.Header().Set("Content-Type", "image/gif")
		w.Header().Set("Cache-Control", "no-cache")
		// PHP's taskrunner web bug is a fixed 42-byte transparent 1x1 GIF.
		// Match it byte-for-byte, including the GCE transparent-color index
		// (0x01) and the image-data sub-block emitted by the reference.
		_, _ = w.Write([]byte{
			0x47, 0x49, 0x46, 0x38, 0x39, 0x61, // GIF89a
			0x01, 0x00, 0x01, 0x00, // 1x1
			0x80, 0x00, 0x00, // GCT flag, background color, aspect
			0x00, 0x00, 0x00, 0xff, 0xff, 0xff, // palette entries
			0x21, 0xf9, 0x04, 0x01, 0x00, 0x00, 0x01, 0x00, // GCE
			0x2c, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, // image descriptor
			0x02, 0x01, 0x4c, 0x00, 0x3b, // image data + terminator
		})
	default:
		http.NotFound(w, r)
	}
}
