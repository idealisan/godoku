package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

// Config is the subset of DokuWiki's $conf that the remote API needs.
type Config struct {
	// Remote mirrors $conf['remote']: the master switch for the API.
	Remote bool
	// RemoteUser mirrors $conf['remoteuser']; "!!not set!!" means API disabled.
	// An empty string allows all users.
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
	// Created and Deleted are the $lang strings used as automatic summaries.
	Created string
	Deleted string
	// Recent is $conf['recent'], the number of recent changes returned.
	Recent int
	// UseHeading mirrors $conf['useheading']; when set, search results use
	// the first heading of a page as its title.
	UseHeading bool
	// BaseURL / SiteURL pin the renderer environment for getPageHTML.
	BaseURL string
	SiteURL string
	// MediaSalt is the salt used for media links in rendered HTML.
	MediaSalt string
	// IsAdmin reports whether the current request user is a superuser.
	// It mirrors auth_isadmin() and is used to restrict ACL checks for other users.
	IsAdmin bool
	// Superuser mirrors $conf['superuser'] (comma-separated user/group rules).
	Superuser string
	// ACLFile is conf/acl.auth.php, used by plugin.acl.*.
	ACLFile string
}

// DefaultConfig returns the values matching an unmodified DokuWiki install.
func DefaultConfig() Config {
	return Config{
		Remote:     true,
		RemoteUser: "!!not set!!",
		Title:      "DokuWiki",
		Version:    "Git unknown",
		APIVersion: 14,
		Recent:     20,
		BaseURL:    "/",
		SiteURL:    "http://localhost/",
		Created:    "created wiki page through web user interface",
		Deleted:    "deleted wiki page through web user interface",
	}
}

// Server holds the dependencies of the remote API endpoints.
type Server struct {
	Config   Config
	Store    wiki.Store
	Auth     wiki.Auth
	Renderer wiki.Renderer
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
	params []param
	public bool
}

// call is the equivalent of Api::call(). It applies the pre-flight checks,
// method lookup, access control and exception translation exactly as the PHP
// implementation does.
func (s *Server) call(ctx context.Context, name string, args []Value) (Value, error) {
	if args == nil {
		args = []Value{}
	}
	if !s.apiEnabled() {
		return Nil(), &AccessDeniedError{RemoteError{
			Code: faultAccessDenied, Message: "The API is not enabled in the configuration",
		}}
	}
	m, ok := lookupMethod(name)
	if !ok {
		return Nil(), &RemoteError{Code: faultNoMethod, Message: "Method does not exist"}
	}
	if !m.public && s.Config.UseACL && phpcompatTrim(s.Config.RemoteUser) != "" {
		if !s.isMember(ctx, s.Config.RemoteUser) {
			return Nil(), &AccessDeniedError{RemoteError{
				Code:    faultAccessDenied,
				Message: "API access is restricted to the users and groups configured in the remoteuser setting",
			}}
		}
	}
	// PHP's call_user_func_array() raises ArgumentCountError before the method
	// body runs. Api::call() catches it and rethrows as -32602 with the
	// reflection-shaped message. Apply the same check centrally so both
	// transports (and direct callers) get identical behavior.
	minArgs := 0
	for _, p := range m.params {
		if !p.optional {
			minArgs++
		}
	}
	if len(args) < minArgs {
		return Nil(), tooFewArgsError(name, m.params, len(args))
	}
	// PHP fills missing optional parameters with their documented defaults;
	// several Go handlers index args directly, so pad here as well.
	if len(args) < len(m.params) {
		padded := make([]Value, len(m.params))
		copy(padded, args)
		for i := len(args); i < len(m.params); i++ {
			padded[i] = m.params[i].def
		}
		args = padded
	}
	return m.fn(ctx, args)
}

// apiEnabled mirrors Api::ensureApiIsEnabled(): the API is disabled when the
// master switch is off or remoteuser is still the default "!!not set!!".
func (s *Server) apiEnabled() bool {
	return s.Config.Remote && phpcompatTrim(s.Config.RemoteUser) != "!!not set!!"
}

func phpcompatTrim(s string) string { return strings.Trim(s, " \t\n\r\v\f\x00") }

// isMember mirrors auth_isMember() using the request's REMOTE_USER plus the
// groups resolved by wiki.Auth.WhoAmI().
func (s *Server) isMember(ctx context.Context, memberlist string) bool {
	user, present := remoteUser(ctx)
	if !present {
		user = ""
	}
	var groups []string
	if s.Auth != nil {
		p := s.Auth.WhoAmI(ctx)
		groups = p.Groups
		if user == "" {
			user = p.User
		}
	}
	return authIsMember(memberlist, user, groups)
}

