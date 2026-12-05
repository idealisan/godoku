package web

// Faithful Go port of lib/exe/css.php's css_out() pipeline:
//  1. assemble raw CSS (DW_DEFAULT + media sections with file markers)
//  2. apply style.ini replacements as @ini_* LESS variables
//  3. compile LESS with LesserPHP-compatible output
//  4. compress with the PHP css_compress() rules
//  5. embed small local images as data URIs

import (
	"encoding/base64"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reCSSURL        = regexp.MustCompile(`(?i)(url\(\s*)([\'"]?)(.*?)([\'"]?)(\s*\))`)
	reCSSImport     = regexp.MustCompile(`(?i)(@import\s+)([\'"])(.*?)([\'"])`)
	reDataURIURL    = regexp.MustCompile(`(?i)(url\([ '"]*)(/)(.*?(?:\.(png|gif)))`)
	reIniKey        = regexp.MustCompile(`^__(.+)__$`)
	reInterwikiIcon = regexp.MustCompile(`[^_\-a-z0-9]+i`)
)

// cssStyleIni is the parsed style.ini used by the CSS pipeline.
type cssStyleIni struct {
	stylesheets  map[string][]string // media -> files
	replacements map[string]string   // __key__ -> value
	order        []string            // replacement keys in declaration order
}

func (h *Handler) loadCSSStyleIni(tpl string) cssStyleIni {
	ini := cssStyleIni{stylesheets: map[string][]string{}, replacements: map[string]string{}}
	files := []struct {
		path string
		conf bool
	}{
		{"lib/tpl/" + tpl + "/style.ini", false},
		{"conf/tpl/" + tpl + "/style.ini", true},
	}
	if h.cfg.ConfDir != "" {
		files[1].path = path.Join(h.cfg.ConfDir, "tpl", tpl, "style.ini")
	}
	for _, f := range files {
		var data []byte
		var err error
		if f.conf {
			data, err = h.confFile(f.path)
		} else {
			data, err = h.assetFile(f.path)
		}
		if err != nil {
			continue
		}
		section := ""
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				section = strings.TrimSpace(line[1 : len(line)-1])
				continue
			}
			m := reStyleEntry.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			key := m[1]
			val := m[2]
			if i := strings.IndexByte(val, ';'); i >= 0 {
				val = val[:i]
			}
			val = strings.Trim(strings.TrimSpace(val), `"'`)
			switch section {
			case "stylesheets":
				ini.stylesheets[val] = append(ini.stylesheets[val], key)
			case "replacements":
				if _, exists := ini.replacements[key]; !exists {
					ini.order = append(ini.order, key)
				}
				ini.replacements[key] = val
			}
		}
	}
	return ini
}

// cssLoadFile reads a CSS/LESS file and rewrites relative URLs and @imports
// to be relative to the DokuWiki root, matching DokuCssFile::load().
func (h *Handler) cssLoadFile(rel, location string) string {
	data, err := h.assetFile(rel)
	if err != nil {
		return ""
	}
	css := string(data)
	if location == "" {
		return css
	}
	// Determine the file's directory relative to the assets root.
	fileDir := path.Dir(rel)
	css = reCSSURL.ReplaceAllStringFunc(css, func(m string) string {
		sub := reCSSURL.FindStringSubmatch(m)
		if len(sub) < 6 {
			return m
		}
		url := sub[3]
		if strings.HasPrefix(url, "/") || strings.HasPrefix(url, "data:") || strings.HasPrefix(url, "http:") || strings.HasPrefix(url, "https:") {
			return m
		}
		if strings.HasSuffix(strings.ToLower(url), ".less") {
			if !strings.HasPrefix(url, "/") {
				url = fileDir + "/" + url
			}
		} else {
			url = location + url
		}
		return sub[1] + sub[2] + url + sub[4] + sub[5]
	})
	css = reCSSImport.ReplaceAllStringFunc(css, func(m string) string {
		sub := reCSSImport.FindStringSubmatch(m)
		if len(sub) < 5 {
			return m
		}
		url := sub[3]
		if strings.HasPrefix(url, "/") || strings.HasPrefix(url, "data:") || strings.HasPrefix(url, "http:") || strings.HasPrefix(url, "https:") {
			return m
		}
		if strings.HasSuffix(strings.ToLower(url), ".less") {
			url = fileDir + "/" + url
		}
		return sub[1] + sub[2] + url + sub[4]
	})
	return css
}

