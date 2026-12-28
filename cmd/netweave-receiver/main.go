package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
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
	dbPath := fs.String("db-path", "", "optional explicit database path for --check-db")

	printUsage := func(w io.Writer) {
		prev := fs.Output()
		fs.SetOutput(w)
		defer fs.SetOutput(prev)
		fmt.Fprintf(w, "Usage: %s [flags]\n\n", appName)
		fmt.Fprintf(w, "NetWeave Orchestration headless receiver entrypoint (%s).\n", version)
		fmt.Fprintln(w, "Status: development scaffold (configuration, diagnostics & SQLite foundation ready; TLS 1.3 listener and NWTP/1 engine not yet initialized).")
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

	fmt.Fprintf(stdout, "%s %s\n", appName, version)
	fmt.Fprintln(stdout, "Development scaffold: configuration, diagnostics, and SQLite foundation available (--check-config, --check-db); TLS 1.3 listener, NWTP/1 receiver, and filesystem confinement are not yet implemented.")
	return 0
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
