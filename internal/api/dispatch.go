package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// Config is the subset of DokuWiki's $conf that the remote API needs.
type Config struct {
	// Remote mirrors $conf['remote']: the master switch for the API.
	Remote bool
	// RemoteUser mirrors $conf['remoteuser']; "!!not set!!" means API disabled.
	RemoteUser string
	// UseACL mirrors $conf['useacl'].
	UseACL bool
	// Title mirrors $conf['title'].
	Title string
	// Version is the DokuWiki version string returned by getVersion().
	Version string
	// APIVersion mirrors ApiCore::API_VERSION (14 in the reference).
	APIVersion int
	// RemoteCORS, when set, is emitted as Access-Control-Allow-Origin.
	RemoteCORS string
	// RemoteUserGroup is the authenticated REMOTE_USER of the request.
	RemoteUserGroup string
	// UserGroups are the groups of the authenticated user.
	UserGroups []string
	// Created and Deleted are the $lang strings used as automatic summaries.
	Created string
	Deleted string
}

// DefaultConfig returns the values matching an unmodified DokuWiki install.
func DefaultConfig() Config {
	return Config{
		Remote:     true,
		RemoteUser: "!!not set!!",
		Title:      "DokuWiki",
		Version:    "Git unknown",
		APIVersion: 14,
		Created:    "created wiki page through web user interface",
		Deleted:    "deleted wiki page through web user interface",
	}
}

// Renderer is the minimal hook used by getPageHTML. The parser agent's
// implementation can supply an adapter later; until then nil means output
// the placeholder documented in KNOWN_GAPS.md.
type Renderer interface {
	Render(ctx context.Context, id wiki.PageID, text string) (string, error)
}

// Server holds the dependencies of the remote API endpoints.
type Server struct {
	Config   Config
	Store    wiki.Store
	Renderer Renderer
}

// RemoteError is the Go equivalent of RemoteException with its numeric code.
type RemoteError struct {
	Code    int
	Message string
	Cause   error
}

func (e *RemoteError) Error() string { return e.Message }
func (e *RemoteError) Unwrap() error { return e.Cause }

// AccessDeniedError is the Go equivalent of AccessDeniedException.
type AccessDeniedError struct {
	RemoteError
}

// method describes one remote method, mirroring dokuwiki\Remote\ApiCall.
type method struct {
	fn     func(context.Context, []Value) (Value, error)
	public bool
}

// call is the equivalent of Api::call(). It applies the pre-flight checks,
// method lookup, access control and exception translation exactly as the PHP
// implementation does.
func (s *Server) call(ctx context.Context, name string, args []Value) (Value, error) {
	if args == nil {
		args = []Value{}
	}
	if !s.Config.Remote || strings.TrimSpace(s.Config.RemoteUser) == "!!not set!!" {
		return Nil(), &AccessDeniedError{RemoteError{-32604, "The API is not enabled in the configuration", nil}}
	}
	m, ok := methods[name]
	if !ok {
		return Nil(), &RemoteError{Code: -32601, Message: "Method does not exist"}
	}
	if !m.public && s.Config.UseACL && strings.TrimSpace(s.Config.RemoteUser) != "" {
		if !isMember(s.Config.RemoteUser, s.Config.RemoteUserGroup, s.Config.UserGroups) {
			return Nil(), &AccessDeniedError{RemoteError{
				Code:    -32604,
				Message: "API access is restricted to the users and groups configured in the remoteuser setting",
			}}
		}
	}
	return m.fn(ctx, args)
}

// isMember is a simplified auth_isMember(): comma-separated users/groups,
// @-prefixed entries denote groups.
func isMember(spec, user string, groups []string) bool {
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "@") {
			for _, g := range groups {
				if g == strings.TrimPrefix(part, "@") {
					return true
				}
			}
		} else if part == user {
			return true
		}
	}
	return false
}

