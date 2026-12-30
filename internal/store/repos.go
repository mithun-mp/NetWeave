package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"netweave.local/netweave/internal/domain"
)

// --- 1. Configuration Preferences Repository (app_settings) ---

// allowedPrefKeys is the closed allowlist of non-secret persisted preferences permitted in app_settings (DBI-03).
// Bootstrap settings (role, db path), internal schema markers, trust paths, and credentials are strictly excluded.
var allowedPrefKeys = map[string]struct{}{
	"monitoring.passive_sample_interval_ms":     {},
	"monitoring.hot_plug_poll_interval_ms":      {},
	"probe.enabled":                             {},
	"probe.endpoints":                           {},
	"probe.interval_ms":                         {},
	"probe.timeout_ms":                          {},
	"probe.max_overlapping":                     {},
	"probe.loss_window_size":                    {},
	"health.healthy_threshold":                  {},
	"health.degraded_threshold":                 {},
	"health.rtt_max_ms":                         {},
	"health.jitter_max_ms":                      {},
	"health.loss_max_pct":                       {},
	"health.stale_after_seconds":                {},
	"network.allow_interfaces":                  {},
	"network.deny_interfaces":                   {},
	"network.priority_order":                    {},
	"network.strict_bind":                       {},
	"network.allow_fallback":                    {},
	"network.metered_interfaces":                {},
	"network.allow_bulk_on_metered":             {},
	"proxy.enabled":                             {},
	"proxy.interactive_port":                    {},
	"proxy.balanced_port":                       {},
	"proxy.bulk_port":                           {},
	"proxy.max_sessions":                        {},
	"proxy.interactive_headroom_pct":            {},
	"logging.level":                             {},
	"retention.metric_10s_hours":                {},
	"retention.metric_60s_days":                 {},
	"retention.metric_300s_days":                {},
	"retention.terminal_transfer_days":          {},
	"retention.max_diag_events":                 {},
	"retention.decision_ring_size":              {},
	"retention.wal_checkpoint_interval_seconds": {},
}

func validatePrefKey(key string) error {
	k := strings.ToLower(strings.TrimSpace(key))
	if _, ok := allowedPrefKeys[k]; !ok {
		return domain.NewError(domain.ErrPolicyRejected, "DISALLOWED_PREF_KEY", "preference key is not in the persisted allowlist", nil)
	}
	return nil
}

// rejectNestedSecretKeys inspects decoded JSON recursively so nested objects cannot smuggle
// secret/credential keys inside an allowlisted preference entry (DBI-03).
func rejectNestedSecretKeys(v any) error {
	switch x := v.(type) {
	case map[string]any:
		for k, sub := range x {
			lk := strings.ToLower(k)
			for _, bad := range []string{"password", "passwd", "secret", "token", "private_key", "privatekey", "credential", "authorization", "apikey", "api_key"} {
				if strings.Contains(lk, bad) {
					return domain.NewError(domain.ErrPolicyRejected, "FORBIDDEN_NESTED_PREF_KEY", "nested secret-like key rejected in preference JSON", nil)
				}
			}
			if err := rejectNestedSecretKeys(sub); err != nil {
				return err
			}
		}
	case []any:
		for _, elem := range x {
			if err := rejectNestedSecretKeys(elem); err != nil {
				return err
			}
		}
	}
	return nil
}

// LoadPreferences reads all non-bootstrap persisted preferences and the highest policy_revision.
func (s *Store) LoadPreferences(ctx context.Context) (map[string]json.RawMessage, int64, error) {
	prefs := make(map[string]json.RawMessage)
	var maxRev int64 = 1
	err := s.Read(ctx, func(rCtx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(rCtx, `SELECT setting_key, value_json, policy_revision FROM app_settings ORDER BY setting_key ASC`)
		if err != nil {
			return translateError("PREF_LOAD", "failed reading preferences", err)
		}
		defer rows.Close()
		for rows.Next() {
			var k, v string
			var rev int64
			if err := rows.Scan(&k, &v, &rev); err != nil {
				return translateError("PREF_SCAN", "failed scanning preference row", err)
			}
			if k == schemaRoleKey {
				continue
			}
			prefs[k] = json.RawMessage(v)
			if rev > maxRev {
				maxRev = rev
			}
		}
		return translateError("PREF_ITER", "failed iterating preferences", rows.Err())
	})
	if err != nil {
		return nil, 0, err
	}
	return prefs, maxRev, nil
}

