package auth

// User management and login/logoff, ported from lib/plugins/authplain/auth.php
// and inc/auth.php (auth_login, auth_logoff, auth_verifyPassword).

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// Error codes returned by CreateUser, matching the PHP remote API's
// RemoteException codes where applicable.
var (
	ErrUserExists   = errors.New("user already exists")
	ErrInvalidUser  = errors.New("empty or invalid user given")
	ErrInvalidName  = errors.New("empty or invalid user name given")
	ErrInvalidMail  = errors.New("empty or invalid mail address given")
	ErrWriteFailed  = errors.New("could not write user file")
	ErrNoUserFile   = errors.New("no user file configured")
	ErrProtected    = errors.New("user is protected")
	ErrNotSupported = errors.New("operation not supported by the authentication backend")
)

// GeneratePassword mirrors PHP's auth_pwgen(): three pronounceable syllables
// built from consonants, vowels and either, followed by a special character
// and a two-digit number. The result is suitable for CreateUser when no
// password was supplied; the caller should notify the user out of band.
func GeneratePassword() string {
	const consonants = "bcdfghjklmnprstvwz"
	const vowels = "aeiou"
	const both = consonants + vowels
	const specials = "!$%&?+*~#-_:.;,"
	pick := func(s string) byte { return s[int(randomBytes(1)[0])%len(s)] }
	var b strings.Builder
	for i := 0; i < 3; i++ {
		b.WriteByte(pick(consonants))
		b.WriteByte(pick(vowels))
		b.WriteByte(pick(both))
	}
	b.WriteByte(pick(specials))
	fmt.Fprintf(&b, "%02d", 10+int(randomBytes(1)[0])%90)
	return b.String()
}

// CreateUserGenerated creates a user with a generated password and returns
// the cleartext password so the caller can send a notification. It returns
// (password, true, nil) when a password was generated and the user should be
// notified; the boolean is always true on success because a generated
// password is never shown to the user automatically.
func (a *Auth) CreateUserGenerated(ctx context.Context, user, name, email, group string) (string, bool, error) {
	password := GeneratePassword()
	if err := a.CreateUser(ctx, user, password, name, email, group); err != nil {
		return "", false, err
	}
	return password, true, nil
}

