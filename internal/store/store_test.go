package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"netweave.local/netweave/internal/domain"
)

const testEmptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func strPtr(s string) *string { return &s }
func i64Ptr(v int64) *int64   { return &v }

func openTestStore(t *testing.T, role Role, name string) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	s, err := Open(context.Background(), Options{
		Role:            role,
		DBPath:          path,
		CreateIfMissing: true,
	})
	if err != nil {
		t.Fatalf("Open(%s, %q) failed: %v", role, name, err)
	}
	t.Cleanup(func() { _ = s.Close(context.Background()) })
	return s, path
}

func TestMigrationsMatchApprovedDocs(t *testing.T) {
	pairs := []struct {
		embedPath string
		docPath   string
	}{
		{"migrations/001_core.sql", filepath.Join("..", "..", "docs", "database", "schema", "schema_v001_core.sql")},
		{"migrations/001_desktop.sql", filepath.Join("..", "..", "docs", "database", "schema", "schema_v001_desktop.sql")},
	}
	for _, p := range pairs {
		got, err := migrationFS.ReadFile(p.embedPath)
		if err != nil {
			t.Fatalf("read embed %s: %v", p.embedPath, err)
		}
		want, err := os.ReadFile(p.docPath)
		if err != nil {
			t.Fatalf("read doc %s: %v", p.docPath, err)
		}
		norm := func(b []byte) string { return strings.ReplaceAll(string(b), "\r\n", "\n") }
		if norm(got) != norm(want) {
			t.Fatalf("embedded migration %s drifted from approved doc %s", p.embedPath, p.docPath)
		}
	}
}

func TestSQLiteVersionComparisonNumeric(t *testing.T) {
	for _, ok := range []string{"3.51.3", "3.51.10", "3.54.1", "4.0.0"} {
		if err := checkMinSQLiteVersion(ok); err != nil {
			t.Errorf("expected %s accepted, got %v", ok, err)
		}
	}
	for _, bad := range []string{"3.51.2", "3.50.6", "3.44.6", "3.9.9", "2.99.99", "invalid", "3.x.1", "3.51.x"} {
		if err := checkMinSQLiteVersion(bad); err == nil {
			t.Errorf("expected %s rejected", bad)
		}
	}
}

func TestOpenVerifyEngineRolesPathsAndGuards(t *testing.T) {
	// Invalid options.
	if _, err := Open(context.Background(), Options{Role: "bad", DBPath: "x.db"}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("invalid role should fail")
	}
	if _, err := Open(context.Background(), Options{Role: RoleDesktop, DBPath: ""}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("empty path should fail")
	}
	if _, err := Open(context.Background(), Options{Role: RoleDesktop, DBPath: filepath.Join(t.TempDir(), "missing.db"), CreateIfMissing: false}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("missing DB with CreateIfMissing=false should fail")
	}

	// Desktop DB with spaces & percent char in path (URI escaping check!).
	deskDir := filepath.Join(t.TempDir(), "dir with space %50")
	deskPath := filepath.Join(deskDir, "netweave desktop.db")
	desk, err := Open(context.Background(), Options{Role: RoleDesktop, DBPath: deskPath, CreateIfMissing: true})
	if err != nil {
		t.Fatalf("Open desktop with special chars failed: %v", err)
	}
	rep, err := desk.HealthCheck(context.Background())
	if err != nil {
		t.Fatalf("HealthCheck desktop failed: %v", err)
	}
	t.Logf("Embedded SQLite engine: version=%s source_id=%s tables=%d journal=%s sync=%d fk=%d",
		rep.SQLiteVersion, rep.SourceID, rep.TableCount, rep.JournalMode, rep.Synchronous, rep.ForeignKeys)
	if rep.TableCount != 10 || rep.JournalMode != "wal" || rep.Synchronous != 2 || rep.ForeignKeys != 1 || !rep.IntegrityOK || !rep.ForeignKeyOK {
		t.Fatalf("unexpected desktop health report: %+v", rep)
	}
	if err := checkMinSQLiteVersion(rep.SQLiteVersion); err != nil {
		t.Fatalf("embedded SQLite failed minimum gate: %v", err)
	}
	if err := desk.Close(context.Background()); err != nil {
		t.Fatalf("Close desktop failed: %v", err)
	}

	// Reopen desktop idempotently.
	desk2, err := Open(context.Background(), Options{Role: RoleDesktop, DBPath: deskPath, CreateIfMissing: false})
	if err != nil {
		t.Fatalf("reopen desktop failed: %v", err)
	}
	_ = desk2.Close(context.Background())

	// Opening desktop DB as receiver must fail safely!
	if _, err := Open(context.Background(), Options{Role: RoleReceiver, DBPath: deskPath, CreateIfMissing: false}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("opening desktop DB as receiver must fail with ErrInvalidConfig, got %v", err)
	}

	// Receiver DB has exactly 6 shared tables.
	recv, recvPath := openTestStore(t, RoleReceiver, "netweave-receiver.db")
	rRep, err := recv.HealthCheck(context.Background())
	if err != nil || rRep.TableCount != 6 || !rRep.IntegrityOK {
		t.Fatalf("unexpected receiver health report: %+v err=%v", rRep, err)
	}
	_ = recv.Close(context.Background())

	// Opening receiver DB as desktop must fail safely!
	if _, err := Open(context.Background(), Options{Role: RoleDesktop, DBPath: recvPath, CreateIfMissing: false}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("opening receiver DB as desktop must fail with ErrInvalidConfig, got %v", err)
	}
}

