// Package auth implements DokuWiki-compatible authentication and ACL checks.
//
// The behaviour mirrors inc/auth.php (auth_isMember, auth_aclcheck_cb,
// auth_loadACL) and conf/dokuwiki.php defaults. It is intentionally free of
// HTTP concerns: the current principal is read from the context populated by
// adapters.PrincipalFromRequest, so the same Auth instance can serve both the
// web and the remote API layers.
package auth

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/idealisan/godoku/internal/wiki"
)

// Permission levels from inc/defines.php.
const (
	None   = 0
	Read   = 1
	Edit   = 2
	Create = 4
	Upload = 8
	Delete = 16
	Admin  = 255
)

// Config mirrors the authentication-related $conf values used by auth.php.
type Config struct {
	// UseACL enables ACL checks. When false CheckAccess always returns Upload
	// (AUTH_UPLOAD), exactly like auth_quickaclcheck() with useacl=0.
	UseACL bool
	// Superuser / Manager are comma separated user/group rules, e.g.
	// "john,@admin,doe,@roots". PHP defaults to "!!not set!!".
	Superuser string
	Manager   string
	// CaseSensitive mirrors AuthPlugin::isCaseSensitive(). authplain's
	// backend is case sensitive; DokuWiki's tests also cover the inverse.
	CaseSensitive bool
	// IDConfig controls cleanID() for user/group names and page IDs.
	IDConfig IDConfig
	// ACLFile is the path to conf/acl.auth.php. Empty disables ACL loading.
	ACLFile string
	// ACL may be supplied directly (one rule per line) instead of a file.
	// Each line has the form "<id> <user|@group> <level> [# comment]".
	ACL []string
	// Users maps login names to their profile. It can be loaded from a
	// conf/users.auth.php file with LoadUsers.
	Users map[string]UserInfo
	// UsersFile is the path to conf/users.auth.php. When set, CreateUser and
	// DeleteUsers read and rewrite this file like authplain does. An empty
	// path disables user modification (PHP's auth backend is then read-only).
	UsersFile string
	// DefaultGroup is $conf['defaultgroup'], assigned to new users when no
	// group is supplied. Defaults to "user".
	DefaultGroup string
	// Passcrypt mirrors $conf['passcrypt']. Empty means "bcrypt".
	Passcrypt string
	// CookieSalt is the secret used to encrypt the credential cookie. It
	// corresponds to data/meta/_htcookiesalt2 in PHP. When empty, New reads
	// (or creates) that file under MetaDir; MetaDir defaults to
	// <UsersFile's data dir>/meta. When no file is available it falls back to
	// SecuritySalt, then to "godoku" for standalone use.
	CookieSalt string
	// MetaDir is the DokuWiki data/meta directory containing _htcookiesalt2.
	// When set, New loads the cookie salt from that file.
	MetaDir string
	// RememberMe is the site-wide default for sticky logins. For HTTP logins
	// the request's "r" checkbox takes precedence; this value is used only
	// when no request is attached (see stickyForLogin).
	RememberMe bool
	// AuthSecurityTimeout mirrors $conf['auth_security_timeout'] (seconds).
	// Zero means recheck the password on every cookie-based login.
	AuthSecurityTimeout int
	// BasePath is DOKU_REL, used as the default cookie path.
	BasePath string
}

// UserInfo is the subset of a DokuWiki user record needed for WhoAmI and
// remote API checks.
type UserInfo struct {
	Name   string
	Mail   string
	Groups []string
}

// userRecord adds the password hash to the fields exposed by UserInfo.
type userRecord struct {
	UserInfo
	Pass      string
	Protected bool
}

// sessionInfo mirrors $_SESSION[DOKU_COOKIE]['auth'].
type sessionInfo struct {
	User    string
	PassSHA string // sha1 of the encrypted cookie password
	Info    UserInfo
	Time    time.Time
	Buid    string // auth_browseruid(): UA / accept-language / IP fingerprint
}

// Auth implements wiki.Auth.
type Auth struct {
	cfg   Config
	acl   []aclRule
	users map[string]UserInfo
	// records holds the full user database loaded from UsersFile, including
	// password hashes. It is nil until loadUsersFile is called.
	records map[string]userRecord
	mu      sync.RWMutex
	// sessions holds login state keyed by a browser/session identifier.
	sessions map[string]sessionInfo
}

