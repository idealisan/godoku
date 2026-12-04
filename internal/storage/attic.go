package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// AtticPath returns the path for a revision in data/attic/.
// PHP wikiFN($id, $rev): data/attic/<ns>/<page>.<rev>.txt[.gz|.bz2]
func AtticPath(dataDir string, id PageID, rev int64) (string, error) {
	return AtticPathWithConfig(dataDir, id, rev, IDConfig{})
}

func AtticPathWithConfig(dataDir string, id PageID, rev int64, cfg IDConfig) (string, error) {
	if dataDir == "" {
		return "", errEmptyDataDir
	}
	clean := CleanIDWithConfig(string(id), cfg)
	clean = strings.ReplaceAll(clean, ":", "/")
	rel, err := encodeFNSegment(clean, cfg.fnEncode())
	if err != nil {
		return "", err
	}
	base := dataDir
	if filepath.Base(filepath.Clean(base)) != "attic" {
		base = filepath.Join(base, "attic")
	}
	path := filepath.Join(base, filepath.FromSlash(rel)) + "." + strconv.FormatInt(rev, 10) + ".txt"
	// wikiFN() prefers whichever compressed file already exists.
	for _, ext := range []string{".gz", ".bz2"} {
		if _, err := os.Stat(path + ext); err == nil {
			return path + ext, nil
		}
	}
	// Default compression is gzip (conf/dokuwiki.php).
	return path + ".gz", nil
}

// LockPath returns the lock file path for id. PHP wikiLockFN() uses
// md5(cleanID($id)) . '.lock' in data/locks/.
func LockPath(dataDir string, id PageID) (string, error) {
	return LockPathWithConfig(dataDir, id, IDConfig{})
}

func LockPathWithConfig(dataDir string, id PageID, cfg IDConfig) (string, error) {
	if dataDir == "" {
		return "", errEmptyDataDir
	}
	clean := CleanIDWithConfig(string(id), cfg)
	base := dataDir
	if filepath.Base(filepath.Clean(base)) != "locks" {
		base = filepath.Join(base, "locks")
	}
	return filepath.Join(base, pageIDHash(clean)+".lock"), nil
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// WriteAttic stores text as an uncompressed attic revision with the
// revision's mtime. Kept for compatibility; Store writes gzip like PHP.
func WriteAttic(dataDir string, id PageID, rev int64, text string) error {
	path, err := AtticPathWithConfig(dataDir, id, rev, IDConfig{})
	if err != nil {
		return err
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, ".gz"), ".bz2")
	if err := atomicWrite(path, []byte(text), 0o644); err != nil {
		return err
	}
	t := time.Unix(rev, 0)
	return os.Chtimes(path, t, t)
}

// AcquireLock creates an exclusive lock file with O_EXCL, returning false
// when another process holds the lock. Call ReleaseLock to remove it.
func AcquireLock(dataDir string, id PageID) (path string, ok bool, err error) {
	path, err = LockPath(dataDir, id)
	if err != nil {
		return "", false, err
	}
	return AcquireLockAt(path)
}

func ReleaseLock(path string) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// AcquireLockWithConfig is AcquireLock with explicit ID configuration.
func AcquireLockWithConfig(dataDir string, id PageID, cfg IDConfig) (path string, ok bool, err error) {
	path, err = LockPath(dataDir, id)
	if err != nil {
		return "", false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return path, false, nil
		}
		return "", false, err
	}
	if err := f.Close(); err != nil {
		return path, false, err
	}
	_ = cfg
	return path, true, nil
}
