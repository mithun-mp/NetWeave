package main

import (
	"context"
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
	"netweave.local/netweave/internal/store"
)

const (
	appName = "netweave-receiver"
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
	runBackend := fs.Bool("run", false, "start foreground backend lifecycle (creates DB if missing; no TLS listener yet)")
	dataDir := fs.String("data-dir", "", "optional application data directory for --run")
	dbPath := fs.String("db-path", "", "optional explicit database path for --check-db or --run")

	printUsage := func(w io.Writer) {
		prev := fs.Output()
		fs.SetOutput(w)
		defer fs.SetOutput(prev)
		fmt.Fprintf(w, "Usage: %s [flags]\n\n", appName)
		fmt.Fprintf(w, "NetWeave Orchestration headless receiver entrypoint (%s).\n", version)
		fmt.Fprintln(w, "Status: backend lifecycle ready (--run); TLS 1.3 listener and NWTP/1 engine not yet implemented.")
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
		logger.Info("check_config", "configuration valid (no listener or database started)", slog.Any("summary", cfg.SafeSummary()))
		return 0
	}

	if *checkDB {
		return runCheckDB(stdout, stderr, store.RoleReceiver, *dbPath)
	}

	if *runBackend {
		return runForeground(stdout, stderr, app.RoleReceiver, *dataDir, *dbPath, *configPath, env)
	}

	fmt.Fprintf(stdout, "%s %s\n", appName, version)
	fmt.Fprintln(stdout, "Development scaffold: configuration, diagnostics, SQLite, and lifecycle available (--check-config, --check-db, --run); TLS 1.3 listener, NWTP/1 receiver, and filesystem confinement are not yet implemented.")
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
		ConfigFilePath: configPath,
		Env:            env,
		LogWriter:      stdout,
		OpenDB:         openStoreAdapter,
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
