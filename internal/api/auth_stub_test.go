package api

import (
	"context"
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

var _ wiki.Auth = (*authStub)(nil)
