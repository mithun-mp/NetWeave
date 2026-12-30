package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"netweave.local/netweave/internal/app"
	"netweave.local/netweave/internal/diag"
	"netweave.local/netweave/internal/domain"
	"netweave.local/netweave/internal/netintel"
	"netweave.local/netweave/internal/platform"
	"netweave.local/netweave/internal/store"
)

const (
	appName = "netweave-desktop"
	version = "v0.1.0-dev"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, app.EnvMapFromOS()))
}

func run(args []string, stdout, stderr io.Writer, env map[string]string) int {
	fs := flag.NewFlagSet(appName, flag.ContinueOnError)
	fs.SetOutput(stderr)

	showVersion := fs.Bool("version", false, "print development version and exit")
	fs.BoolVar(showVersion, "v", false, "print development version and exit")
	configPath := fs.String("config", "", "path to optional JSON configuration file")
	checkConfig := fs.Bool("check-config", false, "validate configuration and emit redacted JSON summary")
	checkDB := fs.Bool("check-db", false, "probe embedded SQLite engine, migrations, and integrity (uses disposable temp DB unless --db-path is given)")
	runBackend := fs.Bool("run", false, "start foreground backend lifecycle (creates DB if missing; no UI/networking yet)")
	listInterfaces := fs.Bool("list-interfaces", false, "run read-only OS network interface discovery (redacted summary by default)")
	jsonOut := fs.Bool("json", false, "emit JSON output for --list-interfaces")
	details := fs.Bool("details", false, "include local IP/MAC/native IDs in --list-interfaces output (do not publish!)")
	dataDir := fs.String("data-dir", "", "optional application data directory for --run")
	dbPath := fs.String("db-path", "", "optional explicit database path for --check-db or --run")

	printUsage := func(w io.Writer) {
		prev := fs.Output()
		fs.SetOutput(w)
		defer fs.SetOutput(prev)
		fmt.Fprintf(w, "Usage: %s [flags]\n\n", appName)
		fmt.Fprintf(w, "NetWeave Orchestration desktop entrypoint (%s).\n", version)
		fmt.Fprintln(w, "Status: backend lifecycle ready (--run); UI, networking, and SOCKS5 not yet implemented.")
		fmt.Fprintln(w, "\nFlags:")
		fs.PrintDefaults()
	}
	fs.Usage = func() {}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			printUsage(stdout)
			return 0
		}
		printUsage(stderr)
		return 2
	}

	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s: unexpected argument: %s\n", appName, fs.Arg(0))
		printUsage(stderr)
		return 2
	}

	if *showVersion {
		fmt.Fprintf(stdout, "%s %s\n", appName, version)
		return 0
	}

	if *checkConfig {
		cfg, err := app.LoadConfig(app.LoadOptions{
			ConfigFilePath: *configPath,
			Env:            env,
		})
		if err != nil {
			logCheckErr(stderr, "check_config", "configuration validation failed", err)
			return 1
		}
		lvl, _ := diag.ParseLevel(cfg.Logging.Level)
		logger, err := diag.New(diag.Config{Writer: stdout, Level: lvl, Component: appName})
		if err != nil {
			fmt.Fprintf(stderr, "%s: failed to initialize logger: %v\n", appName, err)
			return 1
		}
		if !logger.Enabled(diag.LevelInfo) {
			logger, _ = diag.New(diag.Config{Writer: stdout, Level: diag.LevelInfo, Component: appName})
		}
		logger.Info("check_config", "configuration valid (no listeners or database started)", slog.Any("summary", cfg.SafeSummary()))
		return 0
	}

	if *checkDB {
		return runCheckDB(stdout, stderr, store.RoleDesktop, *dbPath)
	}

	if *listInterfaces {
		return runListInterfaces(stdout, stderr, *jsonOut, *details)
	}

	if *runBackend {
		return runForeground(stdout, stderr, app.RoleDesktop, *dataDir, *dbPath, *configPath, env)
	}

	fmt.Fprintf(stdout, "%s %s\n", appName, version)
	fmt.Fprintln(stdout, "Development scaffold: configuration, diagnostics, SQLite, and lifecycle available (--check-config, --check-db, --run); desktop UI, networking, proxy, and transfer subsystems are not yet implemented.")
	return 0
}

