package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/betothewizard/emerald/companion/internal/antigravity"
	"github.com/betothewizard/emerald/companion/internal/claude"
	"github.com/betothewizard/emerald/companion/internal/codex"
	"github.com/betothewizard/emerald/companion/internal/server"
	"github.com/betothewizard/emerald/companion/internal/usage"
)

type usageReader interface {
	ReadUsage(ctx context.Context) (usage.Snapshot, error)
}

type cliDeps struct {
	stdout            io.Writer
	stderr            io.Writer
	codexReader       usageReader
	claudeReader      usageReader
	antigravityReader usageReader
	now               func() time.Time
	loc               *time.Location
}

func main() {
	deps := cliDeps{
		stdout: os.Stdout,
		stderr: os.Stderr,
		codexReader: codex.Client{
			ClientVersion: buildVersion(),
		},
		claudeReader:      claude.Client{},
		antigravityReader: antigravity.Client{},
		now:               time.Now,
		loc:               time.Local,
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
	case "serve":
		return runServe(args[1:], deps)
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

	var canonical string
	var reader usageReader
	switch strings.ToLower(provider) {
	case "codex":
		canonical = "codex"
		reader = deps.codexReader
	case "claude":
		canonical = "claude"
		reader = deps.claudeReader
	case "antigravity", "agy":
		canonical = "antigravity"
		reader = deps.antigravityReader
	default:
		if provider == "" {
			fmt.Fprintln(deps.stderr, "missing provider (supported: codex, claude, antigravity)")
		} else {
			fmt.Fprintf(deps.stderr, "unsupported provider %q (supported: codex, claude, antigravity)\n", provider)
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

	snap, err := reader.ReadUsage(ctx)
	if err != nil {
		if *asJSON {
			if encoded, encErr := usage.Encode(usage.Unavailable()); encErr == nil {
				fmt.Fprintln(deps.stdout, string(encoded))
			}
		}
		fmt.Fprintln(deps.stderr, formatProviderError(canonical, err))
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

	fmt.Fprint(deps.stdout, usage.FormatText(canonical, snap, deps.now(), deps.loc))
	return 0
}

func formatProviderError(provider string, err error) string {
	switch {
	case errors.Is(err, codex.ErrNotInstalled):
		return "codex: CLI not found in PATH"
	case errors.Is(err, codex.ErrNotSignedIn):
		return "codex: not signed in (run `codex login` first)"
	case errors.Is(err, claude.ErrNotInstalled):
		return "claude: CLI not found in PATH"
	case errors.Is(err, claude.ErrNotSignedIn):
		return "claude: not signed in (run `claude auth login` first)"
	case errors.Is(err, claude.ErrUnsupportedAccount):
		return "claude: subscription rate limits unavailable for this account"
	case errors.Is(err, antigravity.ErrNotInstalled):
		return "antigravity: agy CLI not found in PATH"
	case errors.Is(err, antigravity.ErrNotSignedIn):
		return "antigravity: not signed in (run `agy login` first)"
	case errors.Is(err, antigravity.ErrUnsupportedVersion):
		return "antigravity: agy CLI is too old; update to 1.5.22+ for `agy usage`"
	default:
		return fmt.Sprintf("%s: %v", provider, err)
	}
}

func runServe(args []string, deps cliDeps) int {
	fs := flag.NewFlagSet("emerald serve", flag.ContinueOnError)
	fs.SetOutput(deps.stderr)
	addr := fs.String("addr", "127.0.0.1:8787", "loopback address to listen on")
	refresh := fs.Duration("refresh", 60*time.Second, "background refresh interval")
	timeout := fs.Duration("timeout", 15*time.Second, "per-provider timeout")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(deps.stderr, "unexpected arguments for serve")
		return 2
	}
	if err := server.ValidateLoopbackAddr(*addr); err != nil {
		fmt.Fprintln(deps.stderr, err)
		return 2
	}
	if *refresh <= 0 || *timeout <= 0 {
		fmt.Fprintln(deps.stderr, "refresh and timeout must be positive")
		return 2
	}

	svc := server.New(server.Config{
		Readers: map[string]server.Reader{
			"codex":       deps.codexReader,
			"claude":      deps.claudeReader,
			"antigravity": deps.antigravityReader,
		},
		RefreshInterval: *refresh,
		ProviderTimeout: *timeout,
		Now:             deps.now,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(deps.stderr, "emerald companion listening on http://%s\n", *addr)
	if err := svc.ListenAndServe(ctx, *addr); err != nil {
		fmt.Fprintf(deps.stderr, "emerald serve: %v\n", err)
		return 1
	}
	return 0
}

func printRootUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  emerald --version")
	fmt.Fprintln(w, "  emerald usage <codex|claude|antigravity> [--json] [--timeout 15s]")
	fmt.Fprintln(w, "  emerald serve [--addr 127.0.0.1:8787] [--refresh 60s] [--timeout 15s]")
}

func printUsageHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: emerald usage <codex|claude|antigravity> [--json] [--timeout 15s]")
}
