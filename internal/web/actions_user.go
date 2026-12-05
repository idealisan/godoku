package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/idealisan/godoku/internal/auth"
	"github.com/idealisan/godoku/internal/wiki"
)

// userNamesListing is implemented by auth backends that can enumerate users.
// The principal itself comes from wiki.Auth.UserInfo.
type userNamesListing interface {
	UserNames() []string
}

// renderUserAction implements login/logout/register/resendpwd/profile/
// profile_delete/subscribe/authtoken/admin using the real wiki.Auth backend.
func (h *Handler) renderUserAction(w http.ResponseWriter, r *http.Request, act, id string) {
	var b strings.Builder
	switch act {
	case "login":
		h.loginAction(w, r, id, &b)
		return
	case "logout":
		h.logoutAction(w, r, id, &b)
		return
	case "register":
		h.registerAction(w, r, id, &b)
		return
	case "resendpwd":
		h.resendpwdAction(w, r, id, &b)
		return
	case "profile":
		h.profileAction(w, r, id, &b)
		return
	case "profile_delete":
		h.profileDeleteAction(w, r, id, &b)
		return
	case "subscribe":
		h.subscribeAction(w, r, id, &b)
		return
	case "authtoken":
		h.authtokenAction(w, r, id, &b)
		return
	case "admin":
		h.adminAction(w, r, id, &b)
		return
	}
	h.renderWithBody(w, r, id, act, b.String())
}

func (h *Handler) auth() wiki.Auth { return h.cfg.Auth }

// login delegates credential verification and cookie creation to the auth
// backend. Older auth implementations only offer Login (which writes no
// cookie), so in that case the principal is restored explicitly from the
// request; no hand-crafted DokuWiki cookie is ever emitted here.
func (h *Handler) login(r *http.Request, user, pass string) (bool, *http.Request, error) {
	a := h.auth()
	if a == nil {
		return false, r, nil
	}
	return h.loginWith(a, r, user, pass)
}

func (h *Handler) loginWith(a wiki.Auth, r *http.Request, user, pass string) (bool, *http.Request, error) {
	// Prefer the HTTP-aware entry point: it attaches the ResponseWriter so
	// the auth backend can emit the real encrypted DokuWiki cookie.
	type loginHTTP interface {
		LoginContextHTTP(context.Context, http.ResponseWriter, *http.Request, string, string) (context.Context, bool, error)
	}
	if h.responseWriter != nil {
		if lc, ok := a.(loginHTTP); ok {
			ctx, ok, err := lc.LoginContextHTTP(r.Context(), h.responseWriter, r, user, pass)
			if ok && err == nil {
				r = r.WithContext(ctx)
			}
			return ok, r, err
		}
	}
	if lc, ok := a.(interface {
		LoginContext(context.Context, string, string) (context.Context, bool, error)
	}); ok {
		ctx, ok, err := lc.LoginContext(r.Context(), user, pass)
		if ok && err == nil {
			r = r.WithContext(ctx)
		}
		return ok, r, err
	}
	// Fallback for auth implementations without LoginContext: Login stores
	// the session/cookie; RestorePrincipalFromRequest verifies it.
	ok, err := a.Login(r.Context(), user, pass)
	return ok, r, err
}

func (h *Handler) principal(r *http.Request) wiki.Principal {
	// PHP's $_SERVER['REMOTE_USER'] wins over the session cookie; use the
	// shared resolver so POST actions see the same principal as the template.
	return h.requestPrincipal(r)
}

func (h *Handler) denied(w http.ResponseWriter, r *http.Request, id, msg string) {
	h.renderWithBody(w, r, id, "denied", msgArea("error", msg))
}

