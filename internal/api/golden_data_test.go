package api

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// goldenMtimes maps fixture-relative paths to the mtimes used when the PHP
// golden values were captured. Git does not preserve mtimes, so they are
// restored explicitly to keep revision/mtime results deterministic.
var goldenMtimes = loadGoldenMtimes()

func loadGoldenMtimes() map[string]int64 {
	_, thisFile, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(thisFile), "testdata", "goldendata_mtimes.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]int64
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return m
}

// phpGoldenVersion extracts the PHP getVersion() value from a golden case
// list so tests stay valid when the reference checkout advances.
func phpGoldenVersion(t *testing.T, cases []phpGoldenCase) string {
	t.Helper()
	for _, tc := range cases {
		if tc.Method == "core.getWikiVersion" && tc.OK {
			var v string
			if err := json.Unmarshal(tc.Value, &v); err == nil {
				return v
			}
		}
	}
	return strings.TrimSpace("")
}

// committedGoldenDir returns the testdata fixture data directory.
func committedGoldenDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "testdata", "goldendata")
}

// tempGoldenData copies the committed fixture into a fresh temp directory,
// preserving modification times, so mutating API tests cannot invalidate the
// golden values for subsequent tests.
func tempGoldenData(t *testing.T) string {
	t.Helper()
	src := committedGoldenDir(t)
	dst := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, info.Mode().Perm()); err != nil {
			return err
		}
		mt := info.ModTime()
		// Git does not preserve file mtimes. The committed golden values were
		// captured with specific fixture mtimes, so restore them from the
		// manifest to keep revision/mtime results deterministic on any checkout.
		if fixed, ok := goldenMtimes[filepath.ToSlash(rel)]; ok {
			mt = time.Unix(fixed, 0)
		}
		return os.Chtimes(target, mt, mt)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}
