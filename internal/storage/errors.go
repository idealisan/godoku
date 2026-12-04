package storage

import "errors"

var (
	errEmptyDataDir = errors.New("storage: empty data directory")
	errEmptyID      = errors.New("storage: empty page id")
	errNotFound     = errors.New("storage: page not found")
)

// PathError describes a storage path or I/O failure.
type PathError struct {
	Op   string
	Path string
	Err  error
}

func (e *PathError) Error() string {
	if e.Path == "" {
		return "storage: " + e.Op + ": " + e.Err.Error()
	}
	return "storage: " + e.Op + " " + e.Path + ": " + e.Err.Error()
}

func (e *PathError) Unwrap() error { return e.Err }

// IsNotFound reports whether err indicates a missing page.
func IsNotFound(err error) bool {
	return errors.Is(err, errNotFound)
}

var errInvalidEncoding = errors.New("storage: invalid filename encoding")
