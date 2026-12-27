package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/betothewizard/emerald/companion/internal/activity"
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

// Set by scripts/menubar from the app bundle version.
var releaseVersion string

func buildVersion() string {
	if releaseVersion != "" {
		return releaseVersion
	}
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
	case "activity":
		if err := activity.Run(os.Stdin, deps.stdout); err != nil {
			return 1
		}
		return 0
	case "usage":
		return runUsage(args[1:], deps)
	case "serve":
		return runServe(args[1:], deps)
	case "token":
		return runToken(args[1:], deps)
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
	addr := fs.String("addr", "", "address to listen on (default 127.0.0.1:8787, or :8787 with --lan)")
	iface := fs.String("lan-interface", "", "follow the private IPv4 address of a network interface (requires --lan)")
	lan := fs.Bool("lan", false, "allow LAN connections (requires a device token via --token-file or EMERALD_DEVICE_TOKEN)")
	tokenFile := fs.String("token-file", "", "path to device token file (default ~/.config/emerald/device.token in --lan mode)")
	requireAuthLoopback := fs.Bool("require-auth-loopback", false, "also require Bearer token for loopback requests")
	tlsCert := fs.String("tls-cert", "", "optional TLS certificate PEM path for HTTPS")
	tlsKey := fs.String("tls-key", "", "optional TLS private key PEM path for HTTPS")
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
	if (*tlsCert == "") != (*tlsKey == "") {
		fmt.Fprintln(deps.stderr, "both --tls-cert and --tls-key must be provided together")
		return 2
	}

	listenAddr := *addr
	if listenAddr == "" {
		if *lan {
			listenAddr = ":8787"
		} else {
			listenAddr = "127.0.0.1:8787"
		}
	}
	if *iface != "" {
		host, port, err := net.SplitHostPort(listenAddr)
		if !*lan || err != nil || host != "" || port == "" {
			fmt.Fprintln(deps.stderr, "--lan-interface requires --lan and a port-only address such as :8787")
			return 2
		}
		if _, err := net.InterfaceByName(*iface); err != nil {
			fmt.Fprintln(deps.stderr, err)
			return 2
		}
	}
	if !*lan {
		if err := server.ValidateLoopbackAddr(listenAddr); err != nil {
			fmt.Fprintf(deps.stderr, "%v (pass --lan with a device token to expose on Wi-Fi)\n", err)
			return 2
		}
	}
	if *refresh <= 0 || *timeout <= 0 {
		fmt.Fprintln(deps.stderr, "refresh and timeout must be positive")
		return 2
	}

	var deviceToken string
	if *lan || *tokenFile != "" || *requireAuthLoopback {
		tok, err := resolveDeviceToken(*tokenFile)
		if err != nil {
			fmt.Fprintf(deps.stderr, "device token error: %v\n", err)
			fmt.Fprintln(deps.stderr, "hint: run `emerald token init` to generate ~/.config/emerald/device.token")
			return 2
		}
		deviceToken = tok
	}

	svc := server.New(server.Config{
		Readers: map[string]server.Reader{
			"codex":       deps.codexReader,
			"claude":      deps.claudeReader,
			"antigravity": deps.antigravityReader,
		},
		RefreshInterval:       *refresh,
		ProviderTimeout:       *timeout,
		Now:                   deps.now,
		DeviceToken:           deviceToken,
		RequireAuthOnLoopback: *requireAuthLoopback,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *lan && runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			go func() {
				if err := svc.ListenForChimes(ctx, filepath.Join(home, ".config", "emerald", "chime.sock")); err != nil {
					fmt.Fprintf(deps.stderr, "ESP32 sound unavailable: %v\n", err)
				}
			}()
		}
	}
	scheme := "http"
	if *tlsCert != "" {
		scheme = "https"
	}
	opts := server.ListenOptions{Addr: listenAddr, AllowLAN: *lan, TLSCertFile: *tlsCert, TLSKeyFile: *tlsKey}
	if *iface != "" {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		followInterface(ctx, ticker.C, func() string { return interfaceIPv4(*iface) }, func(child context.Context, ip string) error {
			options := opts
			options.Addr = ip + listenAddr
			fmt.Fprintf(deps.stderr, "emerald companion on %s at %s://%s (LAN Bearer auth enabled)\n", *iface, scheme, options.Addr)
			return svc.ListenAndServeWithOptions(child, options)
		}, deps.stderr)
		return 0
	}
	if *lan {
		_, port, _ := net.SplitHostPort(listenAddr)
		if lanIP := server.FirstLANIPv4(); lanIP != "" && port != "" {
			fmt.Fprintf(deps.stderr, "emerald companion listening on %s://%s:%s (LAN Bearer auth enabled)\n", scheme, lanIP, port)
		} else {
			fmt.Fprintf(deps.stderr, "emerald companion listening on %s://%s (LAN Bearer auth enabled)\n", scheme, listenAddr)
		}
	} else {
		fmt.Fprintf(deps.stderr, "emerald companion listening on %s://%s\n", scheme, listenAddr)
	}

	if err := svc.ListenAndServeWithOptions(ctx, opts); err != nil {
		fmt.Fprintf(deps.stderr, "emerald serve: %v\n", err)
		return 1
	}
	return 0
}