func toNetIntelObservation(plat string, p platform.InterfaceObservation) netintel.Observation {
	addrs := make([]netintel.AddressInfo, len(p.Addresses))
	for i, a := range p.Addresses {
		addrs[i] = netintel.AddressInfo{
			IP:        a.IP,
			Family:    a.Family,
			PrefixLen: a.PrefixLen,
			Scope:     a.Scope,
		}
	}
	return netintel.Observation{
		Platform:           plat,
		IfIndex:            p.IfIndex,
		IPv4IfIndex:        p.IPv4IfIndex,
		IPv6IfIndex:        p.IPv6IfIndex,
		LUID:               p.LUID,
		AdapterGUID:        p.AdapterGUID,
		InterfaceGUID:      p.InterfaceGUID,
		NetworkGUID:        p.NetworkGUID,
		Name:               p.Name,
		FriendlyName:       p.FriendlyName,
		Description:        p.Description,
		NativeType:         p.NativeType,
		TunnelType:         p.TunnelType,
		AdminState:         p.AdminState,
		OperState:          p.OperState,
		Carrier:            p.Carrier,
		RawMTU:             p.RawMTU,
		EffectiveMTU:       p.EffectiveMTU,
		TxLinkSpeedBps:     p.TxLinkSpeedBps,
		RxLinkSpeedBps:     p.RxLinkSpeedBps,
		HasGateway:         p.HasGateway,
		DNSServerCount:     len(p.DNSServers),
		Addresses:          addrs,
		MAC:                p.Hints.MAC,
		PermanentMAC:       p.Hints.PermanentMAC,
		BusHint:            p.Hints.BusHint,
		LinkKind:           p.Hints.LinkKind,
		Driver:             p.Hints.Driver,
		HasWireless:        p.PreliminaryType == platform.TypeHintWiFi,
		HardwareFlag:       p.Hints.HardwareFlag,
		FilterFlag:         p.Hints.FilterFlag,
		ConnectorPresent:   p.Hints.ConnectorPresent,
		PhysicalMediumType: p.Hints.PhysicalMediumType,
		Uncertain:          p.Uncertain,
		Notes:              p.Notes,
	}
}

type classifiedInterfaceSummary struct {
	platform.RedactedInterfaceSummary
	Classification netintel.ClassificationResult `json:"classification"`
	Capabilities   netintel.CapabilitySummary    `json:"capabilities"`
}

type redactedDuplicateFinding struct {
	Namespace             string `json:"namespace"`
	Indices               []int  `json:"indices"`
	ConflictingAttributes bool   `json:"conflicting_attributes"`
}

type classifiedDiscoverySummary struct {
	Platform          string                       `json:"platform"`
	ObservedAt        time.Time                    `json:"observed_at"`
	Status            platform.EnumerationStatus   `json:"status"`
	Count             int                          `json:"count"`
	Interfaces        []classifiedInterfaceSummary `json:"interfaces"`
	DuplicateFindings []redactedDuplicateFinding   `json:"duplicate_findings,omitempty"`
	Warnings          []platform.Warning           `json:"warnings,omitempty"`
}

