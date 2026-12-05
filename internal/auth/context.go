package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/idealisan/godoku/internal/wiki"
)

type principalKey struct{}

// WithPrincipal returns a context carrying p. It is used by the HTTP layer
// before handing the request to wiki.Auth implementations.
func WithPrincipal(ctx context.Context, p wiki.Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func principalFromContext(ctx context.Context) (wiki.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(wiki.Principal)
	return p, ok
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

// ContextWithRequestPrincipal attaches the request's principal to ctx.
func (a *Auth) ContextWithRequestPrincipal(r *http.Request) context.Context {
	return WithPrincipal(r.Context(), a.PrincipalFromRequest(r))
}