// CreateUser appends a user to conf/users.auth.php. It mirrors authplain's
// createUser(): the user must not already exist, the password is hashed with
// auth_cryptPassword(), and the default group is added when group is empty.
//
// User, name, email and group names follow the escaping rules of
// authplain::createUserLine(): backslashes, colons and '#' are escaped before
// the line is written.
func (a *Auth) CreateUser(ctx context.Context, user, password, name, email, group string) error {
	if a.cfg.UsersFile == "" {
		return ErrNoUserFile
	}
	if password == "" {
		password = GeneratePassword()
	}
	// stripctl() from inc/common.php: remove all control characters.
	user = stripControl(user)
	user = strings.TrimSpace(a.cleanUser(user))
	if user == "" {
		return ErrInvalidUser
	}
	name = stripControl(name)
	name = strings.TrimSpace(regexp.MustCompile(`[\x00-\x1f:<>&%,;]+`).ReplaceAllString(name, ""))
	if name == "" {
		return ErrInvalidName
	}
	email = stripControl(email)
	email = strings.TrimSpace(regexp.MustCompile(`[\x00-\x1f:<>&%,;]+`).ReplaceAllString(email, ""))
	if !validEmail(email) {
		return ErrInvalidMail
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	records := a.records
	if records == nil {
		var err error
		records, err = readUserFile(a.cfg.UsersFile)
		if err != nil {
			return err
		}
	}
	if _, ok := records[user]; ok {
		return ErrUserExists
	}
	hashed, err := cryptPassword(password, PassConfig{Method: a.cfg.Passcrypt}, "")
	if err != nil {
		return err
	}
	if group == "" {
		group = a.cfg.DefaultGroup
		if group == "" {
			group = "user"
		}
	}
	groups := []string{}
	for _, g := range strings.Split(group, ",") {
		if g = strings.TrimSpace(g); g != "" {
			groups = append(groups, a.cleanGroup(g))
		}
	}
	line := createUserLine(user, hashed, name, email, groups)
	f, err := os.OpenFile(a.cfg.UsersFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrWriteFailed, err)
	}
	if _, err := f.WriteString(line); err != nil {
		f.Close()
		return fmt.Errorf("%w: %v", ErrWriteFailed, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("%w: %v", ErrWriteFailed, err)
	}
	records[user] = userRecord{
		UserInfo: UserInfo{Name: name, Mail: email, Groups: groups},
		Pass:     hashed,
	}
	a.records = records
	a.users[user] = records[user].UserInfo
	return nil
}

// DeleteUsers removes the named users from conf/users.auth.php, mirroring
// authplain::deleteUsers(). It returns the names of the users actually
// removed, in the order they were requested.
func (a *Auth) DeleteUsers(ctx context.Context, users []string) ([]string, error) {
	if len(users) == 0 {
		return nil, nil
	}
	if a.cfg.UsersFile == "" {
		return nil, ErrNoUserFile
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	records := a.records
	if records == nil {
		var err error
		records, err = readUserFile(a.cfg.UsersFile)
		if err != nil {
			return nil, err
		}
	}
	// PHP builds the regex from the names that exist and aren't protected.
	toDelete := make(map[string]bool)
	deleted := []string{}
	for _, user := range users {
		user = strings.TrimSpace(a.cleanUser(stripControl(user)))
		record, ok := records[user]
		if !ok || record.Protected {
			continue
		}
		if !toDelete[user] {
			toDelete[user] = true
			deleted = append(deleted, user)
		}
	}
	if len(deleted) == 0 {
		return nil, nil
	}
	if err := rewriteUserFile(a.cfg.UsersFile, records, toDelete); err != nil {
		return nil, err
	}
	for _, user := range deleted {
		delete(records, user)
		delete(a.users, user)
	}
	a.records = records
	return deleted, nil
}

// Login verifies user/password against the user database. On success it
// stores the login in the session and writes the credential cookie when a
// ResponseWriter is available in ctx (see WithHTTPContext). It returns
// (true, nil) on success and (false, nil) on invalid credentials, matching
// PHP's auth_login()/ApiCore::login() boolean result.
//
// When no user database is configured (no user file and no cfg.Users), Login
// returns false without an error, like PHP's auth_login() when no auth
// plugin is available.
func (a *Auth) Login(ctx context.Context, user, password string) (bool, error) {
	if a.cfg.UsersFile == "" && len(a.cfg.Users) == 0 {
		return false, nil
	}
	user = stripControl(user)
	user = a.cleanUser(user)
	password = stripControl(password)

	hash, ok := a.passwordFor(user)
	if !ok {
		// Prevent timing attacks by verifying against a dummy hash.
		_, _ = cryptPassword("dummy", PassConfig{Method: "bcrypt", BcryptCost: 4}, "")
		return false, nil
	}
	if !verifyPassword(password, hash) {
		return false, nil
	}

	name, mail, groups := a.userFields(user)
	identity := UserInfo{Name: name, Mail: mail, Groups: groups}
	sid := a.SessionID(ctx)
	sticky := a.cfg.RememberMe
	encrypted := authEncrypt([]byte(password), a.cookieSecret(sticky, sid))
	sum := sha1.Sum(encrypted)
	a.mu.Lock()
	a.sessions[sid] = sessionInfo{
		User: user, PassSHA: hex.EncodeToString(sum[:]),
		Info: identity, Time: time.Now(),
	}
	a.mu.Unlock()
	// Login sets the principal on the context used by the caller, like PHP's
	// auth_login() sets $_SERVER['REMOTE_USER']. context values are immutable,
	// so callers should use the context returned by LoginContext when they
	// need the new principal downstream.
	p := a.principalFor(user, identity, sticky)
	a.WritePrincipal(ctx, p)
	a.writeCookie(ctx, user, encrypted, sticky)
	return true, nil
}

// LoginContextHTTP attaches w/r to ctx with WithHTTPContext and then calls
// LoginContext, so writeCookie takes effect. It is the convenience entry point
// for web handlers that perform a form login.
func (a *Auth) LoginContextHTTP(ctx context.Context, w http.ResponseWriter, r *http.Request, user, password string) (context.Context, bool, error) {
	return a.LoginContext(WithHTTPContext(ctx, w, r), user, password)
}

// LoginContext is like Login but returns a context carrying the principal of
// the newly logged-in user. The server handler should use it for subsequent
// request processing so WhoAmI() sees the authenticated user. ctx must already
// carry WithHTTPContext (see LoginContextHTTP) for the cookie to be written.
func (a *Auth) LoginContext(ctx context.Context, user, password string) (context.Context, bool, error) {
	ok, err := a.Login(ctx, user, password)
	if !ok || err != nil {
		return ctx, ok, err
	}
	// Find the freshly stored session to build the principal.
	sid := a.SessionID(ctx)
	a.mu.Lock()
	info := a.sessions[sid]
	a.mu.Unlock()
	p := a.principalFor(info.User, info.Info, a.cfg.RememberMe)
	return WithSessionID(WithPrincipal(ctx, p), sid), true, nil
}

func (a *Auth) passwordFor(user string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.records != nil {
		if record, ok := a.records[user]; ok {
			return record.Pass, true
		}
	}
	// cfg.Users may be supplied without a user file (e.g. SSO setups). Such
	// entries have no password hash and therefore cannot log in.
	return "", false
}

// Logoff clears the session and the credential cookie. It mirrors PHP's
// auth_logoff(): always succeeds, even when nobody is logged in.
func (a *Auth) Logoff(ctx context.Context) error {
	a.mu.Lock()
	delete(a.sessions, a.SessionID(ctx))
	a.mu.Unlock()
	a.WritePrincipal(ctx, wiki.Principal{})
	a.clearCookie(ctx)
	return nil
}

// ---------------------------------------------------------------------------
// User file parsing / writing (authplain::readUserFile / createUserLine)
// ---------------------------------------------------------------------------

// splitUserLine splits on unescaped ':' into at most 5 fields, matching
// authplain::splitUserData()'s preg_split('/(?<![^\\]\\):/', $line, 5).
func splitUserLine(line string, limit int) []string {
	var fields []string
	start := 0
	for i := 0; i < len(line) && len(fields) < limit-1; i++ {
		if line[i] != ':' {
			continue
		}
		// Count preceding backslashes; an odd number means the colon is escaped.
		backslashes := 0
		for j := i - 1; j >= 0 && line[j] == '\\'; j-- {
			backslashes++
		}
		if backslashes%2 == 0 {
			fields = append(fields, line[start:i])
			start = i + 1
		}
	}
	fields = append(fields, line[start:])
	return fields
}

// readUserFile parses conf/users.auth.php. Comments start with an unescaped
// '#' and fields may escape ':', '#' and '\' with a backslash.
func readUserFile(path string) (map[string]userRecord, error) {
	records := map[string]userRecord{}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return records, nil
		}
		return nil, fmt.Errorf("auth: read user file %s: %w", path, err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		// Strip comments: '#' not preceded by a backslash.
		if i := unescapedIndex(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "<?php") {
			continue
		}
		fields := splitUserLine(line, 5)
		if len(fields) < 5 {
			continue
		}
		for i := range fields {
			fields[i] = unescapeUserField(fields[i])
		}
		if fields[0] == "" {
			continue
		}
		var groups []string
		for _, g := range strings.Split(fields[4], ",") {
			if g = strings.TrimSpace(g); g != "" {
				groups = append(groups, g)
			}
		}
		records[fields[0]] = userRecord{
			UserInfo: UserInfo{Name: fields[2], Mail: fields[3], Groups: groups},
			Pass:     fields[1],
		}
	}
	return records, scanner.Err()
}

func rewriteUserFile(path string, records map[string]userRecord, deleted map[string]bool) error {
	// Keep the original header lines (comments plus the PHP guard) exactly as
	// PHP's io_deleteFromFile does when rewriting the file.
	header := ""
	if b, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "<?php") {
				header += line + "\n"
			}
		}
	}
	var b strings.Builder
	b.WriteString(header)
	for user, record := range records {
		if deleted[user] {
			continue
		}
		groups := make([]string, 0, len(record.Groups))
		groups = append(groups, record.Groups...)
		b.WriteString(createUserLine(user, record.Pass, record.Name, record.Mail, groups))
	}
	if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
		return fmt.Errorf("%w: %v", ErrWriteFailed, err)
	}
	return nil
}

