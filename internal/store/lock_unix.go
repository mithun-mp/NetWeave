//go:build unix

package store

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"

	"netweave.local/netweave/internal/domain"
)

func tryLockExclusive(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return domain.NewErrorWithRetry(domain.ErrResourceExhausted, "DB_LOCKED", "database is exclusively owned by another process", false, err)
		}
		return domain.NewError(domain.ErrDatabase, "DB_LOCK_FAILED", "failed acquiring Unix exclusive database lock", err)
	}
	return nil
}

func unlockExclusive(f *os.File) error {
	if err := unix.Flock(int(f.Fd()), unix.LOCK_UN); err != nil {
		return domain.NewError(domain.ErrDatabase, "DB_UNLOCK_FAILED", "failed releasing Unix database lock", err)
	}
	return nil
}
