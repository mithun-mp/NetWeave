package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"netweave.local/netweave/internal/domain"
)

// Tx wraps *sql.Tx inside Store's controlled transaction boundary.
// External packages never receive raw *sql.DB handles.
type Tx struct {
	tx *sql.Tx
}

// Store is the single authoritative owner of a NetWeave SQLite database file (MOD-20).
// Desktop and receiver processes must always open separate database files.
// Opening acquires an OS-enforced exclusive advisory sidecar lock (<dbPath>.lock) held until
// writer draining and *sql.DB closure complete. Arbitrary third-party SQLite clients that bypass
// the sidecar lockfile are outside advisory lockfile enforcement.
type Store struct {
	db            *sql.DB
	lock          *FileLock
	role          Role
	dbPath        string
	engineVersion string
	sourceID      string
	schemaVersion int
	w             *writer

	closeMu      sync.Mutex
	dbClosed     bool
	lockReleased bool
	closed       atomic.Bool
}

// DiagnosticReport contains redacted runtime health metadata suitable for --check-db output.
type DiagnosticReport struct {
	Role               Role   `json:"role"`
	SQLiteVersion      string `json:"sqlite_version"`
	SourceID           string `json:"source_id"`
	SchemaVersion      int    `json:"schema_version"`
	TableCount         int    `json:"table_count"`
	JournalMode        string `json:"journal_mode"`
	Synchronous        int    `json:"synchronous"`
	ForeignKeys        int    `json:"foreign_keys"`
	BusyTimeoutMs      int    `json:"busy_timeout_ms"`
	IntegrityOK        bool   `json:"integrity_ok"`
	ForeignKeyOK       bool   `json:"foreign_key_ok"`
	WALSizeBytes       int64  `json:"wal_size_bytes"`
	DroppedTelemetry   uint64 `json:"dropped_telemetry"`
	PermissionsWarning string `json:"permissions_warning,omitempty"`
}

// Open validates options, probes the embedded SQLite engine version (>= 3.51.3) BEFORE
// enabling WAL operations, verifies PRAGMAs, applies role-scoped embedded migrations,
// and starts the bounded serialized write actor.
func Open(ctx context.Context, opts Options) (*Store, error) {
	if err := opts.normalize(); err != nil {
		return nil, err
	}
	absPath, err := filepath.Abs(opts.DBPath)
	if err != nil {
		return nil, errInvalid("INVALID_DB_PATH", "failed to resolve database path", err)
	}

	_, statErr := os.Stat(absPath)
	exists := statErr == nil
	if os.IsNotExist(statErr) && !opts.CreateIfMissing {
		return nil, domain.NewError(domain.ErrInvalidConfig, "DB_NOT_FOUND", "database file does not exist and CreateIfMissing is false", nil)
	}
	if !exists {
		if err := ensurePrivateDir(filepath.Dir(absPath)); err != nil {
			return nil, err
		}
	}

	// Acquire exclusive OS advisory lock BEFORE probing, migrating, or mutating the database.
	fl, err := acquireFileLock(absPath)
	if err != nil {
		return nil, err
	}
	releaseLock := true
	defer func() {
		if releaseLock {
			_ = fl.Release()
		}
	}()

	// Stage 1: Open WITHOUT WAL first to enforce the SQLite >= 3.51.3 WAL-reset bug gate!
	probeURI := buildFileURI(absPath, opts.BusyTimeoutMs, false)
	probeDB, err := sql.Open("sqlite", probeURI)
	if err != nil {
		return nil, translateError("DB_OPEN_PROBE", "failed opening SQLite probe connection", err)
	}
	probeDB.SetMaxOpenConns(1)
	probeDB.SetMaxIdleConns(1)

	ver, srcID, err := queryEngineInfo(ctx, probeDB)
	_ = probeDB.Close()
	if err != nil {
		return nil, err
	}
	if err := checkMinSQLiteVersion(ver); err != nil {
		return nil, err
	}

	// Stage 2: Open production single-owner connection with WAL + FULL + foreign_keys + _txlock=immediate.
	uri := buildFileURI(absPath, opts.BusyTimeoutMs, true)
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, translateError("DB_OPEN", "failed opening SQLite database", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, translateError("DB_PING", "failed connecting to SQLite database", err)
	}

	schemaVer, err := runMigrations(ctx, db, opts.Role)
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	hardenFilePermissions(absPath)

	releaseLock = false
	s := &Store{
		db:            db,
		lock:          fl,
		role:          opts.Role,
		dbPath:        absPath,
		engineVersion: ver,
		sourceID:      srcID,
		schemaVersion: schemaVer,
		w:             newWriter(opts.CriticalQueueSize, opts.TelemetryQueueSize),
	}
	return s, nil
}

// Role returns the store's validated schema role.
func (s *Store) Role() Role { return s.role }

// EngineVersion returns the runtime-probed embedded SQLite version string.
func (s *Store) EngineVersion() string { return s.engineVersion }

// SchemaVersion returns the applied migration version.
func (s *Store) SchemaVersion() int { return s.schemaVersion }

// DroppedTelemetry returns the count of lossy telemetry writes dropped under queue saturation.
func (s *Store) DroppedTelemetry() uint64 { return s.w.droppedTel.Load() }

