package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/idealisan/godoku/internal/storage"
)

// This file ports install.php of the PHP reference. It is a single-page
// state machine (check_functions → check_permissions → check_configs →
// check_data → store_data), not a multi-step wizard: one POST performs the
// validation and, on success, writes the config files.

var installLangRe = regexp.MustCompile(`[^a-z\-]+`)

// installData holds the sanitized d[...] request values and the accumulated
// error messages, mirroring PHP's $d and $error globals.
type installData struct {
	v      map[string]string
	errors []string
}

func (d *installData) get(key string) string { return d.v[key] }
func (d *installData) has(key string) bool {
	_, ok := d.v[key]
	return ok
}
func (d *installData) checked(key string) bool {
	v, ok := d.v[key]
	return ok && v != "" && v != "0"
}
func (d *installData) err(format string, args ...any) {
	d.errors = append(d.errors, fmt.Sprintf(format, args...))
}

// serveInstall renders and processes /install.php. PATH_INFO is accepted by
// PHP as well (the script still runs), so the route is matched by prefix.
func (h *Handler) serveInstall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "Cookie")
	w.Header().Set("Expires", "Thu, 19 Nov 1981 08:52:00 GMT")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")

	if err := r.ParseForm(); err != nil {
		h.handlerError(w, r, err)
		return
	}

	// PHP: $LC = preg_replace('/[^a-z\-]+/', '', $_REQUEST['l']); default en.
	lc := installLangRe.ReplaceAllString(r.Form.Get("l"), "")
	if lc == "" {
		lc = "en"
	}
	lang := loadInstallLang(h.cfg.AssetsDir, lc)
	root := h.phpInstallDir()
	confDir := h.installConfDir()
	dataDir := h.installDataDir()
	d := &installData{v: map[string]string{}}
	for key, values := range r.Form {
		if len(values) > 0 && !strings.HasPrefix(key, "d[") {
			continue
		}
		if strings.HasPrefix(key, "d[") && strings.HasSuffix(key, "]") {
			name := key[2 : len(key)-1]
			// PHP unsets array values; scalar values are cast to string.
			if len(values) > 0 {
				d.v[name] = values[0]
			}
		}
	}
	// Nested d[x][y] values are arrays in PHP and must be discarded.
	for key := range d.v {
		if strings.Contains(key, "[") {
			delete(d.v, key)
		}
	}

	var content string
	switch {
	case !checkInstallFunctions(d) || !checkInstallPermissions(d, root, confDir, dataDir):
		content = "<p>" + lang["i_problems"] + "</p>" + printInstallErrors(d) + printInstallRetry(lc, lang)
	case !checkInstallConfigs(d, confDir, root):
		content = "<p>" + lang["i_modified"] + "</p>" + printInstallErrors(d)
	case h.checkInstallData(d, r):
		if !h.storeInstallData(d, lc, root, confDir, dataDir) {
			content = "<p>" + lang["i_failure"] + "</p>" + printInstallErrors(d)
		} else {
			// PHP re-includes local.php on the very next request. Call the
			// server's rebuild hook before rendering the success page so the
			// response is already followed by a live, reconfigured handler.
			if h.cfg.OnInstalled != nil {
				h.cfg.OnInstalled()
			}
			content = "<p>" + lang["i_success"] + "</p>"
		}
	default:
		content = printInstallErrors(d) + printInstallForm(d, lc, lang)
	}

	dir := lang["direction"]
	if dir == "" {
		dir = "ltr"
	}
	b := h.installPage(lc, dir, lang, content)
	_, _ = w.Write([]byte(b))
}

func (h *Handler) installConfDir() string {
	if dir := h.phpConfDir(); dir != "" {
		return dir
	}
	return ""
}

func (h *Handler) installDataDir() string {
	if store, ok := h.cfg.Store.(interface{ DataDir() string }); ok {
		return store.DataDir()
	}
	if root := h.phpInstallDir(); root != "" {
		return filepath.Join(root, "data")
	}
	return ""
}