func runListInterfaces(stdout, stderr io.Writer, asJSON, showDetails bool) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	res, err := platform.NewDiscoverer().Discover(ctx)
	if err != nil {
		logCheckErr(stderr, "list_interfaces", "interface discovery failed", err)
		return 1
	}

	sum := res.RedactedSummary()
	obsList := make([]netintel.Observation, len(sum.Interfaces))
	classified := make([]classifiedInterfaceSummary, len(sum.Interfaces))
	for i, it := range sum.Interfaces {
		obs := toNetIntelObservation(res.Platform, res.Interfaces[i])
		obsList[i] = obs
		cls := netintel.Classify(obs)
		capSum := netintel.EvaluateCapabilities(obs, cls)
		classified[i] = classifiedInterfaceSummary{
			RedactedInterfaceSummary: it,
			Classification:           cls,
			Capabilities:             capSum,
		}
	}
	dups := netintel.DetectDuplicateObservations(obsList)
	redactedDups := make([]redactedDuplicateFinding, len(dups))
	for i, d := range dups {
		redactedDups[i] = redactedDuplicateFinding{
			Namespace:             d.Namespace,
			Indices:               d.Indices,
			ConflictingAttributes: d.ConflictingAttributes,
		}
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		var payload any = classifiedDiscoverySummary{
			Platform:          sum.Platform,
			ObservedAt:        sum.ObservedAt,
			Status:            sum.Status,
			Count:             sum.Count,
			Interfaces:        classified,
			DuplicateFindings: redactedDups,
			Warnings:          sum.Warnings,
		}
		if showDetails {
			payload = struct {
				platform.DiscoveryResult
				Classifications []netintel.ClassificationResult `json:"classifications"`
				Capabilities    []netintel.CapabilitySummary    `json:"capabilities"`
			}{
				DiscoveryResult: res,
				Classifications: func() []netintel.ClassificationResult {
					out := make([]netintel.ClassificationResult, len(classified))
					for i, c := range classified {
						out[i] = c.Classification
					}
					return out
				}(),
				Capabilities: func() []netintel.CapabilitySummary {
					out := make([]netintel.CapabilitySummary, len(classified))
					for i, c := range classified {
						out[i] = c.Capabilities
					}
					return out
				}(),
			}
		}
		if encErr := enc.Encode(payload); encErr != nil {
			logCheckErr(stderr, "list_interfaces", "failed encoding interface JSON", encErr)
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "Platform: %s | Status: %s | Observed: %d interfaces | Warnings: %d\n",
		res.Platform, res.Status, len(res.Interfaces), len(res.Warnings))
	for i, it := range classified {
		mtuStr := "unavailable"
		if it.EffectiveMTU != nil {
			mtuStr = fmt.Sprintf("%d", *it.EffectiveMTU)
		}
		spdStr := "unavailable"
		if it.TxLinkSpeedBps != nil {
			spdStr = fmt.Sprintf("%d bps", *it.TxLinkSpeedBps)
		}
		gwStr := "unknown"
		if it.HasGateway != nil {
			if *it.HasGateway {
				gwStr = "present"
			} else {
				gwStr = "absent"
			}
		}
		fmt.Fprintf(stdout, "- [%s] category=%s nature=%s bus=%s conf=%s tether=%s admin=%s oper=%s ipv4=%v ipv6=%v mtu=%s tx_link=%s gw=%s bind_pot=%v bind_ver=%v prelim_op=%v uncertain=%v\n",
			it.Alias, it.Classification.Category, it.Classification.Nature, it.Classification.Bus,
			it.Classification.Confidence, it.Classification.Tethering,
			it.AdminState, it.OperState, it.HasIPv4, it.HasIPv6, mtuStr, spdStr, gwStr,
			it.Capabilities.BindingPotential, it.Capabilities.BindingVerified, it.Capabilities.PreliminaryOperational,
			it.Classification.Uncertain)
		if len(it.Classification.Reasons) > 0 {
			fmt.Fprintf(stdout, "    reasons=%v\n", it.Classification.Reasons)
		}
		if showDetails && i < len(res.Interfaces) {
			raw := res.Interfaces[i]
			fmt.Fprintf(stdout, "    ifIndex=%d v6Index=%d addrs=%d gateways=%d dns=%d\n",
				raw.IfIndex, raw.IPv6IfIndex, len(raw.Addresses), len(raw.Gateways), len(raw.DNSServers))
		}
	}
	return 0
}

