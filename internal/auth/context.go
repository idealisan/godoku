package auth

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

type principalKey struct{}
type sessionIDKey struct{}

// WithPrincipal returns a context carrying p. It is used by the HTTP layer
// before handing the request to wiki.Auth implementations.
func WithPrincipal(ctx context.Context, p wiki.Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func principalFromContext(ctx context.Context) (wiki.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(wiki.Principal)
	return p, ok
}

// WithSessionID returns a context carrying an explicit session id. Handlers
// that manage PHP-style sessions themselves can use it to share the id with
// auth; otherwise SessionID creates one on demand and stores it on the
// request context.
func WithSessionID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionIDKey{}, id)
}

func sessionIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(sessionIDKey{}).(string)
	return id
}

// sessionCookieName is DOKU_SESSION_NAME from inc/init.php.
const sessionCookieName = "DokuWiki"

// SessionID returns the current session id, creating one if needed. It first
// checks an explicit context value, then the PHP session cookie on the HTTP
// request attached with WithHTTPContext, and finally generates a random id.
// A new id is written back to the request context and, when a ResponseWriter
// is available, sent to the browser as the DokuWiki session cookie (mirroring
// PHP's session_start()).
func (a *Auth) SessionID(ctx context.Context) string {
	if id := sessionIDFromContext(ctx); id != "" {
		return id
	}
	v, ok := ctx.Value(httpContextKey{}).(httpContextValue)
	if ok && v.r != nil {
		if c, err := v.r.Cookie(sessionCookieName); err == nil && validSessionID(c.Value) {
			setSessionOnRequest(v.r, c.Value)
			return c.Value
		}
		if id := sessionIDFromContext(v.r.Context()); id != "" {
			return id
		}
		id := newSessionID()
		setSessionOnRequest(v.r, id)
		if v.w != nil {
			path := a.cfg.BasePath
			if path == "" {
				path = "/"
			}
			http.SetCookie(v.w, &http.Cookie{
				Name: sessionCookieName, Value: id, Path: path,
				HttpOnly: true, SameSite: http.SameSiteLaxMode,
			})
		}
		return id
	}
	if id := sessionIDFromContext(ctx); id != "" {
		return id
	}
	id := newSessionID()
	// Best effort: when no HTTP context exists there is nowhere to store the
	// generated id, but callers can keep it via WithSessionID themselves.
	return id
}

func newSessionID() string {
	// PHP accepts 22-256 chars from [-,a-zA-Z0-9]; 16 random bytes in hex
	// give 32 characters in that alphabet (no '_' or '=').
	return hex.EncodeToString(randomBytes(16))
}

func validSessionID(id string) bool {
	if len(id) < 22 || len(id) > 256 {
		return false
	}
	for _, c := range id {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == ',' {
			continue
		}
		return false
	}
	return true
}

func setSessionOnRequest(r *http.Request, id string) {
	*r = *r.WithContext(WithSessionID(r.Context(), id))
}

// sessionIDFromRequest reads the PHP session id from the request cookie when
// present; otherwise it falls back to SessionID (which may create one).
func sessionIDFromRequest(a *Auth, r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil && validSessionID(c.Value) {
		return c.Value
	}
	return a.SessionID(r.Context())
}

// browserUID mirrors auth_browseruid() in inc/auth.php: sha256 of the user
// agent, accept-language header and the first half of the packed client IP.
// Using only half the address keeps clients behind proxy farms (AOL-style)
// from being logged out when their outgoing IP changes.
func browserUID(r *http.Request) string {
	if r == nil {
		return ""
	}
	ip := clientIPFromRequest(r)
	if net.ParseIP(ip) == nil {
		ip = "0.0.0.0"
	}
	packed := net.ParseIP(ip).To4()
	if packed == nil {
		packed = net.ParseIP(ip).To16()
	}
	var half []byte
	if packed != nil {
		half = packed[:len(packed)/2]
	}
	uid := r.Header.Get("User-Agent") + "\n" + r.Header.Get("Accept-Language") + "\n" + string(half)
	sum := sha256.Sum256([]byte(uid))
	return hex.EncodeToString(sum[:])
}

func clientIPFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// PrincipalFromRequest extracts the login name from the REMOTE_USER header
// (the same convention used by DokuWiki's CGI/FastCGI setup) and builds a
// Principal with groups from the user database when available.
func (a *Auth) PrincipalFromRequest(r *http.Request) wiki.Principal {
	user := r.Header.Get("REMOTE_USER")
	if user == "" {
		user = r.Header.Get("X-Remote-User")
	}
	if user == "" {
		user = r.Header.Get("Authorization-User")
	}
	user = strings.TrimSpace(user)
	if user == "" {
		return wiki.Principal{}
	}
	p := wiki.Principal{User: user}
	a.mu.RLock()
	info, ok := a.users[user]
	a.mu.RUnlock()
	if ok {
		p.Groups = append([]string{}, info.Groups...)
	}
	p.Admin = a.IsAdmin(p)
	return p
}

