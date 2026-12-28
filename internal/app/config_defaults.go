package app

// Segment/frame limit mirrors matching internal/transfer/planner.go and docs/protocols/RESOURCE_ALLOCATION.md.
// Per DEPENDENCY_ARCHITECTURE.md, internal/app must NOT import internal/transfer; a cross-check test in
// cmd/netweave-desktop asserts these constants never drift from internal/transfer.
const (
	defaultSegmentSizeBytes int64 = 1 << 20  // 1 MiB
	minSegmentSizeBytes     int64 = 64 << 10 // 64 KiB
	maxSegmentSizeBytes     int64 = 4 << 20  // 4 MiB
	maxFileSizeBytes        int64 = 16 << 30 // 16 GiB
	maxSegmentCount         int   = 65536
	maxFrameMetaBytes       int   = 64 << 10 // 64 KiB
	maxFramePayloadBytes    int   = 4 << 20  // 4 MiB
)

// DefaultConfig returns the approved provisional MVP defaults with zero secrets or personal paths.
func DefaultConfig() Config {
	return Config{
		App: AppConfig{
			Name:                       "netweave",
			Environment:                "development",
			ShutdownTimeoutSeconds:     10,
			DBCheckpointTimeoutSeconds: 5,
		},
		Monitoring: MonitoringConfig{
			PassiveSampleIntervalMs: 1000,
			HotPlugPollIntervalMs:   5000,
		},
		Probe: ProbeConfig{
			Enabled:        false, // Disabled until operator supplies controlled endpoint(s).
			Endpoints:      nil,
			IntervalMs:     1000,
			TimeoutMs:      1500, // PR-05: 3 fails detected in 3.5-4.5s <= 5.0s with MaxOverlapping=2.
			MaxOverlapping: 2,
			LossWindowSize: 20,
		},
		Health: HealthConfig{
			HealthyThreshold:  65,
			DegradedThreshold: 55,
			RTTMaxMs:          300,
			JitterMaxMs:       100,
			LossMaxPct:        25,
			StaleAfterSeconds: 6,
		},
		Network: NetworkConfig{
			StrictBind:         true, // Never silently fall back to an unintended/metered interface.
			AllowFallback:      false,
			AllowBulkOnMetered: false,
		},
		Proxy: ProxyConfig{
			Enabled:                false,
			BindHost:               "127.0.0.1", // PR-06: strict loopback-only MVP.
			InteractivePort:        10801,
			BalancedPort:           10802,
			BulkPort:               10803,
			MaxSessions:            128,
			InteractiveHeadroomPct: 25,
			HandshakeTimeoutMs:     5000,
			ConnectTimeoutMs:       5000,
			IdleTimeoutSeconds:     120,
			RelayBufferBytes:       32 << 10, // 32 KiB per direction
		},
		Transfer: TransferConfig{
			MaxConcurrentTransfers: 4,
			MaxWorkersPerPath:      1, // Sequential TLS 1.3 worker per path per transfer.
			MaxTotalWorkers:        12,
			PendingLeaseTTLSeconds: 15,
			MaxRetries:             5,
			RetryBaseBackoffMs:     1000,
			SegmentSizeBytes:       defaultSegmentSizeBytes,
			MaxFileSizeBytes:       maxFileSizeBytes,
			MaxSegmentCount:        maxSegmentCount,
			MaxFrameMetaBytes:      maxFrameMetaBytes,
			MaxFramePayloadBytes:   maxFramePayloadBytes,
			SegmentDeadlineSeconds: 15,
			SyncMode:               "full",
		},
		Receiver: ReceiverConfig{
			StorageRoot:        "",
			StagingSubdir:      ".netweave-staging",
			CollisionPolicy:    "fail",
			MaxTransferBytes:   maxFileSizeBytes,
			MaxTotalQuotaBytes: 32 << 30, // 32 GiB default quota cap
		},
		Trust: TrustConfig{},
		Logging: LoggingConfig{
			Level:            "info",
			Format:           "json",
			MaxFileSizeBytes: 10 << 20, // 10 MiB
		},
		Retention: RetentionConfig{
			Metric10sHours:               24,
			Metric60sDays:                7,
			Metric300sDays:               30,
			TerminalTransferDays:         30,
			MaxDiagEvents:                10000,
			DecisionRingSize:             512,
			WALCheckpointIntervalSeconds: 60,
		},
	}
}