func TestFutureSchemaAndChecksumMismatch(t *testing.T) {
	s, path := openTestStore(t, RoleReceiver, "mig.db")
	// Tamper with checksum.
	if err := s.ExecCritical(context.Background(), func(ctx context.Context, tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx, `UPDATE schema_migrations SET checksum_sha256 = ? WHERE version = 1`, testEmptySHA256)
		return err
	}); err != nil {
		t.Fatalf("tamper checksum: %v", err)
	}
	_ = s.Close(context.Background())
	if _, err := Open(context.Background(), Options{Role: RoleReceiver, DBPath: path}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("checksum mismatch must fail, got %v", err)
	}

	// Future schema version.
	s2, path2 := openTestStore(t, RoleReceiver, "future.db")
	if err := s2.ExecCritical(context.Background(), func(ctx context.Context, tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, role, name, checksum_sha256, applied_at_utc) VALUES (99, 'core', 'future', ?, ?)`,
			testEmptySHA256, time.Now().UTC().Format(time.RFC3339Nano),
		)
		return err
	}); err != nil {
		t.Fatalf("insert future version: %v", err)
	}
	_ = s2.Close(context.Background())
	if _, err := Open(context.Background(), Options{Role: RoleReceiver, DBPath: path2}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("future schema must fail, got %v", err)
	}
}

func TestPreferencesPeerHardwarePolicyAndMetrics(t *testing.T) {
	s, _ := openTestStore(t, RoleDesktop, "repos.db")
	ctx := context.Background()

	// Preferences round-trip preserving explicit false, 0, "" (using allowlisted keys per DBI-03).
	prefs, rev, err := s.LoadPreferences(ctx)
	if err != nil || rev != 1 || len(prefs) != 0 {
		t.Fatalf("initial prefs = %v rev=%d err=%v", prefs, rev, err)
	}
	if _, err := s.SavePreferences(ctx, 1, map[string]json.RawMessage{"secret.key": json.RawMessage(`"bad"`)}); !errors.Is(err, domain.ErrPolicyRejected) {
		t.Fatalf("secret key must be rejected, got %v", err)
	}
	if _, err := s.SavePreferences(ctx, 1, map[string]json.RawMessage{"bootstrap.db_path": json.RawMessage(`"x"`)}); !errors.Is(err, domain.ErrPolicyRejected) {
		t.Fatalf("bootstrap key must be rejected, got %v", err)
	}
	if _, err := s.SavePreferences(ctx, 1, map[string]json.RawMessage{"unknown.custom_key": json.RawMessage(`1`)}); !errors.Is(err, domain.ErrPolicyRejected) {
		t.Fatalf("non-allowlisted key must be rejected, got %v", err)
	}
	if _, err := s.SavePreferences(ctx, 1, map[string]json.RawMessage{"probe.endpoints": json.RawMessage(`[{"api_token":"x"}]`)}); !errors.Is(err, domain.ErrPolicyRejected) {
		t.Fatalf("nested secret-like key must be rejected, got %v", err)
	}
	newRev, err := s.SavePreferences(ctx, 1, map[string]json.RawMessage{
		"proxy.enabled":          json.RawMessage(`false`),
		"proxy.max_sessions":     json.RawMessage(`0`),
		"network.priority_order": json.RawMessage(`""`),
	})
	if err != nil || newRev != 2 {
		t.Fatalf("SavePreferences failed: rev=%d err=%v", newRev, err)
	}
	// Stale revision rejected.
	if _, err := s.SavePreferences(ctx, 1, map[string]json.RawMessage{"proxy.max_sessions": json.RawMessage(`3`)}); !errors.Is(err, domain.ErrPolicyRejected) {
		t.Fatalf("stale policy_revision must fail, got %v", err)
	}
	prefs, rev, err = s.LoadPreferences(ctx)
	if err != nil || rev != 2 || string(prefs["proxy.enabled"]) != "false" || string(prefs["proxy.max_sessions"]) != "0" || string(prefs["network.priority_order"]) != `""` {
		t.Fatalf("loaded prefs mismatch: %+v rev=%d err=%v", prefs, rev, err)
	}

	// Peer trust upsert & revocation.
	peer := PeerRecord{
		PeerID:           "peer_0123456789abcdef",
		DisplayName:      "Laptop Peer",
		Role:             "both",
		AuthMethod:       "mtls-pin",
		CredentialRef:    "sha256:0123456789abcdef",
		MaxTransferBytes: 2 << 30,
	}
	if err := s.UpsertPeer(ctx, peer); err != nil {
		t.Fatalf("UpsertPeer failed: %v", err)
	}
	if err := s.RevokePeer(ctx, peer.PeerID, time.Now().UTC()); err != nil {
		t.Fatalf("RevokePeer failed: %v", err)
	}
	gotPeer, err := s.GetPeer(ctx, peer.PeerID)
	if err != nil || gotPeer.RevokedAtUTC == nil {
		t.Fatalf("expected revoked peer, got %+v err=%v", gotPeer, err)
	}

	// Hardware soft-retire preserves network_profiles & network_policies (DB-03).
	if err := s.UpsertHardware(ctx, HardwareRecord{HWID: "hw-1", HostKey: "hk-1", AdapterClass: "physical-wifi"}); err != nil {
		t.Fatalf("UpsertHardware: %v", err)
	}
	if err := s.UpsertNetworkProfile(ctx, NetworkProfileRecord{ProfileID: "prof-1", HWID: strPtr("hw-1"), DisplayName: "Home", IsMetered: true, IsTrusted: true}); err != nil {
		t.Fatalf("UpsertNetworkProfile: %v", err)
	}
	if err := s.UpsertNetworkPolicy(ctx, NetworkPolicyRecord{PolicyID: "pol-1", PolicyRevision: 1, ProfileID: strPtr("prof-1"), HWID: strPtr("hw-1"), Mode: "allow", PriorityRank: 10, StrictBind: true}); err != nil {
		t.Fatalf("UpsertNetworkPolicy: %v", err)
	}
	if err := s.RetireHardware(ctx, "hw-1", time.Now().UTC()); err != nil {
		t.Fatalf("RetireHardware: %v", err)
	}
	pols, err := s.ListNetworkPolicies(ctx)
	if err != nil || len(pols) != 1 || pols[0].PolicyID != "pol-1" {
		t.Fatalf("policy lost after hardware soft-retire: %+v err=%v", pols, err)
	}

	// Metric upsert preserves NULL as NULL.
	bucket := time.Now().UTC().Truncate(10 * time.Second).Format(time.RFC3339Nano)
	m := MetricRow{HWID: "hw-1", ProfileID: strPtr("prof-1"), BucketStartUTC: bucket, WindowSeconds: 10, RxBytesSum: nil, CounterCount: 1}
	if err := s.InsertMetricBatch(ctx, []MetricRow{m, m}); err != nil {
		t.Fatalf("InsertMetricBatch: %v", err)
	}
	if err := s.InsertDiagEvent(ctx, DiagEventRow{Severity: "info", Component: "store", EventCode: "TEST", Message: "ok"}); err != nil {
		t.Fatalf("InsertDiagEvent: %v", err)
	}

	// Receiver role rejects desktop-only ops.
	recv, _ := openTestStore(t, RoleReceiver, "recv-guard.db")
	if err := recv.UpsertHardware(ctx, HardwareRecord{HWID: "x", HostKey: "y", AdapterClass: "unknown"}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("receiver DB must reject UpsertHardware")
	}
}

func TestTransferRecoveryAndRetention(t *testing.T) {
	s, path := openTestStore(t, RoleReceiver, "transfer.db")
	ctx := context.Background()

	peerID := domain.PeerID("peer_abcdef0123456789")
	if err := s.UpsertPeer(ctx, PeerRecord{
		PeerID: peerID, DisplayName: "Sender", Role: "sender", AuthMethod: "mtls-pin", CredentialRef: "pin", MaxTransferBytes: 16 << 30,
	}); err != nil {
		t.Fatalf("UpsertPeer: %v", err)
	}

	// Zero-length transfer succeeds with 0 segments.
	if err := s.CreateTransferWithPlan(ctx, TransferRecord{
		TransferID: "tx_empty", Role: "receiver", PeerID: peerID, FileName: "empty.bin",
		SourceOrTargetRel: "empty.bin", TotalSizeBytes: 0, SegmentSizeBytes: 1 << 20, SegmentCount: 0, TotalSHA256: testEmptySHA256,
	}, nil); err != nil {
		t.Fatalf("zero-length transfer failed: %v", err)
	}

	// Invalid plans rejected.
	segSHA := testEmptySHA256
	if err := s.CreateTransferWithPlan(ctx, TransferRecord{
		TransferID: "tx_bad_overlap", Role: "receiver", PeerID: peerID, FileName: "a.bin",
		SourceOrTargetRel: "a.bin", TotalSizeBytes: 200, SegmentSizeBytes: 65536, SegmentCount: 2, TotalSHA256: testEmptySHA256,
	}, []SegmentRecord{
		{SegmentIndex: 0, OffsetBytes: 0, LengthBytes: 150, ExpectedSHA256: segSHA},
		{SegmentIndex: 1, OffsetBytes: 100, LengthBytes: 100, ExpectedSHA256: segSHA},
	}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("overlapping plan should fail, got %v", err)
	}
	if err := s.CreateTransferWithPlan(ctx, TransferRecord{
		TransferID: "tx_overflow", Role: "receiver", PeerID: peerID, FileName: "o.bin",
		SourceOrTargetRel: "o.bin", TotalSizeBytes: 100, SegmentSizeBytes: 65536, SegmentCount: 1, TotalSHA256: testEmptySHA256,
	}, []SegmentRecord{
		{SegmentIndex: 0, OffsetBytes: math.MaxInt64, LengthBytes: 10, ExpectedSHA256: segSHA},
	}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("overflow plan should fail, got %v", err)
	}

	// Valid 2-segment transfer.
	txID := domain.TransferID("tx_real_01")
	segs := []SegmentRecord{
		{SegmentIndex: 0, OffsetBytes: 0, LengthBytes: 1048576, ExpectedSHA256: segSHA},
		{SegmentIndex: 1, OffsetBytes: 1048576, LengthBytes: 524288, ExpectedSHA256: segSHA},
	}
	if err := s.CreateTransferWithPlan(ctx, TransferRecord{
		TransferID: txID, Role: "receiver", PeerID: peerID, FileName: "data.bin",
		SourceOrTargetRel: "data.bin", TotalSizeBytes: 1572864, SegmentSizeBytes: 1048576, SegmentCount: 2, TotalSHA256: testEmptySHA256,
	}, segs); err != nil {
		t.Fatalf("CreateTransferWithPlan failed: %v", err)
	}

	// Premature state rejected.
	if _, err := s.RecordSegmentCompletion(ctx, SegmentCompletionRecord{
		TransferID: txID, Role: "receiver", SegmentIndex: 0, AttemptID: 1, ExpectedSHA256: segSHA, LengthBytes: 1048576, TargetState: "persisted",
	}); !errors.Is(err, domain.ErrIntegrityFailure) {
		t.Fatalf("persisted state must be rejected for completion, got %v", err)
	}

	// Complete segment 0, duplicate completion must NOT double-count!
	dup, err := s.RecordSegmentCompletion(ctx, SegmentCompletionRecord{
		TransferID: txID, Role: "receiver", SegmentIndex: 0, AttemptID: 1, ExpectedSHA256: segSHA, LengthBytes: 1048576, TargetState: "durable_complete",
	})
	if err != nil || dup {
		t.Fatalf("first completion failed: dup=%v err=%v", dup, err)
	}
	dup, err = s.RecordSegmentCompletion(ctx, SegmentCompletionRecord{
		TransferID: txID, Role: "receiver", SegmentIndex: 0, AttemptID: 1, ExpectedSHA256: segSHA, LengthBytes: 1048576, TargetState: "acked",
	})
	if err != nil || !dup {
		t.Fatalf("duplicate promotion to acked expected dup=true err=nil, got dup=%v err=%v", dup, err)
	}
	// Conflicting digest rejected.
	badSHA := strings.Repeat("a", 64)
	if _, err := s.RecordSegmentCompletion(ctx, SegmentCompletionRecord{
		TransferID: txID, Role: "receiver", SegmentIndex: 0, AttemptID: 2, ExpectedSHA256: badSHA, LengthBytes: 1048576, TargetState: "acked",
	}); !errors.Is(err, domain.ErrIntegrityFailure) {
		t.Fatalf("conflicting SHA must fail, got %v", err)
	}

	rec, err := s.GetTransfer(ctx, txID, "receiver")
	if err != nil || rec.AckedSegmentCount != 1 || rec.AckedBytes != 1048576 {
		t.Fatalf("progress mismatch (double-count?): %+v err=%v", rec, err)
	}

	// Cannot complete with unacked segment 1.
	if err := s.TransitionTransferState(ctx, txID, "receiver", rec.Version, domain.TransferStatePending, domain.TransferStateActive, nil); err != nil {
		t.Fatalf("PENDING->ACTIVE failed: %v", err)
	}
	if err := s.TransitionTransferState(ctx, txID, "receiver", rec.Version+1, domain.TransferStateActive, domain.TransferStateVerifying, nil); err != nil {
		t.Fatalf("ACTIVE->VERIFYING failed: %v", err)
	}
	if err := s.TransitionTransferState(ctx, txID, "receiver", rec.Version+2, domain.TransferStateVerifying, domain.TransferStateCompleted, nil); !errors.Is(err, domain.ErrIntegrityFailure) {
		t.Fatalf("must reject COMPLETED with unacked segment, got %v", err)
	}

	// Retention must NOT delete recoverable transfers!
	futureCutoff := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339Nano)
	stats, err := s.PruneRetention(ctx, RetentionOptions{DiagCutoffUTC: futureCutoff, TransferCutoffUTC: futureCutoff, BatchLimit: 100})
	if err != nil || stats.TransfersDeleted != 0 {
		t.Fatalf("retention deleted active/verifying transfer! stats=%+v err=%v", stats, err)
	}

	// Complete segment 1, finish transfer, close & reopen verify recovery list.
	_, err = s.RecordSegmentCompletion(ctx, SegmentCompletionRecord{
		TransferID: txID, Role: "receiver", SegmentIndex: 1, AttemptID: 1, ExpectedSHA256: segSHA, LengthBytes: 524288, TargetState: "acked",
	})
	if err != nil {
		t.Fatalf("complete seg 1: %v", err)
	}
	_ = s.Close(ctx)

	s2, err := Open(ctx, Options{Role: RoleReceiver, DBPath: path})
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	defer s2.Close(ctx)
	recoverable, err := s2.ListRecoverableTransfers(ctx, "receiver")
	if err != nil || len(recoverable) != 2 {
		t.Fatalf("expected 2 recoverable transfers after reopen, got %d err=%v", len(recoverable), err)
	}
	listedSegs, err := s2.ListSegments(ctx, txID, "receiver")
	if err != nil || len(listedSegs) != 2 || listedSegs[0].State != "acked" {
		t.Fatalf("unexpected listed segments: %+v err=%v", listedSegs, err)
	}
}

func TestWALConcurrentStress(t *testing.T) {
	s, path := openTestStore(t, RoleDesktop, "stress.db")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := s.UpsertHardware(ctx, HardwareRecord{HWID: "hw-s", HostKey: "hk-s", AdapterClass: "physical-ethernet"}); err != nil {
		t.Fatalf("seed hardware: %v", err)
	}

	start := time.Now()
	const writers = 8
	const opsPerWriter = 15
	var wg sync.WaitGroup
	errCh := make(chan error, writers*opsPerWriter+20)

	// 8 concurrent critical write submitters.
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < opsPerWriter; i++ {
				ev := DiagEventRow{
					Severity:  "info",
					Component: "stress",
					EventCode: "TICK",
					Message:   fmt.Sprintf("w%d-i%d", id, i),
				}
				if err := s.InsertDiagEvent(ctx, ev); err != nil {
					errCh <- err
					return
				}
			}
		}(w)
	}

	// 2 concurrent readers.
	for r := 0; r < 2; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				if _, err := s.HealthCheck(ctx); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}

	// Repeated PASSIVE checkpoints alongside writes.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 5; i++ {
			if _, err := s.CheckpointPassive(ctx); err != nil {
				errCh <- err
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("stress error: %v", err)
	}
	elapsed := time.Since(start)
	_ = s.Close(ctx)

	// Reopen & verify exact count + integrity_check + foreign_key_check.
	s2, err := Open(ctx, Options{Role: RoleDesktop, DBPath: path})
	if err != nil {
		t.Fatalf("reopen after stress failed: %v", err)
	}
	defer s2.Close(ctx)

	var diagCount int
	rep, err := s2.HealthCheck(ctx)
	if err != nil || !rep.IntegrityOK || !rep.ForeignKeyOK {
		t.Fatalf("post-stress health check failed: %+v err=%v", rep, err)
	}
	if err := s2.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM diagnostic_events`).Scan(&diagCount); err != nil {
		t.Fatalf("count diagnostic_events: %v", err)
	}
	want := writers * opsPerWriter
	if diagCount != want {
		t.Fatalf("diagnostic_events count = %d, want %d", diagCount, want)
	}
	t.Logf("WAL stress PASS (1 SQLite conn, %d app submitters): %d writes + 20 reads + 5 passive checkpoints in %s (WAL=%d B)", writers, want, elapsed, rep.WALSizeBytes)
}

