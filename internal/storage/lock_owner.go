package storage

import (
	"context"
	"strings"
)

// LockOwner identifies who holds a page lock. inc/common.php writes an
// authenticated user's name verbatim, or "clientIP()\nSessionID()" for an
// anonymous visitor.
type LockOwner struct {
	User    string
	IP      string
	Session string
}

type lockOwnerKey struct{}

// WithLockOwner attaches lock ownership information to ctx. Callers with an
// authenticated principal or session should pass it here so the lock file is
// byte-compatible with PHP's lock() and ownership checks behave like
// checklock()/unlock().
func WithLockOwner(ctx context.Context, owner LockOwner) context.Context {
	return context.WithValue(ctx, lockOwnerKey{}, owner)
}

func lockOwnerFromContext(ctx context.Context) LockOwner {
	if ctx == nil {
		return LockOwner{}
	}
	if owner, ok := ctx.Value(lockOwnerKey{}).(LockOwner); ok {
		return owner
	}
	return LockOwner{}
}

// lockFileContent mirrors common.php's lock(): a user name, or IP and session.
func lockFileContent(owner LockOwner) string {
	if owner.User != "" {
		return owner.User
	}
	ip := owner.IP
	if ip == "" {
		ip = "127.0.0.1"
	}
	return ip + "\n" + owner.Session
}

// parseLockFile splits "ip\nsession" like checklock()'s sexplode(..., 2).
func parseLockFile(data []byte) (ip, session string) {
	s := string(data)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// ownsForCheck mirrors checklock(): a lock is "mine" when the stored name is
// my REMOTE_USER, or when I have a session and the stored session matches.
func (o LockOwner) ownsForCheck(ip, session string) bool {
	if o.User != "" && ip == o.User {
		return true
	}
	return o.Session != "" && session == o.Session
}

// ownsForUnlock mirrors unlock(): checklock requires a truthy session, while
// unlock() compares the (possibly empty) session id directly.
func (o LockOwner) ownsForUnlock(ip, session string) bool {
	if o.User != "" && ip == o.User {
		return true
	}
	return session == o.Session
}