func defaultAppDataDir(role app.DatabaseRole) (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "NetWeave", string(role)), nil
}

func runForeground(stdout, stderr io.Writer, role app.DatabaseRole, dataDir, dbPath, configPath string, env map[string]string) int {
	if dataDir == "" && dbPath == "" {
		dir, err := defaultAppDataDir(role)
		if err != nil {
			logCheckErr(stderr, "run", "failed resolving default application data directory", err)
			return 1
		}
		dataDir = dir
	}
	runner, err := app.NewRunner(app.RunnerOptions{
		Version: version,
		Bootstrap: app.BootstrapConfig{
			Role:            role,
			AppDataDir:      dataDir,
			DBPath:          dbPath,
			CreateIfMissing: true,
		},
		ConfigFilePath:       configPath,
		Env:                  env,
		LogWriter:            stdout,
		OpenDB:               openStoreAdapter,
		OpenInterfaceService: openDesktopInterfaceService,
	})
	if err != nil {
		logCheckErr(stderr, "run", "failed initializing runner", err)
		return 1
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runner.Run(sigCtx); err != nil {
		logCheckErr(stderr, "run", "backend exited with error", err)
		return 1
	}
	return 0
}

type storeAdapter struct {
	st *store.Store
}

func openStoreAdapter(ctx context.Context, boot app.BootstrapConfig) (app.DBHandle, error) {
	p, err := boot.ResolveDBPath()
	if err != nil {
		return nil, err
	}
	role := store.RoleDesktop
	if boot.Role == app.RoleReceiver {
		role = store.RoleReceiver
	}
	st, err := store.Open(ctx, store.Options{
		Role:            role,
		DBPath:          p,
		CreateIfMissing: boot.CreateIfMissing,
	})
	if err != nil {
		return nil, err
	}
	return &storeAdapter{st: st}, nil
}

func (a *storeAdapter) HealthCheck(ctx context.Context) (app.DBHealthInfo, error) {
	rep, err := a.st.HealthCheck(ctx)
	if err != nil {
		return app.DBHealthInfo{}, err
	}
	return app.DBHealthInfo{
		Role:             app.DatabaseRole(rep.Role),
		SQLiteVersion:    rep.SQLiteVersion,
		SchemaVersion:    rep.SchemaVersion,
		TableCount:       rep.TableCount,
		JournalMode:      rep.JournalMode,
		Synchronous:      rep.Synchronous,
		ForeignKeys:      rep.ForeignKeys,
		IntegrityOK:      rep.IntegrityOK,
		ForeignKeyOK:     rep.ForeignKeyOK,
		WALSizeBytes:     rep.WALSizeBytes,
		DroppedTelemetry: rep.DroppedTelemetry,
	}, nil
}

func (a *storeAdapter) LoadPreferences(ctx context.Context) (map[string]json.RawMessage, int64, error) {
	return a.st.LoadPreferences(ctx)
}

func (a *storeAdapter) CheckpointPassive(ctx context.Context) (app.CheckpointInfo, error) {
	r, err := a.st.CheckpointPassive(ctx)
	if err != nil {
		return app.CheckpointInfo{}, err
	}
	return app.CheckpointInfo{
		Busy:               r.Busy,
		LogFrames:          r.LogFrames,
		CheckpointedFrames: r.CheckpointedFrames,
	}, nil
}

func (a *storeAdapter) PruneRetention(ctx context.Context, p app.RetentionParams) (app.RetentionResult, error) {
	res, err := a.st.PruneRetention(ctx, store.RetentionOptions{
		MetricCutoffUTC:   p.MetricCutoffUTC,
		DiagCutoffUTC:     p.DiagCutoffUTC,
		TransferCutoffUTC: p.TransferCutoffUTC,
		BatchLimit:        p.BatchLimit,
	})
	if err != nil {
		return app.RetentionResult{}, err
	}
	return app.RetentionResult{
		MetricsDeleted:   res.MetricsDeleted,
		DiagDeleted:      res.DiagDeleted,
		TransfersDeleted: res.TransfersDeleted,
	}, nil
}

func (a *storeAdapter) Close(ctx context.Context) error {
	return a.st.Close(ctx)
}

type platformBatchAdapter struct {
	disc platform.Discoverer
}

func (p platformBatchAdapter) Discover(ctx context.Context) netintel.DiscoveryBatch {
	res, err := p.disc.Discover(ctx)
	status := netintel.DiscoveryStatus(res.Status)
	if err != nil && status == "" {
		status = netintel.DiscoveryFailed
	}
	obs := make([]netintel.Observation, len(res.Interfaces))
	for i, raw := range res.Interfaces {
		obs[i] = toNetIntelObservation(res.Platform, raw)
	}
	warns := make([]string, len(res.Warnings))
	for i, w := range res.Warnings {
		warns[i] = w.Code
	}
	return netintel.DiscoveryBatch{
		Platform:   res.Platform,
		ObservedAt: res.ObservedAt,
		Status:     status,
		Interfaces: obs,
		Warnings:   warns,
		Err:        err,
	}
}

type storeHardwareAdapter struct {
	st        *store.Store
	hostScope string
}

func (h storeHardwareAdapter) ListHardware(ctx context.Context) ([]netintel.KnownHardwareRecord, error) {
	rows, err := h.st.ListHardware(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]netintel.KnownHardwareRecord, len(rows))
	for i, r := range rows {
		var pmac, bus, iguid string
		if r.MACHint != nil {
			pmac = *r.MACHint
		}
		if r.BusHint != nil {
			bus = *r.BusHint
		}
		// Extract stored iguid hint from deterministic host_key if present (never fabricates).
		if idx := findSubstr(r.HostKey, "|iguid:"); idx >= 0 {
			iguid = r.HostKey[idx+7:]
		}
		out[i] = netintel.KnownHardwareRecord{
			HWID:          r.HWID,
			HostScope:     h.hostScope,
			InterfaceGUID: iguid,
			PermanentMAC:  pmac,
			BusHint:       bus,
			AdapterClass:  r.AdapterClass,
		}
	}
	return out, nil
}