func TestWALIndependentConnections(t *testing.T) {
	// Separate read-only SQLite connection alongside Store's single-owner writer connection (DBI-05).
	s, path := openTestStore(t, RoleDesktop, "multi_conn.db")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	roURI := buildFileURI(path, 5000, false) + "&mode=ro"
	roDB, err := sql.Open("sqlite", roURI)
	if err != nil {
		t.Fatalf("open independent reader: %v", err)
	}
	defer roDB.Close()
	roDB.SetMaxOpenConns(1)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = s.InsertDiagEvent(ctx, DiagEventRow{Severity: "info", Component: "mc", EventCode: "W", Message: fmt.Sprintf("m%d", i)})
			if i%5 == 0 {
				_, _ = s.CheckpointPassive(ctx)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			var n int
			if qErr := roDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM diagnostic_events`).Scan(&n); qErr != nil {
				t.Errorf("independent reader failed: %v", qErr)
			}
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()

	var finalCount int
	if err := roDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM diagnostic_events`).Scan(&finalCount); err != nil || finalCount != 20 {
		t.Fatalf("expected 20 rows from independent reader, got %d err=%v", finalCount, err)
	}
	rep, err := s.HealthCheck(ctx)
	if err != nil || !rep.IntegrityOK || !rep.ForeignKeyOK {
		t.Fatalf("post multi-conn health failed: %+v err=%v", rep, err)
	}
	t.Logf("Independent-connection WAL test PASS (2 SQLite conns: 1 writer + 1 RO reader, %d rows)", finalCount)
}

