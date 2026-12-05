package web

import (
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strings"

	"github.com/idealisan/godoku/internal/wiki"
)

// userInfoLookup is implemented by auth.Auth. It keeps the web layer free
// of a compile-time dependency on the concrete auth package.
type userInfoLookup interface {
	UserInfo(user string) (name, email string, groups []string, ok bool)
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
		b.WriteString(h.subscribeForm(id))
	case "authtoken":
		h.authtokenAction(w, r, id, &b)
	case "admin":
		b.WriteString(h.adminBody(r))
	}
	h.renderWithBody(w, r, id, act, b.String())
}

func (h *Handler) auth() wiki.Auth { return h.cfg.Auth }

func (h *Handler) principal(r *http.Request) wiki.Principal {
	if h.auth() == nil {
		return wiki.Principal{}
	}
	return h.auth().WhoAmI(r.Context())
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
		ok, err := h.auth().Login(r.Context(), user, pass)
		if err != nil {
			h.handlerError(w, r, err)
			return
		}
		if ok {
			http.SetCookie(w, &http.Cookie{
				Name: "DokuWiki", Value: url.QueryEscape(user), Path: "/",
				HttpOnly: true, SameSite: http.SameSiteLaxMode,
			})
			b.WriteString(msgArea("info", "You are now logged in as "+user+"."))
			h.renderWithBody(w, r, id, "show", b.String())
			return
		}
		b.WriteString(msgArea("error", "Sorry, those credentials did not match."))
	}
	b.WriteString(h.loginForm(id))
	h.renderWithBody(w, r, id, "login", b.String())
}

func (h *Handler) loginForm(id string) string {
	return `<form id="dw__login" method="post" action="` + h.wl(id, "login", "&amp;") + `" accept-charset="utf-8" class="doku_form"><div class="no"><fieldset ><legend>Log In</legend><label for="focus__this" class="block"><span>Username</span><input name="u" type="text" id="focus__this" class="edit" value="" autocomplete="username" /></label><br><label class="block"><span>Password</span><input name="p" type="password" class="block edit" autocomplete="current-password" value="" /></label><br><label for="remember__me"><input name="r" type="checkbox" value="1" id="remember__me" /><span>Remember me</span></label><button value="1" type="submit">Log In</button></fieldset></div></form>`
}

func (h *Handler) logoutAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	if h.auth() != nil {
		if err := h.auth().Logoff(r.Context()); err != nil {
			h.handlerError(w, r, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: "DokuWiki", Value: "", Path: "/", MaxAge: -1})
	b.WriteString(`<p>You are now logged out.</p>`)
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
		if found, ok := h.userByEmail(login); ok {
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

func (h *Handler) userByEmail(email string) (string, bool) {
	lookup, ok := h.auth().(userInfoLookup)
	if !ok {
		return "", false
	}
	for _, name := range lookup.UserNames() {
		_, mail, _, found := lookup.UserInfo(name)
		if found && mail == email {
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
	name, email := "", ""
	if lookup, ok := h.auth().(userInfoLookup); ok {
		name, email, _, _ = lookup.UserInfo(p.User)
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
				mail := ""
				if lookup, ok := h.auth().(userInfoLookup); ok {
					_, mail, _, _ = lookup.UserInfo(p.User)
				}
				if err := h.sendMail(r, mail, "Your account was deleted", "User "+p.User+" was deleted."); err != nil {
					b.WriteString(msgArea("error", err.Error()))
				}
				http.SetCookie(w, &http.Cookie{Name: "DokuWiki", Value: "", Path: "/", MaxAge: -1})
				b.WriteString(msgArea("info", "Your user account has been deleted."))
				h.renderWithBody(w, r, id, "show", b.String())
				return
			}
		}
	}
	b.WriteString(`<form id="dw__profiledelete" method="post" action="` + h.wl(id, "profile_delete", "&amp;") + `" accept-charset="utf-8"><fieldset><legend>Delete Account</legend><input type="checkbox" name="confirm_delete" value="1" /><span>Yes, delete my account</span><button type="submit" name="delete" value="1">Delete</button></fieldset></form>`)
	h.renderWithBody(w, r, id, "profile_delete", b.String())
}

func (h *Handler) subscribeForm(id string) string {
	return `<form id="subscribe__form" method="post" action="` + h.wl(id, "subscribe", "&amp;") + `" accept-charset="utf-8"><fieldset><legend>Subscribe</legend><label><input type="radio" name="sub" value="1" /> Subscribe to changes</label><label><input type="radio" name="sub" value="0" /> Unsubscribe</label><button type="submit" class="button">Save</button></fieldset></form>`
}

func (h *Handler) authtokenAction(w http.ResponseWriter, r *http.Request, id string, b *strings.Builder) {
	p := h.principal(r)
	if p.User == "" {
		h.denied(w, r, id, "Sorry, you don't have permission to access this page.")
		return
	}
	b.WriteString(`<div class="ui-admin"><h1>Auth Tokens</h1><form method="post" action="` + h.wl(id, "authtoken", "&amp;") + `"><fieldset><legend>Auth Token</legend><button type="submit" name="token" value="1">Create</button></fieldset></form></div>`)
}

func (h *Handler) adminBody(r *http.Request) string {
	p := h.principal(r)
	if h.auth() == nil || !p.Admin {
		return msgArea("error", "Sorry, you don't have permission to access this page.")
	}
	return `<div class="ui-admin"><h1>Administration</h1><ul class="admin_tasks"><li><a href="doku.php?do=admin&amp;page=config">Configuration</a></li></ul><p id="admin__version">DokuWiki Go</p></div>`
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
	lookup, ok := h.auth().(userInfoLookup)
	if !ok {
		return fmt.Errorf("Unable to send mail: user database unavailable.")
	}
	_, mail, _, found := lookup.UserInfo(user)
	if !found || mail == "" {
		return fmt.Errorf("No mail address known for this user.")
	}
	return h.sendMail(r, mail, "Your new DokuWiki password", "A new password was requested for "+user+".")
}
