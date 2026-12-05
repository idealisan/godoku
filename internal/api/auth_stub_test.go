package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/idealisan/godoku/internal/wiki"
)

// authStub implements wiki.Auth for tests. It models DokuWiki's default ACL
// behavior: without ACL, everyone gets AUTH_UPLOAD (8); with ACL, @user
// members get edit (2) and admins get full access.
type authStub struct {
	user   string
	groups []string
	admin  bool
	useACL bool
}

func (a *authStub) WhoAmI(context.Context) wiki.Principal {
	return wiki.Principal{User: a.user, Groups: a.groups, Admin: a.admin}
}

func (a *authStub) IsMember(rule string, p wiki.Principal) bool {
	return authIsMember(rule, p.User, p.Groups)
}

func (a *authStub) CheckAccess(_ context.Context, _ wiki.PageID, p wiki.Principal) int {
	if !a.useACL {
		return 8
	}
	if p.Admin {
		return 8
	}
	for _, g := range p.Groups {
		if strings.EqualFold(g, "user") {
			return 2
		}
	}
	return 1
}

func (a *authStub) CreateUser(context.Context, string, string, string, string, string) error {
	return nil
}

func (a *authStub) DeleteUsers(_ context.Context, users []string) ([]string, error) {
	return users, nil
}

func (a *authStub) Login(_ context.Context, user, pass string) (bool, error) {
	return user == "john" && pass == "secret", nil
}

func (a *authStub) Logoff(context.Context) error { return nil }

func (a *authStub) IsAdmin(p wiki.Principal) bool {
	return a.admin || authIsMember("admin,@admin", p.User, p.Groups)
}

func (a *authStub) IsManager(p wiki.Principal) bool {
	return a.IsAdmin(p) || authIsMember("manager,@manager", p.User, p.Groups)
}

func (a *authStub) UserInfo(_ context.Context, user string) (wiki.Principal, bool) {
	if user != a.user && user != "john" && user != "admin" {
		return wiki.Principal{}, false
	}
	return wiki.Principal{User: user, Name: "John Doe", Mail: "john@example.com", Groups: a.groups, Admin: a.admin}, true
}

func (a *authStub) RestorePrincipalFromRequest(r *http.Request) wiki.Principal {
	user := r.Header.Get("REMOTE_USER")
	if user == "" {
		user = a.user
	}
	return wiki.Principal{User: user, Groups: a.groups, Admin: a.admin}
}

func (a *authStub) SessionID(context.Context) string { return "test-session" }

var _ wiki.Auth = (*authStub)(nil)
