package web

import (
	"embed"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// bundledAssets contains a small set of static assets needed by the template
// when no external AssetsDir is configured. The files live in testdata/assets
// so tests can use them too.
//
//go:embed testdata/assets
var bundledAssets embed.FS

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
}

// serveAsset serves /lib/... from AssetsDir (or from the embedded copy).
// Path traversal is rejected; only the tpl, scripts and images trees are
// exposed, matching index.php's access restrictions.
func (h *Handler) serveAsset(w http.ResponseWriter, r *http.Request) {
	clean := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
	if strings.Contains(clean, "..") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	rel := strings.TrimPrefix(clean, "/")
	parts := strings.Split(rel, "/")
	if len(parts) < 2 || parts[0] != "lib" {
		http.NotFound(w, r)
		return
	}
	switch parts[1] {
	case "tpl", "scripts", "images":
	default:
		http.NotFound(w, r)
		return
	}

	var data []byte
	var err error
	if h.cfg.AssetsDir != "" {
		data, err = os.ReadFile(filepath.Join(h.cfg.AssetsDir, filepath.FromSlash(rel)))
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