func findSubstr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func (h storeHardwareAdapter) UpsertHardware(ctx context.Context, cand netintel.PersistCandidate) error {
	return h.st.UpsertHardware(ctx, store.HardwareRecord{
		HWID:         cand.HWID,
		HostKey:      cand.HostKey,
		MACHint:      cand.MACHint,
		BusHint:      cand.BusHint,
		AdapterClass: mapStoreAdapterClass(cand.Category),
		IsUncertain:  cand.IsUncertain,
		NowUTC:       cand.ObservedAt.UTC().Format(time.RFC3339Nano),
	})
}

func (h storeHardwareAdapter) RetireHardware(ctx context.Context, hwID string, retiredAt time.Time) error {
	return h.st.RetireHardware(ctx, hwID, retiredAt)
}

func mapStoreAdapterClass(cat netintel.Category) string {
	switch cat {
	case netintel.CategoryWiFi:
		return "physical-wifi"
	case netintel.CategoryEthernet:
		return "physical-ethernet"
	case netintel.CategoryUSBTetherCandidate:
		return "usb-tether"
	case netintel.CategoryLoopback:
		return "loopback"
	case netintel.CategoryVirtual:
		return "virtual-adapter"
	case netintel.CategoryVPNTunnel:
		return "tunnel"
	default:
		return "unknown"
	}
}

type interfaceServiceAdapter struct {
	svc         *netintel.DiscoveryService
	tel         *netintel.TelemetryService
	probe       *netintel.ProbeService
	probeStatus string
}

