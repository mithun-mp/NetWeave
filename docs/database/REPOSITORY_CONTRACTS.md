# NetWeave Orchestration — Repository Contracts

**Document ID:** `NW-DB-REPO-01`<br>
**Phase:** 01.4 — Database Architecture<br>
**Owning Package:** `internal/store` (`MOD-20`) — Go snippets are illustrative design contracts (no `.go` files yet).

All repositories enforce **transaction-level atomic business invariants** instead of exposing generic raw SQL execution. Every method accepts `ctx context.Context`, honors cancellation/timeouts, uses parameterized queries exclusively, and returns typed `domain.ErrorCategory` errors.

```go
type ConfigRepo interface {
    LoadSettings(ctx context.Context) (map[string]json.RawMessage, domain.PolicyRevision, error)
    UpdatePolicyAtomic(ctx context.Context, nextRev domain.PolicyRevision, settings map[string]json.RawMessage, policies []domain.PolicyRecord) error
}

type NetworkRepo interface {
    UpsertHardware(ctx context.Context, hw domain.HardwareIdentityRecord) error
    UpsertProfile(ctx context.Context, p domain.NetworkProfileRecord) error
    ListProfiles(ctx context.Context) ([]domain.NetworkProfileRecord, error)
    EnqueueMetricsBatch(samples []domain.MetricRollup) bool // lossy: returns false when queue full
}

type PeerTrustRepo interface {
    LookupPeer(ctx context.Context, id domain.PeerID) (domain.PeerTrustRecord, error)
    EnrollPeer(ctx context.Context, rec domain.PeerTrustRecord) error
    RevokePeer(ctx context.Context, id domain.PeerID, revokedAt time.Time) error
}

type TransferRepo interface {
    CreateTransferWithSegments(ctx context.Context, t domain.TransferRecord, segs []domain.SegmentRecord) error
    MarkSegmentDurableComplete(ctx context.Context, cmd domain.CompleteSegmentCmd) (domain.SegmentAckResult, error) // atomic segment+transfer aggregate update
    TransitionTransferState(ctx context.Context, id domain.TransferID, role string, expectedVersion uint64, nextState domain.TransferState, errInfo *domain.ErrorInfo) error
    LoadIncomplete(ctx context.Context, role string) ([]domain.TransferRecord, []domain.SegmentRecord, error)
    ReconcileSegments(ctx context.Context, id domain.TransferID, role string, resetToPending []domain.SegmentID) error
}

type DiagnosticsRepo interface {
    AppendEvents(ctx context.Context, events []domain.DiagnosticEvent) bool // lossy bounded queue
    PruneHistory(ctx context.Context, policy domain.RetentionPolicy) (domain.PruneReport, error)
}
```

## Contract Rules
- **Ownership:** Callers own returned slices/structs; `internal/store` owns `*sql.DB` exclusively.
- **No nested connections:** A repo method must never acquire another DB connection while holding a transaction.
- **Retry:** Transient `SQLITE_BUSY` retries are bounded inside the serialized writer only; constraint/integrity errors (`ErrInvalidConfig`, `ErrPolicyRejected`) never auto-retry.
- **Idempotency:** `MarkSegmentDurableComplete` is idempotent on `(transfer_id, role, segment_index, expected_sha256)`; conflicting digest returns `ErrIntegrityFailure`.
