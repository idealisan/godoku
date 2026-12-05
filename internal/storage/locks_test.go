package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/idealisan/godoku/internal/wiki"
)

func TestIsLockedAndForceUnlock(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id := wiki.PageID("wiki:syntax")

	locked, err := s.IsLocked(ctx, id)
	if err != nil || locked {
		t.Fatalf("IsLocked before lock = %v, %v", locked, err)
	}

	unlock, err := s.Lock(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	locked, err = s.IsLocked(ctx, id)
	if err != nil || !locked {
		t.Fatalf("IsLocked after lock = %v, %v", locked, err)
	}

	// A different "request" can force-unlock without the UnlockFunc.
	if err := s.ForceUnlock(ctx, id); err != nil {
		t.Fatal(err)
	}
	locked, err = s.IsLocked(ctx, id)
	if err != nil || locked {
		t.Fatalf("IsLocked after ForceUnlock = %v, %v", locked, err)
	}
	// ForceUnlock is idempotent.
	if err := s.ForceUnlock(ctx, id); err != nil {
		t.Fatalf("second ForceUnlock: %v", err)
	}
	// Releasing through the original UnlockFunc is also idempotent.
	if err := unlock(); err != nil {
		t.Fatalf("unlock after ForceUnlock: %v", err)
	}
}

func TestIsLockedRemovesStaleLock(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id := wiki.PageID("stale:page")

	path, err := LockPathWithConfig(s.dataDir, PageID(id), s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old lock"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-20 * time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	// PHP's checklock() removes locks older than conf['locktime'] (15 min).
	locked, err := s.IsLocked(ctx, id)
	if err != nil || locked {
		t.Fatalf("IsLocked(stale) = %v, %v; want false", locked, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("stale lock file was not removed")
	}
}
