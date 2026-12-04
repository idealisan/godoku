package wiki

import "context"

// Store abstracts the on-disk DokuWiki data directory. Implementations must
// read and write the exact same file layout as the PHP original.
type Store interface {
	// ReadPage returns the raw wiki source for id.
	ReadPage(ctx context.Context, id PageID) (string, error)
	// WritePage stores raw wiki source for id.
	WritePage(ctx context.Context, id PageID, text string) error
	// PageExists reports whether the page exists.
	PageExists(ctx context.Context, id PageID) (bool, error)
	// ListPages returns all page ids under the given namespace ("": all).
	ListPages(ctx context.Context, namespace string) ([]PageID, error)
}