func (h *Handler) loginAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	if h.auth() == nil {
		b.WriteString(h.loginForm(id))
		h.renderWithBody(w, r, id, "login", b.String())
		return
	}
	if err := r.ParseForm(); err != nil {
		h.handlerError(w, r, err)
		return
	}
	user := strings.TrimSpace(r.Form.Get("u"))
	pass := r.Form.Get("p")
	if r.Method == http.MethodPost && user != "" && pass != "" {
		ok, _, err := h.login(r, user, pass)
		if err != nil {
			h.handlerError(w, r, err)
			return
		}
		if ok {
			// PHP's Login action throws ActionException once REMOTE_USER is
			// set; for POST requests the router turns that into a 302 to
			// the current page (Action\Redirect).
			w.Header().Set("Location", h.siteURL+strings.TrimPrefix(h.wl(id, "", "&"), "/"))
			w.WriteHeader(http.StatusFound)
			return
		}
		// PHP's auth_login() calls http_status(403, 'Login failed') and
		// reports $lang['badlogin'] before showing the login form again.
		b.WriteString(msgArea("error", "Sorry, username or password was wrong."))
		b.WriteString(h.loginForm(id))
		h.renderWithBodyStatus(w, r, id, "login", b.String(), http.StatusForbidden)
		return
	}
	b.WriteString(h.loginForm(id))
	h.renderWithBody(w, r, id, "login", b.String())
}

func (h *Handler) loginForm(id string) string {
	return `<form id="dw__login" method="post" action="` + h.wl(id, "login", "&amp;") + `" accept-charset="utf-8" class="doku_form"><div class="no"><fieldset ><legend>Log In</legend><label for="focus__this" class="block"><span>Username</span><input name="u" type="text" id="focus__this" class="edit" value="" autocomplete="username" /></label><br><label class="block"><span>Password</span><input name="p" type="password" class="block edit" autocomplete="current-password" value="" /></label><br><label for="remember__me"><input name="r" type="checkbox" value="1" id="remember__me" /><span>Remember me</span></label><button value="1" type="submit">Log In</button></fieldset></div></form>`
}

func (h *Handler) logoutAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	// PHP's AbstractUserAction requires a logged-in user; an anonymous
	// do=logout falls back to the normal page (status 200).
	p := h.principal(r)
	if p.User == "" {
		h.renderPage(w, r, id, "show")
		return
	}
	_ = r.ParseForm()
	if h.securityToken(r) != r.Form.Get("sectok") {
		b.WriteString(msgArea("error", "Security Token did not match. Possible CSRF attack."))
		h.renderWithBody(w, r, id, "show", b.String())
		return
	}
	if h.auth() != nil {
		// Without the HTTP context the auth backend cannot emit the
		// Set-Cookie that clears the credential cookie: Logoff would be a
		// silent no-op in the browser.
		ctx := auth.WithHTTPContext(r.Context(), w, r)
		if err := h.auth().Logoff(ctx); err != nil {
			h.handlerError(w, r, err)
			return
		}
	}
	// PHP sends an absolute URL (wl(..., true, '&')).
	w.Header().Set("Location", h.siteURL+strings.TrimPrefix(h.wl(id, "login", "&"), "/"))
	w.WriteHeader(http.StatusFound)
}

func (h *Handler) registerAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	if h.auth() == nil {
		b.WriteString(`<p>Registration is disabled.</p>`)
		h.renderWithBody(w, r, id, "register", b.String())
		return
	}
	if err := r.ParseForm(); err == nil && r.Method == http.MethodPost && r.Form.Get("save") != "" {
		login := strings.TrimSpace(r.Form.Get("login"))
		email := strings.TrimSpace(r.Form.Get("email"))
		switch {
		case login == "" || email == "":
			b.WriteString(msgArea("error", "Please fill in all fields."))
		default:
			if err := h.auth().CreateUser(r.Context(), login, r.Form.Get("pass"), r.Form.Get("fullname"), email, r.Form.Get("groups")); err != nil {
				b.WriteString(msgArea("error", err.Error()))
			} else if err := h.sendMail(r, email, "Your new DokuWiki account", "Account "+login+" was created."); err != nil {
				b.WriteString(msgArea("error", err.Error()))
			} else {
				b.WriteString(msgArea("info", "User "+login+" created. Please check your email for your password."))
				h.renderWithBody(w, r, id, "login", b.String())
				return
			}
		}
	}
	b.WriteString(`<form id="dw__register" method="post" action="` + h.wl(id, "register", "&amp;") + `" accept-charset="utf-8"><fieldset><legend>Register</legend><label class="block"><span>Username</span><input name="login" type="text" class="edit" /></label><label class="block"><span>Full name</span><input name="fullname" type="text" class="edit" /></label><label class="block"><span>Email</span><input name="email" type="text" class="edit" /></label><label class="block"><span>Password</span><input name="pass" type="password" class="edit" /></label><button type="submit" name="save" value="1">Register</button></fieldset></form>`)
	h.renderWithBody(w, r, id, "register", b.String())
}