// SavePreferences atomically validates and persists updates if current max policy_revision matches expectedRev.
// Preserves explicit false, 0, and "" JSON values without coercing them to defaults.
func (s *Store) SavePreferences(ctx context.Context, expectedRev int64, updates map[string]json.RawMessage) (int64, error) {
	if expectedRev < 1 {
		return 0, errInvalid("INVALID_POLICY_REV", "expectedRev must be >= 1", nil)
	}
	for k, v := range updates {
		if err := validatePrefKey(k); err != nil {
			return 0, err
		}
		if !json.Valid(v) {
			return 0, errInvalid("INVALID_PREF_JSON", "preference value must be valid JSON", nil)
		}
		var parsed any
		if err := json.Unmarshal(v, &parsed); err != nil {
			return 0, errInvalid("INVALID_PREF_JSON", "preference value failed JSON decoding", err)
		}
		if err := rejectNestedSecretKeys(parsed); err != nil {
			return 0, err
		}
	}
	var nextRev int64
	err := s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		var curRev int64
		if err := tx.tx.QueryRowContext(txCtx, `SELECT COALESCE(MAX(policy_revision), 1) FROM app_settings`).Scan(&curRev); err != nil {
			return translateError("PREF_REV_READ", "failed reading policy revision", err)
		}
		if curRev != expectedRev {
			return domain.NewError(domain.ErrPolicyRejected, "STALE_POLICY_REV",
				fmt.Sprintf("policy revision conflict: expected %d, actual %d", expectedRev, curRev), nil)
		}
		nextRev = curRev + 1
		nowUTC := time.Now().UTC().Format(time.RFC3339Nano)
		for k, v := range updates {
			if _, err := tx.tx.ExecContext(txCtx,
				`INSERT INTO app_settings (setting_key, value_json, policy_revision, updated_at_utc)
				 VALUES (?, ?, ?, ?)
				 ON CONFLICT(setting_key) DO UPDATE SET
				   value_json = excluded.value_json,
				   policy_revision = excluded.policy_revision,
				   updated_at_utc = excluded.updated_at_utc`,
				k, string(v), nextRev, nowUTC,
			); err != nil {
				return translateError("PREF_SAVE", "failed saving preference", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return nextRev, nil
}

// --- 2. Peer Trust Repository (peer_trust) ---

// PeerRecord stores public peer identity/authorization metadata (zero private keys/plaintext tokens).
type PeerRecord struct {
	PeerID           domain.PeerID
	DisplayName      string
	Role             string // "sender" | "receiver" | "both"
	AuthMethod       string // "mtls-pin" | "bearer-token-hash"
	CredentialRef    string
	MaxTransferBytes int64
	AllowedRootRel   *string
	EnrolledAtUTC    string
	RevokedAtUTC     *string
}

func (s *Store) UpsertPeer(ctx context.Context, p PeerRecord) error {
	if err := p.PeerID.Validate(); err != nil {
		return err
	}
	if p.EnrolledAtUTC == "" {
		p.EnrolledAtUTC = time.Now().UTC().Format(time.RFC3339Nano)
	}
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		_, err := tx.tx.ExecContext(txCtx,
			`INSERT INTO peer_trust (peer_id, display_name, role, auth_method, credential_ref, max_transfer_bytes, allowed_root_rel, enrolled_at_utc, revoked_at_utc)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(peer_id) DO UPDATE SET
			   display_name = excluded.display_name,
			   role = excluded.role,
			   auth_method = excluded.auth_method,
			   credential_ref = excluded.credential_ref,
			   max_transfer_bytes = excluded.max_transfer_bytes,
			   allowed_root_rel = excluded.allowed_root_rel`,
			string(p.PeerID), p.DisplayName, p.Role, p.AuthMethod, p.CredentialRef, p.MaxTransferBytes, p.AllowedRootRel, p.EnrolledAtUTC, p.RevokedAtUTC,
		)
		return translateError("PEER_UPSERT", "failed upserting peer trust record", err)
	})
}

func (s *Store) RevokePeer(ctx context.Context, peerID domain.PeerID, revokedAt time.Time) error {
	if err := peerID.Validate(); err != nil {
		return err
	}
	ts := revokedAt.UTC().Format(time.RFC3339Nano)
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		res, err := tx.tx.ExecContext(txCtx,
			`UPDATE peer_trust SET revoked_at_utc = COALESCE(revoked_at_utc, ?) WHERE peer_id = ?`,
			ts, string(peerID),
		)
		if err != nil {
			return translateError("PEER_REVOKE", "failed revoking peer", err)
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return errInvalid("PEER_NOT_FOUND", "peer not found for revocation", nil)
		}
		return nil
	})
}

func (s *Store) GetPeer(ctx context.Context, peerID domain.PeerID) (PeerRecord, error) {
	var p PeerRecord
	err := s.Read(ctx, func(rCtx context.Context, db *sql.DB) error {
		var id string
		err := db.QueryRowContext(rCtx,
			`SELECT peer_id, display_name, role, auth_method, credential_ref, max_transfer_bytes, allowed_root_rel, enrolled_at_utc, revoked_at_utc
			 FROM peer_trust WHERE peer_id = ?`, string(peerID)).Scan(
			&id, &p.DisplayName, &p.Role, &p.AuthMethod, &p.CredentialRef, &p.MaxTransferBytes, &p.AllowedRootRel, &p.EnrolledAtUTC, &p.RevokedAtUTC,
		)
		if err == sql.ErrNoRows {
			return errInvalid("PEER_NOT_FOUND", "peer not found", err)
		}
		if err != nil {
			return translateError("PEER_GET", "failed reading peer", err)
		}
		p.PeerID = domain.PeerID(id)
		return nil
	})
	return p, err
}

// --- 3. Desktop Hardware, Profile & Policy Repositories ---

type HardwareRecord struct {
	HWID         string
	HostKey      string
	MACHint      *string
	BusHint      *string
	AdapterClass string
	UserAlias    *string
	IsUncertain  bool
	NowUTC       string
}

type NetworkProfileRecord struct {
	ProfileID       string
	HWID            *string
	DisplayName     string
	NetworkGUIDHint *string
	IsMetered       bool
	IsTrusted       bool
}

type NetworkPolicyRecord struct {
	PolicyID           string
	PolicyRevision     int64
	ProfileID          *string
	HWID               *string
	Mode               string
	PriorityRank       int
	StrictBind         bool
	AllowFallback      bool
	AllowBulkOnMetered bool
}

