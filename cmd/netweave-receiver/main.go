package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

const (
	appName = "netweave-receiver"
	version = "v0.1.0-dev"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(appName, flag.ContinueOnError)
	fs.SetOutput(stderr)

	showVersion := fs.Bool("version", false, "print development version and exit")
	fs.BoolVar(showVersion, "v", false, "print development version and exit")

	printUsage := func(w io.Writer) {
		prev := fs.Output()
		fs.SetOutput(w)
		defer fs.SetOutput(prev)
		fmt.Fprintf(w, "Usage: %s [flags]\n\n", appName)
		fmt.Fprintf(w, "NetWeave Orchestration headless receiver entrypoint (%s).\n", version)
		fmt.Fprintln(w, "Status: development scaffold only (TLS 1.3 listener, NWTP/1 engine, and SQLite not yet initialized).")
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
		return 2
	}

	if *showVersion {
		fmt.Fprintf(stdout, "%s %s\n", appName, version)
		return 0
	}

	fmt.Fprintf(stdout, "%s %s\n", appName, version)
	fmt.Fprintln(stdout, "Development scaffold: TLS 1.3 listener, NWTP/1 receiver, filesystem confinement, and database subsystems are not yet implemented.")
	return 0
}