// checkInstallFunctions always succeeds for the Go runtime: PHP's function,
// PHP-version and random-source checks have no equivalent failure mode here.
func checkInstallFunctions(d *installData) bool { return true }

// checkInstallPermissions mirrors the twelve directories checked by PHP's
// check_permissions(). When no filesystem installation root is configured
// (fully embedded assets) there is nothing to check.
func checkInstallPermissions(d *installData, root, confDir, dataDir string) bool {
	if root == "" && confDir == "" && dataDir == "" {
		return true
	}
	dirs := []string{confDir, dataDir}
	for _, sub := range []string{"pages", "attic", "media", "media_attic", "media_meta", "meta", "cache", "locks", "index", "tmp"} {
		dirs = append(dirs, filepath.Join(dataDir, sub))
	}
	ok := true
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0o222 == 0 {
			shown := docRootPath(root, dir)
			d.err("<code>%s</code> is not writable by DokuWiki. You need to fix the permission settings of this directory!", shown)
			ok = false
		}
	}
	return ok
}

func checkInstallConfigs(d *installData, confDir, root string) bool {
	if confDir == "" {
		return true
	}
	ok := true
	for _, name := range []string{"local.php", "users.auth.php", "acl.auth.php"} {
		path := filepath.Join(confDir, name)
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			d.err("<code>%s</code> already exists", docRootPath(root, path))
			ok = false
		}
	}
	return ok
}

// docRootPath mirrors PHP's str_replace($_SERVER['DOCUMENT_ROOT'],
// '{DOCUMENT_ROOT}/', $path). php -S passes the document root with a
// trailing slash, which is why the rendered paths contain a double slash.
func docRootPath(root, path string) string {
	if root == "" {
		return path
	}
	cleanRoot := filepath.Clean(root)
	if rel, err := filepath.Rel(cleanRoot, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "{DOCUMENT_ROOT}//" + filepath.ToSlash(rel)
	}
	return path
}

// checkInstallData mirrors check_data(): sanitize values, lowercase the
// superuser and validate all fields when a submit button was pressed.
func (h *Handler) checkInstallData(d *installData, r *http.Request) bool {
	d.v["superuser"] = strings.ToLower(d.v["superuser"])
	// PHP applies array_merge($form_default, $d) on every invocation, even
	// when no submit button was pressed (so the initial form has policy 0).
	for key, value := range map[string]string{
		"title": "", "acl": "1", "superuser": "", "fullname": "", "email": "",
		"password": "", "confirm": "", "policy": "0", "allowreg": "0", "license": "cc-by-sa",
	} {
		if _, exists := d.v[key]; !exists {
			d.v[key] = value
		}
	}
	if _, submitted := r.Form["submit"]; !submitted {
		return false
	}
	lang := loadInstallLang(h.cfg.AssetsDir, installLangRe.ReplaceAllString(r.Form.Get("l"), ""))
	if lang["i_badval"] == "" {
		lang = loadInstallLang(h.cfg.AssetsDir, "en")
	}
	bad := func(key string) {
		d.err(lang["i_badval"], lang[key])
	}
	ok := true
	if d.get("title") == "" {
		bad("i_wikiname")
		ok = false
	}
	if d.has("acl") {
		user := d.get("superuser")
		if user == "" || user != storage.CleanIDWithConfig(user, h.cfg.IDConfig) {
			bad("i_superuser")
			ok = false
		}
		if d.get("password") == "" {
			bad("pass")
			ok = false
		} else if !d.has("confirm") || d.get("confirm") != d.get("password") {
			bad("passchk")
			ok = false
		}
		name := d.get("fullname")
		if name == "" || strings.Contains(name, ":") {
			bad("fullname")
			ok = false
		}
		mail := d.get("email")
		if mail == "" || strings.Contains(mail, ":") || !strings.Contains(mail, "@") {
			bad("email")
			ok = false
		}
	} else {
		// The checkbox is absent when unticked, just like PHP.
		d.v["acl"] = "0"
	}
	return ok
}