func (s *Store) requireDesktopRole() error {
	if s.role != RoleDesktop {
		return errInvalid("DESKTOP_ONLY", "operation requires desktop database role", nil)
	}
	return nil
}

func (s *Store) UpsertHardware(ctx context.Context, hw HardwareRecord) error {
	if err := s.requireDesktopRole(); err != nil {
		return err
	}
	now := hw.NowUTC
	if now == "" {
		now = time.Now().UTC().Format(time.RFC3339Nano)
	}
	unc := 0
	if hw.IsUncertain {
		unc = 1
	}
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		_, err := tx.tx.ExecContext(txCtx,
			`INSERT INTO hardware_identities (hw_id, host_key, mac_hint, bus_hint, adapter_class, user_alias, is_uncertain, first_seen_utc, last_seen_utc)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(hw_id) DO UPDATE SET
			   mac_hint = excluded.mac_hint,
			   bus_hint = excluded.bus_hint,
			   adapter_class = excluded.adapter_class,
			   user_alias = excluded.user_alias,
			   is_uncertain = excluded.is_uncertain,
			   last_seen_utc = excluded.last_seen_utc,
			   retired_at_utc = NULL`,
			hw.HWID, hw.HostKey, hw.MACHint, hw.BusHint, hw.AdapterClass, hw.UserAlias, unc, now, now,
		)
		return translateError("HW_UPSERT", "failed upserting hardware identity", err)
	})
}

// RetireHardware soft-retires an adapter so associated profiles and policies remain intact (DB-03).
func (s *Store) RetireHardware(ctx context.Context, hwID string, retiredAt time.Time) error {
	if err := s.requireDesktopRole(); err != nil {
		return err
	}
	ts := retiredAt.UTC().Format(time.RFC3339Nano)
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		_, err := tx.tx.ExecContext(txCtx,
			`UPDATE hardware_identities SET retired_at_utc = COALESCE(retired_at_utc, ?), last_seen_utc = ? WHERE hw_id = ?`,
			ts, ts, hwID,
		)
		return translateError("HW_RETIRE", "failed retiring hardware identity", err)
	})
}

// ListHardware returns persisted hardware identity hints for conservative matching across restarts.
func (s *Store) ListHardware(ctx context.Context) ([]HardwareRecord, error) {
	if err := s.requireDesktopRole(); err != nil {
		return nil, err
	}
	var out []HardwareRecord
	err := s.Read(ctx, func(rCtx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(rCtx,
			`SELECT hw_id, host_key, mac_hint, bus_hint, adapter_class, user_alias, is_uncertain, last_seen_utc
			 FROM hardware_identities ORDER BY hw_id ASC`)
		if err != nil {
			return translateError("HW_LIST", "failed listing hardware identities", err)
		}
		defer rows.Close()
		for rows.Next() {
			var r HardwareRecord
			var unc int
			if err := rows.Scan(&r.HWID, &r.HostKey, &r.MACHint, &r.BusHint, &r.AdapterClass, &r.UserAlias, &unc, &r.NowUTC); err != nil {
				return translateError("HW_SCAN", "failed scanning hardware identity", err)
			}
			r.IsUncertain = unc == 1
			out = append(out, r)
		}
		return translateError("HW_ITER", "failed iterating hardware identities", rows.Err())
	})
	return out, err
}

func (s *Store) UpsertNetworkProfile(ctx context.Context, p NetworkProfileRecord) error {
	if err := s.requireDesktopRole(); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		_, err := tx.tx.ExecContext(txCtx,
			`INSERT INTO network_profiles (profile_id, hw_id, display_name, network_guid_hint, is_metered, is_trusted, created_at_utc, updated_at_utc)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(profile_id) DO UPDATE SET
			   hw_id = excluded.hw_id,
			   display_name = excluded.display_name,
			   network_guid_hint = excluded.network_guid_hint,
			   is_metered = excluded.is_metered,
			   is_trusted = excluded.is_trusted,
			   updated_at_utc = excluded.updated_at_utc`,
			p.ProfileID, p.HWID, p.DisplayName, p.NetworkGUIDHint, boolInt(p.IsMetered), boolInt(p.IsTrusted), now, now,
		)
		return translateError("PROFILE_UPSERT", "failed upserting network profile", err)
	})
}

func (s *Store) UpsertNetworkPolicy(ctx context.Context, pol NetworkPolicyRecord) error {
	if err := s.requireDesktopRole(); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		_, err := tx.tx.ExecContext(txCtx,
			`INSERT INTO network_policies (policy_id, policy_revision, profile_id, hw_id, mode, priority_rank, strict_bind, allow_fallback, allow_bulk_on_metered, updated_at_utc)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(policy_id) DO UPDATE SET
			   policy_revision = excluded.policy_revision,
			   profile_id = excluded.profile_id,
			   hw_id = excluded.hw_id,
			   mode = excluded.mode,
			   priority_rank = excluded.priority_rank,
			   strict_bind = excluded.strict_bind,
			   allow_fallback = excluded.allow_fallback,
			   allow_bulk_on_metered = excluded.allow_bulk_on_metered,
			   updated_at_utc = excluded.updated_at_utc`,
			pol.PolicyID, pol.PolicyRevision, pol.ProfileID, pol.HWID, pol.Mode, pol.PriorityRank,
			boolInt(pol.StrictBind), boolInt(pol.AllowFallback), boolInt(pol.AllowBulkOnMetered), now,
		)
		return translateError("POLICY_UPSERT", "failed upserting network policy", err)
	})
}