func (a *interfaceServiceAdapter) Start(ctx context.Context) error {
	if err := a.svc.Start(ctx); err != nil {
		return err
	}
	if a.tel != nil {
		if err := a.tel.Start(ctx); err != nil {
			_ = a.svc.Stop(context.Background())
			return err
		}
	}
	if a.probe != nil {
		if err := a.probe.Start(ctx); err != nil {
			if a.tel != nil {
				_ = a.tel.Stop(context.Background())
			}
			_ = a.svc.Stop(context.Background())
			return err
		}
	}
	return nil
}

func (a *interfaceServiceAdapter) Stop(ctx context.Context) error {
	// Exact reverse shutdown order: probes -> telemetry -> discovery (before DB close).
	if a.probe != nil {
		if err := a.probe.Stop(ctx); err != nil {
			return err
		}
	}
	if a.tel != nil {
		if err := a.tel.Stop(ctx); err != nil {
			return err
		}
	}
	return a.svc.Stop(ctx)
}
func (a *interfaceServiceAdapter) Status() app.InterfaceServiceStatus {
	sum := a.svc.Registry().Snapshot().RedactedSummary()
	okCnt, errCnt, lastErr := a.svc.PersistenceCounts()
	var telOK, telErr, telDrop uint64
	if a.tel != nil {
		telOK, telErr, telDrop = a.tel.Stats()
	}
	probePaths := 0
	if a.probe != nil {
		probePaths = len(a.probe.Store().Snapshot().Paths)
	}
	return app.InterfaceServiceStatus{
		DiscoveryStatus:         string(sum.DiscoveryStatus),
		SnapshotVersion:         sum.Version,
		TotalActive:             sum.TotalActive,
		PhysicalCount:           sum.PhysicalCount,
		LogicalCount:            sum.LogicalCount,
		StaleCount:              sum.StaleCount,
		TombstoneCount:          sum.TombstoneCount,
		DuplicateCount:          sum.DuplicateCount,
		ConsecutiveFailures:     sum.ConsecutiveFailures,
		PersistOK:               okCnt,
		PersistErrors:           errCnt,
		TelemetrySamplesOK:      telOK,
		TelemetrySamplesErrors:  telErr,
		TelemetryRollupsDropped: telDrop,
		ProbeStatus:             a.probeStatus,
		ProbePathCount:          probePaths,
		LastErrorCode:           lastErr,
		LastCompleteAt:          sum.LastCompleteAt,
	}
}

func hashedHostScope() string {
	hn, _ := os.Hostname()
	sum := sha256.Sum256([]byte("netweave-host-v1:" + hn))
	return "host_" + hex.EncodeToString(sum[:8])
}

type platformCounterAdapter struct {
	reader platform.CounterReader
}

