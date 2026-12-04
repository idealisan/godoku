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
	Title    string
	Date     int64
	User     string
	Summary  string
	Revision int64
}