func (s *Store) ListNetworkPolicies(ctx context.Context) ([]NetworkPolicyRecord, error) {
	if err := s.requireDesktopRole(); err != nil {
		return nil, err
	}
	var out []NetworkPolicyRecord
	err := s.Read(ctx, func(rCtx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(rCtx,
			`SELECT policy_id, policy_revision, profile_id, hw_id, mode, priority_rank, strict_bind, allow_fallback, allow_bulk_on_metered
			 FROM network_policies ORDER BY priority_rank ASC, policy_id ASC`)
		if err != nil {
			return translateError("POLICY_LIST", "failed listing network policies", err)
		}
		defer rows.Close()
		for rows.Next() {
			var p NetworkPolicyRecord
			var sb, af, ab int
			if err := rows.Scan(&p.PolicyID, &p.PolicyRevision, &p.ProfileID, &p.HWID, &p.Mode, &p.PriorityRank, &sb, &af, &ab); err != nil {
				return translateError("POLICY_SCAN", "failed scanning network policy", err)
			}
			p.StrictBind = sb == 1
			p.AllowFallback = af == 1
			p.AllowBulkOnMetered = ab == 1
			out = append(out, p)
		}
		return translateError("POLICY_ITER", "failed iterating network policies", rows.Err())
	})
	return out, err
}

// --- 4. Transfer & Segment Recovery Repository ---

type TransferRecord struct {
	TransferID         domain.TransferID
	Role               string // "sender" | "receiver"
	PeerID             domain.PeerID
	FileName           string
	SourceOrTargetRel  string
	CollisionPolicy    string
	TotalSizeBytes     int64
	ReservedQuotaBytes int64
	SegmentSizeBytes   int64
	SegmentCount       int
	AckedSegmentCount  int
	AckedBytes         int64
	TotalSHA256        string
	State              domain.TransferState
	Version            int64
	DurableCompleteAt  *string
}

type SegmentRecord struct {
	SegmentIndex   int
	OffsetBytes    int64
	LengthBytes    int64
	ExpectedSHA256 string
	State          string
	LastAttemptID  int64
	RetryCount     int
}

type SegmentCompletionRecord struct {
	TransferID     domain.TransferID
	Role           string
	SegmentIndex   int
	AttemptID      int64
	ExpectedSHA256 string
	LengthBytes    int64
	TargetState    string // "durable_complete" or "acked" ONLY
}

const (
	maxTransferFileBytes int64 = 16 << 30 // 16 GiB (RESOURCE_ALLOCATION.md)
	minTransferSegBytes  int64 = 64 << 10 // 64 KiB
	maxTransferSegBytes  int64 = 4 << 20  // 4 MiB
	maxTransferSegCount  int   = 65536
)

