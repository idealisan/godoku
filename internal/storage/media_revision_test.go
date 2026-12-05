package storage

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/idealisan/godoku/internal/wiki"
)

func TestMediaRevisionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id := "wiki:logo.png"

	if err := s.WriteMedia(ctx, id, []byte("first version"), wiki.PageEdit{Timestamp: 1700000000}); err != nil {
		t.Fatalf("WriteMedia: %v", err)
	}
	if err := s.WriteMedia(ctx, id, []byte("second version"), wiki.PageEdit{Timestamp: 1700000100}); err != nil {
		t.Fatalf("WriteMedia: %v", err)
	}

	// The first revision was archived at the old file's mtime.
	revs, err := mediaAtticRevisions(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 1 {
		t.Fatalf("media_attic revisions = %v, want one", revs)
	}
	rev := revs[0]

	data, err := s.ReadMedia(ctx, id, 0)
	if err != nil || string(data) != "second version" {
		t.Fatalf("current media = %q, %v", data, err)
	}
	data, err = s.ReadMedia(ctx, id, rev)
	if err != nil || string(data) != "first version" {
		t.Fatalf("media rev %d = %q, %v", rev, data, err)
	}

	info, err := s.MediaInfo(ctx, id, rev)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Exists || info.ModTime != rev || info.Mime != "image/png" || !info.IsImage {
		t.Fatalf("MediaInfo(rev) = %+v", info)
	}
	if _, err := s.ReadMedia(ctx, id, 12345); !IsNotFound(err) {
		t.Fatalf("ReadMedia(missing rev) error = %v, want not found", err)
	}

	// Verify on-disk layout matches mediaFN(): <ns>/<name>.<rev>.<ext>.
	path, err := s.mediaPathAtRev(wiki.PageID(id), rev)
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(dir, "media_attic", "wiki", "logo."+itoa(rev)+".png")
	if path != wantPath {
		t.Errorf("attic path = %q, want %q", path, wantPath)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("attic file missing: %v", err)
	}
}

// mediaAtticRevisions lists revision numbers in data/media_attic for id.
func mediaAtticRevisions(dir, id string) ([]int64, error) {
	base := filepath.Join(dir, "media_attic", "wiki", "logo.")
	matches, err := filepath.Glob(base + "*.png")
	if err != nil {
		return nil, err
	}
	var revs []int64
	for _, m := range matches {
		name := strings.TrimSuffix(filepath.Base(m), ".png")
		name = strings.TrimPrefix(name, "logo.")
		rev, err := strconv.ParseInt(name, 10, 64)
		if err != nil {
			continue
		}
		revs = append(revs, rev)
	}
	return revs, nil
}

func TestDeleteMedia(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id := "wiki:doc.pdf"

	if err := s.WriteMedia(ctx, id, []byte("pdf bytes"), wiki.PageEdit{Timestamp: 1700000000}); err != nil {
		t.Fatal(err)
	}
	// Add media meta files that PHP removes on delete.
	metaBase, err := s.mediaMetaPath(wiki.PageID(id))
	if err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".meta", ".changes"} {
		if err := os.MkdirAll(filepath.Dir(metaBase), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(metaBase+ext, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.DeleteMedia(ctx, id, wiki.PageEdit{Timestamp: 1700000200, User: "editor"}); err != nil {
		t.Fatalf("DeleteMedia: %v", err)
	}
	if _, err := s.ReadMedia(ctx, id, 0); !IsNotFound(err) {
		t.Errorf("media still readable after delete: %v", err)
	}
	if _, err := os.Stat(metaBase + ".meta"); !os.IsNotExist(err) {
		t.Error("media meta .meta still present after delete")
	}
	// PHP keeps the per-media changelog on delete so the deletion is visible
	// in the file's revision history.
	if data, err := os.ReadFile(metaBase + ".changes"); err != nil {
		t.Errorf("per-media changelog missing after delete: %v", err)
	} else if !strings.Contains(string(data), "\tD\t"+id+"\teditor\t") {
		t.Errorf("per-media changelog = %q", data)
	}
	// Changelog records the deletion in the global media changelog.
	changes, err := os.ReadFile(filepath.Join(dir, "meta", "_media.changes"))
	if err != nil {
		t.Fatal(err)
	}
	line := string(changes)
	if !strings.Contains(line, "\tD\t"+id+"\teditor\t") {
		t.Errorf("media changelog = %q", line)
	}
	// The deleted file was archived before unlinking.
	revs, err := mediaAtticRevisionsFor(dir, "wiki", "doc", "pdf")
	if err != nil || len(revs) != 1 {
		t.Fatalf("attic revisions = %v, %v", revs, err)
	}
	data, err := s.ReadMedia(ctx, id, revs[0])
	if err != nil || string(data) != "pdf bytes" {
		t.Errorf("archived media = %q, %v", data, err)
	}
}

func mediaAtticRevisionsFor(dir, ns, name, ext string) ([]int64, error) {
	pattern := filepath.Join(dir, "media_attic", ns, name+".*."+ext)
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var revs []int64
	for _, m := range matches {
		base := strings.TrimSuffix(filepath.Base(m), "."+ext)
		base = strings.TrimPrefix(base, name+".")
		rev, err := strconv.ParseInt(base, 10, 64)
		if err == nil {
			revs = append(revs, rev)
		}
	}
	return revs, nil
}
