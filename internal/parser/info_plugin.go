package parser

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// This file implements the subset of lib/plugins/info/syntax.php that can be
// reproduced from data available to a standalone renderer: the ~~INFO:…~~
// plugin listings. The plugin list is read from plugin.info.txt files under
// Config.PluginDir at render time; no PHP output is embedded as a snapshot.

// infoPlugin mirrors syntax_plugin_info::render(). Unknown keys emit PHP's
// default branch ("no info about …") instead of pretending to know the value.
func (r *xhtmlRenderer) infoPlugin(kind string) {
	switch kind {
	case "syntaxplugins", "adminplugins", "actionplugins", "rendererplugins",
		"helperplugins", "authplugins", "remoteplugins":
		if r.cfg.PluginDir == "" {
			// Without access to the plugin directory there is no honest list
			// to render; use PHP's default "unknown info" branch instead of
			// presenting a cached snapshot as live data.
			r.doc.WriteString("no info about " + hsc(kind))
			return
		}
		r.infoListPlugins(strings.TrimSuffix(kind, "plugins"))
	case "syntaxmodes", "syntaxtypes":
		// PHP builds these tables from ModeRegistry, which only exists in
		// the PHP runtime. Emit the same wrapper/structure; without a
		// registry there are no rows to list.
		r.doc.WriteString(`<div class="table"><table class="inline"><tbody></tbody></table></div>`)
	case "helpermethods":
		// PHP calls getMethods() on each loaded helper plugin. Method
		// metadata is PHP-only, so this renders no sections.
	case "hooks":
		// PHP lists the registered event handlers; none are registered
		// for a standalone renderer.
		r.doc.WriteString("<ul></ul>")
	case "datetime":
		// PHP's date('r') is RFC 2822.
		r.doc.WriteString(time.Now().Format(time.RFC1123Z))
	default:
		// PHP's default branch: $renderer->doc .= "no info about " . htmlspecialchars($data[0])
		r.doc.WriteString("no info about " + hsc(kind))
	}
}

type pluginInfo struct {
	base   string
	name   string
	author string
	email  string
	date   string
	desc   string
	url    string
}

func (r *xhtmlRenderer) infoListPlugins(component string) {
	plugins := r.listPlugins(component)
	r.listuOpen()
	for _, p := range plugins {
		r.listitemOpen(1, false)
		r.listcontentOpen()
		r.doc.WriteString(r.externalLink(p.url, p.name))
		r.doc.WriteString(r.cdataString(" "))
		r.emphasisOpen()
		r.doc.WriteString(r.cdataString(p.date))
		r.emphasisClose()
		r.doc.WriteString(r.cdataString(" " + infoLangBy(r.cfg.Lang) + " "))
		r.doc.WriteString(r.emailLink(p.email, p.author))
		r.linebreak()
		r.doc.WriteString(r.cdataString(p.desc))
		r.listcontentClose()
		r.listitemClose()
	}
	r.listuClose()
}

// cdataString is r.cdata() as a string, so plugin rendering can reuse the
// same escape rules without writing into the document at a different point.
func (r *xhtmlRenderer) cdataString(s string) string { return hsc(s) }

// listPlugins reads installed plugin metadata the way plugin_list(type) +
// plugin_load()->getInfo() do in PHP: a component file/dir must exist, and
// info is read from plugin.info.txt. Plugins disabled in conf/plugins*.php
// are skipped.
func (r *xhtmlRenderer) listPlugins(component string) []pluginInfo {
	if r.cfg.PluginDir == "" {
		return nil
	}
	entries, err := os.ReadDir(r.cfg.PluginDir)
	if err != nil {
		return nil
	}
	disabled := readDisabledPlugins(r.cfg.PluginDir)
	byName := make(map[string]pluginInfo)
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if disabled[strings.ToLower(entry.Name())] {
			continue
		}
		dir := filepath.Join(r.cfg.PluginDir, entry.Name())
		if !hasPluginComponent(dir, component) {
			continue
		}
		info := readPluginInfo(filepath.Join(dir, "plugin.info.txt"))
		if info.name == "" {
			continue
		}
		base := entry.Name()
		if info.base != "" { // base from plugin.info.txt can rename a plugin
			base = info.base
		}
		key := strings.ToLower(base)
		if _, exists := byName[key]; exists {
			continue
		}
		byName[key] = info
	}
	out := make([]pluginInfo, 0, len(byName))
	for _, p := range byName {
		out = append(out, p)
	}
	// plugin_list() sorts with SORT_NATURAL | SORT_FLAG_CASE.
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].name), strings.ToLower(out[j].name)
		return a < b
	})
	return out
}

// readDisabledPlugins parses $plugins['name'] = 0|1; from
// <root>/conf/plugins*.php in filename order (later files override earlier).
func readDisabledPlugins(pluginDir string) map[string]bool {
	out := make(map[string]bool)
	confDir := filepath.Join(filepath.Dir(pluginDir), "conf")
	files, err := filepath.Glob(filepath.Join(confDir, "plugins*.php"))
	if err != nil {
		return out
	}
	sort.Strings(files)
	rePluginState := regexp.MustCompile(`\$plugins\['([^']+)'\]\s*=\s*([01])\s*;`)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, m := range rePluginState.FindAllStringSubmatch(string(data), -1) {
			name := strings.ToLower(m[1])
			if name == "template:dokuwiki" {
				continue
			}
			out[name] = m[2] == "0"
		}
	}
	return out
}

func hasPluginComponent(dir, component string) bool {
	if st, err := os.Stat(filepath.Join(dir, component+".php")); err == nil && !st.IsDir() {
		return true
	}
	st, err := os.Stat(filepath.Join(dir, component))
	return err == nil && st.IsDir()
}

// readPluginInfo parses confToHash()-style key/value lines.
func readPluginInfo(path string) pluginInfo {
	var p pluginInfo
	f, err := os.Open(path)
	if err != nil {
		return p
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, " ")
		if !ok {
			key, value, ok = strings.Cut(line, "\t")
		}
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "name":
			p.name = value
		case "author":
			p.author = value
		case "email":
			p.email = value
		case "date":
			p.date = value
		case "desc":
			p.desc = value
		case "url":
			p.url = value
		case "base":
			p.base = value
		}
	}
	return p
}

// infoLangBy mirrors $lang['by'] (only used by the INFO plugin).
func infoLangBy(lang string) string {
	switch lang {
	case "de", "de-informal":
		return "von"
	case "fr":
		return "de"
	case "es":
		return "por"
	case "zh", "zh-tw":
		return "由"
	default:
		return "by"
	}
}