// methods is the registry of implemented core methods. More methods will be
// added as the storage, parser and renderer agents' packages land.
var methods = map[string]method{
	"wiki.getRPCVersionSupported": {fn: noArgs(func(context.Context) (Value, error) { return Int(2), nil }), public: true},
	"dokuwiki.getXMLRPCAPIVersion": {fn: noArgs(func(ctx context.Context) (Value, error) {
		return sAPIVersion(ctx)
	}), public: true},
	"core.getAPIVersion": {fn: noArgs(func(ctx context.Context) (Value, error) {
		return sAPIVersion(ctx)
	}), public: true},
	"core.getWikiVersion": {fn: noArgs(func(ctx context.Context) (Value, error) {
		return sFromConfig(ctx, func(c Config) Value { return String(c.Version) })
	})},
	"dokuwiki.getVersion": {fn: noArgs(func(ctx context.Context) (Value, error) {
		return sFromConfig(ctx, func(c Config) Value { return String(c.Version) })
	})},
	"core.getWikiTitle": {fn: noArgs(func(ctx context.Context) (Value, error) {
		return sFromConfig(ctx, func(c Config) Value { return String(c.Title) })
	}), public: true},
	"dokuwiki.getTitle": {fn: noArgs(func(ctx context.Context) (Value, error) {
		return sFromConfig(ctx, func(c Config) Value { return String(c.Title) })
	}), public: true},
	"core.getWikiTime": {fn: noArgs(func(context.Context) (Value, error) {
		return Int(currentUnix()), nil
	})},
	"dokuwiki.getTime": {fn: noArgs(func(context.Context) (Value, error) {
		return Int(currentUnix()), nil
	})},
	// "wiki.getWikiInfo" is a convenience alias used by some clients; it is
	// not part of the reference API (see KNOWN_GAPS.md).
	"wiki.getWikiInfo": {fn: noArgs(func(ctx context.Context) (Value, error) {
		return sWikiInfo(ctx)
	}), public: true},
	"dokuwiki.getPagelist": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sGetPagelist(ctx, args)
	}},
	"wiki.getAllPages": {fn: noArgs(func(ctx context.Context) (Value, error) {
		return sGetPagelist(ctx, []Value{String(""), Struct()})
	})},
	"wiki.getPage": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sGetPage(ctx, args)
	}},
	"wiki.getPageVersion": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sGetPage(ctx, args)
	}},
	"core.getPage": {fn: func(ctx context.Context, args []Value) (Value, error) {
		text, err := sGetPageText(ctx, args)
		if err != nil {
			return text, err
		}
		return text, nil
	}},
	"wiki.getPageHTML": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sGetPageHTML(ctx, args, false)
	}},
	"wiki.getPageHTMLVersion": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sGetPageHTML(ctx, args, false)
	}},
	"core.getPageHTML": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sGetPageHTML(ctx, args, true)
	}},
	"wiki.putPage": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sPutPage(ctx, args)
	}},
	"core.savePage": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sPutPage(ctx, args)
	}},
	"dokuwiki.appendPage": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sAppendPage(ctx, args)
	}},
	"core.appendPage": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sAppendPage(ctx, args)
	}},
	"wiki.aclCheck": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sACLCheck(ctx, args)
	}},
	"dokuwiki.aclCheck": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sACLCheck(ctx, args)
	}},
	"core.aclCheck": {fn: func(ctx context.Context, args []Value) (Value, error) {
		return sACLCheck(ctx, args)
	}},
}

func init() {
	methods["system.listMethods"] = method{fn: noArgs(func(ctx context.Context) (Value, error) {
		names := make([]string, 0, len(methods))
		for name := range methods {
			names = append(names, name)
		}
		sort.Strings(names)
		items := make([]Value, 0, len(names))
		for _, name := range names {
			items = append(items, String(name))
		}
		return Array(items...), nil
	}), public: true}
}

// s* helpers retrieve the Server from the context. They exist so that the
// registry above can be a package-level map while still using per-server
// configuration; the HTTP handlers insert the server into the context.
type serverKey struct{}

func withServer(ctx context.Context, s *Server) context.Context {
	return context.WithValue(ctx, serverKey{}, s)
}

func serverFrom(ctx context.Context) (*Server, error) {
	s, ok := ctx.Value(serverKey{}).(*Server)
	if !ok || s == nil {
		return nil, &RemoteError{Code: faultInternal, Message: "server not configured"}
	}
	return s, nil
}

func sAPIVersion(ctx context.Context) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	return Int(int64(s.Config.APIVersion)), nil
}

func sFromConfig(ctx context.Context, f func(Config) Value) (Value, error) {
	s, err := serverFrom(ctx)
	if err != nil {
		return Nil(), err
	}
	return f(s.Config), nil
}

// noArgs wraps a zero-argument handler: extra arguments are ignored, matching
// PHP's call_user_func_array behavior for methods with no parameters.
func noArgs(fn func(context.Context) (Value, error)) func(context.Context, []Value) (Value, error) {
	return func(ctx context.Context, _ []Value) (Value, error) { return fn(ctx) }
}

// timeNow is a variable so tests can freeze time.
var timeNow = func() time.Time { return time.Now() }

// currentUnix is a variable so tests can freeze time.
var currentUnix = func() int64 { return timeNow().Unix() }

// argError builds the -32602 error with the same message PHP uses for
// InvalidArgumentException ('Missing argument $name').
func argError(name string) error {
	return fmt.Errorf("Missing argument %s", name)
}
