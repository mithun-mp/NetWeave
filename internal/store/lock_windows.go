//go:build windows

package store

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"

	"netweave.local/netweave/internal/domain"
)

func tryLockExclusive(f *os.File) error {
	var ol windows.Overlapped
	err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&ol,
	)
	if err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return domain.NewErrorWithRetry(domain.ErrResourceExhausted, "DB_LOCKED", "database is exclusively owned by another process", false, err)
		}
		return domain.NewError(domain.ErrDatabase, "DB_LOCK_FAILED", "failed acquiring Windows exclusive database lock", err)
	}
	return nil
}

func unlockExclusive(f *os.File) error {
	var ol windows.Overlapped
	err := windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &ol)
	if err != nil {
		return domain.NewError(domain.ErrDatabase, "DB_UNLOCK_FAILED", "failed releasing Windows database lock", err)
	}
	return nil
}
