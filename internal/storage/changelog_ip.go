package storage

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// ChangelogIP returns the author of the most recent changelog entry for id.
// DokuWiki's template shows this author in the docInfo line when the .meta
// file has no user/creator (the common case for pages created by external
// edits). The web handler looks for this optional method on wiki.Store.
func (s *Store) ChangelogIP(id string) string {
	path, err := changelogPath(s.dataDir, id)
	if err != nil {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	last := ""
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) >= 2 && fields[1] != "" {
			last = fields[1]
		}
	}
	return last
}

func changelogPath(dataDir, id string) (string, error) {
	rel, err := PagePath(id, IDConfig{})
	if err != nil {
		return "", err
	}
	// PagePath returns "<ns>/<page>.txt"; the changelog lives in meta/ with
	// a ".changes" suffix.
	rel = strings.TrimSuffix(rel, ".txt") + ".changes"
	return filepath.Join(dataDir, "meta", filepath.FromSlash(rel)), nil
}
