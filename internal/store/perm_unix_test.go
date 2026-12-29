//go:build unix

package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestUnixPrivatePermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private-data")
	dbPath := filepath.Join(dir, "netweave-desktop.db")

	s, err := Open(context.Background(), Options{
		Role:            RoleDesktop,
		DBPath:          dbPath,
		CreateIfMissing: true,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.InsertDiagEvent(context.Background(), DiagEventRow{
		Severity: "info", Component: "perm", EventCode: "OK", Message: "wal",
	}); err != nil {
		t.Fatalf("InsertDiagEvent: %v", err)
	}

	// Verify directory mode is strictly 0700 (no group/other access).
	dInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if mode := dInfo.Mode().Perm(); mode != 0o700 {
		t.Errorf("data dir mode = %o, want 0700", mode)
	}

	// Verify DB, lockfile, and present WAL/SHM files have no group/other permissions (0600).
	for _, p := range []string{dbPath, dbPath + ".lock", dbPath + "-wal", dbPath + "-shm"} {
		info, err := os.Stat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
		if mode := info.Mode().Perm(); mode&0o077 != 0 {
			t.Errorf("%s mode = %o exposes group/other bits", filepath.Base(p), mode)
		}
	}

	// Verify symlink lockfile rejection (LIFE-03).
	symDir := t.TempDir()
	realTarget := filepath.Join(symDir, "target")
	_ = os.WriteFile(realTarget, []byte("x"), 0o600)
	symDB := filepath.Join(symDir, "sym.db")
	if err := os.Symlink(realTarget, symDB+".lock"); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	if _, err := acquireFileLock(symDB); err == nil {
		t.Fatal("symlink lockfile must be rejected")
	}

	if err := s.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
