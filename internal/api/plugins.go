package api

import (
	"bufio"
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// The bundled DokuWiki remote plugins expose these methods in addition to the
// 61 core methods. PHP registers them from lib/plugins/{acl,usermanager,
// extension}/remote.php; all of them are non-public and guard their own admin
// checks. The registry is kept separate from `methods` so the core method
// count remains the PHP-defined 61.
func init() {
	registerPlugin("plugin.acl.listAcls", sPluginACLList,
		noParams()...)
	registerPlugin("plugin.acl.addAcl", sPluginACLAdd,
		req("scope"), req("user"), req("level"))
	registerPlugin("plugin.acl.delAcl", sPluginACLDel,
		req("scope"), req("user"))

	registerPlugin("plugin.usermanager.createUser", sPluginUMCreateUser,
		req("user"), req("name"), req("mail"), req("groups"),
		opt("password", String("")), opt("notify", Bool(false)))
	registerPlugin("plugin.usermanager.deleteUser", sPluginUMDeleteUser,
		req("user"))

	registerPlugin("plugin.extension.list", sPluginExtensionList, noParams()...)
	registerPlugin("plugin.extension.search", sPluginExtensionSearch,
		req("query"), opt("max", Int(10)))
	registerPlugin("plugin.extension.enable", sPluginExtensionUnsupported, req("extension"))
	registerPlugin("plugin.extension.disable", sPluginExtensionUnsupported, req("extension"))
	registerPlugin("plugin.extension.install", sPluginExtensionUnsupported, req("extension"))
	registerPlugin("plugin.extension.uninstall", sPluginExtensionUnsupported, req("extension"))
}

// noParams is intentionally a function so call sites read like the core
// registry's variadic parameter lists.
func noParams() []param { return nil }

func pluginAdminError(ctx context.Context, message string) error {
	s, err := serverFrom(ctx)
	if err != nil {
		return err
	}
	if !isAdmin(ctx, s) {
		return &AccessDeniedError{RemoteError{Code: 114, Message: message}}
	}
	return nil
}

const aclAdminMessage = "You are not allowed to access ACLs, superuser permission is required"

// aclFileLines reads conf/acl.auth.php the way admin_plugin_acl does: comments
// are stripped and each remaining line is split on whitespace.
func aclFileLines(ctx context.Context) ([]string, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return nil, err
	}
	if s.Config.ACLFile == "" {
		return nil, &RemoteError{Code: faultInternal, Message: "ACL configuration file is not configured"}
	}
	b, err := os.ReadFile(s.Config.ACLFile)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(string(b)))
	for scanner.Scan() {
		line := strings.TrimSpace(strings.SplitN(scanner.Text(), "#", 2)[0])
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines, scanner.Err()
}

func aclFields(line string) (scope, user, level string, ok bool) {
	parts := strings.Fields(line)
	if len(parts) < 3 {
		return "", "", "", false
	}
	decoded, err := url.PathUnescape(parts[1])
	if err != nil {
		decoded = parts[1]
	}
	return parts[0], decoded, parts[2], true
}

func sPluginACLList(ctx context.Context, _ []Value) (Value, error) {
	if err := pluginAdminError(ctx, aclAdminMessage); err != nil {
		return Nil(), err
	}
	lines, err := aclFileLines(ctx)
	if err != nil {
		return Nil(), err
	}
	scopes := make([]string, 0)
	byScope := make(map[string][]Member)
	for _, line := range lines {
		scope, user, level, ok := aclFields(line)
		if !ok {
			continue
		}
		if _, seen := byScope[scope]; !seen {
			scopes = append(scopes, scope)
		}
		members := byScope[scope]
		found := false
		for _, m := range members {
			if m.Name == user {
				found = true
				break
			}
		}
		if !found {
			members = append(members, Member{Name: user, Value: String(level)})
		}
		byScope[scope] = members
	}
	out := make([]Member, 0, len(scopes))
	for _, scope := range scopes {
		out = append(out, Member{Name: scope, Value: Struct(byScope[scope]...)})
	}
	return Struct(out...), nil
}