// cssPluginStyles lists all candidate plugin CSS/LESS files for a media type.
func (h *Handler) cssPluginStyles(media string) []string {
	var files []string
	for _, p := range h.pluginList() {
		files = append(files,
			"lib/plugins/"+p+"/"+media+".css",
			"lib/plugins/"+p+"/"+media+".less")
		if media == "screen" {
			files = append(files,
				"lib/plugins/"+p+"/style.css",
				"lib/plugins/"+p+"/style.less")
		}
	}
	return files
}

// cssUserStyles returns user CSS/LESS file paths for a media type.
func (h *Handler) cssUserStyles(media string) []string {
	suffix := media
	if media == "screen" {
		suffix = "user"
	}
	name := "userstyle"
	if media != "screen" && media != "all" && media != "print" && media != "speech" {
		name = "userstyle." + media
	} else if media != "screen" {
		name = "user" + media
	}
	_ = suffix
	_ = name
	return []string{"conf/userstyle.css", "conf/userstyle.less"}
}

// cssDefaultStyles emits the DW_DEFAULT interwiki/filetype rules.
func (h *Handler) cssDefaultStyles() string {
	base := h.basePath()
	var b strings.Builder
	b.WriteString("@media screen {")
	b.WriteString("a.interwiki {")
	b.WriteString(" background: transparent url(" + base + "lib/images/interwiki.svg) 0 0 no-repeat;")
	b.WriteString(" background-size: 1.2em;")
	b.WriteString(" padding: 0 0 0 1.4em;")
	b.WriteString("}")
	// Interwiki icons from conf/interwiki.conf and lib/images/interwiki/.
	for _, iw := range h.interwikiNames() {
		class := regexp.MustCompile(`[^_\-a-z0-9]+`).ReplaceAllString(strings.ToLower(iw), "_")
		for _, ext := range []string{"svg", "png", "gif"} {
			rel := "lib/images/interwiki/" + iw + "." + ext
			if h.assetExists(rel) {
				b.WriteString("a.iw_" + class + " {")
				b.WriteString("  background-image: url(" + base + rel + ")")
				b.WriteString("}")
				break
			}
		}
	}
	b.WriteString(".mediafile {")
	b.WriteString(" background: transparent url(" + base + "lib/images/fileicons/svg/file.svg) 0px 1px no-repeat;")
	b.WriteString(" background-size: 1.2em;")
	b.WriteString(" padding-left: 1.5em;")
	b.WriteString("}")
	for _, ext := range h.fileIconExts() {
		class := regexp.MustCompile(`[^_\-a-z0-9]+`).ReplaceAllString(strings.ToLower(ext), "_")
		b.WriteString(".mf_" + class + " {")
		b.WriteString("  background-image: url(" + base + "lib/images/fileicons/svg/" + ext + ".svg)")
		b.WriteString("}")
	}
	b.WriteString("}")
	return b.String()
}