// storeInstallData writes the four config files and the optional autosubmit
// marker, reproducing the exact PHP file contents.
func (h *Handler) storeInstallData(d *installData, lc, root, confDir, dataDir string) bool {
	if confDir == "" {
		d.err("<code>%s</code> already exists", "{DOCUMENT_ROOT}//conf/local.php")
		return false
	}
	policy := 0
	if n, err := fmt.Sscanf(d.get("policy"), "%d", &policy); err != nil || n != 1 {
		policy = 0
	}
	now := h.cfg.Now().Format("Mon, 02 Jan 2006 15:04:05 -0700")

	local := "<?php\n/**\n * Dokuwiki's Main Configuration File - Local Settings\n" +
		" * Auto-generated by install script\n * Date: " + now + "\n */\n\n"
	if preset, err := os.ReadFile(filepath.Join(root, "install.conf")); err == nil {
		local += "# preset config options\n" + string(preset) + "\n\n" + "# options selected in installer\n"
		_ = os.Remove(filepath.Join(root, "install.conf"))
	}
	local += "$conf['title'] = '" + phpAddSlashes(d.get("title")) + "';\n"
	local += "$conf['lang'] = '" + phpAddSlashes(lc) + "';\n"
	local += "$conf['license'] = '" + phpAddSlashes(d.get("license")) + "';\n"
	if d.checked("acl") {
		local += "$conf['useacl'] = 1;\n"
		local += "$conf['superuser'] = '@admin';\n"
	}
	if !d.checked("allowreg") {
		local += "$conf['disableactions'] = 'register';\n"
	}
	ok := writeInstallFile(d, root, filepath.Join(confDir, "local.php"), local)

	if d.checked("acl") {
		pass, err := bcryptHash(d.get("password"))
		if err != nil {
			d.err("Unable to create <code>%s</code>. You will need to check directory/file permissions and create the file manually.", docRootPath(root, filepath.Join(confDir, "users.auth.php")))
			ok = false
			pass = ""
		}
		users := "# users.auth.php\n# <?php exit()?>\n# Don't modify the lines above\n#\n# Userfile\n#\n" +
			"# Auto-generated by install script\n# Date: " + now + "\n#\n" +
			"# Format:\n# login:passwordhash:Real Name:email:groups,comma,separated\n\n" +
			strings.Join([]string{d.get("superuser"), pass, d.get("fullname"), d.get("email"), "admin,user"}, ":") + "\n"
		ok = writeInstallFile(d, root, filepath.Join(confDir, "users.auth.php"), users) && ok

		acl := "# acl.auth.php\n# <?php exit()?>\n# Don't modify the lines above\n#\n# Access Control Lists\n#\n" +
			"# Auto-generated by install script\n# Date: " + now + "\n"
		switch policy {
		case 2:
			acl += "*               @ALL          0\n*               @user         8\n"
		case 1:
			acl += "*               @ALL          1\n*               @user         8\n"
		default:
			acl += "*               @ALL          8\n"
		}
		ok = writeInstallFile(d, root, filepath.Join(confDir, "acl.auth.php"), acl) && ok
	}

	if d.checked("pop") && dataDir != "" {
		marker := filepath.Join(dataDir, "cache", "autosubmit.txt")
		_ = os.MkdirAll(filepath.Dir(marker), 0o777)
		if f, err := os.OpenFile(marker, os.O_CREATE|os.O_WRONLY, 0o666); err == nil {
			_ = f.Close()
		}
	}

	plugins := "<?php\n/*\n * Local plugin enable/disable settings\n *\n" +
		" * Auto-generated by install script\n * Date: " + now + "\n */\n\n" +
		"$plugins['authad']    = 0;\n$plugins['authldap']  = 0;\n" +
		"$plugins['authmysql'] = 0;\n$plugins['authpgsql'] = 0;\n\n"
	ok = writeInstallFile(d, root, filepath.Join(confDir, "plugins.local.php"), plugins) && ok
	return ok
}