func createUserLine(user, pass, name, mail string, groups []string) string {
	fields := []string{user, pass, name, mail, strings.Join(groups, ",")}
	for i, f := range fields {
		f = strings.ReplaceAll(f, `\`, `\\`)
		f = strings.ReplaceAll(f, ":", `\:`)
		f = strings.ReplaceAll(f, "#", `\#`)
		fields[i] = f
	}
	return strings.Join(fields, ":") + "\n"
}

func unescapeUserField(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func unescapedIndex(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == c {
			return i
		}
	}
	return -1
}

func validEmail(s string) bool {
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	at := strings.LastIndexByte(s, '@')
	return at > 0 && at < len(s)-1 && strings.Contains(s[at+1:], ".")
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// ---------------------------------------------------------------------------
// Session / cookie support
// ---------------------------------------------------------------------------

type httpContextKey struct{}

// WithHTTPContext attaches the current HTTP request and response writer to
// ctx so Login/Logoff can read the auth cookie and set/clear it. The server
// handler calls this on every request before dispatching to the API layer.
func WithHTTPContext(ctx context.Context, w http.ResponseWriter, r *http.Request) context.Context {
	return context.WithValue(ctx, httpContextKey{}, httpContextValue{w: w, r: r})
}

type httpContextValue struct {
	w http.ResponseWriter
	r *http.Request
}

func (a *Auth) cookieName() string {
	// PHP: DOKU_COOKIE = 'DW' . md5(DOKU_REL . (securecookie ? port : '')).
	base := a.cfg.BasePath
	if base == "" {
		base = "/"
	}
	sum := md5.Sum([]byte(base))
	return "DW" + hex.EncodeToString(sum[:])
}

// WritePrincipal stores p on the context's request when HTTP context is
// available. Because context values are immutable, the caller must use
// LoginContext for a principal that propagates back to its own ctx.
func (a *Auth) WritePrincipal(ctx context.Context, p wiki.Principal) {
	if v, ok := ctx.Value(httpContextKey{}).(httpContextValue); ok && v.r != nil {
		*v.r = *v.r.WithContext(WithPrincipal(v.r.Context(), p))
	}
}

// writeCookie emits the DokuWiki credential cookie. encrypted is the output
// of authEncrypt() over the cleartext password using cookieSecret(sticky,sid),
// already computed in Login so the session cache can store its sha1 exactly
// like PHP's auth_setCookie().
func (a *Auth) writeCookie(ctx context.Context, user string, encrypted []byte, sticky bool) {
	v, ok := ctx.Value(httpContextKey{}).(httpContextValue)
	if !ok || v.w == nil {
		return
	}
	stickyInt := 0
	if sticky {
		stickyInt = 1
	}
	cookie := base64.StdEncoding.EncodeToString([]byte(user)) + "|" +
		strconv.Itoa(stickyInt) + "|" + base64.StdEncoding.EncodeToString(encrypted)
	path := a.cfg.BasePath
	if path == "" {
		path = "/"
	}
	maxAge := 0
	if sticky {
		maxAge = 60 * 60 * 24 * 365
	}
	http.SetCookie(v.w, &http.Cookie{
		Name: a.cookieName(), Value: cookie, Path: path, HttpOnly: true,
		MaxAge: maxAge, SameSite: http.SameSiteLaxMode,
	})
}

func (a *Auth) clearCookie(ctx context.Context) {
	v, ok := ctx.Value(httpContextKey{}).(httpContextValue)
	if !ok || v.w == nil {
		return
	}
	path := a.cfg.BasePath
	if path == "" {
		path = "/"
	}
	http.SetCookie(v.w, &http.Cookie{
		Name: a.cookieName(), Value: "", Path: path, HttpOnly: true,
		Expires: time.Unix(1, 0), MaxAge: -1,
	})
}

// UserInfo returns the full profile of user as a wiki.Principal, including
// admin/manager flags. It implements wiki.Auth.UserInfo and is used by the
// remote API's whoAmI implementation. It returns false when the user is not
// known to the backend.
func (a *Auth) UserInfo(ctx context.Context, user string) (wiki.Principal, bool) {
	raw := strings.TrimSpace(stripControl(user))
	user = strings.TrimSpace(a.cleanUser(raw))
	if user == "" {
		return wiki.Principal{}, false
	}
	a.mu.RLock()
	_, inRecords := a.records[user]
	_, inUsers := a.users[user]
	if !inRecords && !inUsers && raw != user {
		_, inRecords = a.records[raw]
		_, inUsers = a.users[raw]
		if inRecords || inUsers {
			user = raw
		}
	}
	a.mu.RUnlock()
	if !inRecords && !inUsers {
		return wiki.Principal{}, false
	}
	name, mail, groups := a.userFields(user)
	p := a.principalFor(user, UserInfo{Name: name, Mail: mail, Groups: groups}, a.cfg.RememberMe)
	return p, true
}

// UserInfoFields returns a user's profile as plain strings. It is a helper for
// callers that do not need a wiki.Principal (e.g. web user actions).
func (a *Auth) UserInfoFields(user string) (name, email string, groups []string, ok bool) {
	name, email, groups = a.userFields(user)
	return name, email, groups, name != "" || email != "" || len(groups) > 0
}

// usersToRecord builds a record from cfg.Users when no full user file is
// configured. Such entries have no password hash.
func (a *Auth) usersToRecord(user string) (userRecord, bool) {
	info, ok := a.users[user]
	if !ok {
		return userRecord{}, false
	}
	return userRecord{UserInfo: info}, true
}

// UserNames returns all login names known to the backend.
func (a *Auth) UserNames() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.users))
	for u := range a.users {
		out = append(out, u)
	}
	return out
}