// RestorePrincipalFromRequest reads and decrypts the DokuWiki auth cookie,
// restoring the authenticated principal. It follows auth_login()'s cookie
// branch: base64(user)|sticky|base64(encrypted password), with the secret
// bound to the session id for non-sticky cookies. A valid session cache entry
// is trusted for auth_security_timeout seconds; otherwise the password in the
// cookie is decrypted and rechecked. Requests with a REMOTE_USER header keep
// the header-based behaviour (SSO), but still receive a session id.
func (a *Auth) RestorePrincipalFromRequest(r *http.Request) wiki.Principal {
	if r == nil {
		return wiki.Principal{}
	}
	if p := a.PrincipalFromRequest(r); p.User != "" {
		p.Name, p.Mail, _ = a.userFields(p.User)
		p.Manager = a.IsManager(p)
		p.Admin = a.IsAdmin(p)
		p.Authenticated = true
		setSessionOnRequest(r, sessionIDFromRequest(a, r))
		return p
	}

	cookie, err := r.Cookie(a.cookieName(r))
	if err != nil || cookie.Value == "" {
		return wiki.Principal{}
	}
	sid := sessionIDFromRequest(a, r)
	setSessionOnRequest(r, sid)

	user, sticky, encrypted := parseAuthCookie(cookie.Value)
	if user == "" || len(encrypted) == 0 {
		return wiki.Principal{}
	}
	user = a.cleanUser(stripControl(user))

	// Trust the session cache when it is fresh and matches the cookie, as
	// PHP's auth_login() does.
	a.mu.RLock()
	session, hasSession := a.sessions[sid]
	a.mu.RUnlock()
	if hasSession && session.User == user && a.AuthSecurityTimeoutOK(session) {
		sum := sha1.Sum(encrypted)
		if session.PassSHA == hex.EncodeToString(sum[:]) {
			// PHP requires auth_browseruid() to match before trusting its
			// session cache (inc/auth.php:344). A replayed cookie/session
			// from a different UA or IP within the security window is
			// therefore rejected instead of restoring the principal.
			if session.Buid == browserUID(r) {
				return a.principalFor(user, session.Info, sticky)
			}
			a.mu.Lock()
			delete(a.sessions, sid)
			a.mu.Unlock()
			return wiki.Principal{}
		}
	}

	decrypted := authDecrypt(encrypted, a.cookieSecret(sticky, sid))
	if len(decrypted) == 0 {
		return wiki.Principal{}
	}
	hash, ok := a.passwordFor(user)
	if !ok || !verifyPassword(string(decrypted), hash) {
		return wiki.Principal{}
	}
	name, mail, groups := a.userFields(user)
	info := UserInfo{Name: name, Mail: mail, Groups: groups}
	a.mu.Lock()
	a.sessions[sid] = sessionInfo{User: user, Info: info, Time: time.Now()}
	a.mu.Unlock()
	return a.principalFor(user, info, sticky)
}

func (a *Auth) principalFor(user string, info UserInfo, sticky bool) wiki.Principal {
	p := wiki.Principal{
		User: user, Name: info.Name, Mail: info.Mail,
		Groups: append([]string{}, info.Groups...), Authenticated: true,
	}
	p.Admin = a.IsAdmin(p)
	p.Manager = a.IsManager(p)
	_ = sticky // sticky is reflected in the cookie, not in wiki.Principal.
	return p
}

func (a *Auth) userFields(user string) (name, mail string, groups []string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.records != nil {
		if rec, ok := a.records[user]; ok {
			return rec.Name, rec.Mail, append([]string{}, rec.Groups...)
		}
	}
	if info, ok := a.users[user]; ok {
		return info.Name, info.Mail, append([]string{}, info.Groups...)
	}
	return "", "", nil
}

// AuthSecurityTimeoutOK reports whether s is still within
// conf['auth_security_timeout']. A zero timeout always requires a password
// recheck, matching PHP.
func (a *Auth) AuthSecurityTimeoutOK(s sessionInfo) bool {
	timeout := a.cfg.AuthSecurityTimeout
	if timeout <= 0 {
		return false
	}
	return s.Time.After(time.Now().Add(-time.Duration(timeout) * time.Second))
}

// parseAuthCookie splits "base64(user)|sticky|base64(ciphertext)".
func parseAuthCookie(value string) (user string, sticky bool, encrypted []byte) {
	parts := strings.SplitN(value, "|", 3)
	if len(parts) < 3 {
		return "", false, nil
	}
	sticky, _ = strconv.ParseBool(parts[1])
	if u, err := base64.StdEncoding.DecodeString(parts[0]); err == nil {
		user = string(u)
	}
	enc, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return user, sticky, nil
	}
	return user, sticky, enc
}

// cookieSecret mirrors auth_cookiesalt(!$sticky, true): non-sticky cookies
// are bound to the current session, sticky ones are not.
func (a *Auth) cookieSecret(sticky bool, sid string) string {
	secret := a.cfg.CookieSalt
	if secret == "" {
		secret = "godoku"
	}
	if !sticky && sid != "" {
		secret += sid
	}
	return secret
}

// ContextWithRequestPrincipal attaches the request's principal to ctx.
func (a *Auth) ContextWithRequestPrincipal(r *http.Request) context.Context {
	return WithPrincipal(r.Context(), a.RestorePrincipalFromRequest(r))
}