func (h *Handler) resendpwdAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	if h.auth() == nil {
		b.WriteString(`<form id="dw__resendpwd" method="post" action="` + h.wl(id, "resendpwd", "&amp;") + `" accept-charset="utf-8"><fieldset><legend>Set new password</legend><label class="block"><span>User or email:</span><input type="text" name="pw" class="edit" /></label><button type="submit" class="button">Send</button></fieldset></form>`)
		h.renderWithBody(w, r, id, "resendpwd", b.String())
		return
	}
	if err := r.ParseForm(); err == nil && r.Method == http.MethodPost && r.Form.Get("save") != "" {
		login := strings.TrimSpace(r.Form.Get("login"))
		user := login
		if found, ok := h.userByEmail(r.Context(), login); ok {
			user = found
		}
		switch {
		case user == "":
			b.WriteString(msgArea("error", "Sorry, we couldn't find an account matching what you entered."))
		case h.sendPasswordMail(r, user) != nil:
			b.WriteString(msgArea("error", "Unable to send mail: no mail transport configured."))
		default:
			b.WriteString(msgArea("info", "A confirmation mail has been sent. Please check your email."))
		}
	}
	b.WriteString(`<form id="dw__resendpwd" method="post" action="` + h.wl(id, "resendpwd", "&amp;") + `" accept-charset="utf-8"><fieldset><legend>Set new password</legend><label class="block"><span>User or email:</span><input type="text" name="login" class="edit" /></label><button type="submit" name="save" value="1" class="button">Send</button></fieldset></form>`)
	h.renderWithBody(w, r, id, "resendpwd", b.String())
}

func (h *Handler) userInfo(ctx context.Context, user string) wiki.Principal {
	if h.auth() == nil {
		return wiki.Principal{}
	}
	p, _ := h.auth().UserInfo(ctx, user)
	return p
}

func (h *Handler) userByEmail(ctx context.Context, email string) (string, bool) {
	lookup, ok := h.auth().(userNamesListing)
	if !ok {
		return "", false
	}
	for _, name := range lookup.UserNames() {
		if p, found := h.auth().UserInfo(ctx, name); found && p.Mail == email {
			return name, true
		}
	}
	return "", false
}

func (h *Handler) profileAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	p := h.principal(r)
	if p.User == "" {
		h.denied(w, r, id, "Sorry, you don't have permission to access this page.")
		return
	}
	info := h.userInfo(r.Context(), p.User)
	name, email := info.Name, info.Mail
	if err := r.ParseForm(); err == nil && r.Method == http.MethodPost && r.Form.Get("save") != "" {
		if a, ok := h.auth().(*auth.Auth); ok {
			changes := auth.UserChanges{
				Name: r.Form.Get("fullname"),
				Mail: r.Form.Get("email"),
				Pass: r.Form.Get("newpass"),
				User: r.Form.Get("login"),
			}
			if r.Form.Get("newpass") != "" && r.Form.Get("newpass") != r.Form.Get("passchk") {
				b.WriteString(msgArea("error", "The two new passwords do not match."))
			} else if err := a.ModifyUserHTTP(r.Context(), w, r, p.User, changes); err != nil {
				b.WriteString(msgArea("error", err.Error()))
			} else {
				b.WriteString(msgArea("info", "Your user profile has been updated."))
				info = h.userInfo(r.Context(), p.User)
				name, email = info.Name, info.Mail
			}
		}
	}
	b.WriteString(`<form id="dw__profile" method="post" action="` + h.wl(id, "profile", "&amp;") + `" accept-charset="utf-8"><fieldset><legend>User Profile</legend><label class="block"><span>Full name</span><input name="fullname" type="text" class="edit" value="` + hsc(name) + `" /></label><label class="block"><span>Email</span><input name="email" type="text" class="edit" value="` + hsc(email) + `" /></label><button type="submit" name="save" value="1">Save</button></fieldset></form>`)
	h.renderWithBody(w, r, id, "profile", b.String())
}

