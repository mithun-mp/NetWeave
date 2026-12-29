//go:build !windows && !unix

package store

import (
	"os"

	"netweave.local/netweave/internal/domain"
)

func tryLockExclusive(*os.File) error {
	return domain.NewError(domain.ErrUnsupportedCapability, "DB_LOCK_UNSUPPORTED", "exclusive database file locking is unsupported on this platform", nil)
}

func unlockExclusive(*os.File) error {
	return nil
}