func TestWriterBackpressureDropsCancellationAndErrorCodes(t *testing.T) {
	// Test telemetry drop accounting when saturated.
	w := newWriter(2, 1)
	block := make(chan struct{})
	started := make(chan struct{})
	go func() {
		_ = w.submitCritical(context.Background(), func(context.Context) error {
			close(started)
			<-block
			return nil
		})
	}()
	<-started
	ok1 := w.trySubmitTelemetry(func(context.Context) error { return nil })
	ok2 := w.trySubmitTelemetry(func(context.Context) error { return nil })
	if !ok1 || ok2 || w.droppedTel.Load() != 1 {
		t.Errorf("expected 1 admitted and 1 dropped telemetry write, got ok1=%v ok2=%v dropped=%d", ok1, ok2, w.droppedTel.Load())
	}

	// Caller cancel after queue admission returns uncertain commit error and never blocks writer.
	ctxCancel, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- w.submitCritical(ctxCancel, func(context.Context) error { return nil })
	}()
	time.Sleep(10 * time.Millisecond)
	cancel()
	if err := <-errCh; !errors.Is(err, domain.ErrTimeout) {
		t.Errorf("expected ErrTimeout (DB_UNCERTAIN_COMMIT), got %v", err)
	}

	close(block)
	if err := w.close(context.Background()); err != nil {
		t.Errorf("writer close failed: %v", err)
	}
	if err := w.submitCritical(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, domain.ErrCanceled) {
		t.Errorf("post-close write must fail with ErrCanceled, got %v", err)
	}

	// Numeric SQLite error translation checks (no string matching).
	if !errors.Is(translateError("X", "m", context.Canceled), domain.ErrCanceled) ||
		!errors.Is(translateError("X", "m", context.DeadlineExceeded), domain.ErrTimeout) {
		t.Error("context error translation mismatch")
	}
	if !errors.Is(translateError("X", "m", &sqlite.Error{}), domain.ErrDatabase) {
		t.Error("sqlite.Error translation mismatch")
	}
	_ = sqlite3.SQLITE_BUSY
	_ = i64Ptr(1)
}

