package store

import (
	"context"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"netweave.local/netweave/internal/domain"
)

// translateError maps SQLite numeric result codes and context errors into domain error categories.
// Raw DSNs and filesystem paths are never embedded in user-facing messages.
func translateError(code, msg string, err error) error {
	if err == nil {
		return nil
	}
	var existing *domain.ErrorInfo
	if errors.As(err, &existing) {
		return err
	}
	if errors.Is(err, context.Canceled) {
		return domain.NewError(domain.ErrCanceled, code, "database operation canceled", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return domain.NewError(domain.ErrTimeout, code, "database operation timed out", err)
	}

	var se *sqlite.Error
	if errors.As(err, &se) {
		extCode := se.Code()
		primary := extCode & 0xFF
		switch extCode {
		case sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY, sqlite3.SQLITE_CONSTRAINT_UNIQUE:
			return domain.NewErrorWithRetry(domain.ErrDatabase, "DB_DUPLICATE", fmt.Sprintf("%s: duplicate identifier", msg), false, err)
		case sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
			return domain.NewErrorWithRetry(domain.ErrDatabase, "DB_FOREIGN_KEY", fmt.Sprintf("%s: foreign key constraint violated", msg), false, err)
		}
		switch primary {
		case sqlite3.SQLITE_CONSTRAINT:
			return domain.NewErrorWithRetry(domain.ErrDatabase, "DB_CONSTRAINT", fmt.Sprintf("%s: constraint violated", msg), false, err)
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return domain.NewErrorWithRetry(domain.ErrDatabase, "DB_BUSY", fmt.Sprintf("%s: database busy or locked", msg), true, err)
		case sqlite3.SQLITE_FULL:
			return domain.NewError(domain.ErrStorageExhausted, "DB_DISK_FULL", fmt.Sprintf("%s: storage exhausted", msg), err)
		case sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_NOTADB:
			return domain.NewErrorWithRetry(domain.ErrDatabase, "DB_CORRUPT", fmt.Sprintf("%s: database file corrupt or invalid", msg), false, err)
		case sqlite3.SQLITE_READONLY, sqlite3.SQLITE_CANTOPEN:
			return domain.NewErrorWithRetry(domain.ErrDatabase, "DB_ACCESS", fmt.Sprintf("%s: database file inaccessible or read-only", msg), false, err)
		case sqlite3.SQLITE_IOERR:
			return domain.NewErrorWithRetry(domain.ErrDatabase, "DB_IO", fmt.Sprintf("%s: database I/O failure", msg), false, err)
		}
	}

	return domain.NewErrorWithRetry(domain.ErrDatabase, code, msg, false, err)
}

func errInvalid(code, msg string, cause error) error {
	return domain.NewError(domain.ErrInvalidConfig, code, msg, cause)
}

func errStoreClosed() error {
	return domain.NewError(domain.ErrCanceled, "STORE_CLOSED", "database store is closed", nil)
}
