package web

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/storage"
	"github.com/idealisan/godoku/internal/wiki"
)

// mediaToken mirrors inc/media.php:media_get_token(): the first six hex
// digits of hmac-md5(id[.w][.h], cookiesalt). It must match the token the
// parser embeds in fetch.php URLs for resized images.
func mediaToken(id, w, h, salt string) string {
	token := id
	if w != "" && w != "0" {
		token += "." + w
	}
	if h != "" && h != "0" {
		token += "." + h
	}
	mac := hmac.New(md5.New, []byte(salt))
	_, _ = mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))[:6]
}

// mediaACLPath mirrors inc/auth.php:mediaAclPath(): media inherits the
// permissions of the namespace wildcard, not of an individual file.
func mediaACLPath(id string) string {
	ns := getNS(id)
	if ns == "" {
		return "*"
	}
	return ns + ":*"
}

// mediaMIME looks up the extension in conf/mime.conf, falling back to a
// small built-in table (used when the default embedded assets are active).
func (h *Handler) mediaMIME(id string) (mime string, download bool) {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(id)), ".")
	if data, err := h.confFile("conf/mime.conf"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
			if line == "" {
				continue
			}
			parts := strings.Fields(line)
			if len(parts) >= 2 && parts[0] == ext {
				dl := strings.HasPrefix(parts[1], "!")
				return strings.TrimPrefix(parts[1], "!"), dl
			}
		}
	}
	switch ext {
	case "svg":
		return "image/svg+xml", false
	case "png":
		return "image/png", false
	case "jpg", "jpeg":
		return "image/jpeg", false
	case "gif":
		return "image/gif", false
	case "webp":
		return "image/webp", false
	case "ico":
		return "image/vnd.microsoft.icon", false
	case "pdf":
		return "application/pdf", false
	case "txt", "md":
		return "text/plain; charset=utf-8", false
	}
	return "application/octet-stream", true
}