func sPluginACLAdd(ctx context.Context, args []Value) (Value, error) {
	if err := pluginAdminError(ctx, aclAdminMessage); err != nil {
		return Nil(), err
	}
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if s.Config.ACLFile == "" {
		return Nil(), &RemoteError{Code: faultInternal, Message: "ACL configuration file is not configured"}
	}
	scope := args[0].phpString()
	user := args[1].phpString()
	level := args[2].phpString()
	lines, err := aclFileLines(ctx)
	if err != nil {
		return Nil(), err
	}
	replaced := false
	for i, line := range lines {
		lineScope, lineUser, _, ok := aclFields(line)
		if ok && lineScope == scope && lineUser == user {
			lines[i] = scope + " " + user + " " + level
			replaced = true
			break
		}
	}
	if !replaced {
		lines = append(lines, scope+" "+user+" "+level)
	}
	if err := os.WriteFile(s.Config.ACLFile, []byte(strings.Join(lines, "\n")+"\n"), 0644); err != nil {
		return Nil(), err
	}
	return Bool(true), nil
}

func sPluginACLDel(ctx context.Context, args []Value) (Value, error) {
	if err := pluginAdminError(ctx, aclAdminMessage); err != nil {
		return Nil(), err
	}
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	if s.Config.ACLFile == "" {
		return Nil(), &RemoteError{Code: faultInternal, Message: "ACL configuration file is not configured"}
	}
	scope := args[0].phpString()
	user := args[1].phpString()
	lines, err := aclFileLines(ctx)
	if err != nil {
		return Nil(), err
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		lineScope, lineUser, _, ok := aclFields(line)
		if ok && lineScope == scope && lineUser == user {
			continue
		}
		out = append(out, line)
	}
	if err := os.WriteFile(s.Config.ACLFile, []byte(strings.Join(out, "\n")+"\n"), 0644); err != nil {
		return Nil(), err
	}
	return Bool(true), nil
}

func sPluginUMCreateUser(ctx context.Context, args []Value) (Value, error) {
	if err := pluginAdminError(ctx, "Only admins are allowed to create users"); err != nil {
		return Nil(), err
	}
	// Reuse the legacy method's validation and auth backend call; its struct
	// argument has the same fields with different names.
	payload := Struct(
		Member{"user", args[0]},
		Member{"name", args[1]},
		Member{"mail", args[2]},
		Member{"groups", args[3]},
		Member{"password", args[4]},
	)
	return sCreateUser(ctx, []Value{payload})
}

func sPluginUMDeleteUser(ctx context.Context, args []Value) (Value, error) {
	if err := pluginAdminError(ctx, "Only admins are allowed to delete users"); err != nil {
		return Nil(), err
	}
	return sDeleteUsers(ctx, []Value{Array(args[0])})
}

func sPluginExtensionList(ctx context.Context, _ []Value) (Value, error) {
	if err := pluginAdminError(ctx, "Only admins are allowed to access extensions"); err != nil {
		return Nil(), err
	}
	return Array(), nil
}

func sPluginExtensionSearch(ctx context.Context, args []Value) (Value, error) {
	if err := pluginAdminError(ctx, "Only admins are allowed to access extensions"); err != nil {
		return Nil(), err
	}
	if len(args) > 0 && args[0].phpString() == "" {
		return Nil(), &RemoteError{Code: faultBadParams, Message: "Missing argument query"}
	}
	return Array(), nil
}

func sPluginExtensionUnsupported(ctx context.Context, args []Value) (Value, error) {
	if err := pluginAdminError(ctx, "Only admins are allowed to manage extensions"); err != nil {
		return Nil(), err
	}
	return Nil(), &RemoteError{
		Code:    faultInternal,
		Message: fmt.Sprintf("extension %s is not available in godoku", args[0].phpString()),
	}
}
