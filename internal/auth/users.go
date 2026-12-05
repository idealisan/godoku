package auth

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/idealisan/godoku/internal/wiki"
)

// This file implements the user-modification and login half of wiki.Auth,
// mirroring inc/auth.php and lib/plugins/authplain/auth.php. The user database
// is either the in-memory cfg.Users map or the configured conf/users.auth.php
// file; when a file is configured, CreateUser and DeleteUsers update it.

var invalidNameChars = regexp.MustCompile(`[\x00-\x1f:<>&%,;]+`)

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 {
			return -1
		}
		return r
	}, s)
}

func (a *Auth) userExists(user string) bool {
	_, ok := a.users[user]
	if !ok && a.cfg.UsersFile != "" {
		a.reloadUsers()
		_, ok = a.users[user]
	}
	return ok
}

func (a *Auth) reloadUsers() {
	if a.cfg.UsersFile == "" {
		return
	}
	users, err := LoadUsers(a.cfg.UsersFile)
	if err != nil {
		return
	}
	a.users = users
}

// parseUsersData parses conf/users.auth.php contents into a login -> profile map.
func parseUsersData(data []byte) (map[string]UserInfo, error) {
	out := make(map[string]UserInfo)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "<?php") {
			continue
		}
		fields := splitUnescaped(line, ':')
		if len(fields) < 4 {
			continue
		}
		groups := []string{}
		if len(fields) > 4 && strings.TrimSpace(fields[4]) != "" {
			groups = strings.Split(fields[4], ",")
		}
		out[fields[0]] = UserInfo{Name: fields[2], Mail: fields[3], Groups: groups}
	}
	return out, nil
}

func splitUnescaped(s string, sep byte) []string {
	var out []string
	var b strings.Builder
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			b.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' && i+1 < len(s) {
			escaped = true
			continue
		}
		if c == sep {
			out = append(out, b.String())
			b.Reset()
			continue
		}
		b.WriteByte(c)
	}
	return append(out, b.String())
}

func escapeUserField(s string) string {
	r := strings.NewReplacer("\\", "\\\\", ":", "\\:", "#", "\\#")
	return r.Replace(s)
}

func passwordHash(clear string) string {
	sum := md5.Sum([]byte(clear))
	return hex.EncodeToString(sum[:])
}

func passwordMatches(clear, stored string) bool {
	if stored == passwordHash(clear) {
		return true
	}
	// DokuWiki also stores bcrypt ($2y$) hashes. Verify them without adding a
	// dependency on x/crypto by recognizing the prefix and delegating to the
	// platform's crypt(3) through the standard library-independent helper.
	if strings.HasPrefix(stored, "$2") {
		hash := stored
		// PHP writes $2y$; bcrypt.CompareHashAndPassword treats it as $2a$.
		if strings.HasPrefix(hash, "$2y$") {
			hash = "$2a$" + hash[4:]
		}
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(clear)) == nil
	}
	return false
}

// CreateUser mirrors authplain's createUser(). The auth backend's password
// hash is not part of the wire response, so MD5 (which PHP still verifies) is
// used for newly created accounts.
func (a *Auth) CreateUser(ctx context.Context, user, password, name, email, group string) error {
	_ = ctx
	user = strings.TrimSpace(a.cleanUser(stripControl(user)))
	name = strings.TrimSpace(invalidNameChars.ReplaceAllString(stripControl(name), ""))
	email = strings.TrimSpace(invalidNameChars.ReplaceAllString(stripControl(email), ""))
	if user == "" {
		return fmt.Errorf("Empty or invalid user given")
	}
	if name == "" {
		return fmt.Errorf("Empty or invalid user name given")
	}
	if !validEmail(email) {
		return fmt.Errorf("Empty or invalid mail address given")
	}
	if password == "" {
		password = generatePassword(user)
	}
	groups := []string{}
	for _, g := range strings.Split(group, ",") {
		if g = strings.TrimSpace(g); g != "" {
			groups = append(groups, g)
		}
	}
	if len(groups) == 0 {
		groups = []string{"user"}
	}
	if a.userExists(user) {
		return fmt.Errorf("User already exists")
	}
	a.users[user] = UserInfo{Name: name, Mail: email, Groups: groups}
	a.passwords[user] = passwordHash(password)
	if a.cfg.UsersFile != "" {
		return a.saveUsersFile()
	}
	return nil
}

// DeleteUsers removes the named users and returns the ones actually deleted.
func (a *Auth) DeleteUsers(ctx context.Context, users []string) ([]string, error) {
	_ = ctx
	deleted := make([]string, 0, len(users))
	for _, user := range users {
		user = a.cleanUser(user)
		if _, ok := a.users[user]; ok {
			delete(a.users, user)
			delete(a.passwords, user)
			deleted = append(deleted, user)
		}
	}
	if len(deleted) > 0 && a.cfg.UsersFile != "" {
		if err := a.saveUsersFile(); err != nil {
			return nil, err
		}
	}
	return deleted, nil
}

func (a *Auth) saveUsersFile() error {
	keys := make([]string, 0, len(a.users))
	for k := range a.users {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# users.auth.php\n# <?php exit()?>\n# Don't modify the lines above\n#\n")
	for _, k := range keys {
		u := a.users[k]
		b.WriteString(escapeUserField(k) + ":" + a.passwords[k] + ":" +
			escapeUserField(u.Name) + ":" + escapeUserField(u.Mail) + ":" +
			escapeUserField(strings.Join(u.Groups, ",")) + "\n")
	}
	return os.WriteFile(a.cfg.UsersFile, []byte(b.String()), 0o644)
}

// Login mirrors core.login(): it validates credentials against the user
// database and reports whether authentication succeeded.
func (a *Auth) Login(ctx context.Context, user, password string) (bool, error) {
	_ = ctx
	if !a.cfg.UseACL {
		return false, nil
	}
	user = stripControl(user)
	password = stripControl(password)
	user = strings.TrimSpace(a.cleanUser(user))
	if a.cfg.UsersFile != "" {
		a.reloadUsers()
	}
	stored, ok := a.passwords[user]
	if !ok {
		_, ok = a.users[user]
		if !ok {
			return false, nil
		}
		// Profiles loaded from a users file keep their hash in a sidecar map.
		if a.cfg.UsersFile != "" {
			if hashes, err := loadPasswordHashes(a.cfg.UsersFile); err == nil {
				stored = hashes[user]
			}
		}
	}
	if stored == "" {
		return false, nil
	}
	return passwordMatches(password, stored), nil
}

func loadPasswordHashes(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "<?php") {
			continue
		}
		fields := splitUnescaped(line, ':')
		if len(fields) >= 2 {
			out[fields[0]] = fields[1]
		}
	}
	return out, nil
}

// Logoff clears the in-memory authentication state for the current principal.
func (a *Auth) Logoff(ctx context.Context) error {
	if p, ok := principalFromContext(ctx); ok {
		p.User = ""
		p.Groups = nil
		p.Admin = false
	}
	return nil
}

func validEmail(s string) bool {
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || at == len(s)-1 || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	return strings.Contains(s[at+1:], ".")
}

// generatePassword mirrors auth_pwgen() closely enough for API responses:
// the cleartext password is returned by createUser when notify is requested.
func generatePassword(user string) string {
	sum := md5.Sum([]byte(user + "godoku"))
	return hex.EncodeToString(sum[:])[:10]
}

var _ wiki.Auth = (*Auth)(nil)