// CreateTransferWithPlan atomically validates contiguous non-overlapping segment coverage,
// MVP upper limits, and active (non-revoked) peer ownership before persisting in one transaction.
// Note: SQLite rows track transfer metadata only — they do NOT prove external file durability or publication.
func (s *Store) CreateTransferWithPlan(ctx context.Context, txRec TransferRecord, segs []SegmentRecord) error {
	if err := txRec.TransferID.Validate(); err != nil {
		return err
	}
	if err := txRec.PeerID.Validate(); err != nil {
		return err
	}
	if txRec.Role != "sender" && txRec.Role != "receiver" {
		return errInvalid("INVALID_TRANSFER_ROLE", "transfer role must be sender or receiver", nil)
	}
	if txRec.TotalSizeBytes < 0 || txRec.TotalSizeBytes > maxTransferFileBytes {
		return errInvalid("INVALID_TRANSFER_BOUNDS", "total file size must be in 0..16 GiB", nil)
	}
	if txRec.SegmentSizeBytes < minTransferSegBytes || txRec.SegmentSizeBytes > maxTransferSegBytes {
		return errInvalid("INVALID_TRANSFER_BOUNDS", "segment size must be in 64 KiB..4 MiB", nil)
	}
	if txRec.SegmentCount < 0 || txRec.SegmentCount > maxTransferSegCount {
		return errInvalid("INVALID_TRANSFER_BOUNDS", "segment count must be in 0..65536", nil)
	}
	if err := domain.ValidateSHA256Hex(txRec.TotalSHA256); err != nil {
		return err
	}
	if txRec.TotalSizeBytes == 0 && len(segs) != 0 {
		return errInvalid("INVALID_EMPTY_PLAN", "zero-length file must have 0 segments", nil)
	}
	if len(segs) != txRec.SegmentCount {
		return errInvalid("SEGMENT_COUNT_MISMATCH", "segment slice length must equal segment_count", nil)
	}

	// Verify contiguous, non-overlapping coverage of [0, TotalSizeBytes) with int64 overflow safety.
	var covered int64
	for i, seg := range segs {
		if seg.SegmentIndex != i {
			return errInvalid("SEGMENT_INDEX_GAP", "segment indexes must be contiguous starting at 0", nil)
		}
		if seg.OffsetBytes != covered || seg.LengthBytes <= 0 || seg.OffsetBytes > math.MaxInt64-seg.LengthBytes {
			return errInvalid("SEGMENT_BOUNDS_INVALID", "segment offsets must be contiguous without overlap or overflow", nil)
		}
		if err := domain.ValidateSHA256Hex(seg.ExpectedSHA256); err != nil {
			return err
		}
		covered += seg.LengthBytes
	}
	if covered != txRec.TotalSizeBytes {
		return errInvalid("INCOMPLETE_SEGMENT_PLAN", "segment plan does not cover exact total file size", nil)
	}

	nowUTC := time.Now().UTC().Format(time.RFC3339Nano)
	state := txRec.State
	if state == "" {
		state = domain.TransferStatePending
	}
	policy := txRec.CollisionPolicy
	if policy == "" {
		policy = "fail"
	}

	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		// Reject revoked peer ownership explicitly (DBI-04). Unknown peer triggers FK check below.
		var revoked *string
		if qErr := tx.tx.QueryRowContext(txCtx, `SELECT revoked_at_utc FROM peer_trust WHERE peer_id = ?`, string(txRec.PeerID)).Scan(&revoked); qErr == nil && revoked != nil {
			return domain.NewError(domain.ErrAuthFailure, "PEER_REVOKED", "cannot create transfer for revoked peer", nil)
		}
		if _, err := tx.tx.ExecContext(txCtx,
			`INSERT INTO transfers (
			   transfer_id, role, peer_id, file_name, source_or_target_rel, collision_policy,
			   total_size_bytes, reserved_quota_bytes, segment_size_bytes, segment_count,
			   acked_segment_count, acked_bytes, total_sha256, state, version, created_at_utc, updated_at_utc
			 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, 1, ?, ?)`,
			string(txRec.TransferID), txRec.Role, string(txRec.PeerID), txRec.FileName, txRec.SourceOrTargetRel,
			policy, txRec.TotalSizeBytes, txRec.ReservedQuotaBytes, txRec.SegmentSizeBytes, txRec.SegmentCount,
			txRec.TotalSHA256, string(state), nowUTC, nowUTC,
		); err != nil {
			return translateError("TX_CREATE", "failed creating transfer record", err)
		}

		for _, seg := range segs {
			if _, err := tx.tx.ExecContext(txCtx,
				`INSERT INTO transfer_segments (transfer_id, role, segment_index, offset_bytes, length_bytes, expected_sha256, state, last_attempt_id, retry_count)
				 VALUES (?, ?, ?, ?, ?, ?, 'pending', 0, 0)`,
				string(txRec.TransferID), txRec.Role, seg.SegmentIndex, seg.OffsetBytes, seg.LengthBytes, seg.ExpectedSHA256,
			); err != nil {
				return translateError("SEG_CREATE", "failed inserting segment descriptor", err)
			}
		}
		return nil
	})
}

func (s *Store) GetTransfer(ctx context.Context, txID domain.TransferID, role string) (TransferRecord, error) {
	var rec TransferRecord
	err := s.Read(ctx, func(rCtx context.Context, db *sql.DB) error {
		var id, peer, st string
		err := db.QueryRowContext(rCtx,
			`SELECT transfer_id, role, peer_id, file_name, source_or_target_rel, collision_policy,
			        total_size_bytes, reserved_quota_bytes, segment_size_bytes, segment_count,
			        acked_segment_count, acked_bytes, total_sha256, state, version, durable_complete_at
			 FROM transfers WHERE transfer_id = ? AND role = ?`, string(txID), role).Scan(
			&id, &rec.Role, &peer, &rec.FileName, &rec.SourceOrTargetRel, &rec.CollisionPolicy,
			&rec.TotalSizeBytes, &rec.ReservedQuotaBytes, &rec.SegmentSizeBytes, &rec.SegmentCount,
			&rec.AckedSegmentCount, &rec.AckedBytes, &rec.TotalSHA256, &st, &rec.Version, &rec.DurableCompleteAt,
		)
		if err == sql.ErrNoRows {
			return errInvalid("TRANSFER_NOT_FOUND", "transfer not found", err)
		}
		if err != nil {
			return translateError("TX_GET", "failed reading transfer", err)
		}
		rec.TransferID = domain.TransferID(id)
		rec.PeerID = domain.PeerID(peer)
		rec.State = domain.TransferState(st)
		return nil
	})
	return rec, err
}

func (s *Store) ListSegments(ctx context.Context, txID domain.TransferID, role string) ([]SegmentRecord, error) {
	var out []SegmentRecord
	err := s.Read(ctx, func(rCtx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(rCtx,
			`SELECT segment_index, offset_bytes, length_bytes, expected_sha256, state, last_attempt_id, retry_count
			 FROM transfer_segments WHERE transfer_id = ? AND role = ? ORDER BY segment_index ASC`,
			string(txID), role,
		)
		if err != nil {
			return translateError("SEG_LIST", "failed listing segments", err)
		}
		defer rows.Close()
		for rows.Next() {
			var seg SegmentRecord
			if err := rows.Scan(&seg.SegmentIndex, &seg.OffsetBytes, &seg.LengthBytes, &seg.ExpectedSHA256, &seg.State, &seg.LastAttemptID, &seg.RetryCount); err != nil {
				return translateError("SEG_SCAN", "failed scanning segment row", err)
			}
			out = append(out, seg)
		}
		return translateError("SEG_ITER", "failed iterating segments", rows.Err())
	})
	return out, err
}