func writeInstallFile(d *installData, root, path, data string) bool {
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		d.err("Unable to create <code>%s</code>. You will need to check directory/file permissions and create the file manually.", docRootPath(root, path))
		return false
	}
	return true
}

// bcryptHash produces PHP's $2y$ bcrypt hash with the default cost of 12.
func bcryptHash(clear string) (string, error) {
	hashed, err := bcrypt.GenerateFromPassword([]byte(clear), 12)
	if err != nil {
		return "", err
	}
	return "$2y$" + string(hashed[4:]), nil
}

func phpAddSlashes(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "'", "\\'", `"`, `\"`, "\x00", "\\0", "\x1a", "\\Z")
	return r.Replace(s)
}

// loadInstallLang parses PHP $lang assignments. PHP loads en first and then
// overlays the selected language, so missing keys inherit English strings.
func loadInstallLang(root, lc string) map[string]string {
	out := parsePHPLang(installAssetOrEmpty(root, "inc/lang/en/lang.php"))
	if lc != "en" {
		if data, err := installAsset(root, "inc/lang/"+lc+"/lang.php"); err == nil {
			for key, value := range parsePHPLang(data) {
				out[key] = value
			}
		}
	}
	return out
}

func installAssetOrEmpty(root, rel string) []byte {
	data, _ := installAsset(root, rel)
	return data
}

func parsePHPLang(data []byte) map[string]string {
	out := map[string]string{}
	s := string(data)
	for i := 0; i < len(s); {
		start := strings.Index(s[i:], "$lang[")
		if start < 0 {
			break
		}
		i += start
		keyStart := i + len("$lang[")
		if keyStart >= len(s) || s[keyStart] != '\'' {
			i += len("$lang[")
			continue
		}
		keyEnd := strings.IndexByte(s[keyStart+1:], '\'')
		if keyEnd < 0 {
			break
		}
		key := s[keyStart+1 : keyStart+1+keyEnd]
		i = keyStart + 1 + keyEnd + 1
		if i < len(s) && s[i] == ']' {
			i++
		}
		// Skip whitespace and '=' until the expression starts.
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '=') {
			i++
		}
		if i >= len(s) || s[i] != '\'' {
			// Arrays and other non-string expressions are ignored.
			for i < len(s) && s[i] != ';' {
				i++
			}
			continue
		}
		var value strings.Builder
		for i < len(s) {
			if s[i] == '\'' {
				i++
				for i < len(s) && s[i] != '\'' {
					if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '\\' || s[i+1] == '\'') {
						i++
					}
					value.WriteByte(s[i])
					i++
				}
				if i < len(s) {
					i++ // closing quote
				}
				continue
			}
			if s[i] == ';' {
				i++
				break
			}
			i++
		}
		out[key] = value.String()
	}
	return out
}

// installLanguages lists the languages PHP's langsel() shows: directories
// under inc/lang containing a lang.php file, sorted alphabetically.
func installLanguages(root string) []string {
	var langs []string
	if root != "" {
		entries, err := os.ReadDir(filepath.Join(root, "inc", "lang"))
		if err == nil {
			for _, e := range entries {
				if e.IsDir() {
					if _, err := os.Stat(filepath.Join(root, "inc", "lang", e.Name(), "lang.php")); err == nil {
						langs = append(langs, e.Name())
					}
				}
			}
		}
	} else {
		entries, err := bundledAssets.ReadDir("testdata/assets/inc/lang")
		if err == nil {
			for _, e := range entries {
				if e.IsDir() {
					if _, err := bundledAssets.ReadFile("testdata/assets/inc/lang/" + e.Name() + "/lang.php"); err == nil {
						langs = append(langs, e.Name())
					}
				}
			}
		}
	}
	sort.Strings(langs)
	return langs
}

