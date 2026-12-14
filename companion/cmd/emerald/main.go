package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/betothewizard/emerald/companion/internal/codex"
	"github.com/betothewizard/emerald/companion/internal/usage"
)

type usageReader interface {
	ReadUsage(ctx context.Context) (usage.Snapshot, error)
}

type cliDeps struct {
	stdout      io.Writer
	stderr      io.Writer
	codexReader usageReader
	now         func() time.Time
	loc         *time.Location
}

func main() {
	deps := cliDeps{
		stdout: os.Stdout,
		stderr: os.Stderr,
		codexReader: codex.Client{
			ClientVersion: buildVersion(),
		},
		now: time.Now,
		loc: time.Local,
	}
	os.Exit(run(os.Args[1:], deps))
}

func buildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "devel"
}

func run(args []string, deps cliDeps) int {
	if len(args) == 0 {
		printRootUsage(deps.stderr)
		return 0
	}

	switch args[0] {
	case "usage":
		return runUsage(args[1:], deps)
	case "-h", "--help", "help":
		printRootUsage(deps.stdout)
		return 0
	}

	fs := flag.NewFlagSet("emerald", flag.ContinueOnError)
	fs.SetOutput(deps.stderr)
	version := fs.Bool("version", false, "print the companion build version")
	fs.Usage = func() { printRootUsage(deps.stderr) }
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		printRootUsage(deps.stderr)
		return 2
	}
	if !*version {
		printRootUsage(deps.stderr)
		return 0
	}
	fmt.Fprintln(deps.stdout, "emerald", buildVersion())
	return 0
}

func runUsage(args []string, deps cliDeps) int {
	// Accept flags either before or after the provider name (e.g. `usage codex --json` or `usage --json codex`).
	var provider string
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-h" || arg == "--help" {
			printUsageHelp(deps.stdout)
			return 0
		}
		if strings.HasPrefix(arg, "-") {
			flagArgs = append(flagArgs, arg)
			if arg == "--timeout" || arg == "-timeout" {
				if i+1 < len(args) {
					i++
					flagArgs = append(flagArgs, args[i])
				}
			}
			continue
		}
		if provider == "" {
			provider = arg
			continue
		}
		fmt.Fprintf(deps.stderr, "unexpected argument: %s\n", arg)
		printUsageHelp(deps.stderr)
		return 2
	}

	fs := flag.NewFlagSet("emerald usage", flag.ContinueOnError)
	fs.SetOutput(deps.stderr)
	asJSON := fs.Bool("json", false, "print the allowlisted v1 JSON snapshot")
	timeout := fs.Duration("timeout", 15*time.Second, "maximum time to wait for the provider")
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}

	if provider != "codex" {
		if provider == "" {
			fmt.Fprintln(deps.stderr, "missing provider (supported: codex)")
		} else {
			fmt.Fprintf(deps.stderr, "unsupported provider %q (supported: codex)\n", provider)
		}
		printUsageHelp(deps.stderr)
		return 2
	}
	if *timeout <= 0 {
		fmt.Fprintln(deps.stderr, "timeout must be positive")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	snap, err := deps.codexReader.ReadUsage(ctx)
	if err != nil {
		if *asJSON {
			if encoded, encErr := usage.Encode(usage.Unavailable()); encErr == nil {
				fmt.Fprintln(deps.stdout, string(encoded))
			}
		}
		fmt.Fprintln(deps.stderr, formatProviderError(err))
		return 1
	}

	if *asJSON {
		encoded, err := usage.Encode(snap)
		if err != nil {
			fmt.Fprintf(deps.stderr, "encode usage snapshot: %v\n", err)
			return 1
		}
		fmt.Fprintln(deps.stdout, string(encoded))
		return 0
	}

	fmt.Fprint(deps.stdout, usage.FormatText("codex", snap, deps.now(), deps.loc))
	return 0
}

func formatProviderError(err error) string {
	switch {
	case errors.Is(err, codex.ErrNotInstalled):
		return "codex: CLI not found in PATH"
	case errors.Is(err, codex.ErrNotSignedIn):
		return "codex: not signed in (run `codex login` first)"
	default:
		return fmt.Sprintf("codex: %v", err)
	}
}

func printRootUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  emerald --version")
	fmt.Fprintln(w, "  emerald usage codex [--json] [--timeout 15s]")
}

func printUsageHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: emerald usage codex [--json] [--timeout 15s]")
}
