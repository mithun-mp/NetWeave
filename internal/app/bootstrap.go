package app

import (
	"path/filepath"
	"strings"

	"netweave.local/netweave/internal/domain"
)

// DatabaseRole identifies the independent executable database schema role (DB-02 / CFG-02).
type DatabaseRole string

const (
	RoleDesktop  DatabaseRole = "desktop"
	RoleReceiver DatabaseRole = "receiver"
)

// Valid reports whether r is "desktop" or "receiver".
func (r DatabaseRole) Valid() bool {
	return r == RoleDesktop || r == RoleReceiver
}

// DefaultDBFilename returns the default SQLite filename for role.
func (r DatabaseRole) DefaultDBFilename() string {
	if r == RoleReceiver {
		return "netweave-receiver.db"
	}
	return "netweave-desktop.db"
}

// BootstrapConfig holds minimal settings required to locate and open a database BEFORE
// persisted preferences are available (CFG-02). These fields live outside ConfigPatch so
// persisted preferences can never override database role, location, or creation policy.
type BootstrapConfig struct {
	Role            DatabaseRole
	AppDataDir      string
	DBPath          string
	CreateIfMissing bool
}

// Validate checks role validity and ensures a usable database location can be resolved.
func (b BootstrapConfig) Validate() error {
	if !b.Role.Valid() {
		return domain.NewError(domain.ErrInvalidConfig, "INVALID_DB_ROLE", "database role must be desktop or receiver", nil)
	}
	if strings.TrimSpace(b.DBPath) == "" && strings.TrimSpace(b.AppDataDir) == "" {
		return domain.NewError(domain.ErrInvalidConfig, "MISSING_DB_LOCATION", "either db path or app data dir must be configured", nil)
	}
	return nil
}

// ResolveDBPath returns the validated database path without performing filesystem mutations.
func (b BootstrapConfig) ResolveDBPath() (string, error) {
	if err := b.Validate(); err != nil {
		return "", err
	}
	if strings.TrimSpace(b.DBPath) != "" {
		return filepath.Clean(strings.TrimSpace(b.DBPath)), nil
	}
	return filepath.Join(filepath.Clean(strings.TrimSpace(b.AppDataDir)), b.Role.DefaultDBFilename()), nil
}

// LoadTwoStageConfig executes the deterministic CFG-02 two-stage configuration flow:
//  1. Validate BootstrapConfig (never overridden by persisted preferences).
//  2. Invoke loadPrefs (wired by the composition root) to read persisted preferences if present,
//     then merge defaults -> config file -> persisted prefs -> env -> CLI overrides and validate.
func LoadTwoStageConfig(
	bootstrap BootstrapConfig,
	filePath string,
	env map[string]string,
	cli *ConfigPatch,
	loadPrefs func(BootstrapConfig) (*ConfigPatch, error),
) (BootstrapConfig, Config, error) {
	if err := bootstrap.Validate(); err != nil {
		return BootstrapConfig{}, Config{}, err
	}
	var prefs *ConfigPatch
	if loadPrefs != nil {
		var err error
		prefs, err = loadPrefs(bootstrap)
		if err != nil {
			return BootstrapConfig{}, Config{}, err
		}
	}
	cfg, err := LoadConfig(LoadOptions{
		ConfigFilePath: filePath,
		PersistedPrefs: prefs,
		Env:            env,
		CLIOverrides:   cli,
	})
	if err != nil {
		return BootstrapConfig{}, Config{}, err
	}
	return bootstrap, cfg, nil
}
