package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"netweave.local/netweave/internal/domain"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

const (
	coreTableCount    = 6
	desktopTableCount = 10
	schemaRoleKey     = "schema.role"
)

type migrationDef struct {
	version int
	role    Role
	name    string
	file    string
	sqlRole string // 'core' or 'desktop' matching schema_migrations CHECK constraint
}

var coreMigrations = []migrationDef{
	{version: 1, role: RoleReceiver, name: "001_core", file: "migrations/001_core.sql", sqlRole: "core"},
}

var desktopMigrations = []migrationDef{
	{version: 1, role: RoleReceiver, name: "001_core", file: "migrations/001_core.sql", sqlRole: "core"},
	{version: 2, role: RoleDesktop, name: "001_desktop", file: "migrations/001_desktop.sql", sqlRole: "desktop"},
}

func migrationsForRole(role Role) []migrationDef {
	if role == RoleDesktop {
		return desktopMigrations
	}
	return coreMigrations
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func runMigrations(ctx context.Context, db *sql.DB, role Role) (int, error) {
	defs := migrationsForRole(role)
	maxKnown := defs[len(defs)-1].version

	// Ensure schema_migrations exists before reading applied history.
	hasMigTable, err := tableExists(ctx, db, "schema_migrations")
	if err != nil {
		return 0, err
	}

	applied := make(map[int]string) // version -> checksum_sha256
	if hasMigTable {
		if err := verifyExistingRole(ctx, db, role); err != nil {
			return 0, err
		}
		rows, err := db.QueryContext(ctx, `SELECT version, checksum_sha256 FROM schema_migrations ORDER BY version ASC`)
		if err != nil {
			return 0, translateError("DB_MIG_READ", "failed to read migration history", err)
		}
		defer rows.Close()
		for rows.Next() {
			var v int
			var csum string
			if err := rows.Scan(&v, &csum); err != nil {
				return 0, translateError("DB_MIG_SCAN", "failed to scan migration row", err)
			}
			if v > maxKnown {
				return 0, errInvalid("FUTURE_SCHEMA", fmt.Sprintf("database schema version %d exceeds supported version %d", v, maxKnown), nil)
			}
			applied[v] = csum
		}
		if err := rows.Err(); err != nil {
			return 0, translateError("DB_MIG_ITER", "failed iterating migration history", err)
		}
	}

	nowUTC := time.Now().UTC().Format(time.RFC3339Nano)
	for _, m := range defs {
		rawSQL, err := migrationFS.ReadFile(m.file)
		if err != nil {
			return 0, domain.NewError(domain.ErrInternal, "MIG_EMBED_READ", "failed reading embedded migration", err)
		}
		csum := sha256Hex(rawSQL)

		if prev, ok := applied[m.version]; ok {
			if prev != csum {
				return 0, errInvalid("CHECKSUM_MISMATCH", fmt.Sprintf("migration %d (%s) checksum mismatch", m.version, m.name), nil)
			}
			continue
		}

		// Execute entire migration script inside one immediate transaction (no naive ';' splitting!).
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return 0, translateError("DB_MIG_BEGIN", "failed starting migration transaction", err)
		}
		if _, err := tx.ExecContext(ctx, string(rawSQL)); err != nil {
			_ = tx.Rollback()
			return 0, translateError("DB_MIG_EXEC", fmt.Sprintf("failed executing migration %s", m.name), err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, role, name, checksum_sha256, applied_at_utc) VALUES (?, ?, ?, ?, ?)`,
			m.version, m.sqlRole, m.name, csum, nowUTC,
		); err != nil {
			_ = tx.Rollback()
			return 0, translateError("DB_MIG_RECORD", "failed recording migration version", err)
		}
		if m.version == 1 {
			roleJSON := fmt.Sprintf("%q", string(role))
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO app_settings (setting_key, value_json, policy_revision, updated_at_utc) VALUES (?, ?, 1, ?)
				 ON CONFLICT(setting_key) DO NOTHING`,
				schemaRoleKey, roleJSON, nowUTC,
			); err != nil {
				_ = tx.Rollback()
				return 0, translateError("DB_ROLE_WRITE", "failed recording database role marker", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return 0, translateError("DB_MIG_COMMIT", "failed committing migration transaction", err)
		}
	}

	// Post-migration verification: role marker + expected table count.
	if err := verifyExistingRole(ctx, db, role); err != nil {
		return 0, err
	}
	count, err := countAppTables(ctx, db)
	if err != nil {
		return 0, err
	}
	want := coreTableCount
	if role == RoleDesktop {
		want = desktopTableCount
	}
	if count != want {
		return 0, errInvalid("SCHEMA_TABLE_COUNT", fmt.Sprintf("expected %d tables for role %s, found %d", want, role, count), nil)
	}
	return maxKnown, nil
}

func verifyExistingRole(ctx context.Context, db *sql.DB, expected Role) error {
	hasSettings, err := tableExists(ctx, db, "app_settings")
	if err != nil || !hasSettings {
		return err
	}
	var raw string
	err = db.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE setting_key = ?`, schemaRoleKey).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return translateError("DB_ROLE_READ", "failed to read database role marker", err)
	}
	actual := strings.Trim(strings.TrimSpace(raw), `"`)
	if actual != string(expected) {
		return errInvalid("ROLE_MISMATCH", fmt.Sprintf("database role is %q, cannot open as %q", actual, expected), nil)
	}
	return nil
}

func tableExists(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var found int
	err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&found)
	if err != nil {
		return false, translateError("DB_META_READ", "failed checking table existence", err)
	}
	return found > 0, nil
}

func countAppTables(ctx context.Context, db *sql.DB) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&count)
	if err != nil {
		return 0, translateError("DB_META_COUNT", "failed counting application tables", err)
	}
	return count, nil
}
