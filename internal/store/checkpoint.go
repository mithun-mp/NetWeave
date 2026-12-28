package store

import (
	"context"
	"os"

	"netweave.local/netweave/internal/domain"
)

// CheckpointResult captures SQLite PRAGMA wal_checkpoint(PASSIVE) output.
type CheckpointResult struct {
	Busy               int
	LogFrames          int
	CheckpointedFrames int
}

// Incomplete reports whether frames remain uncheckpointed (e.g., due to active readers or busy lock).
func (r CheckpointResult) Incomplete() bool {
	return r.Busy != 0 || r.CheckpointedFrames < r.LogFrames
}

// CheckpointPassive executes a non-blocking PASSIVE WAL checkpoint via the serialized writer
// outside an explicit transaction. It never assumes TRUNCATE succeeds and never deletes -wal/-shm files.
func (s *Store) CheckpointPassive(ctx context.Context) (CheckpointResult, error) {
	if s.closed.Load() {
		return CheckpointResult{}, errStoreClosed()
	}
	var res CheckpointResult
	err := s.runDirect(ctx, func(execCtx context.Context) error {
		row := s.db.QueryRowContext(execCtx, `PRAGMA wal_checkpoint(PASSIVE);`)
		if scanErr := row.Scan(&res.Busy, &res.LogFrames, &res.CheckpointedFrames); scanErr != nil {
			return translateError("DB_CHECKPOINT", "PASSIVE WAL checkpoint failed", scanErr)
		}
		return nil
	})
	if err != nil {
		return CheckpointResult{}, err
	}
	return res, nil
}

// WALSizeBytes returns the current size of the -wal file in bytes (0 if absent).
func (s *Store) WALSizeBytes() (int64, error) {
	info, err := os.Stat(s.dbPath + "-wal")
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, domain.NewError(domain.ErrDatabase, "DB_WAL_STAT", "failed to inspect WAL file size", err)
	}
	return info.Size(), nil
}