// aclRule is one parsed ACL line (after %USER% / %GROUP% expansion).
type aclRule struct {
	id     string
	member string
	perm   int
}

var _ wiki.Auth = (*Auth)(nil)

// resolveCookieSalt returns the secret for credential cookies. When a meta
// directory is configured (or can be derived from a DokuWiki conf/users file)
// the PHP salt file takes precedence: cookies must remain valid across the
// Go/PHP boundary. Otherwise the explicitly configured salt is used, with
// "godoku" as the standalone fallback.
func resolveCookieSalt(cfg Config) (string, error) {
	metaDir := cfg.MetaDir
	if metaDir == "" {
		metaDir = deriveMetaDir(cfg.UsersFile)
	}
	if metaDir == "" {
		metaDir = deriveMetaDir(cfg.ACLFile)
	}
	if metaDir == "" {
		if cfg.CookieSalt != "" {
			return cfg.CookieSalt, nil
		}
		return "godoku", nil
	}
	return loadCookieSalt(metaDir)
}

// deriveMetaDir maps "<site>/conf/users.auth.php" to "<site>/data/meta",
// DokuWiki's standard layout. It returns "" for unrelated paths so callers
// that use temporary files are unaffected.
func deriveMetaDir(path string) string {
	if path == "" {
		return ""
	}
	dir := filepath.Dir(path)
	if filepath.Base(dir) != "conf" {
		return ""
	}
	return filepath.Join(filepath.Dir(dir), "data", "meta")
}