func resolveDeviceToken(tokenFile string) (string, error) {
	if tokenFile != "" {
		return server.LoadTokenFile(tokenFile)
	}
	if envTok := strings.TrimSpace(os.Getenv("EMERALD_DEVICE_TOKEN")); envTok != "" {
		if err := server.ValidateToken(envTok); err != nil {
			return "", fmt.Errorf("EMERALD_DEVICE_TOKEN: %w", err)
		}
		return envTok, nil
	}
	defaultPath, err := server.DefaultTokenPath()
	if err != nil {
		return "", err
	}
	return server.LoadTokenFile(defaultPath)
}

func runToken(args []string, deps cliDeps) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printTokenHelp(deps.stdout)
		return 0
	}

	sub := args[0]
	fs := flag.NewFlagSet("emerald token "+sub, flag.ContinueOnError)
	fs.SetOutput(deps.stderr)
	fileFlag := fs.String("file", "", "token file path (default ~/.config/emerald/device.token)")
	force := fs.Bool("force", false, "overwrite existing token file (for init)")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(deps.stderr, "unexpected arguments for token")
		return 2
	}

	path := *fileFlag
	if path == "" {
		var err error
		path, err = server.DefaultTokenPath()
		if err != nil {
			fmt.Fprintln(deps.stderr, err)
			return 1
		}
	}

	switch sub {
	case "path":
		fmt.Fprintln(deps.stdout, path)
		return 0
	case "init", "rotate":
		overwrite := sub == "rotate" || *force
		tok, err := server.GenerateToken()
		if err != nil {
			fmt.Fprintln(deps.stderr, err)
			return 1
		}
		if err := server.WriteTokenFile(path, tok, overwrite); err != nil {
			if errors.Is(err, server.ErrTokenExists) {
				fmt.Fprintf(deps.stderr, "token already exists at %s (use `emerald token rotate` to replace it)\n", path)
				return 1
			}
			fmt.Fprintln(deps.stderr, err)
			return 1
		}
		fmt.Fprintf(deps.stderr, "saved device token (0600) to %s\n", path)
		fmt.Fprintln(deps.stdout, tok)
		return 0
	default:
		fmt.Fprintf(deps.stderr, "unknown token command %q\n", sub)
		printTokenHelp(deps.stderr)
		return 2
	}
}

func printRootUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  emerald --version")
	fmt.Fprintln(w, "  emerald usage <codex|claude|antigravity> [--json] [--timeout 15s]")
	fmt.Fprintln(w, "  emerald serve [--addr 127.0.0.1:8787] [--lan] [--lan-interface en0] [--token-file <path>] [--refresh 60s]")
	fmt.Fprintln(w, "  emerald token <init|rotate|path> [--file <path>]")
}

func printTokenHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: emerald token <init|rotate|path> [--file <path>] [--force]")
}

func printUsageHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: emerald usage <codex|claude|antigravity> [--json] [--timeout 15s]")
}