// RecordSegmentCompletion atomically marks a segment durable_complete/acked (after the owning
// service has verified SHA-256 and synced file bytes!) and increments transfer progress ONLY once.
// Duplicate matching completions return (true, nil); conflicting digest/length fails with ErrIntegrityFailure.
func (s *Store) RecordSegmentCompletion(ctx context.Context, req SegmentCompletionRecord) (duplicate bool, err error) {
	if req.TargetState != "durable_complete" && req.TargetState != "acked" {
		return false, domain.NewError(domain.ErrIntegrityFailure, "PREMATURE_DB_ACK", "segment completion state must be durable_complete or acked", nil)
	}
	if err := domain.ValidateSHA256Hex(req.ExpectedSHA256); err != nil {
		return false, err
	}
	nowUTC := time.Now().UTC().Format(time.RFC3339Nano)
	err = s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		var txState string
		if scanErr := tx.tx.QueryRowContext(txCtx,
			`SELECT state FROM transfers WHERE transfer_id = ? AND role = ?`,
			string(req.TransferID), req.Role,
		).Scan(&txState); scanErr != nil {
			if scanErr == sql.ErrNoRows {
				return errInvalid("TRANSFER_NOT_FOUND", "transfer not found", scanErr)
			}
			return translateError("TX_STATE_READ", "failed reading transfer state", scanErr)
		}
		if txState == string(domain.TransferStateCancelled) || txState == string(domain.TransferStateCompleted) || txState == string(domain.TransferStateFailed) {
			return domain.NewError(domain.ErrPolicyRejected, "TX_TERMINAL", "cannot record segment completion on terminal transfer", nil)
		}

		var curState, curSHA string
		var curLen int64
		if scanErr := tx.tx.QueryRowContext(txCtx,
			`SELECT state, expected_sha256, length_bytes FROM transfer_segments
			 WHERE transfer_id = ? AND role = ? AND segment_index = ?`,
			string(req.TransferID), req.Role, req.SegmentIndex,
		).Scan(&curState, &curSHA, &curLen); scanErr != nil {
			if scanErr == sql.ErrNoRows {
				return errInvalid("SEGMENT_NOT_FOUND", "segment not found", scanErr)
			}
			return translateError("SEG_READ", "failed reading segment state", scanErr)
		}

		if curSHA != req.ExpectedSHA256 || curLen != req.LengthBytes {
			return domain.NewErrorWithRetry(domain.ErrIntegrityFailure, "SEGMENT_CONFLICT", "conflicting segment integrity metadata", false, nil)
		}

		// Duplicate or late valid completion: idempotent no-op, zero double-counting (MC-04).
		if curState == "durable_complete" || curState == "acked" {
			duplicate = true
			if curState == "durable_complete" && req.TargetState == "acked" {
				_, upErr := tx.tx.ExecContext(txCtx,
					`UPDATE transfer_segments SET state = 'acked', acked_at_utc = ?
					 WHERE transfer_id = ? AND role = ? AND segment_index = ?`,
					nowUTC, string(req.TransferID), req.Role, req.SegmentIndex,
				)
				return translateError("SEG_ACK_MARK", "failed promoting segment to acked", upErr)
			}
			return nil
		}

		if _, upErr := tx.tx.ExecContext(txCtx,
			`UPDATE transfer_segments
			 SET state = ?, last_attempt_id = CASE WHEN ? > last_attempt_id THEN ? ELSE last_attempt_id END,
			     verified_at_utc = COALESCE(verified_at_utc, ?),
			     persisted_at_utc = COALESCE(persisted_at_utc, ?),
			     acked_at_utc = CASE WHEN ? = 'acked' THEN ? ELSE acked_at_utc END
			 WHERE transfer_id = ? AND role = ? AND segment_index = ?`,
			req.TargetState, req.AttemptID, req.AttemptID, nowUTC, nowUTC, req.TargetState, nowUTC,
			string(req.TransferID), req.Role, req.SegmentIndex,
		); upErr != nil {
			return translateError("SEG_COMPLETE", "failed updating segment completion", upErr)
		}

		if _, upErr := tx.tx.ExecContext(txCtx,
			`UPDATE transfers
			 SET acked_segment_count = acked_segment_count + 1,
			     acked_bytes = acked_bytes + ?,
			     version = version + 1,
			     updated_at_utc = ?
			 WHERE transfer_id = ? AND role = ?`,
			curLen, nowUTC, string(req.TransferID), req.Role,
		); upErr != nil {
			return translateError("TX_PROGRESS", "failed updating transfer progress", upErr)
		}
		return nil
	})
	return duplicate, err
}