// loadCookieSalt mirrors PHP's auth_cookiesalt(false, true): the secure cookie
// salt lives in <metadir>/_htcookiesalt2 as a lowercase hex string (PHP writes
// bin2hex(random_bytes(64))). An existing file is read verbatim so cookies
// remain valid across restarts and across the Go/PHP implementations; a
// missing or empty file is generated once and written back.
func loadCookieSalt(metaDir string) (string, error) {
	if metaDir == "" {
		return "godoku", nil
	}
	if err := os.MkdirAll(metaDir, 0755); err != nil {
		return "", fmt.Errorf("auth: create meta dir: %w", err)
	}
	path := filepath.Join(metaDir, "_htcookiesalt2")
	b, err := os.ReadFile(path)
	if err == nil {
		if salt := strings.TrimSpace(string(b)); salt != "" {
			return salt, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("auth: read cookie salt: %w", err)
	}
	salt := hex.EncodeToString(randomBytes(64))
	if err := os.WriteFile(path, []byte(salt), 0644); err != nil {
		return "", fmt.Errorf("auth: write cookie salt: %w", err)
	}
	return salt, nil
}

// New builds an Auth from cfg. ACL rules are loaded from cfg.ACLFile when set
// and appended with cfg.ACL. A missing ACL file is not an error: PHP's
// auth_loadACL() returns an empty array in that case.
func New(cfg Config) (*Auth, error) {
	users := make(map[string]UserInfo, len(cfg.Users))
	for k, v := range cfg.Users {
		users[k] = v
	}
	salt, err := resolveCookieSalt(cfg)
	if err != nil {
		return nil, err
	}
	cfg.CookieSalt = salt
	a := &Auth{cfg: cfg, users: users, sessions: make(map[string]sessionInfo)}
	if cfg.UsersFile != "" {
		records, err := readUserFile(cfg.UsersFile)
		if err != nil {
			return nil, err
		}
		a.records = records
		for user, record := range records {
			if _, ok := users[user]; !ok {
				users[user] = record.UserInfo
			}
		}
	}
	if cfg.ACLFile != "" {
		lines, err := readACLFile(cfg.ACLFile)
		if err != nil {
			return nil, err
		}
		cfg.ACL = append(append([]string{}, cfg.ACL...), lines...)
	}
	for _, line := range cfg.ACL {
		a.acl = append(a.acl, parseACL(line)...)
	}
	return a, nil
}

// cleanUser mirrors authplain's cleanUser(): replace ':', '/', ';' with the
// separator character, then cleanID(). The default backend is case sensitive;
// callers that use a case-insensitive backend should pass a lowercased value.
func (a *Auth) cleanUser(s string) string {
	if a.cfg.CaseSensitive {
		// The default DokuWiki test backend (dokuwiki\test\mock\AuthPlugin)
		// inherits the base class' identity cleanUser/cleanGroup. Keep names
		// verbatim so case-sensitive matching follows auth_isMember()'s
		// strict comparisons.
		return s
	}
	s = strings.NewReplacer(":", "_", "/", "_", ";", "_").Replace(s)
	return cleanID(s, a.cleanCfg())
}

func (a *Auth) cleanCfg() cleanIDConfig {
	return cleanIDConfig{
		sepChar:  a.cfg.IDConfig.SepChar,
		useSlash: a.cfg.IDConfig.UseSlash,
		deaccent: a.cfg.IDConfig.Deaccent,
	}
}

// cleanGroup is identical to cleanUser for authplain.
func (a *Auth) cleanGroup(s string) string { return a.cleanUser(s) }

// normalize folds case when the backend is case insensitive.
func (a *Auth) normalize(s string) string {
	if a.cfg.CaseSensitive {
		return s
	}
	// PhpString::strtolower() lowercases Unicode; unicode.ToLower covers the
	// overwhelming majority of the relevant code points.
	return strings.Map(unicode.ToLower, s)
}

// nameEncode mirrors auth_nameencode(): ASCII punctuation is percent-encoded
// as two-digit lower-case hex; UTF-8 multibyte characters are left as-is.
func nameEncode(name string) string {
	if name == "%USER%" || name == "%GROUP%" {
		return name
	}
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c <= 0x2f || (c >= 0x3a && c <= 0x40) || (c >= 0x5b && c <= 0x60) || (c >= 0x7b && c <= 0x7f) {
			const hex = "0123456789abcdef"
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xf])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// IsMember mirrors auth_isMember(): match a user and their groups against a
// comma separated list of users and groups. "@ALL" always matches.
func (a *Auth) IsMember(rule string, p wiki.Principal) bool {
	user := a.cleanUser(a.normalize(p.User))
	groups := make([]string, 0, len(p.Groups))
	for _, g := range p.Groups {
		groups = append(groups, a.cleanGroup(a.normalize(g)))
	}
	for _, member := range strings.Split(rule, ",") {
		member = strings.TrimSpace(member)
		if member == "" {
			continue
		}
		if member == "@ALL" {
			return true
		}
		member = a.normalize(member)
		if strings.HasPrefix(member, "@") {
			g := a.cleanGroup(strings.TrimPrefix(member, "@"))
			for _, have := range groups {
				if have == g {
					return true
				}
			}
			continue
		}
		if a.cleanUser(member) == user {
			return true
		}
	}
	return false
}

// IsAdmin mirrors auth_isadmin(): superuser list only.
func (a *Auth) IsAdmin(p wiki.Principal) bool {
	return p.Admin || a.IsMember(a.cfg.Superuser, p)
}

// IsManager mirrors auth_ismanager(): superuser or manager list.
func (a *Auth) IsManager(p wiki.Principal) bool {
	return a.IsAdmin(p) || a.IsMember(a.cfg.Manager, p)
}

// WhoAmI returns the principal carried in ctx. When no principal is present
// it returns an anonymous principal. adapters.PrincipalFromRequest stores one
// on each request using the REMOTE_USER header / user database.
func (a *Auth) WhoAmI(ctx context.Context) wiki.Principal {
	if p, ok := principalFromContext(ctx); ok {
		return a.decorate(p)
	}
	return wiki.Principal{}
}

func (a *Auth) decorate(p wiki.Principal) wiki.Principal {
	a.mu.RLock()
	info, ok := a.users[p.User]
	a.mu.RUnlock()
	if ok && len(p.Groups) == 0 {
		p.Groups = append([]string{}, info.Groups...)
	}
	p.Admin = a.IsAdmin(p)
	return p
}

// CheckAccess mirrors auth_aclcheck_cb(): exact page match first, then the
// namespace hierarchy up to the root wildcard. With useacl=0 it returns
// AUTH_UPLOAD (8) for everyone, matching auth_quickaclcheck().
func (a *Auth) CheckAccess(ctx context.Context, id wiki.PageID, p wiki.Principal) int {
	if !a.cfg.UseACL {
		return Upload
	}
	p = a.decorate(p)
	if a.IsAdmin(p) {
		return Admin
	}

	user := a.cleanUser(a.normalize(p.User))
	groups := []string{"@ALL"}
	for _, g := range p.Groups {
		g = a.cleanGroup(a.normalize(g))
		groups = append(groups, "@"+nameEncode(g))
	}
	if user != "" {
		groups = append(groups, nameEncode(user))
	}

	page := cleanID(string(id), a.cleanCfg())
	// auth_loadACL() expands %USER% / %GROUP% wildcards at load time. We
	// expand them per principal so one Auth instance can serve all users.
	rules := a.rulesFor(p, user)
	perm := -1
	for _, r := range rules {
		if r.id != page {
			continue
		}
		group := r.member
		if group != "@ALL" && !a.cfg.CaseSensitive {
			group = a.normalize(group)
		}
		if !containsString(groups, group) {
			continue
		}
		level := r.perm
		if level > Delete {
			level = Delete
		}
		if level > perm {
			perm = level
		}
	}
	if perm > -1 {
		return perm
	}

	ns := namespace(page)
	path := ns + ":*"
	if ns == "" {
		path = "*"
	}
	for {
		for _, r := range rules {
			if r.id != path {
				continue
			}
			group := r.member
			if group != "@ALL" && !a.cfg.CaseSensitive {
				group = a.normalize(group)
			}
			if !containsString(groups, group) {
				continue
			}
			level := r.perm
			if level > Delete {
				level = Delete
			}
			if level > perm {
				perm = level
			}
		}
		if perm != -1 {
			return perm
		}
		if path == "*" {
			// No matching ACL setup at all: PHP denies everyone.
			return None
		}
		ns = namespace(ns)
		if ns == "" {
			path = "*"
		} else {
			path = ns + ":*"
		}
	}
}

// rulesFor expands the %USER% / %GROUP% wildcards from auth_loadACL() for a
// single request principal.
func (a *Auth) rulesFor(p wiki.Principal, encodedUser string) []aclRule {
	if !strings.Contains(strings.Join(aclRuleStrings(a.acl), "\n"), "%") {
		return a.acl
	}
	user := p.User
	groups := p.Groups
	rawUser := cleanID(strings.NewReplacer(":", "_", "/", "_", ";", "_").Replace(user), a.cleanCfg())
	var out []aclRule
	for _, r := range a.acl {
		if strings.Contains(r.id, "%USER%") || strings.Contains(r.member, "%USER%") {
			if user == "" {
				continue
			}
		}
		if strings.Contains(r.id, "%GROUP%") && len(groups) == 0 {
			continue
		}
		if strings.Contains(r.member, "%GROUP%") && len(groups) == 0 {
			continue
		}
		if strings.Contains(r.id, "%GROUP%") {
			for _, g := range groups {
				clean := cleanID(g, a.cleanCfg())
				out = append(out, aclRule{
					id:     strings.ReplaceAll(r.id, "%GROUP%", clean),
					member: strings.ReplaceAll(r.member, "%GROUP%", "@"+nameEncode(clean)),
					perm:   r.perm,
				})
			}
			continue
		}
		out = append(out, aclRule{
			id:     strings.ReplaceAll(strings.ReplaceAll(r.id, "%USER%", rawUser), "%GROUP%", ""),
			member: strings.ReplaceAll(strings.ReplaceAll(r.member, "%USER%", encodedUser), "%GROUP%", ""),
			perm:   r.perm,
		})
	}
	return out
}

func aclRuleStrings(rules []aclRule) []string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = r.id + "\t" + r.member
	}
	return out
}

// namespace mirrors getNS(): the part before the final colon, or "".
func namespace(id string) string {
	if i := strings.LastIndexByte(id, ':'); i >= 0 {
		return id[:i]
	}
	return ""
}

func containsString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}