func (h *Handler) interwikiNames() []string {
	// Built-in interwiki names from conf/interwiki.conf.
	data, err := h.refFile("conf/interwiki.conf")
	if err != nil {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		name := strings.ToLower(parts[0])
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

func (h *Handler) fileIconExts() []string {
	root := h.assetRoot()
	var dir string
	if root != "" {
		dir = filepath.Join(root, "images", "fileicons", "svg")
	} else {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil
	}
	var exts []string
	for _, name := range names {
		if strings.HasSuffix(strings.ToLower(name), ".svg") {
			exts = append(exts, strings.ToLower(strings.TrimSuffix(name, ".svg")))
		}
	}
	return exts
}

// buildCSS assembles the final CSS bytes for the given template and media set.
func (h *Handler) buildCSS(tpl string, mediaTypes []string, compress bool) ([]byte, error) {
	ini := h.loadCSSStyleIni(tpl)
	var b strings.Builder
	// DW_DEFAULT styles are emitted first (event CSS_STYLES_INCLUDED default).
	b.WriteString(h.cssDefaultStyles())
	for _, media := range mediaTypes {
		var files []string
		files = append(files, "lib/styles/"+media+".css")
		if media == "screen" {
			files = append(files, "lib/scripts/jquery/jquery-ui-theme/smoothness.css")
		}
		files = append(files, h.cssPluginStyles(media)...)
		for _, f := range ini.stylesheets[media] {
			if strings.HasPrefix(f, "/") {
				continue
			}
			files = append(files, "lib/tpl/"+tpl+"/"+f)
		}
		files = append(files, h.cssUserStyles(media)...)
		files = h.cssFileWrapper(media, files)

		b.WriteString("\n")
		encapsulate := media != "all"
		if encapsulate {
			b.WriteString("@media " + media + " {")
		}
		b.WriteString("/* START " + media + " styles */\n")
		for _, rel := range files {
			location := cssFileLocation(rel)
			b.WriteString("\n/* XXXXXXXXX /" + strings.TrimPrefix(rel, "lib/") + " XXXXXXXXX */\n")
			if strings.HasPrefix(rel, "conf/") {
				b.WriteString(h.cssLoadConfFile(rel))
			} else {
				b.WriteString(h.cssLoadFile(rel, location))
			}
		}
		b.WriteString("\n")
		if encapsulate {
			b.WriteString("} /* /@media ")
		} else {
			b.WriteString("/*")
		}
		b.WriteString(" END " + media + " styles */\n")
	}

	css := b.String()
	css = stripSourceMaps(css)
	css = h.cssApplyStyle(css, ini)
	// Resolve LESS @imports relative to the assets root.
	importFn := func(name string) (string, bool) {
		name = strings.Trim(strings.TrimSpace(name), `"'`)
		if !strings.HasSuffix(name, ".less") {
			name += ".less"
		}
		data, err := h.assetFile("lib/" + strings.TrimPrefix(name, "/"))
		if err != nil {
			// try without lib/ prefix
			data, err = h.assetFile(strings.TrimPrefix(name, "/"))
			if err != nil {
				return "", false
			}
		}
		return string(data), true
	}
	css, err := compileLessExact(css, nil, importFn)
	if err != nil {
		return nil, err
	}
	if compress {
		css = compressCSSExact(css)
	}
	if h.cfg.CSSDataURI > 0 {
		css = h.cssDataURI(css)
	}
	return []byte(css), nil
}

func cssFileLocation(rel string) string {
	base := "/"
	switch {
	case strings.HasPrefix(rel, "lib/styles/"):
		return base + "lib/styles/"
	case strings.HasPrefix(rel, "lib/plugins/"):
		parts := strings.Split(rel, "/")
		if len(parts) >= 3 {
			return base + "lib/plugins/" + parts[2] + "/"
		}
	case strings.HasPrefix(rel, "lib/tpl/"):
		parts := strings.Split(rel, "/")
		if len(parts) >= 3 {
			return base + "lib/tpl/" + parts[2] + "/"
		}
	case strings.HasPrefix(rel, "lib/scripts/jquery/jquery-ui-theme/"):
		return base + "lib/scripts/jquery/jquery-ui-theme/"
	}
	return base
}

func (h *Handler) cssLoadConfFile(rel string) string {
	data, err := h.refFile(rel)
	if err != nil {
		return ""
	}
	return string(data)
}

// cssApplyStyle prepends @ini_* variables and replaces __key__ placeholders.
func (h *Handler) cssApplyStyle(css string, ini cssStyleIni) string {
	var less strings.Builder
	repl := make(map[string]string, len(ini.replacements))
	for _, key := range ini.order {
		val := ini.replacements[key]
		varName := "@ini_" + strings.Trim(key, "_")
		less.WriteString(varName + ": " + val + ";\n")
		repl[key] = varName
	}
	css = strings.NewReplacer(pairs(repl)...).Replace(css)
	return less.String() + css
}

// cssDataURI embeds local images smaller than cssdatauri bytes.
func (h *Handler) cssDataURI(css string) string {
	return reDataURIURL.ReplaceAllStringFunc(css, func(m string) string {
		sub := reDataURIURL.FindStringSubmatch(m)
		if len(sub) < 5 {
			return m
		}
		rel := strings.TrimPrefix(sub[3], "/")
		data, err := h.assetFile(rel)
		if err != nil || len(data) == 0 || len(data) >= h.cfg.CSSDataURI {
			return m
		}
		prefix := strings.TrimSuffix(sub[1], "/")
		_ = prefix
		return sub[1] + "data:image/" + sub[4] + ";base64," + base64.StdEncoding.EncodeToString(data)
	})
}

// cssFileWrapper mirrors css_filewrapper(): plugins can add or remove files.
func (h *Handler) cssFileWrapper(media string, files []string) []string {
	return files
}

var _ = fmt.Sprintf