// authIsMember is a direct port of auth_isMember() in inc/auth.php for the
// default (case-insensitive, identity cleanUser/cleanGroup) backend.
func authIsMember(memberlist, user string, groups []string) bool {
	user = cleanUser(fmt.Sprint(user))
	cleaned := make([]string, 0, len(groups))
	for _, g := range groups {
		cleaned = append(cleaned, cleanGroup(fmt.Sprint(g)))
	}
	seen := make(map[string]bool)
	for _, member := range strings.Split(memberlist, ",") {
		member = phpTrimRule(member)
		if member == "" || seen[member] {
			continue
		}
		seen[member] = true
		if member == "@ALL" {
			return true
		}
		member = cleanUser(member)
		if strings.HasPrefix(member, "@") {
			g := cleanGroup(member[1:])
			for _, have := range cleaned {
				if have == g {
					return true
				}
			}
		} else if member == user && member != "" {
			return true
		}
	}
	return false
}

// methods is the full registry of the 61 PHP API methods. Method names,
// parameter order and defaults are taken from ApiCore::getMethods() and
// LegacyApiCore::getMethods() in the PHP reference.
var methods = map[string]method{}

// pluginMethods holds the methods contributed by DokuWiki's bundled remote
// plugins. PHP's Api::getMethods() merges them with the core registry; they
// are kept separate here so the core registry stays the PHP-defined 61
// methods that existing golden tests assert.
var pluginMethods = map[string]method{}

func register(name string, public bool, fn func(context.Context, []Value) (Value, error), params ...param) {
	methods[name] = method{fn: fn, params: params, public: public}
}

func registerPlugin(name string, fn func(context.Context, []Value) (Value, error), params ...param) {
	pluginMethods[name] = method{fn: fn, params: params, public: false}
}

func lookupMethod(name string) (method, bool) {
	if m, ok := methods[name]; ok {
		return m, true
	}
	m, ok := pluginMethods[name]
	return m, ok
}

