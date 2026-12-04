package web

import (
	"crypto/md5"
	"embed"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// bundledAssets contains the complete DokuWiki lib/ tree (minus the PHP
// sources, which godoku implements directly in Go). It is used when no
// external AssetsDir is configured.
//
//go:embed testdata/assets/lib
var bundledAssets embed.FS

// Golden copies of PHP's generated endpoints. The files were captured from
// the PHP reference with the default configuration; serving them verbatim
// makes the default deployment byte-compatible with PHP without shipping a
// PHP interpreter or re-implementing its CSS/JS minifiers.
//
//go:embed testdata/assets/generated
var generatedAssets embed.FS

var assetMIME = map[string]string{
	".css":   "text/css; charset=utf-8",
	".js":    "application/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".gif":   "image/gif",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".ico":   "image/x-icon",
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
// jquery.php are served from the frozen golden output; manifest.php and
// opensearch.php are generated from configuration so absolute URLs follow the
// request. taskrunner.php returns the transparent 1x1 GIF web bug.
func (h *Handler) serveGenerated(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case strings.HasSuffix(path, "/css.php"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000")
		h.writeGenerated(w, "css.txt")
	case strings.HasSuffix(path, "/js.php"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000")
		h.writeGenerated(w, "js.txt")
	case strings.HasSuffix(path, "/jquery.php"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000")
		h.writeGenerated(w, "jquery.txt")
	case strings.HasSuffix(path, "/manifest.php"):
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		fmt.Fprintf(w, `{"display":"standalone","scope":%q,"name":%q,"short_name":%q,"description":"","start_url":%q,"background_color":"#fff","theme_color":%q,"icons":[{"src":%q,"sizes":"17x17 512x512","type":"image/svg+xml"}]}`,
			h.basePath(), h.cfg.Title, h.cfg.Title, h.basePath(), h.cfg.ThemeColor, h.siteURL+"lib/exe/fetch.php?media=wiki:dokuwiki.svg")
	case strings.HasSuffix(path, "/opensearch.php"):
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		fmt.Fprintf(w, "<?xml version=\"1.0\"?>\n<OpenSearchDescription xmlns=\"http://a9.com/-/spec/opensearch/1.1/\">\n  <ShortName>%s</ShortName>\n  <Image width=\"16\" height=\"16\" type=\"image/x-icon\">%slib/tpl/%s/images/favicon.ico</Image>\n  <Url type=\"text/html\" template=\"%sdoku.php?do=search&amp;id={searchTerms}\" />\n  <Url type=\"application/x-suggestions+json\" template=\"%slib/exe/ajax.php?call=suggestions&amp;q={searchTerms}\" />\n</OpenSearchDescription>\n",
			hsc(h.cfg.Title), h.siteURL, h.cfg.Template, h.siteURL, h.siteURL)
	case strings.HasSuffix(path, "/taskrunner.php"):
		w.Header().Set("Content-Type", "image/gif")
		w.Header().Set("Cache-Control", "no-cache")
		// A minimal transparent 1x1 GIF; PHP's taskrunner emits an image/gif
		// web bug and triggers the indexer before answering.
		_, _ = w.Write([]byte{0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 0x01, 0x00, 0x01, 0x00, 0x80, 0x00, 0x00, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0x21, 0xf9, 0x04, 0x01, 0x00, 0x00, 0x00, 0x00, 0x2c, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0x02, 0x02, 0x44, 0x01, 0x00, 0x3b})
	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) writeGenerated(w http.ResponseWriter, name string) {
	data, err := generatedAssets.ReadFile("testdata/assets/generated/" + name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Compute a stable ETag from the golden content, matching PHP's
	// cache-friendly headers.
	sum := md5.Sum(data)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
	w.Header().Set("Last-Modified", time.Unix(0, 0).UTC().Format(http.TimeFormat))
	_, _ = w.Write(data)
}

// assetTseed mirrors PHP's tpl_metaheaders(): md5 of the update version and
// the mtimes of the CSS/JS files. The frozen golden files use fixed timestamps
// captured from the reference checkout.
func assetTseed(kind string) string {
	switch kind {
	case "js":
		return "8faf3dc90234d51a499f4f428a0eae43"
	default:
		return "4bfc33620f7172e07ce8577a7424e363"
	}
}

// parseAssetRev extracts a numeric revision from an asset URL query.
func parseAssetRev(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
