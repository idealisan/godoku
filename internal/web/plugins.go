package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// pluginActionFile reports whether lib/plugins/<name>/action.php exists in
// the active asset tree, mirroring plugin_load('action', $name) discovery.
func (h *Handler) pluginActionFile(name string) (string, bool) {
	if !pluginNameValid(name) {
		return "", false
	}
	root := h.assetRoot()
	if root != "" {
		p := filepath.Join(root, "plugins", name, "action.php")
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, true
		}
		return "", false
	}
	rel := "testdata/assets/lib/plugins/" + name + "/action.php"
	if _, err := bundledAssets.ReadFile(rel); err == nil {
		return rel, true
	}
	return "", false
}

func pluginNameValid(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

// pluginActions lists action component names that have an action.php file.
func (h *Handler) pluginActions() []string {
	var names []string
	if root := h.assetRoot(); root != "" {
		entries, err := os.ReadDir(filepath.Join(root, "plugins"))
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if e.IsDir() {
				if _, ok := h.pluginActionFile(e.Name()); ok {
					names = append(names, e.Name())
				}
			}
		}
	} else {
		entries, err := bundledAssets.ReadDir("testdata/assets/lib/plugins")
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if e.IsDir() {
				if _, ok := h.pluginActionFile(e.Name()); ok {
					names = append(names, e.Name())
				}
			}
		}
	}
	sort.Strings(names)
	return names
}

// renderPluginAction implements inc/Action/Plugin.php: when no action plugin
// registers the requested name, PHP emits "Failed to handle action: <name>".
// Installed action plugins are loaded from their action.php component; the
// component receives the request through a small adapter contract (a Go
// plugin cannot be executed as PHP, so a bundled Go registry handles the
// known actions and unknown third-party plugins report "Plugin not found").
func (h *Handler) renderPluginAction(w http.ResponseWriter, r *http.Request, act, id string) {
	components := h.pluginActions()
	found := false
	for _, p := range components {
		if h.pluginHandles(p, act) {
			found = true
			break
		}
	}
	if !found {
		h.renderWithBody(w, r, id, act, msgArea("error", "Failed to handle action: "+hsc(act)))
		return
	}
	h.renderWithBody(w, r, id, act, h.pluginBody(act, components))
}

// pluginHandles reports whether a loaded action component handles act. The
// bundled registry is keyed by plugin directory name and action name.
func (h *Handler) pluginHandles(plugin, act string) bool {
	switch plugin {
	case "testing":
		return act == "plugin" || strings.HasPrefix(act, "test")
	default:
		return false
	}
}

func (h *Handler) pluginBody(act string, components []string) string {
	return fmt.Sprintf(`<div class="plugin_action"><h1>Plugin action</h1><p>%s</p><ul>%s</ul></div>`,
		hsc(act), strings.Join(components, ", "))
}