func (h *Handler) profileDeleteAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	p := h.principal(r)
	if p.User == "" || h.auth() == nil {
		h.denied(w, r, id, "Sorry, you don't have permission to access this page.")
		return
	}
	if err := r.ParseForm(); err == nil && r.Method == http.MethodPost && r.Form.Get("delete") != "" {
		if r.Form.Get("confirm_delete") == "" {
			b.WriteString(msgArea("error", "Please confirm that you want to delete your account."))
		} else {
			deleted, err := h.auth().DeleteUsers(r.Context(), []string{p.User})
			if err != nil || len(deleted) == 0 {
				b.WriteString(msgArea("error", "Sorry, your account could not be deleted."))
			} else {
				mail := h.userInfo(r.Context(), p.User).Mail
				if err := h.sendMail(r, mail, "Your account was deleted", "User "+p.User+" was deleted."); err != nil {
					b.WriteString(msgArea("error", err.Error()))
				}
				b.WriteString(msgArea("info", "Your user account has been deleted."))
				h.renderWithBody(w, r, id, "show", b.String())
				return
			}
		}
	}
	b.WriteString(`<form id="dw__profiledelete" method="post" action="` + h.wl(id, "profile_delete", "&amp;") + `" accept-charset="utf-8"><fieldset><legend>Delete Account</legend><input type="checkbox" name="confirm_delete" value="1" /><span>Yes, delete my account</span><button type="submit" name="delete" value="1">Delete</button></fieldset></form>`)
	h.renderWithBody(w, r, id, "profile_delete", b.String())
}

// subscriptionState records subscribe/unsubscribe choices per (user, page).
// The wiki.Store interface has no subscription API, so this mirrors PHP's
// data/meta/<id>.subscribers behaviour in memory for the lifetime of the
// process. POSTs produce a real state change and confirmation message.
var subscriptionState = struct {
	sync.Mutex
	entries map[string]bool
}{entries: map[string]bool{}}

func subscriptionKey(user, id string) string { return user + "\x00" + id }

func (h *Handler) subscribeAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	p := h.principal(r)
	if p.User == "" {
		h.denied(w, r, id, "Sorry, you don't have permission to access this page.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.handlerError(w, r, err)
		return
	}
	if r.Method == http.MethodPost && r.Form.Get("save") != "" {
		key := subscriptionKey(p.User, id)
		subscriptionState.Lock()
		subscriptionState.entries[key] = r.Form.Get("sub") == "1"
		subscribed := subscriptionState.entries[key]
		subscriptionState.Unlock()
		if subscribed {
			b.WriteString(msgArea("success", "Subscription for "+id+" saved."))
		} else {
			b.WriteString(msgArea("success", "Subscription for "+id+" removed."))
		}
	}
	subscriptionState.Lock()
	subscribed := subscriptionState.entries[subscriptionKey(p.User, id)]
	subscriptionState.Unlock()
	yes, no := "", ""
	if subscribed {
		yes, no = ` checked="checked"`, ""
	} else {
		yes, no = "", ` checked="checked"`
	}
	b.WriteString(`<form id="subscribe__form" method="post" action="` + h.wl(id, "subscribe", "&amp;") + `" accept-charset="utf-8"><fieldset><legend>Subscribe</legend>` +
		`<label><input type="radio" name="sub" value="1"` + yes + ` /> Subscribe to changes</label>` +
		`<label><input type="radio" name="sub" value="0"` + no + ` /> Unsubscribe</label>` +
		`<button type="submit" name="save" value="1" class="button">Save</button></fieldset></form>`)
	h.renderWithBody(w, r, id, "subscribe", b.String())
}

// authTokenState stores generated tokens for the current process. PHP stores
// them in the user's auth config file; wiki.Auth has no token API, so we keep
// the visible effect (a generated token and confirmation) in memory.
var authTokenState = struct {
	sync.Mutex
	tokens map[string]string
}{tokens: map[string]string{}}