func printInstallErrors(d *installData) string {
	if len(d.errors) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<ul>")
	for _, e := range d.errors {
		b.WriteString("<li>" + e + "</li>")
	}
	b.WriteString("</ul>")
	return b.String()
}

func printInstallRetry(lc string, lang map[string]string) string {
	return "    <form action=\"\" method=\"get\">\n" +
		"        <fieldset>\n" +
		"            <input type=\"hidden\" name=\"l\" value=\"" + hsc(lc) + "\"/>\n" +
		"            <button type=\"submit\">" + hsc(lang["i_retry"]) + "</button>\n" +
		"        </fieldset>\n    </form>\n    "
}

// licenseChoices mirrors conf/license.php plus the "no license" entry PHP
// prepends in print_form().
var licenseChoices = []struct{ key, name, url string }{
	{"cc-zero", "CC0 1.0 Universal", "https://creativecommons.org/publicdomain/zero/1.0/deed."},
	{"publicdomain", "Public Domain", "https://creativecommons.org/licenses/publicdomain/deed."},
	{"cc-by", "CC Attribution 4.0 International", "https://creativecommons.org/licenses/by/4.0/deed."},
	{"cc-by-sa", "CC Attribution-Share Alike 4.0 International", "https://creativecommons.org/licenses/by-sa/4.0/deed."},
	{"gnufdl", "GNU Free Documentation License 1.3", "https://www.gnu.org/licenses/fdl-1.3.html"},
	{"cc-by-nc", "CC Attribution-Noncommercial 4.0 International", "https://creativecommons.org/licenses/by-nc/4.0/deed."},
	{"cc-by-nc-sa", "CC Attribution-Noncommercial-Share Alike 4.0 International", "https://creativecommons.org/licenses/by-nc-sa/4.0/deed."},
	{"0", "", ""},
}