// serveFetch implements /lib/exe/fetch.php: it streams media from the wiki
// data directory, validates resize tokens, and answers with PHP's status
// codes (400, 403, 404, 412).
func (h *Handler) serveFetch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	media := q.Get("media")
	if media == "" {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	// PHP reads w/h with $INPUT->int(), i.e. a C-style integer cast: "abc"
	// becomes 0 and trailing garbage is ignored. The token is computed from
	// those integers, so w=abc needs no token at all.
	width, height := phpIntString(q.Get("w")), phpIntString(q.Get("h"))
	if isExternalMedia(media) {
		// External images need a token even without resizing. We never proxy
		// remote content; redirect to the original like PHP does when its
		// local cache cannot be populated.
		if mediaToken(media, width, height, h.cfg.MediaSalt) != q.Get("tok") {
			http.Error(w, "Precondition Failed", http.StatusPreconditionFailed)
			return
		}
		http.Redirect(w, r, media, http.StatusFound)
		return
	}
	id := storage.CleanIDWithConfig(stripControl(media), h.cfg.IDConfig)
	if id == "" {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if (atoi(width) > 0 || atoi(height) > 0) && mediaToken(id, width, height, h.cfg.MediaSalt) != q.Get("tok") {
		http.Error(w, "Precondition Failed", http.StatusPreconditionFailed)
		return
	}
	if h.cfg.Auth != nil {
		p := h.requestPrincipal(r)
		if h.cfg.Auth.CheckAccess(r.Context(), wiki.PageID(mediaACLPath(id)), p) < 1 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}
	rev, _ := strconv.ParseInt(q.Get("rev"), 10, 64)
	data, err := h.cfg.Store.ReadMedia(r.Context(), id, rev)
	if err != nil {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	mime, download := h.mediaMIME(id)
	fit := q.Get("fit") == "1"
	if wReq, hReq := atoi(width), atoi(height); (wReq > 0 || hReq > 0) && !strings.HasPrefix(mime, "image/svg+xml") {
		if resized, ok := resizeMedia(data, mime, wReq, hReq, fit); ok {
			data = resized
		}
	}

	// PHP's sendFile(): session/cache headers, conditional GET, CSP and
	// range support (inc/fetch.functions.php, inc/httputils.php).
	mod := h.cfg.Now()
	if info, err := h.cfg.Store.MediaInfo(r.Context(), id, rev); err == nil && info.ModTime > 0 {
		mod = time.Unix(info.ModTime, 0)
	}
	lastModified := mod.UTC().Format("Mon, 02 Jan 2006 15:04:05") + " GMT"
	etagSum := md5.Sum([]byte(lastModified))
	etag := `"` + hex.EncodeToString(etagSum[:]) + `"`
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; media-src 'self'; object-src 'self'; font-src 'self' data:; form-action 'none'; frame-ancestors 'self';")
	maxAge := 86400 // conf['cachetime'] = 60*60*24
	if strings.EqualFold(q.Get("cache"), "nocache") {
		maxAge = 0
	}
	if maxAge > 0 {
		w.Header().Set("Expires", h.cfg.Now().Add(time.Duration(maxAge)*time.Second).UTC().Format("Mon, 02 Jan 2006 15:04:05")+" GMT")
		w.Header().Set("Cache-Control", "public, proxy-revalidate, no-transform, max-age="+strconv.Itoa(maxAge))
	} else {
		w.Header().Set("Expires", "Thu, 01 Jan 1970 00:00:00 GMT")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
	}
	w.Header().Set("Last-Modified", lastModified)
	// PHP spells the header "ETag". Header.Set canonicalises it to "Etag",
	// so assign the map key directly to keep the byte-level header spelling.
	w.Header()["ETag"] = []string{etag}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	disposition := "inline"
	if download {
		disposition = "attachment"
	}
	w.Header().Set("Content-Disposition", disposition+`; filename="`+noNS(id)+`";`)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", mime)

	if r.Header.Get("If-None-Match") == etag ||
		(r.Header.Get("If-None-Match") == "" && r.Header.Get("If-Modified-Since") == lastModified) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	if header := r.Header.Get("Range"); strings.HasPrefix(header, "bytes=") {
		part := strings.SplitN(strings.TrimPrefix(header, "bytes="), ",", 2)[0]
		bounds := strings.SplitN(part, "-", 2)
		start, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
		end := len(data) - 1
		if len(bounds) == 2 && strings.TrimSpace(bounds[1]) != "" {
			end, err1 = strconv.Atoi(strings.TrimSpace(bounds[1]))
		}
		if err1 == nil && start >= 0 && start <= end && end < len(data) {
			w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[start : end+1])
			return
		}
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		_, _ = w.Write([]byte("Bad Range Request!"))
		return
	}
	_, _ = w.Write(data)
}

// serveDetail implements /lib/exe/detail.php: the media detail HTML page
// wraps the image in the template's dedicated detail shell.
func (h *Handler) serveDetail(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	media := q.Get("media")
	id := storage.CleanIDWithConfig(stripControl(media), h.cfg.IDConfig)
	pageID := h.cleanID(q.Get("id"))
	if pageID == "" {
		pageID = id
	}
	if h.cfg.Auth != nil {
		p := h.requestPrincipal(r)
		if h.cfg.Auth.CheckAccess(r.Context(), wiki.PageID(mediaACLPath(id)), p) < 1 {
			h.denied(w, r, pageID, "Sorry, you don't have enough rights to continue.")
			return
		}
	}
	d := &detailModel{mediaID: id, fileName: noNSorNS(id)}
	mediaData, err := h.cfg.Store.ReadMedia(r.Context(), id, 0)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		d.error = "File not found"
	} else {
		info, infoErr := h.cfg.Store.MediaInfo(r.Context(), id, 0)
		if infoErr != nil || info.ModTime == 0 {
			info.ModTime = time.Now().Unix()
			info.Size = int64(len(mediaData))
			info.Mime, _ = h.mediaMIME(id)
		}
		d.date = time.Unix(info.ModTime, 0).UTC()
		d.niceSize = niceMediaSize(info.Size)
		d.format = mediaFormat(info.Mime, id)
		d.width, d.height = mediaDimensions(r.Context(), h.cfg.Store, id)
		// PHP builds these with '&' separators and hsc() escapes them once.
		d.origURL = h.basePath() + "lib/exe/fetch.php?cache=&media=" + id
		tok := mediaToken(id, "900", "700", h.cfg.MediaSalt)
		d.scaledURL = h.basePath() + "lib/exe/fetch.php?cache=&w=900&h=700&fit=1&tok=" + tok + "&media=" + id
		// PHP's metadata index is not built in this environment, so no
		// references are found (matching the reference detail page).
		d.references = nil
	}
	h.renderWithBody(w, r, pageID, "detail", "", withTitleID(id), withDetail(d))
}

// withDetail attaches the media detail model to the template.
func withDetail(d *detailModel) bodyOption {
	return func(m *templateModel) { m.detailModel = d }
}

