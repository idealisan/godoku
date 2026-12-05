// Package wiki defines the core domain types shared by the storage, parser,
// rendering and API layers.
package wiki

// PageID is a normalized DokuWiki page id, e.g. "wiki:syntax".
type PageID string

// Page is a wiki page as loaded from the file store.
type Page struct {
	ID       PageID
	Text     string
	Metadata Metadata
}

// Metadata mirrors the data/meta/<id>.meta file structure.
type Metadata struct {
	Title       string
	Date        int64
	Created     int64
	User        string
	Creator     string
	Summary     string
	LastChange  int64
	Revision    int64
	Description string
	Abstract    string
}

// PageInfo is the file-backed metadata DokuWiki exposes for a page. It is
// returned by Store.PageInfo in one snapshot to avoid TOCTOU races.
type PageInfo struct {
	ID         PageID
	Exists     bool
	ModTime    int64 // unix seconds (filemtime / changelog revision)
	Revision   int64 // latest changelog revision, 0 when unknown
	Size       int64 // bytes
	Permission int   // ACL level, 8 = full access when ACL disabled
	Locked     bool
}

// Revision describes one attic entry.
type Revision struct {
	Rev  int64
	Time int64
	User string
	IP   string
	Sum  string
	Size int64
	Type string // 'C' create, 'E' edit, 'D' delete, 'R' revert
	Text string // archived source for this revision (empty when unavailable)
}

// MediaInfo describes a media file.
type MediaInfo struct {
	ID      string
	Exists  bool
	ModTime int64
	Size    int64
	IsImage bool
	Mime    string
}

// Principal is the authenticated user context for ACL checks.
type Principal struct {
	User          string
	Name          string
	Mail          string
	Groups        []string
	Admin         bool
	Manager       bool
	Authenticated bool
}

// MediaRevision describes one media attic entry.
type MediaRevision struct {
	Rev  int64
	Time int64
	User string
	Sum  string
	Size int64
	Type string
}