// TransitionTransferState enforces domain.CanTransitionTransfer plus optimistic version locking.
func (s *Store) TransitionTransferState(ctx context.Context, txID domain.TransferID, role string, expectedVersion int64, from, to domain.TransferState, durableAt *time.Time) error {
	if !domain.CanTransitionTransfer(from, to) {
		return errInvalid("ILLEGAL_TX_TRANSITION", fmt.Sprintf("illegal transfer transition %s -> %s", from, to), nil)
	}
	nowUTC := time.Now().UTC().Format(time.RFC3339Nano)
	var durableStr *string
	if durableAt != nil {
		ts := durableAt.UTC().Format(time.RFC3339Nano)
		durableStr = &ts
	}
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		if to == domain.TransferStateCompleted {
			var segCnt, ackCnt int
			if err := tx.tx.QueryRowContext(txCtx,
				`SELECT segment_count, acked_segment_count FROM transfers WHERE transfer_id = ? AND role = ?`,
				string(txID), role,
			).Scan(&segCnt, &ackCnt); err != nil {
				return translateError("TX_VERIFY_CHECK", "failed verifying segment completion count", err)
			}
			if ackCnt != segCnt {
				return domain.NewErrorWithRetry(domain.ErrIntegrityFailure, "INCOMPLETE_TRANSFER", "cannot mark transfer COMPLETED with unacked segments", false, nil)
			}
		}
		res, err := tx.tx.ExecContext(txCtx,
			`UPDATE transfers
			 SET state = ?, version = version + 1, durable_complete_at = COALESCE(?, durable_complete_at), updated_at_utc = ?
			 WHERE transfer_id = ? AND role = ? AND state = ? AND version = ?`,
			string(to), durableStr, nowUTC, string(txID), role, string(from), expectedVersion,
		)
		if err != nil {
			return translateError("TX_STATE_UPDATE", "failed updating transfer state", err)
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return domain.NewError(domain.ErrPolicyRejected, "TX_VERSION_CONFLICT", "transfer state or version conflict", nil)
		}
		return nil
	})
}

func (s *Store) ListRecoverableTransfers(ctx context.Context, role string) ([]TransferRecord, error) {
	var out []TransferRecord
	err := s.Read(ctx, func(rCtx context.Context, db *sql.DB) error {
		rows, err := db.QueryContext(rCtx,
			`SELECT transfer_id, role, peer_id, file_name, source_or_target_rel, collision_policy,
			        total_size_bytes, reserved_quota_bytes, segment_size_bytes, segment_count,
			        acked_segment_count, acked_bytes, total_sha256, state, version, durable_complete_at
			 FROM transfers
			 WHERE role = ? AND state IN ('PENDING','ACTIVE','PAUSED','INTERRUPTED','VERIFYING')
			 ORDER BY updated_at_utc ASC`, role,
		)
		if err != nil {
			return translateError("TX_RECOVER_LIST", "failed listing recoverable transfers", err)
		}
		defer rows.Close()
		for rows.Next() {
			var r TransferRecord
			var id, peer, st string
			if err := rows.Scan(
				&id, &r.Role, &peer, &r.FileName, &r.SourceOrTargetRel, &r.CollisionPolicy,
				&r.TotalSizeBytes, &r.ReservedQuotaBytes, &r.SegmentSizeBytes, &r.SegmentCount,
				&r.AckedSegmentCount, &r.AckedBytes, &r.TotalSHA256, &st, &r.Version, &r.DurableCompleteAt,
			); err != nil {
				return translateError("TX_RECOVER_SCAN", "failed scanning recoverable transfer", err)
			}
			r.TransferID = domain.TransferID(id)
			r.PeerID = domain.PeerID(peer)
			r.State = domain.TransferState(st)
			out = append(out, r)
		}
		return translateError("TX_RECOVER_ITER", "failed iterating recoverable transfers", rows.Err())
	})
	return out, err
}

// --- 5. Metrics, Diagnostics & Bounded Retention ---

type MetricRow struct {
	HWID           string
	ProfileID      *string
	BucketStartUTC string
	WindowSeconds  int
	RxBytesSum     *int64
	TxBytesSum     *int64
	CounterCount   int
	RTTMsSum       *float64
	RTTMsMin       *float64
	RTTMsMax       *float64
	RTTCount       int
	ProbeOKCount   int
	ProbeFailCount int
}

type DiagEventRow struct {
	OccurredAtUTC string
	Severity      string
	Component     string
	EventCode     string
	Message       string
	TransferID    *string
	DetailsJSON   *string
}

type RetentionOptions struct {
	MetricCutoffUTC   string
	DiagCutoffUTC     string
	TransferCutoffUTC string
	BatchLimit        int
}

type RetentionStats struct {
	MetricsDeleted   int64
	DiagDeleted      int64
	TransfersDeleted int64
}

func (s *Store) InsertMetricBatch(ctx context.Context, rows []MetricRow) error {
	if err := s.requireDesktopRole(); err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		return insertMetricRowsTx(txCtx, tx, rows)
	})
}

// TrySubmitMetricBatch enqueues an additive (NON-IDEMPOTENT) metric batch onto the bounded
// lossy telemetry queue. Callers MUST NOT retry a batch after an uncertain commit outcome (PRB-05).
// Returns true on queue admission only (NOT proof of SQLite commit).
func (s *Store) TrySubmitMetricBatch(rows []MetricRow) bool {
	if s.role != RoleDesktop || len(rows) == 0 {
		return false
	}
	cp := make([]MetricRow, len(rows))
	copy(cp, rows)
	return s.TrySubmitTelemetry(func(txCtx context.Context, tx *Tx) error {
		return insertMetricRowsTx(txCtx, tx, cp)
	})
}