func init() {
	// info
	register("core.getAPIVersion", true, func(ctx context.Context, _ []Value) (Value, error) {
		return sAPIVersion(ctx)
	})
	register("core.getWikiVersion", false, func(ctx context.Context, _ []Value) (Value, error) {
		return sFromConfig(ctx, func(c Config) Value { return String(c.Version) })
	})
	register("core.getWikiTitle", true, func(ctx context.Context, _ []Value) (Value, error) {
		return sFromConfig(ctx, func(c Config) Value { return String(c.Title) })
	})
	register("core.getWikiTime", false, func(context.Context, []Value) (Value, error) {
		return Int(currentUnix()), nil
	})

	// user
	register("core.login", true, sLogin, req("user"), req("pass"))
	register("core.logoff", false, sLogoff)
	register("core.whoAmI", false, sWhoAmI)
	register("core.aclCheck", false, sACLCheck, req("page"), opt("user", String("")), opt("groups", Array()))

	// pages
	register("core.listPages", false, sListPages, opt("namespace", String("")), opt("depth", Int(1)), opt("hash", Bool(false)))
	register("core.searchPages", false, sSearchPages, req("query"))
	register("core.getRecentPageChanges", false, sGetRecentPageChanges, opt("timestamp", Int(0)))
	register("core.getPage", false, sCoreGetPage, req("page"), opt("rev", Int(0)))
	register("core.getPageHTML", false, sCoreGetPageHTML, req("page"), opt("rev", Int(0)))
	register("core.getPageInfo", false, sGetPageInfo, req("page"), opt("rev", Int(0)), opt("author", Bool(false)), opt("hash", Bool(false)))
	register("core.getPageHistory", false, sGetPageHistory, req("page"), opt("first", Int(0)))
	register("core.getPageLinks", false, sGetPageLinks, req("page"))
	register("core.getPageBackLinks", false, sGetPageBackLinks, req("page"))
	register("core.lockPages", false, sLockPages, req("pages"))
	register("core.unlockPages", false, sUnlockPages, req("pages"))
	register("core.savePage", false, sSavePage, req("page"), req("text"), opt("summary", String("")), opt("isminor", Bool(false)))
	register("core.appendPage", false, sAppendPage, req("page"), req("text"), opt("summary", String("")), opt("isminor", Bool(false)))

	// media
	register("core.listMedia", false, sListMedia, opt("namespace", String("")), opt("pattern", String("")), opt("depth", Int(1)), opt("hash", Bool(false)))
	register("core.getRecentMediaChanges", false, sGetRecentMediaChanges, opt("timestamp", Int(0)))
	register("core.getMedia", false, sGetMedia, req("media"), opt("rev", Int(0)))
	register("core.getMediaInfo", false, sGetMediaInfo, req("media"), opt("rev", Int(0)), opt("author", Bool(false)), opt("hash", Bool(false)))
	register("core.getMediaUsage", false, sGetMediaUsage, req("media"))
	register("core.getMediaHistory", false, sGetMediaHistory, req("media"), opt("first", Int(0)))
	register("core.saveMedia", false, sSaveMedia, req("media"), req("base64"), opt("overwrite", Bool(false)))
	register("core.deleteMedia", false, sDeleteMedia, req("media"))

	// legacy
	register("dokuwiki.getVersion", false, func(ctx context.Context, _ []Value) (Value, error) {
		return sFromConfig(ctx, func(c Config) Value { return String(c.Version) })
	})
	register("dokuwiki.login", true, sLogin, req("user"), req("pass"))
	register("dokuwiki.logoff", false, sLogoff)
	register("dokuwiki.getPagelist", false, sGetPagelist, req("ns"), opt("opts", Struct()))
	register("dokuwiki.search", false, sLegacySearch, req("query"))
	register("dokuwiki.getTime", false, func(context.Context, []Value) (Value, error) {
		return Int(currentUnix()), nil
	})
	register("dokuwiki.setLocks", false, sSetLocks, req("set"))
	register("dokuwiki.getTitle", true, func(ctx context.Context, _ []Value) (Value, error) {
		return sFromConfig(ctx, func(c Config) Value { return String(c.Title) })
	})
	register("dokuwiki.appendPage", false, sLegacyAppendPage, req("id"), req("text"), opt("params", Struct()))
	register("dokuwiki.createUser", false, sCreateUser, req("userStruct"))
	register("dokuwiki.deleteUsers", false, sDeleteUsers, req("usernames"))

	register("wiki.getPage", false, sLegacyGetPage, req("id"))
	register("wiki.getPageVersion", false, sLegacyGetPageVersion, req("id"), opt("rev", String("")))
	register("wiki.getPageHTML", false, sLegacyGetPageHTML, req("id"))
	register("wiki.getPageHTMLVersion", false, sLegacyGetPageHTMLVersion, req("id"), opt("rev", String("")))
	register("wiki.getAllPages", false, sGetAllPages)
	register("wiki.getAttachments", false, sGetAttachments, req("ns"), opt("options", Struct()))
	register("wiki.getBackLinks", false, sGetPageBackLinks, req("id"))
	register("wiki.getPageInfo", false, sLegacyGetPageInfo, req("id"))
	register("wiki.getPageInfoVersion", false, sLegacyGetPageInfoVersion, req("id"), opt("rev", String("")))
	register("wiki.getPageVersions", false, sLegacyGetPageVersions, req("id"), opt("first", Int(0)))
	register("wiki.putPage", false, sPutPage, req("id"), req("text"), opt("params", Struct()))
	register("wiki.listLinks", false, sListLinks, req("id"))
	register("wiki.getRecentChanges", false, sLegacyGetRecentChanges, req("timestamp"))
	register("wiki.getRecentMediaChanges", false, sLegacyGetRecentMediaChanges, req("timestamp"))
	register("wiki.aclCheck", false, sLegacyACLCheck, req("id"), opt("user", Nil()), opt("groups", Nil()))
	register("wiki.putAttachment", false, sPutAttachment, req("id"), req("file"), opt("params", Struct()))
	register("wiki.deleteAttachment", false, sDeleteAttachment, req("id"))
	register("wiki.getAttachment", false, sGetAttachment, req("id"))
	register("wiki.getAttachmentInfo", false, sGetAttachmentInfo, req("id"))
	register("dokuwiki.getXMLRPCAPIVersion", true, func(ctx context.Context, _ []Value) (Value, error) {
		return sAPIVersion(ctx)
	})
	register("wiki.getRPCVersionSupported", true, func(context.Context, []Value) (Value, error) {
		return Int(2), nil
	})
}

// requestKey carries per-request user context from the HTTP handler. PHP reads
// REMOTE_USER from $_SERVER and groups from $USERINFO['grps'].
type requestKey struct{}

type requestInfo struct {
	remoteUser string
	present    bool
}

func withRequest(ctx context.Context, remoteUser string, present bool) context.Context {
	return context.WithValue(ctx, requestKey{}, requestInfo{remoteUser: remoteUser, present: present})
}

func remoteUser(ctx context.Context) (string, bool) {
	if info, ok := ctx.Value(requestKey{}).(requestInfo); ok {
		return info.remoteUser, info.present
	}
	return "", false
}

// serverKey lets the package-level method registry use per-server state.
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
