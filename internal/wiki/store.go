package wiki

import (
	"context"
	"net/http"
)

// Store abstracts the on-disk DokuWiki data directory. Implementations must
// read and write the exact same file layout as the PHP original, including
// meta, changelog, attic and lock files.
type Store interface {
	// ReadPage returns the raw wiki source for id, optionally at a revision
	// (rev == 0 means current).
	ReadPage(ctx context.Context, id PageID, rev int64) (string, error)
	// WritePage stores wiki source for id using the supplied edit metadata.
	// It must maintain .changes, .meta, attic and .indexed exactly like PHP.
	WritePage(ctx context.Context, id PageID, text string, edit PageEdit) error
	// DeletePage removes the page and records a delete revision.
	DeletePage(ctx context.Context, id PageID, edit PageEdit) error
	// PageExists reports whether the page exists.
	PageExists(ctx context.Context, id PageID, rev int64) (bool, error)
	// ListPages returns all page ids under the given namespace ("": all).
	ListPages(ctx context.Context, namespace string) ([]PageID, error)
	// PageInfo returns file-backed metadata in one snapshot.
	PageInfo(ctx context.Context, id PageID) (PageInfo, error)
	// ReadRevision / ListRevisions expose attic history.
	ReadRevision(ctx context.Context, id PageID, rev int64) (string, error)
	ListRevisions(ctx context.Context, id PageID) ([]Revision, error)
	// ReadMeta / WriteMeta expose the PHP-serialized .meta file.
	ReadMeta(ctx context.Context, id PageID) (Metadata, error)
	WriteMeta(ctx context.Context, id PageID, m Metadata, merge bool) error
	// Media operations.
	ReadMedia(ctx context.Context, id string, rev int64) ([]byte, error)
	WriteMedia(ctx context.Context, id string, data []byte, edit PageEdit) error
	DeleteMedia(ctx context.Context, id string, edit PageEdit) error
	ListMedia(ctx context.Context, namespace string) ([]string, error)
	MediaInfo(ctx context.Context, id string, rev int64) (MediaInfo, error)
	ListMediaRevisions(ctx context.Context, id string) ([]MediaRevision, error)
	// Lock / Unlock manage data/locks/<id>.lock. Unlock is idempotent.
	Lock(ctx context.Context, id PageID) (UnlockFunc, error)
	// IsLocked / ForceUnlock support cross-request lock management
	// (core.unlockPages can release locks acquired by other requests).
	IsLocked(ctx context.Context, id PageID) (bool, error)
	ForceUnlock(ctx context.Context, id PageID) error
	// Search performs DokuWiki fulltext search with snippets and hits.
	Search(ctx context.Context, query string) ([]SearchHit, error)
}

// SearchHit is one fulltext search result.
type SearchHit struct {
	ID      PageID
	Score   int
	Snippet string
	Title   string
}

// UnlockFunc releases a page lock.
type UnlockFunc func() error

// PageEdit carries the metadata PHP writes into changelog and meta files.
type PageEdit struct {
	User      string
	Summary   string
	Minor     bool
	IsCreate  bool
	IsDelete  bool
	IsRevert  bool
	Timestamp int64 // 0 = time.Now()
	Target    string
	CodeBlock int
}

// Auth resolves users/groups and checks ACLs, mirroring PHP auth_* functions.
type Auth interface {
	// CheckAccess returns the effective permission level.
	CheckAccess(ctx context.Context, id PageID, p Principal) int
	// IsMember mirrors auth_isMember (comma-separated rules, @groups, @ALL).
	IsMember(rule string, p Principal) bool
	// WhoAmI returns the current principal.
	WhoAmI(ctx context.Context) Principal
	// CreateUser / DeleteUsers / Login / Logoff mirror the PHP auth backend.
	CreateUser(ctx context.Context, user, password, name, email, group string) error
	DeleteUsers(ctx context.Context, users []string) ([]string, error)
	Login(ctx context.Context, user, password string) (bool, error)
	Logoff(ctx context.Context) error
	// IsAdmin / IsManager mirror auth_isAdmin/auth_isManager.
	IsAdmin(p Principal) bool
	IsManager(p Principal) bool
	// UserInfo returns full user data (name/mail/groups) for whoAmI.
	UserInfo(ctx context.Context, user string) (Principal, bool)
	// RestorePrincipalFromRequest reads and decrypts the DokuWiki auth cookie
	// from r, returning the authenticated principal (anonymous if none).
	RestorePrincipalFromRequest(r *http.Request) Principal
	// SessionID returns the current session id, creating one if needed.
	SessionID(ctx context.Context) string
}