// mediaFormat returns the human-readable image format DokuWiki shows in the
// detail metadata list (the "Format:" row).
func mediaFormat(mime, id string) string {
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(id), ".")) {
	case "png":
		return "PNG"
	case "jpg", "jpeg":
		return "JPEG"
	case "gif":
		return "GIF"
	case "svg":
		return "SVG"
	case "webp":
		return "WebP"
	case "bmp":
		return "BMP"
	case "tif", "tiff":
		return "TIFF"
	}
	switch mime {
	case "image/png":
		return "PNG"
	case "image/jpeg":
		return "JPEG"
	case "image/gif":
		return "GIF"
	}
	return strings.ToUpper(strings.TrimPrefix(filepath.Ext(id), "."))
}

// niceMediaSize mirrors JpegMeta._parseFileInfo(): sizes below 1 KiB are
// shown in bytes, otherwise the size is rounded to whole KiB/MiB.
func niceMediaSize(size int64) string {
	switch {
	case size < 1024:
		return strconv.FormatInt(size, 10) + "B"
	case size < 1024*1024:
		return strconv.FormatInt((size+512)/1024, 10) + "KB"
	case size < 1024*1024*1024:
		return strconv.FormatInt((size+512*1024)/(1024*1024), 10) + "MB"
	default:
		return strconv.FormatInt(size, 10) + "B"
	}
}

// mediaDimensions returns the intrinsic width and height of an image. The
// store exposes the raw media bytes through ReadMedia, which Go's image
// decoders can inspect even when the file is not a JPEG.
func mediaDimensions(ctx context.Context, store wiki.Store, id string) (int, int) {
	data, err := store.ReadMedia(ctx, id, 0)
	if err != nil {
		return 0, 0
	}
	cfg, _, err := image.DecodeConfig(strings.NewReader(string(data)))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

func isExternalMedia(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "ftp://")
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	if n < 0 {
		return 0
	}
	return n
}

// phpIntString mirrors a PHP (int) cast of a request value: leading
// whitespace/sign and digits are consumed, the rest is ignored.
func phpIntString(s string) string {
	s = strings.TrimLeft(s, " \t\n\r\v\f")
	if s == "" {
		return "0"
	}
	sign := ""
	if s[0] == '+' || s[0] == '-' {
		if s[0] == '-' {
			sign = "-"
		}
		s = s[1:]
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return "0"
	}
	n := strings.TrimLeft(s[:i], "0")
	if n == "" {
		return "0"
	}
	return sign + n
}

// resizeMedia decodes a raster image and returns a resized (or centre-cropped)
// copy. SVG and unrecognised formats are returned unchanged.
func resizeMedia(data []byte, mime string, width, height int, fit bool) ([]byte, bool) {
	if width <= 0 && height <= 0 {
		return data, false
	}
	src, _, err := image.Decode(strings.NewReader(string(data)))
	if err != nil {
		return data, false
	}
	bounds := src.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	if sw <= 0 || sh <= 0 {
		return data, false
	}
	dw, dh := width, height
	if dw <= 0 {
		dw = sw * height / sh
	}
	if dh <= 0 {
		dh = sh * width / sw
	}
	if !fit && width > 0 && height > 0 {
		// Centre crop to the requested aspect before scaling.
		aspect := float64(width) / float64(height)
		cw, ch := sw, int(float64(sw)/aspect+0.5)
		if ch > sh {
			ch, cw = sh, int(float64(sh)*aspect+0.5)
		}
		crop := image.Rect(bounds.Min.X+(sw-cw)/2, bounds.Min.Y+(sh-ch)/2, 0, 0)
		crop.Max = crop.Min.Add(image.Pt(cw, ch))
		src = croppedImage(src, crop)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			sx := bounds.Min.X + x*src.Bounds().Dx()/dw
			sy := bounds.Min.Y + y*src.Bounds().Dy()/dh
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	var out strings.Builder
	switch mime {
	case "image/png":
		err = png.Encode(&out, dst)
	case "image/jpeg":
		err = jpeg.Encode(&out, dst, nil)
	case "image/gif":
		err = gif.Encode(&out, dst, nil)
	default:
		return data, false
	}
	if err != nil {
		return data, false
	}
	return []byte(out.String()), true
}

func croppedImage(src image.Image, r image.Rectangle) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		for x := 0; x < r.Dx(); x++ {
			dst.Set(x, y, src.At(r.Min.X+x, r.Min.Y+y))
		}
	}
	return dst
}
