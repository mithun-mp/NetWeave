package app

import (
	"time"

	"netweave.local/netweave/internal/domain"
)

// DBHealthInfo carries redacted database runtime health without paths or user content.
type DBHealthInfo struct {
	Role             DatabaseRole `json:"role"`
	SQLiteVersion    string       `json:"sqlite_version"`
	SchemaVersion    int          `json:"schema_version"`
	TableCount       int          `json:"table_count"`
	JournalMode      string       `json:"journal_mode"`
	Synchronous      int          `json:"synchronous"`
	ForeignKeys      int          `json:"foreign_keys"`
	IntegrityOK      bool         `json:"integrity_ok"`
	ForeignKeyOK     bool         `json:"foreign_key_ok"`
	WALSizeBytes     int64        `json:"wal_size_bytes"`
	DroppedTelemetry uint64       `json:"dropped_telemetry"`
}

// MaintenanceStatus summarizes the most recent bounded periodic maintenance run.
type MaintenanceStatus struct {
	Runs                   uint64    `json:"runs"`
	LastRunAt              time.Time `json:"last_run_at,omitempty"`
	LastCheckpointBusy     int       `json:"last_checkpoint_busy"`
	LastCheckpointRemain   int       `json:"last_checkpoint_remaining_frames"`
	LastCheckpointComplete bool      `json:"last_checkpoint_complete"`
	LastMetricsDeleted     int64     `json:"last_metrics_deleted"`
	LastDiagDeleted        int64     `json:"last_diag_deleted"`
	LastTransfersDeleted   int64     `json:"last_transfers_deleted"`
	LastErrorCode          string    `json:"last_error_code,omitempty"`
}

// HealthSnapshot is an immutable, redacted view of application lifecycle health (no paths/secrets).
// Unimplemented engines are explicitly marked "not_initialized", never healthy.
type HealthSnapshot struct {
	Role                  DatabaseRole             `json:"role"`
	Version               string                   `json:"version"`
	ProcessInstanceID     domain.ProcessInstanceID `json:"process_instance_id"`
	State                 domain.AppState          `json:"state"`
	StartupStatus         string                   `json:"startup_status"`
	PolicyRevision        domain.PolicyRevision    `json:"policy_revision"`
	PendingRestart        []string                 `json:"pending_restart,omitempty"`
	DB                    *DBHealthInfo            `json:"db,omitempty"`
	Maintenance           MaintenanceStatus        `json:"maintenance"`
	UnimplementedServices map[string]string        `json:"unimplemented_services"`
	LastError             *domain.ErrorInfo        `json:"last_error,omitempty"`
	UpdatedAt             time.Time                `json:"updated_at"`
}

// Clone returns a deep immutable copy of hs.
func (hs HealthSnapshot) Clone() HealthSnapshot {
	cp := hs
	cp.PendingRestart = cloneStrings(hs.PendingRestart)
	if hs.DB != nil {
		d := *hs.DB
		cp.DB = &d
	}
	if hs.UnimplementedServices != nil {
		m := make(map[string]string, len(hs.UnimplementedServices))
		for k, v := range hs.UnimplementedServices {
			m[k] = v
		}
		cp.UnimplementedServices = m
	}
	cp.LastError = hs.LastError.Clone()
	return cp
}

func defaultUnimplementedServices(role DatabaseRole) map[string]string {
	m := map[string]string{
		"transfer_engine": "not_initialized",
		"tls_listener":    "not_initialized",
	}
	if role == RoleDesktop {
		m["netintel"] = "not_initialized"
		m["orchestrator"] = "not_initialized"
		m["socks5_proxy"] = "not_initialized"
		m["desktop_ui"] = "not_initialized"
	}
	return m
}
