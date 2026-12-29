package store

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"netweave.local/netweave/internal/domain"
)

// FileLock holds an OS-enforced exclusive non-blocking advisory lock on a dedicated
// sidecar lockfile (<dbPath>.lock) for the lifetime of an open Store.
//
// Invariants and limitations:
//   - The lockfile is NEVER unlinked or replaced on release, preventing open/unlink races.
//   - Process termination (including SIGKILL / TerminateProcess) releases OS advisory locks automatically.
//   - Parent directory symlinks and existing database symlinks are resolved via EvalSymlinks.
//   - On Windows, path casing is normalized to lowercase for consistent alias identification.
//   - Existing lockfiles that are symlinks are rejected (SYMLINK_LOCKFILE).
//   - Hard links to the same SQLite file, cross-mount aliases, and third-party tools that bypass
//     the sidecar lockfile are outside advisory lockfile enforcement (supported local FS only).
type FileLock struct {
	path     string
	file     *os.File
	once     sync.Once
	released atomic.Bool
}

// canonicalLockPath normalizes dbPath (relative/abs, dot segments, symlinks, Windows case) and appends ".lock".
func canonicalLockPath(dbPath string) (string, error) {
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return "", errInvalid("INVALID_DB_PATH", "failed resolving absolute database path", err)
	}
	abs = filepath.Clean(abs)
	// Resolve existing database symlink first, else resolve parent directory symlinks.
	if resolvedDB, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolvedDB
	} else {
		dir := filepath.Dir(abs)
		if resolvedDir, err := filepath.EvalSymlinks(dir); err == nil {
			abs = filepath.Join(resolvedDir, filepath.Base(abs))
		}
	}
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return abs + ".lock", nil
}

// acquireFileLock opens or creates the sidecar lockfile and acquires an exclusive non-blocking OS lock.
func acquireFileLock(dbPath string) (*FileLock, error) {
	lockPath, err := canonicalLockPath(dbPath)
	if err != nil {
		return nil, err
	}
	if err := ensurePrivateDir(filepath.Dir(lockPath)); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(lockPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, domain.NewError(domain.ErrPolicyRejected, "SYMLINK_LOCKFILE", "database lockfile must not be a symlink", nil)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, domain.NewError(domain.ErrDatabase, "DB_LOCK_OPEN", "failed opening database lockfile", err)
	}
	if err := tryLockExclusive(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	hardenFilePermissions(lockPath)
	return &FileLock{
		path: lockPath,
		file: f,
	}, nil
}

// Release idempotently unlocks and closes the lockfile handle WITHOUT deleting the lockfile.
func (l *FileLock) Release() error {
	if l == nil {
		return nil
	}
	var releaseErr error
	l.once.Do(func() {
		l.released.Store(true)
		if l.file != nil {
			uErr := unlockExclusive(l.file)
			cErr := l.file.Close()
			if uErr != nil {
				releaseErr = uErr
			} else if cErr != nil {
				releaseErr = cErr
			}
			l.file = nil
		}
	})
	return releaseErr
}
