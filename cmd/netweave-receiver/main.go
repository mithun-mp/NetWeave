package main

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"netweave.local/netweave/internal/app"
	"netweave.local/netweave/internal/diag"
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

	printUsage := func(w io.Writer) {
		prev := fs.Output()
		fs.SetOutput(w)
		defer fs.SetOutput(prev)
		fmt.Fprintf(w, "Usage: %s [flags]\n\n", appName)
		fmt.Fprintf(w, "NetWeave Orchestration headless receiver entrypoint (%s).\n", version)
		fmt.Fprintln(w, "Status: development scaffold (configuration & diagnostics ready; TLS 1.3 listener, NWTP/1 engine, and SQLite not yet initialized).")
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
			errLog, _ := diag.New(diag.Config{Writer: stderr, Level: diag.LevelError, Component: appName})
			if errLog != nil {
				errLog.LogError(diag.LevelError, "check_config", "configuration validation failed", err)
			} else {
				fmt.Fprintf(stderr, "%s: configuration invalid: %v\n", appName, err)
			}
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

	fmt.Fprintf(stdout, "%s %s\n", appName, version)
	fmt.Fprintln(stdout, "Development scaffold: configuration & diagnostics available (--check-config); TLS 1.3 listener, NWTP/1 receiver, filesystem confinement, and database subsystems are not yet implemented.")
	return 0
}