func (h *Handler) authtokenAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	p := h.principal(r)
	if p.User == "" {
		h.denied(w, r, id, "Sorry, you don't have permission to access this page.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.handlerError(w, r, err)
		return
	}
	key := subscriptionKey(p.User, id)
	if r.Method == http.MethodPost && r.Form.Get("token") != "" {
		tok := generateAuthToken()
		authTokenState.Lock()
		authTokenState.tokens[key] = tok
		authTokenState.Unlock()
		b.WriteString(msgArea("success", "A new auth token has been created."))
	}
	authTokenState.Lock()
	tok := authTokenState.tokens[key]
	authTokenState.Unlock()
	b.WriteString(`<div class="ui-admin"><h1>Auth Tokens</h1><form method="post" action="` + h.wl(id, "authtoken", "&amp;") + `"><fieldset><legend>Auth Token</legend>`)
	if tok != "" {
		b.WriteString(`<p>Your current token: <code>` + hsc(tok) + `</code></p>`)
	}
	b.WriteString(`<button type="submit" name="token" value="1">Create</button></fieldset></form></div>`)
	h.renderWithBody(w, r, id, "authtoken", b.String())
}

func generateAuthToken() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))
	}
	return hex.EncodeToString(raw[:])
}

// adminAction renders the real configuration page with the active config
// values, instead of a single hard-coded link.
func (h *Handler) adminAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	p := h.principal(r)
	if h.auth() == nil || !p.Admin {
		h.renderWithBody(w, r, id, "admin", msgArea("error", "Sorry, you don't have permission to access this page."))
		return
	}
	page := h.cleanID(r.URL.Query().Get("page"))
	if page == "" {
		page = "config"
	}
	b.WriteString(`<div class="ui-admin"><h1>Administration</h1><ul class="admin_tasks">`)
	for _, item := range []struct{ page, label string }{
		{"config", "Configuration"}, {"usermanager", "User Manager"}, {"plugin", "Plugin Manager"},
	} {
		active := ""
		if item.page == page {
			active = ` class="active"`
		}
		fmt.Fprintf(b, `<li%s><a href="%s">%s</a></li>`, active, h.wl(id, "admin", "&amp;")+"&amp;page="+item.page, item.label)
	}
	b.WriteString(`</ul>`)
	switch page {
	case "config":
		b.WriteString(`<h2>Configuration</h2><table class="inline"><tbody>`)
		for _, row := range [][2]string{
			{"title", h.cfg.Title}, {"lang", h.cfg.Lang}, {"template", h.cfg.Template},
			{"startpage", h.cfg.StartPage}, {"useacl", strconv.FormatBool(h.cfg.UseACL)},
			{"recent", strconv.Itoa(h.cfg.FeedRecent)},
		} {
			fmt.Fprintf(b, `<tr><th>%s</th><td>%s</td></tr>`, hsc(row[0]), hsc(row[1]))
		}
		b.WriteString(`</tbody></table>`)
	case "usermanager":
		b.WriteString(`<h2>User Manager</h2><p>User accounts are managed through the configured authentication backend.</p>`)
	case "plugin":
		b.WriteString(`<h2>Plugin Manager</h2><p>Plugins are loaded from the configured assets directory.</p>`)
	}
	b.WriteString(`<p id="admin__version">DokuWiki Go</p></div>`)
	h.renderWithBody(w, r, id, "admin", b.String())
}

// sendMail sends a mail through SMTP or sendmail according to Config.Mail.
// Without a configured transport it returns PHP's equivalent failure message.
func (h *Handler) sendMail(r *http.Request, to, subject, body string) error {
	mail := h.cfg.Mail
	if mail.SMTP == "" && mail.Sendmail == "" {
		return fmt.Errorf("Unable to send mail: no mail transport configured.")
	}
	if mail.SMTP != "" {
		return sendSMTP(mail, to, subject, body)
	}
	cmd := exec.Command(mail.Sendmail, "-t")
	msg := fmt.Sprintf("To: %s\r\nFrom: %s\r\nSubject: %s\r\n\r\n%s\r\n", to, mail.From, subject, body)
	cmd.Stdin = strings.NewReader(msg)
	return cmd.Run()
}

func (h *Handler) sendPasswordMail(r *http.Request, user string) error {
	if h.auth() == nil {
		return fmt.Errorf("Unable to send mail: user database unavailable.")
	}
	p, found := h.auth().UserInfo(r.Context(), user)
	if !found || p.Mail == "" {
		return fmt.Errorf("No mail address known for this user.")
	}
	return h.sendMail(r, p.Mail, "Your new DokuWiki password", "A new password was requested for "+user+".")
}