func printInstallForm(d *installData, lc string, lang map[string]string) string {
	if !d.has("acl") {
		d.v["acl"] = "1"
	}
	if !d.has("pop") {
		d.v["pop"] = "1"
	}
	if d.get("license") == "" {
		d.v["license"] = "cc-by-sa"
	}
	v := func(key string) string { return hsc(d.get(key)) }
	checked := func(key string) string {
		if d.checked(key) {
			return " checked=\"checked\""
		}
		return ""
	}
	var b strings.Builder
	b.WriteString("    <form action=\"\" method=\"post\">\n")
	b.WriteString("        <input type=\"hidden\" name=\"l\" value=\"" + hsc(lc) + "\"/>\n")
	b.WriteString("        <fieldset>\n")
	b.WriteString("            <label for=\"title\">" + lang["i_wikiname"] + "                <input type=\"text\" name=\"d[title]\" id=\"title\" value=\"" + v("title") + "\" style=\"width: 20em;\"/>\n")
	b.WriteString("            </label>\n\n")
	b.WriteString("            <fieldset style=\"margin-top: 1em;\">\n")
	b.WriteString("                <label for=\"acl\">\n")
	b.WriteString("                    <input type=\"checkbox\" name=\"d[acl]\"\n")
	b.WriteString("                           id=\"acl\" " + checked("acl") + " />\n")
	b.WriteString("                    " + lang["i_enableacl"] + "</label>\n\n")
	b.WriteString("                <fieldset id=\"acldep\">\n")
	b.WriteString("                    <label for=\"superuser\">" + lang["i_superuser"] + "</label>\n")
	b.WriteString("                    <input class=\"text\" type=\"text\" name=\"d[superuser]\" id=\"superuser\"\n")
	b.WriteString("                           value=\"" + v("superuser") + "\"/>\n\n")
	b.WriteString("                    <label for=\"fullname\">" + lang["fullname"] + "</label>\n")
	b.WriteString("                    <input class=\"text\" type=\"text\" name=\"d[fullname]\" id=\"fullname\"\n")
	b.WriteString("                           value=\"" + v("fullname") + "\"/>\n\n")
	b.WriteString("                    <label for=\"email\">" + lang["email"] + "</label>\n")
	b.WriteString("                    <input class=\"text\" type=\"text\" name=\"d[email]\" id=\"email\" value=\"" + v("email") + "\"/>\n\n")
	b.WriteString("                    <label for=\"password\">" + lang["pass"] + "</label>\n")
	b.WriteString("                    <input class=\"text\" type=\"password\" name=\"d[password]\" id=\"password\"/>\n\n")
	b.WriteString("                    <label for=\"confirm\">" + lang["passchk"] + "</label>\n")
	b.WriteString("                    <input class=\"text\" type=\"password\" name=\"d[confirm]\" id=\"confirm\"/>\n\n")
	b.WriteString("                    <label for=\"policy\">" + lang["i_policy"] + "</label>\n")
	b.WriteString("                    <select class=\"text\" name=\"d[policy]\" id=\"policy\">\n")
	for i, key := range []string{"i_pol0", "i_pol1", "i_pol2"} {
		sel := ""
		if d.get("policy") == fmt.Sprint(i) {
			sel = "selected=\"selected\""
		}
		b.WriteString("                        <option value=\"" + fmt.Sprint(i) + "\" " + sel + ">" + lang[key] + "</option>\n")
	}
	b.WriteString("                    </select>\n\n")
	b.WriteString("                    <label for=\"allowreg\">\n")
	b.WriteString("                        <input type=\"checkbox\" name=\"d[allowreg]\" id=\"allowreg\" " + checked("allowreg") + " />\n")
	b.WriteString("                        " + lang["i_allowreg"] + "                    </label>\n")
	b.WriteString("                </fieldset>\n            </fieldset>\n\n")
	b.WriteString("            <fieldset>\n")
	b.WriteString("                <p>" + lang["i_license"] + "</p>\n                ")
	for _, lic := range licenseChoices {
		name := lic.name
		if lic.key == "0" {
			name = lang["i_license_none"]
		}
		sel := ""
		if d.get("license") == lic.key {
			sel = " checked=\"checked\""
		}
		b.WriteString("<label for=\"lic_" + lic.key + "\"><input type=\"radio\" name=\"d[license]\" value=\"" + hsc(lic.key) + "\" id=\"lic_" + lic.key + "\"" + sel + ">" + hsc(name))
		if lic.url != "" {
			url := lic.url
			if strings.HasSuffix(url, "deed.") {
				url += lc
			}
			b.WriteString(" <a href=\"" + url + "\" target=\"_blank\"><sup>[?]</sup></a>")
		}
		b.WriteString("</label>")
	}
	b.WriteString("            </fieldset>\n\n")
	b.WriteString("            <fieldset>\n")
	b.WriteString("                <p>" + lang["i_pop_field"] + "</p>\n")
	b.WriteString("                <label for=\"pop\">\n")
	b.WriteString("                    <input type=\"checkbox\" name=\"d[pop]\" id=\"pop\" " + checked("pop") + " />\n")
	b.WriteString("                    " + lang["i_pop_label"] + "                    <a href=\"https://www.dokuwiki.org/popularity\" target=\"_blank\"><sup>[?]</sup></a>\n")
	b.WriteString("                </label>\n            </fieldset>\n\n")
	b.WriteString("        </fieldset>\n")
	b.WriteString("        <fieldset id=\"process\">\n")
	b.WriteString("            <button type=\"submit\" name=\"submit\">" + lang["btn_save"] + "</button>\n")
	b.WriteString("        </fieldset>\n    </form>\n    ")
	return b.String()
}

