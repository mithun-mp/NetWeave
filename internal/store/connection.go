package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"

	"netweave.local/netweave/internal/domain"
)

// Role identifies the database schema role (DB-02). Desktop and receiver use separate DB files.
type Role string

const (
	RoleDesktop  Role = "desktop"
	RoleReceiver Role = "receiver"
)

// Valid reports whether r is "desktop" or "receiver".
func (r Role) Valid() bool {
	return r == RoleDesktop || r == RoleReceiver
}

const (
	minSQLiteMajor = 3
	minSQLiteMinor = 51
	minSQLitePatch = 3

	defaultBusyTimeoutMs      = 5000
	defaultCriticalQueueSize  = 64
	defaultTelemetryQueueSize = 128
)

// Options configures opening a NetWeave SQLite database.
// User-supplied arbitrary SQL, PRAGMA expressions, or DSN query parameters are forbidden.
type Options struct {
	Role               Role
	DBPath             string
	CreateIfMissing    bool
	BusyTimeoutMs      int
	CriticalQueueSize  int
	TelemetryQueueSize int
}

func (o *Options) normalize() error {
	if !o.Role.Valid() {
		return errInvalid("INVALID_DB_ROLE", "database role must be desktop or receiver", nil)
	}
	if strings.TrimSpace(o.DBPath) == "" {
		return errInvalid("EMPTY_DB_PATH", "database path must not be empty", nil)
	}
	if strings.ContainsRune(o.DBPath, '\x00') {
		return errInvalid("INVALID_DB_PATH", "database path contains NUL byte", nil)
	}
	if o.BusyTimeoutMs == 0 {
		o.BusyTimeoutMs = defaultBusyTimeoutMs
	}
	if o.BusyTimeoutMs < 100 || o.BusyTimeoutMs > 60000 {
		return errInvalid("INVALID_BUSY_TIMEOUT", "busy timeout must be in 100..60000 ms", nil)
	}
	if o.CriticalQueueSize == 0 {
		o.CriticalQueueSize = defaultCriticalQueueSize
	}
	if o.CriticalQueueSize < 1 || o.CriticalQueueSize > 4096 {
		return errInvalid("INVALID_QUEUE_SIZE", "critical queue size must be in 1..4096", nil)
	}
	if o.TelemetryQueueSize == 0 {
		o.TelemetryQueueSize = defaultTelemetryQueueSize
	}
	if o.TelemetryQueueSize < 1 || o.TelemetryQueueSize > 8192 {
		return errInvalid("INVALID_QUEUE_SIZE", "telemetry queue size must be in 1..8192", nil)
	}
	return nil
}

// buildFileURI constructs a driver-safe SQLite file: URI handling Windows drive letters,
// spaces, percent signs, #, and ? without accepting arbitrary user query parameters.
func buildFileURI(absPath string, busyTimeoutMs int, enableWAL bool) string {
	slashPath := filepath.ToSlash(absPath)
	// Ensure Windows drive letter paths start with a leading slash (file:///C:/dir/db).
	if len(slashPath) >= 2 && slashPath[1] == ':' {
		slashPath = "/" + slashPath
	} else if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}

	u := url.URL{
		Scheme: "file",
		Path:   slashPath,
	}
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMs))
	if enableWAL {
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "synchronous(FULL)")
	}
	q.Add("_txlock", "immediate")
	u.RawQuery = q.Encode()
	return u.String()
}

// ensurePrivateDir creates dir (0700 on Unix/Linux).
// Windows security note: os.MkdirAll/os.Chmod does NOT enforce user-only NTFS ACLs on Windows;
// Windows relies on inherited user-profile directory ACLs unless explicit ACL APIs are applied.
func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return domain.NewError(domain.ErrDatabase, "DB_DIR_CREATE", "failed to create database directory", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			return domain.NewError(domain.ErrDatabase, "DB_DIR_PERM", "failed to set private directory permissions", err)
		}
	}
	return nil
}

// hardenFilePermissions applies mode 0600 on Unix/Linux for db, -wal, and -shm files if present.
// On Windows this is a documented no-op because os.Chmod cannot set NTFS user-only ACLs.
func hardenFilePermissions(dbPath string) {
	if runtime.GOOS == "windows" {
		return
	}
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(p); err == nil {
			_ = os.Chmod(p, 0o600)
		}
	}
}

func parseSQLiteVersion(raw string) (major, minor, patch int, err error) {
	parts := strings.Split(strings.TrimSpace(raw), ".")
	if len(parts) < 3 {
		return 0, 0, 0, errInvalid("INVALID_SQLITE_VERSION", "malformed SQLite version string", nil)
	}
	major, err = strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, 0, errInvalid("INVALID_SQLITE_VERSION", "malformed SQLite major version", err)
	}
	minor, err = strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, 0, errInvalid("INVALID_SQLITE_VERSION", "malformed SQLite minor version", err)
	}
	patchStr := parts[2]
	// Strip optional suffix (e.g., alpha/rc) if ever encountered.
	for i := 0; i < len(patchStr); i++ {
		if patchStr[i] < '0' || patchStr[i] > '9' {
			patchStr = patchStr[:i]
			break
		}
	}
	patch, err = strconv.Atoi(patchStr)
	if err != nil {
		return 0, 0, 0, errInvalid("INVALID_SQLITE_VERSION", "malformed SQLite patch version", err)
	}
	return major, minor, patch, nil
}

// checkMinSQLiteVersion performs numeric component comparison enforcing SQLite >= 3.51.3
// (patched against the WAL-reset bug: https://www.sqlite.org/wal.html#the_wal_reset_bug).
func checkMinSQLiteVersion(raw string) error {
	maj, min, pat, err := parseSQLiteVersion(raw)
	if err != nil {
		return err
	}
	if maj < minSQLiteMajor ||
		(maj == minSQLiteMajor && min < minSQLiteMinor) ||
		(maj == minSQLiteMajor && min == minSQLiteMinor && pat < minSQLitePatch) {
		return domain.NewError(
			domain.ErrUnsupportedCapability,
			"UNPATCHED_SQLITE",
			fmt.Sprintf("embedded SQLite %s is below required minimum %d.%d.%d", raw, minSQLiteMajor, minSQLiteMinor, minSQLitePatch),
			nil,
		)
	}
	return nil
}

func queryEngineInfo(ctx context.Context, db *sql.DB) (version, sourceID string, err error) {
	if err := db.QueryRowContext(ctx, `SELECT sqlite_version(), sqlite_source_id()`).Scan(&version, &sourceID); err != nil {
		return "", "", translateError("DB_ENGINE_PROBE", "failed to probe SQLite version", err)
	}
	return version, sourceID, nil
}