func (p platformCounterAdapter) Collect(ctx context.Context, snap netintel.RegistrySnapshot) ([]netintel.CounterSample, error) {
	targets := make([]platform.CounterTarget, 0, len(snap.Interfaces))
	byIdx := make(map[uint32]netintel.RuntimeInterface, len(snap.Interfaces))
	byLUID := make(map[uint64]netintel.RuntimeInterface, len(snap.Interfaces))
	for _, it := range snap.Interfaces {
		if it.State == domain.IfaceStateRemoved {
			continue
		}
		targets = append(targets, platform.CounterTarget{
			IfIndex:       it.RuntimeKey.IfIndex,
			LUID:          it.RuntimeKey.LUID,
			InterfaceGUID: it.RuntimeKey.InterfaceGUID,
			NativeName:    it.Observation.Name,
		})
		if it.RuntimeKey.LUID != nil && *it.RuntimeKey.LUID != 0 {
			byLUID[*it.RuntimeKey.LUID] = it
		} else if it.RuntimeKey.IfIndex != 0 {
			byIdx[it.RuntimeKey.IfIndex] = it
		}
	}
	batch := p.reader.ReadCounters(ctx, targets)
	if batch.Err != nil {
		return nil, batch.Err
	}
	out := make([]netintel.CounterSample, 0, len(batch.Counters))
	for _, c := range batch.Counters {
		var ri netintel.RuntimeInterface
		var ok bool
		if c.LUID != nil && *c.LUID != 0 {
			ri, ok = byLUID[*c.LUID]
		}
		if !ok && c.IfIndex != 0 {
			ri, ok = byIdx[c.IfIndex]
		}
		if !ok {
			continue
		}
		out = append(out, netintel.CounterSample{
			ProcessInstance: ri.ProcessInstance,
			InterfaceID:     ri.ID,
			Generation:      ri.Generation,
			PersistentHWID:  ri.PersistentHWID,
			ProfileID:       string(ri.NetworkProfileID),
			CounterSource:   c.CounterSource,
			CounterWidth:    string(c.Width),
			ObservedAt:      c.ObservedAt,
			MonotonicNs:     c.MonotonicNs,
			RxBytes:         c.RxBytes,
			TxBytes:         c.TxBytes,
			RxPackets:       c.RxPackets,
			TxPackets:       c.TxPackets,
			RxErrors:        c.RxErrors,
			TxErrors:        c.TxErrors,
			RxDiscards:      c.RxDiscards,
			TxDiscards:      c.TxDiscards,
			RxLinkSpeedBps:  c.RxLinkSpeedBps,
			TxLinkSpeedBps:  c.TxLinkSpeedBps,
		})
	}
	return out, nil
}

type storeMetricSink struct {
	st *store.Store
}

func (m storeMetricSink) SubmitRollups(batch []netintel.MetricRollup) bool {
	rows := make([]store.MetricRow, len(batch))
	for i, r := range batch {
		rows[i] = store.MetricRow{
			HWID:           r.HWID,
			ProfileID:      r.ProfileID,
			BucketStartUTC: r.BucketStartUTC.UTC().Format(time.RFC3339),
			WindowSeconds:  r.WindowSeconds,
			RxBytesSum:     r.RxBytesSum,
			TxBytesSum:     r.TxBytesSum,
			CounterCount:   r.CounterCount,
		}
	}
	return m.st.TrySubmitMetricBatch(rows)
}