func TestFaultInjectionAndAdditionalBoundaries(t *testing.T) {
	ctx := context.Background()

	// Opening a corrupt (non-SQLite) file must fail safely without overwriting it.
	corruptPath := filepath.Join(t.TempDir(), "corrupt.db")
	if err := os.WriteFile(corruptPath, []byte("this is definitely not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if _, err := Open(ctx, Options{Role: RoleReceiver, DBPath: corruptPath, CreateIfMissing: false}); !errors.Is(err, domain.ErrDatabase) {
		t.Errorf("corrupt DB should return ErrDatabase, got %v", err)
	}

	// Options normalization bounds.
	if _, err := Open(ctx, Options{Role: RoleReceiver, DBPath: filepath.Join(t.TempDir(), "a.db"), BusyTimeoutMs: 10}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("busy timeout too small should fail")
	}
	if _, err := Open(ctx, Options{Role: RoleReceiver, DBPath: filepath.Join(t.TempDir(), "a.db"), CriticalQueueSize: 99999}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("critical queue too large should fail")
	}
	if _, err := Open(ctx, Options{Role: RoleReceiver, DBPath: filepath.Join(t.TempDir(), "a.db"), TelemetryQueueSize: 99999}); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("telemetry queue too large should fail")
	}

	s, _ := openTestStore(t, RoleDesktop, "fault.db")

	// Real SQLite foreign-key error translation (DB_FOREIGN_KEY).
	errFK := s.CreateTransferWithPlan(ctx, TransferRecord{
		TransferID: "tx_fk", Role: "sender", PeerID: "peer_missing", FileName: "f.bin",
		SourceOrTargetRel: "f.bin", TotalSizeBytes: 0, SegmentSizeBytes: 1 << 20, SegmentCount: 0, TotalSHA256: testEmptySHA256,
	}, nil)
	var domErr *domain.ErrorInfo
	if !errors.As(errFK, &domErr) || domErr.Code != "DB_FOREIGN_KEY" {
		t.Fatalf("expected DB_FOREIGN_KEY from real driver, got %v", errFK)
	}

	// Real SQLite duplicate primary key error translation (DB_DUPLICATE) + revoked peer reject (DBI-04).
	peerID := domain.PeerID("peer_dup_test_01")
	if err := s.UpsertPeer(ctx, PeerRecord{
		PeerID: peerID, DisplayName: "P", Role: "sender", AuthMethod: "mtls-pin", CredentialRef: "pin", MaxTransferBytes: 1024,
	}); err != nil {
		t.Fatalf("seed peer: %v", err)
	}
	revPeer := domain.PeerID("peer_revoked_01")
	revTS := time.Now().UTC().Format(time.RFC3339Nano)
	if err := s.UpsertPeer(ctx, PeerRecord{
		PeerID: revPeer, DisplayName: "Rev", Role: "sender", AuthMethod: "mtls-pin", CredentialRef: "pin", MaxTransferBytes: 1024, RevokedAtUTC: &revTS,
	}); err != nil {
		t.Fatalf("seed revoked peer: %v", err)
	}
	if err := s.CreateTransferWithPlan(ctx, TransferRecord{
		TransferID: "tx_rev", Role: "sender", PeerID: revPeer, FileName: "f.bin",
		SourceOrTargetRel: "f.bin", TotalSizeBytes: 0, SegmentSizeBytes: 1 << 20, SegmentCount: 0, TotalSHA256: testEmptySHA256,
	}, nil); !errors.Is(err, domain.ErrAuthFailure) {
		t.Fatalf("revoked peer transfer must fail with ErrAuthFailure, got %v", err)
	}
	if err := s.CreateTransferWithPlan(ctx, TransferRecord{
		TransferID: "tx_toobig", Role: "sender", PeerID: peerID, FileName: "f.bin",
		SourceOrTargetRel: "f.bin", TotalSizeBytes: (16 << 30) + 1, SegmentSizeBytes: 1 << 20, SegmentCount: 0, TotalSHA256: testEmptySHA256,
	}, nil); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("oversized transfer > 16 GiB must fail, got %v", err)
	}
	txRec := TransferRecord{
		TransferID: "tx_dup", Role: "sender", PeerID: peerID, FileName: "f.bin",
		SourceOrTargetRel: "f.bin", TotalSizeBytes: 0, SegmentSizeBytes: 1 << 20, SegmentCount: 0, TotalSHA256: testEmptySHA256,
	}
	if err := s.CreateTransferWithPlan(ctx, txRec, nil); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	errDup := s.CreateTransferWithPlan(ctx, txRec, nil)
	if !errors.As(errDup, &domErr) || domErr.Code != "DB_DUPLICATE" {
		t.Fatalf("expected DB_DUPLICATE from real driver, got %v", errDup)
	}

	// Complete zero-length transfer and verify terminal retention pruning.
	now := time.Now().UTC()
	if err := s.TransitionTransferState(ctx, "tx_dup", "sender", 1, domain.TransferStatePending, domain.TransferStateActive, nil); err != nil {
		t.Fatalf("PENDING->ACTIVE: %v", err)
	}
	if err := s.TransitionTransferState(ctx, "tx_dup", "sender", 2, domain.TransferStateActive, domain.TransferStateVerifying, nil); err != nil {
		t.Fatalf("ACTIVE->VERIFYING: %v", err)
	}
	if err := s.TransitionTransferState(ctx, "tx_dup", "sender", 3, domain.TransferStateVerifying, domain.TransferStateCompleted, &now); err != nil {
		t.Fatalf("VERIFYING->COMPLETED: %v", err)
	}
	// Version conflict rejected.
	if err := s.TransitionTransferState(ctx, "tx_dup", "sender", 1, domain.TransferStatePending, domain.TransferStateActive, nil); !errors.Is(err, domain.ErrPolicyRejected) {
		t.Errorf("stale version transition should fail, got %v", err)
	}
	// Illegal transition rejected.
	if err := s.TransitionTransferState(ctx, "tx_dup", "sender", 4, domain.TransferStateCompleted, domain.TransferStateActive, nil); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Errorf("illegal COMPLETED->ACTIVE should fail, got %v", err)
	}

	// Fault-injected transaction rollback leaves DB unchanged.
	boom := errors.New("simulated tx failure")
	errRB := s.ExecCritical(ctx, func(txCtx context.Context, tx *Tx) error {
		if _, err := tx.tx.ExecContext(txCtx, `INSERT INTO diagnostic_events (occurred_at_utc, severity, component, event_code, message) VALUES (?, 'info', 't', 'RB', 'should rollback')`, now.Format(time.RFC3339Nano)); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(errRB, boom) {
		t.Fatalf("expected rollback cause preserved, got %v", errRB)
	}

	// TrySubmitMetricBatch + CheckpointPassive + PruneRetention (terminal transfer + metric + diag).
	if err := s.UpsertHardware(ctx, HardwareRecord{HWID: "hw-f", HostKey: "hk-f", AdapterClass: "physical-wifi"}); err != nil {
		t.Fatalf("UpsertHardware: %v", err)
	}
	bucket := now.Add(-48 * time.Hour).Format(time.RFC3339Nano)
	if !s.TrySubmitMetricBatch([]MetricRow{{HWID: "hw-f", BucketStartUTC: bucket, WindowSeconds: 10, RxBytesSum: i64Ptr(1024), CounterCount: 1}}) {
		t.Fatal("expected TrySubmitMetricBatch admitted")
	}
	if err := s.InsertDiagEvent(ctx, DiagEventRow{OccurredAtUTC: bucket, Severity: "info", Component: "t", EventCode: "OLD", Message: "old"}); err != nil {
		t.Fatalf("InsertDiagEvent: %v", err)
	}
	if _, err := s.CheckpointPassive(ctx); err != nil {
		t.Fatalf("CheckpointPassive: %v", err)
	}
	if (CheckpointResult{Busy: 1}).Incomplete() != true || (CheckpointResult{Busy: 0, LogFrames: 5, CheckpointedFrames: 5}).Incomplete() != false {
		t.Error("CheckpointResult.Incomplete mismatch")
	}
	// Verify closed store rejects all new operations cleanly.
	cutoff := now.Add(time.Hour).Format(time.RFC3339Nano)
	stats, err := s.PruneRetention(ctx, RetentionOptions{MetricCutoffUTC: cutoff, DiagCutoffUTC: cutoff, TransferCutoffUTC: cutoff, BatchLimit: 100})
	if err != nil || stats.TransfersDeleted != 1 || stats.MetricsDeleted != 1 || stats.DiagDeleted != 1 {
		t.Fatalf("unexpected prune stats: %+v err=%v", stats, err)
	}
	if _, err := s.GetPeer(ctx, "peer_does_not_exist"); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("missing peer should fail")
	}
	if _, err := s.GetTransfer(ctx, "tx_missing", "sender"); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("missing transfer should fail")
	}
	if err := s.RevokePeer(ctx, "peer_does_not_exist", now); !errors.Is(err, domain.ErrInvalidConfig) {
		t.Error("revoking missing peer should fail")
	}
	if err := s.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := s.Close(ctx); err != nil {
		t.Fatalf("idempotent second Close failed: %v", err)
	}
	if err := s.ExecCritical(ctx, func(context.Context, *Tx) error { return nil }); !errors.Is(err, domain.ErrCanceled) {
		t.Error("ExecCritical after Close must fail")
	}
	if s.TrySubmitTelemetry(func(context.Context, *Tx) error { return nil }) {
		t.Error("TrySubmitTelemetry after Close must return false")
	}
	if _, err := s.CheckpointPassive(ctx); !errors.Is(err, domain.ErrCanceled) {
		t.Error("CheckpointPassive after Close must fail")
	}
	if err := s.Read(ctx, func(context.Context, *sql.DB) error { return nil }); !errors.Is(err, domain.ErrCanceled) {
		t.Error("Read after Close must fail")
	}
}