// Close stops accepting new work, drains queued critical writes (bounded by ctx),
// attempts a best-effort PASSIVE WAL checkpoint, hardens permissions on Unix, closes *sql.DB,
// and ONLY THEN releases the exclusive database lockfile.
// Unlike a rigid sync.Once, if writer draining exceeds ctx, Close returns ErrTimeout WITHOUT
// closing *sql.DB or releasing the lockfile, allowing a subsequent Close(freshCtx) retry to finish
// cleanup safely once the blocked operation clears (LIFE-01).
func (s *Store) Close(ctx context.Context) error {
	s.closed.Store(true)

	s.closeMu.Lock()
	defer s.closeMu.Unlock()

	if s.dbClosed && s.lockReleased {
		return nil
	}

	if s.w != nil {
		if err := s.w.close(ctx); err != nil {
			return err
		}
	}

	var firstErr error
	if !s.dbClosed {
		if s.db != nil {
			var busy, logF, ckF int
			_ = s.db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(PASSIVE);`).Scan(&busy, &logF, &ckF)
			if err := s.db.Close(); err != nil {
				firstErr = translateError("DB_CLOSE", "failed closing SQLite database", err)
			}
		}
		s.dbClosed = true
		hardenFilePermissions(s.dbPath)
	}

	if !s.lockReleased {
		if s.lock != nil {
			if err := s.lock.Release(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		s.lockReleased = true
	}
	return firstErr
}

// ExecCritical runs fn inside one serialized immediate write transaction with commit/rollback control.
// Contract: fn MUST NOT invoke Store methods (ExecCritical/Read/CheckpointPassive/Close) recursively,
// as doing so deadlocks the single-owner writer actor.
func (s *Store) ExecCritical(ctx context.Context, fn func(context.Context, *Tx) error) error {
	if s.closed.Load() {
		return errStoreClosed()
	}
	return s.w.submitCritical(ctx, func(execCtx context.Context) error {
		return s.execInTx(execCtx, fn)
	})
}

// TrySubmitTelemetry queues a lossy batched telemetry transaction without blocking.
func (s *Store) TrySubmitTelemetry(fn func(context.Context, *Tx) error) bool {
	if s.closed.Load() {
		return false
	}
	return s.w.trySubmitTelemetry(func(execCtx context.Context) error {
		return s.execInTx(execCtx, fn)
	})
}

// runDirect executes a non-transactional serialized operation (e.g. PRAGMA wal_checkpoint) on the writer.
func (s *Store) runDirect(ctx context.Context, fn func(context.Context) error) error {
	if s.closed.Load() {
		return errStoreClosed()
	}
	return s.w.submitCritical(ctx, fn)
}

// Read executes fn serialized through the single-owner connection so zero nested connection
// deadlocks can occur while an active transaction holds the sole connection.
func (s *Store) Read(ctx context.Context, fn func(context.Context, *sql.DB) error) error {
	if s.closed.Load() {
		return errStoreClosed()
	}
	return s.w.submitCritical(ctx, func(execCtx context.Context) error {
		return fn(execCtx, s.db)
	})
}

func (s *Store) execInTx(ctx context.Context, fn func(context.Context, *Tx) error) error {
	sqlTx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return translateError("DB_TX_BEGIN", "failed beginning transaction", err)
	}
	wrap := &Tx{tx: sqlTx}
	if err := fn(ctx, wrap); err != nil {
		_ = sqlTx.Rollback()
		return translateError("DB_TX_OP", "transaction operation failed", err)
	}
	if err := sqlTx.Commit(); err != nil {
		return translateError("DB_TX_COMMIT", "failed committing transaction", err)
	}
	return nil
}

// HealthCheck inspects actual runtime PRAGMAs, table count, integrity_check, foreign_key_check,
// and WAL size, returning a redacted DiagnosticReport (no file paths or user data).
func (s *Store) HealthCheck(ctx context.Context) (DiagnosticReport, error) {
	rep := DiagnosticReport{
		Role:             s.role,
		SQLiteVersion:    s.engineVersion,
		SourceID:         s.sourceID,
		SchemaVersion:    s.schemaVersion,
		DroppedTelemetry: s.DroppedTelemetry(),
	}
	err := s.Read(ctx, func(rCtx context.Context, db *sql.DB) error {
		if err := db.QueryRowContext(rCtx, `PRAGMA journal_mode;`).Scan(&rep.JournalMode); err != nil {
			return translateError("DB_PRAGMA", "failed reading journal_mode", err)
		}
		rep.JournalMode = strings.ToLower(rep.JournalMode)
		if err := db.QueryRowContext(rCtx, `PRAGMA synchronous;`).Scan(&rep.Synchronous); err != nil {
			return translateError("DB_PRAGMA", "failed reading synchronous", err)
		}
		if err := db.QueryRowContext(rCtx, `PRAGMA foreign_keys;`).Scan(&rep.ForeignKeys); err != nil {
			return translateError("DB_PRAGMA", "failed reading foreign_keys", err)
		}
		if err := db.QueryRowContext(rCtx, `PRAGMA busy_timeout;`).Scan(&rep.BusyTimeoutMs); err != nil {
			return translateError("DB_PRAGMA", "failed reading busy_timeout", err)
		}
		cnt, err := countAppTables(rCtx, db)
		if err != nil {
			return err
		}
		rep.TableCount = cnt

		var integrity string
		if err := db.QueryRowContext(rCtx, `PRAGMA integrity_check;`).Scan(&integrity); err != nil {
			return translateError("DB_INTEGRITY", "integrity_check failed", err)
		}
		rep.IntegrityOK = strings.EqualFold(integrity, "ok")

		rows, err := db.QueryContext(rCtx, `PRAGMA foreign_key_check;`)
		if err != nil {
			return translateError("DB_FK_CHECK", "foreign_key_check failed", err)
		}
		defer rows.Close()
		rep.ForeignKeyOK = !rows.Next()
		if err := rows.Err(); err != nil {
			return translateError("DB_FK_CHECK", "foreign_key_check iteration failed", err)
		}
		return nil
	})
	if err != nil {
		return DiagnosticReport{}, err
	}
	if walBytes, wErr := s.WALSizeBytes(); wErr == nil {
		rep.WALSizeBytes = walBytes
	}
	return rep, nil
}