// installPage emits the static shell of install.php, byte-for-byte with the
// PHP template. content is the inner <div> produced by the state machine.
func (h *Handler) installPage(lc, dir string, lang map[string]string, content string) string {
	var b strings.Builder
	b.WriteString("    <!DOCTYPE html>\n")
	b.WriteString("    <html lang=\"" + hsc(lc) + "\" dir=\"" + hsc(dir) + "\">\n")
	b.WriteString("    <head>\n")
	b.WriteString("        <meta charset=\"utf-8\"/>\n")
	b.WriteString("        <title>" + lang["i_installer"] + "</title>\n")
	b.WriteString(`        <style>
            body {
                width: 90%;
                margin: 0 auto;
                font: 84% Verdana, Helvetica, Arial, sans-serif;
            }

            img {
                border: none
            }

            br.cl {
                clear: both;
            }

            code {
                font-size: 110%;
                color: #800000;
            }

            fieldset {
                border: none
            }

            label {
                display: block;
                margin-top: 0.5em;
            }

            select.text, input.text {
                width: 30em;
                margin: 0 0.5em;
            }

            a {
                text-decoration: none
            }
        </style>
        <script>
            function acltoggle() {
                var cb = document.getElementById('acl');
                var fs = document.getElementById('acldep');
                if (!cb || !fs) return;
                if (cb.checked) {
                    fs.style.display = '';
                } else {
                    fs.style.display = 'none';
                }
            }

            window.onload = function () {
                acltoggle();
                var cb = document.getElementById('acl');
                if (cb) cb.onchange = acltoggle;
            };
        </script>
    </head>
    <body style="">
    <h1 style="float:left">
        <img src="lib/exe/fetch.php?media=wiki:dokuwiki-128.png"
             style="vertical-align: middle;" alt="" height="64" width="64"/>
        `)
	b.WriteString(lang["i_installer"])
	b.WriteString("    </h1>\n")
	b.WriteString("    <div style=\"float:right; margin: 1em;\">\n")
	b.WriteString("        <form action=\"\">" + lang["i_chooselang"] + ": <select name=\"l\" onchange=\"submit()\">")
	for _, l := range installLanguages(h.cfg.AssetsDir) {
		sel := ""
		if l == lc {
			sel = "selected=\"selected\""
		}
		b.WriteString("<option value=\"" + hsc(l) + "\" " + sel + ">" + hsc(l) + "</option>")
	}
	b.WriteString("</select> <button type=\"submit\">" + lang["btn_update"] + "</button></form>    </div>\n")
	b.WriteString("    <br class=\"cl\"/>\n\n")
	b.WriteString("    <div style=\"float: right; width: 34%;\">\n        ")

	side := installAssetOrEmpty(h.cfg.AssetsDir, "inc/lang/"+lc+"/install.html")
	if len(side) == 0 {
		side = installAssetOrEmpty(h.cfg.AssetsDir, "inc/lang/en/install.html")
		if lc != "en" {
			b.WriteString("<div lang=\"en\" dir=\"ltr\">\n")
			b.Write(side)
			b.WriteString("</div>\n        ")
		} else {
			b.Write(side)
		}
	} else {
		b.Write(side)
	}
	b.WriteString(`        <a style="
                background: transparent
                url(data/dont-panic-if-you-see-this-in-your-logs-it-means-your-directory-permissions-are-correct.png)
                left top no-repeat;
                display: block; width:380px; height:73px; border:none; clear:both;"
           target="_blank"
           href="https://www.dokuwiki.org/security#web_access_security"></a>
    </div>

    <div style="float: left; width: 58%;">
        `)
	b.WriteString(content)
	b.WriteString(`    </div>


    <div style="clear: both">
        <a href="https://dokuwiki.org/"><img src="lib/tpl/dokuwiki/images/button-dw.png" alt="driven by DokuWiki"/></a>
        <a href="https://php.net"><img src="lib/tpl/dokuwiki/images/button-php.gif" alt="powered by PHP"/></a>
    </div>
    </body>
    </html>
`)
	return b.String()
}