func openDesktopInterfaceService(_ context.Context, db app.DBHandle, procID domain.ProcessInstanceID, cfg app.Config) (app.InterfaceService, error) {
	hostScope := hashedHostScope()
	poll := time.Duration(cfg.Monitoring.HotPlugPollIntervalMs) * time.Millisecond
	if poll <= 0 {
		poll = 5 * time.Second
	}
	sampleInterval := time.Duration(cfg.Monitoring.PassiveSampleIntervalMs) * time.Millisecond
	if sampleInterval <= 0 {
		sampleInterval = time.Second
	}
	reg, err := netintel.NewRegistry(netintel.RegistryOptions{
		ProcessInstance: procID,
		HostScope:       hostScope,
		StaleAfter:      poll * 3,
	})
	if err != nil {
		return nil, err
	}
	var hwStore netintel.HardwareStore
	var metricSink netintel.MetricSink
	if sa, ok := db.(*storeAdapter); ok && sa.st != nil {
		hwStore = storeHardwareAdapter{st: sa.st, hostScope: hostScope}
		metricSink = storeMetricSink{st: sa.st}
	}
	svc, err := netintel.NewDiscoveryService(
		platformBatchAdapter{disc: platform.NewDiscoverer()},
		reg,
		hwStore,
		netintel.DiscoveryServiceConfig{
			PollInterval:    poll,
			DiscoverTimeout: 4 * time.Second,
			MaxBackoff:      30 * time.Second,
		},
	)
	if err != nil {
		return nil, err
	}
	ts, err := netintel.NewTelemetryStore(netintel.TelemetryStoreOptions{
		ProcessInstance: procID,
		StaleAfter:      sampleInterval * 3,
	})
	if err != nil {
		return nil, err
	}
	telSvc, err := netintel.NewTelemetryService(
		reg,
		platformCounterAdapter{reader: platform.NewCounterReader()},
		ts,
		metricSink,
		netintel.TelemetryServiceConfig{
			SampleInterval: sampleInterval,
			SampleTimeout:  2 * time.Second,
			MaxBackoff:     15 * time.Second,
		},
	)
	if err != nil {
		return nil, err
	}
	// MOD-06 active probe service: real binder wired when explicitly enabled with authorized endpoints.
	// Default installation remains disabled with zero external probe traffic (PRB-01 / PRB-02).
	ps, err := netintel.NewProbeStore(netintel.ProbeStoreOptions{
		ProcessInstance: procID,
		WindowSize:      cfg.Probe.LossWindowSize,
		Freshness:       time.Duration(cfg.Health.StaleAfterSeconds) * time.Second,
	})
	if err != nil {
		return nil, err
	}
	probeStatus := "disabled"
	var probeSvc *netintel.ProbeService
	if cfg.Probe.Enabled {
		eps, epErr := parseConfiguredProbeEndpoints(cfg.Probe.Endpoints)
		if epErr != nil {
			return nil, epErr
		}
		if len(eps) == 0 {
			probeStatus = "awaiting_endpoints"
		} else {
			binder, bErr := platform.NewSocketBinder(platform.BinderOptions{
				Validator: &registryPathValidator{
					registry: reg,
					disc:     platform.NewDiscoverer(),
				},
			})
			if bErr != nil {
				return nil, bErr
			}
			probeSvc, err = netintel.NewProbeService(reg, ps, platformProbeDialer{binder: binder}, netintel.ProbeServiceConfig{
				Enabled:          true,
				Endpoints:        eps,
				Interval:         cfg.ProbeInterval(),
				Timeout:          cfg.ProbeTimeout(),
				MaxOverlap:       cfg.Probe.MaxOverlapping,
				MaxGlobalWorkers: 8,
			})
			if err != nil {
				return nil, err
			}
			probeStatus = "active"
		}
	}
	return &interfaceServiceAdapter{svc: svc, tel: telSvc, probe: probeSvc, probeStatus: probeStatus}, nil
}

func runCheckDB(stdout, stderr io.Writer, role store.Role, explicitPath string) int {
	disposable := explicitPath == ""
	target := explicitPath
	if disposable {
		tmpDir, err := os.MkdirTemp("", "netweave-checkdb-*")
		if err != nil {
			logCheckErr(stderr, "check_db", "failed creating temporary directory", err)
			return 1
		}
		defer os.RemoveAll(tmpDir)
		target = filepath.Join(tmpDir, string(role)+".db")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	st, err := store.Open(ctx, store.Options{
		Role:            role,
		DBPath:          target,
		CreateIfMissing: disposable,
	})
	if err != nil {
		logCheckErr(stderr, "check_db", "database check failed", err)
		return 1
	}
	rep, err := st.HealthCheck(ctx)
	closeErr := st.Close(ctx)
	if err != nil {
		logCheckErr(stderr, "check_db", "database health check failed", err)
		return 1
	}
	if closeErr != nil {
		logCheckErr(stderr, "check_db", "database close failed", closeErr)
		return 1
	}

	logger, _ := diag.New(diag.Config{Writer: stdout, Level: diag.LevelInfo, Component: appName})
	logger.Info("check_db", "database check passed", slog.Bool("disposable", disposable), slog.Any("report", rep))
	return 0
}

func logCheckErr(w io.Writer, op, msg string, err error) {
	errLog, _ := diag.New(diag.Config{Writer: w, Level: diag.LevelError, Component: appName})
	if errLog != nil {
		errLog.LogError(diag.LevelError, op, msg, err)
	} else {
		fmt.Fprintf(w, "%s: %s: %v\n", appName, msg, err)
	}
}