func insertMetricRowsTx(ctx context.Context, tx *Tx, rows []MetricRow) error {
	for _, m := range rows {
		if _, err := tx.tx.ExecContext(ctx,
			`INSERT INTO metric_samples (
			   hw_id, profile_id, bucket_start_utc, window_seconds,
			   rx_bytes_sum, tx_bytes_sum, counter_count,
			   rtt_ms_sum, rtt_ms_min, rtt_ms_max, rtt_count,
			   probe_ok_count, probe_fail_count
			 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(hw_id, bucket_start_utc, window_seconds) DO UPDATE SET
			   rx_bytes_sum = CASE WHEN metric_samples.rx_bytes_sum IS NULL AND excluded.rx_bytes_sum IS NULL THEN NULL ELSE COALESCE(metric_samples.rx_bytes_sum, 0) + COALESCE(excluded.rx_bytes_sum, 0) END,
			   tx_bytes_sum = CASE WHEN metric_samples.tx_bytes_sum IS NULL AND excluded.tx_bytes_sum IS NULL THEN NULL ELSE COALESCE(metric_samples.tx_bytes_sum, 0) + COALESCE(excluded.tx_bytes_sum, 0) END,
			   counter_count = metric_samples.counter_count + excluded.counter_count,
			   rtt_ms_sum = CASE WHEN metric_samples.rtt_ms_sum IS NULL AND excluded.rtt_ms_sum IS NULL THEN NULL ELSE COALESCE(metric_samples.rtt_ms_sum, 0.0) + COALESCE(excluded.rtt_ms_sum, 0.0) END,
			   rtt_ms_min = CASE
			     WHEN metric_samples.rtt_ms_min IS NULL THEN excluded.rtt_ms_min
			     WHEN excluded.rtt_ms_min IS NULL THEN metric_samples.rtt_ms_min
			     WHEN excluded.rtt_ms_min < metric_samples.rtt_ms_min THEN excluded.rtt_ms_min
			     ELSE metric_samples.rtt_ms_min
			   END,
			   rtt_ms_max = CASE
			     WHEN metric_samples.rtt_ms_max IS NULL THEN excluded.rtt_ms_max
			     WHEN excluded.rtt_ms_max IS NULL THEN metric_samples.rtt_ms_max
			     WHEN excluded.rtt_ms_max > metric_samples.rtt_ms_max THEN excluded.rtt_ms_max
			     ELSE metric_samples.rtt_ms_max
			   END,
			   rtt_count = metric_samples.rtt_count + excluded.rtt_count,
			   probe_ok_count = metric_samples.probe_ok_count + excluded.probe_ok_count,
			   probe_fail_count = metric_samples.probe_fail_count + excluded.probe_fail_count`,
			m.HWID, m.ProfileID, m.BucketStartUTC, m.WindowSeconds,
			m.RxBytesSum, m.TxBytesSum, m.CounterCount,
			m.RTTMsSum, m.RTTMsMin, m.RTTMsMax, m.RTTCount,
			m.ProbeOKCount, m.ProbeFailCount,
		); err != nil {
			return translateError("METRIC_INSERT", "failed inserting metric batch", err)
		}
	}
	return nil
}

func (s *Store) InsertDiagEvent(ctx context.Context, ev DiagEventRow) error {
	if ev.OccurredAtUTC == "" {
		ev.OccurredAtUTC = time.Now().UTC().Format(time.RFC3339Nano)
	}
	return s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		_, err := tx.tx.ExecContext(txCtx,
			`INSERT INTO diagnostic_events (occurred_at_utc, severity, component, event_code, message, transfer_id, details_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			ev.OccurredAtUTC, ev.Severity, ev.Component, ev.EventCode, ev.Message, ev.TransferID, ev.DetailsJSON,
		)
		return translateError("DIAG_INSERT", "failed inserting diagnostic event", err)
	})
}

// PruneRetention deletes bounded batches of expired metrics, diagnostic events, and ONLY
// terminal transfers (COMPLETED, FAILED, CANCELLED). Recoverable transfers are never deleted.
func (s *Store) PruneRetention(ctx context.Context, opts RetentionOptions) (RetentionStats, error) {
	limit := opts.BatchLimit
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	var stats RetentionStats
	err := s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		if s.role == RoleDesktop && opts.MetricCutoffUTC != "" {
			res, err := tx.tx.ExecContext(txCtx,
				`DELETE FROM metric_samples WHERE sample_id IN (
				   SELECT sample_id FROM metric_samples WHERE bucket_start_utc < ? ORDER BY bucket_start_utc ASC LIMIT ?
				 )`, opts.MetricCutoffUTC, limit)
			if err != nil {
				return translateError("PRUNE_METRICS", "failed pruning metric samples", err)
			}
			stats.MetricsDeleted, _ = res.RowsAffected()
		}
		if opts.DiagCutoffUTC != "" {
			res, err := tx.tx.ExecContext(txCtx,
				`DELETE FROM diagnostic_events WHERE event_id IN (
				   SELECT event_id FROM diagnostic_events WHERE occurred_at_utc < ? ORDER BY occurred_at_utc ASC LIMIT ?
				 )`, opts.DiagCutoffUTC, limit)
			if err != nil {
				return translateError("PRUNE_DIAG", "failed pruning diagnostic events", err)
			}
			stats.DiagDeleted, _ = res.RowsAffected()
		}
		if opts.TransferCutoffUTC != "" {
			res, err := tx.tx.ExecContext(txCtx,
				`DELETE FROM transfers WHERE rowid IN (
				   SELECT rowid FROM transfers
				   WHERE state IN ('COMPLETED','FAILED','CANCELLED') AND updated_at_utc < ?
				   ORDER BY updated_at_utc ASC LIMIT ?
				 )`, opts.TransferCutoffUTC, limit)
			if err != nil {
				return translateError("PRUNE_TRANSFERS", "failed pruning terminal transfers", err)
			}
			stats.TransfersDeleted, _ = res.RowsAffected()
		}
		return nil
	})
	return stats, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
