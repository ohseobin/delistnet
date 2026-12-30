// Command netmode is the Windows (and cross-platform) console entrypoint for
// NetMode's mode-selectable local HTTP CONNECT proxy.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ohseobin/delistnet/core"
)

const usageText = `NetMode v0.3.1 - mode-selectable network utility (local HTTP CONNECT proxy)

On Windows, NetMode.exe (the desktop app) launches this proxy engine automatically.
Run netmode from a console to use the proxy directly with the options below.

Usage:
  netmode [options]           Run the proxy in this console with the options below

Modes (--mode):
  doh     Resolve hostnames via DoH (JSON API) and connect directly to the resolved IP
  split   Split the TLS ClientHello across multiple TCP segments (2-segment split by default)
  ech     Check HTTPS/SVCB records for ECH advertisement, then connect with standard TLS

Options:
  --mode string            Operating mode: doh | split | ech (default "doh")
  --listen string          Local proxy address (default "127.0.0.1:8080")
  --doh-url string         DoH endpoint URL (default "https://cloudflare-dns.com/dns-query")
  --split-size int         Number of TCP segments for the ClientHello, 2-64 (default 2)
  --split-delay-ms int     Delay between split segments in milliseconds (default 10)
  --check string           Inspect DNS (A/AAAA) and HTTPS/ECH support for a domain, then exit
  --headless               Accepted for v0.2 compatibility; the console proxy is always the mode
  --gui                    Accepted for v0.2 compatibility; the desktop UI is now NetMode.exe
  --no-update-check        Skip the GitHub latest-release check on launch
  --version                Print version
  --help                   Print this help

Examples:
  netmode --mode doh --listen 127.0.0.1:8080
  netmode --mode split --split-size 2
  netmode --mode ech
  netmode --check example.com

Using the proxy (from another terminal):
  curl -x http://127.0.0.1:8080 https://example.com
`

func main() {
	// Prepare console output first so os.Stdout/os.Stderr are attached before
	// run captures them (the Windows build is GUI-subsystem to avoid a console
	// flash on double-click; CLI runs attach to the parent terminal here).
	setupConsole()
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	// With no arguments, print usage and exit: the desktop UI is the separate
	// windows-wpf app (NetMode.exe), and this binary is the proxy engine it
	// launches. netmode-core is built with -H=windowsgui, so silently starting
	// an invisible long-running proxy on double-click would leave an orphan.
	if len(args) == 0 {
		fmt.Fprint(stdout, usageText)
		return 0
	}

	fs := flag.NewFlagSet("netmode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	// Usage is printed explicitly below so --help goes to stdout and parse
	// errors show the full help on stderr.
	fs.Usage = func() {}

	modeFlag := fs.String("mode", string(core.ModeDoH), "")
	listenFlag := fs.String("listen", core.DefaultListen, "")
	dohURLFlag := fs.String("doh-url", core.DefaultDoHURL, "")
	splitSizeFlag := fs.Int("split-size", core.DefaultSplitSize, "")
	splitDelayFlag := fs.Int("split-delay-ms", int(core.DefaultSplitDelay/time.Millisecond), "")
	checkFlag := fs.String("check", "", "")
	noUpdateCheckFlag := fs.Bool("no-update-check", false, "")
	headlessFlag := fs.Bool("headless", false, "")
	guiFlag := fs.Bool("gui", false, "")
	versionFlag := fs.Bool("version", false, "")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usageText)
			return 0
		}
		fmt.Fprint(stderr, usageText)
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "[NetMode] Unknown argument(s): %s\n\n", strings.Join(fs.Args(), " "))
		fmt.Fprint(stderr, usageText)
		return 2
	}
	if *versionFlag {
		fmt.Fprintf(stdout, "NetMode %s\n", core.Version)
		return 0
	}
	// --headless and --gui are accepted for v0.2 compatibility: the console
	// proxy below is the only mode this engine has, and the desktop UI is the
	// separate NetMode.exe app (windows-wpf).
	_ = headlessFlag
	_ = guiFlag

	cfg := core.DefaultConfig()
	mode, err := core.ParseMode(*modeFlag)
	if err != nil {
		fmt.Fprintf(stderr, "[NetMode] Configuration error: %v\n", err)
		return 2
	}
	cfg.Mode = mode
	cfg.Listen = *listenFlag
	cfg.DoHURL = *dohURLFlag
	cfg.SplitSize = *splitSizeFlag
	cfg.SplitDelay = time.Duration(*splitDelayFlag) * time.Millisecond
	cfg.Normalize()

	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "[NetMode] Configuration error: %v\n", err)
		return 2
	}

	if domain := strings.TrimSpace(*checkFlag); domain != "" {
		return runCheck(stdout, cfg.DoHURL, domain)
	}

	out := &syncWriter{w: stdout}
	p, err := core.NewProxy(cfg, log.New(out, "", 0))
	if err != nil {
		fmt.Fprintf(stderr, "[NetMode] Proxy configuration error: %v\n", err)
		return 2
	}

	printBanner(out, cfg)

	// Check GitHub for a newer release in the background so proxy startup is
	// never delayed (for example when offline).
	if !*noUpdateCheckFlag {
		go notifyUpdate(context.Background(), out, core.Version)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := p.ListenAndServe(ctx); err != nil {
		fmt.Fprintf(stderr, "[NetMode] Proxy error: %v\n", err)
		return 1
	}
	fmt.Fprintln(out, "")
	fmt.Fprintln(out, "[NetMode] Shut down.")
	return 0
}

// syncWriter serializes writes to stdout so proxy logs and the asynchronous
// update notice never interleave mid-line.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

func printBanner(w io.Writer, cfg core.Config) {
	line := strings.Repeat("-", 62)
	fmt.Fprintln(w, strings.Repeat("=", 62))
	fmt.Fprintf(w, " NetMode %s - mode-selectable network utility\n", core.Version)
	fmt.Fprintln(w, strings.Repeat("=", 62))
	fmt.Fprintf(w, "  Mode         : %s\n", cfg.Mode.Label())
	fmt.Fprintf(w, "  Local proxy  : http://%s\n", cfg.Listen)
	fmt.Fprintf(w, "  DoH server   : %s\n", cfg.DoHURL)
	if cfg.Mode == core.ModeSplit {
		fmt.Fprintf(w, "  Split config : %d segments (%dms delay between segments)\n", cfg.SplitSize, cfg.SplitDelay/time.Millisecond)
	}
	fmt.Fprintln(w, line)
	switch cfg.Mode {
	case core.ModeDoH:
		fmt.Fprintln(w, "  All hostnames are resolved via DoH and dialed directly by the resolved IP.")
		fmt.Fprintln(w, "  (The system DNS resolver is not used.)")
	case core.ModeSplit:
		fmt.Fprintln(w, "  Splits the TLS ClientHello into the configured number of TCP segments.")
		fmt.Fprintln(w, "  The default 2-segment split cuts inside the SNI hostname.")
	case core.ModeECH:
		fmt.Fprintln(w, "  Checks HTTPS/SVCB records for ECH advertisement before connecting.")
		fmt.Fprintln(w, "  v0.1 reports the advertisement and connects with standard TLS.")
	}
	fmt.Fprintln(w, line)
	fmt.Fprintf(w, "[NetMode] Proxy listening on http://%s - set it as your HTTPS proxy.\n", cfg.Listen)
	fmt.Fprintf(w, "[NetMode] Try: curl -x http://%s https://example.com\n", cfg.Listen)
	fmt.Fprintln(w, "[NetMode] Press Ctrl+C to stop.")
}

func runCheck(stdout io.Writer, dohURL, domain string) int {
	resolver := core.NewDoHResolver(dohURL)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	fmt.Fprintf(stdout, "[NetMode] DNS/ECH diagnostics: %s\n", domain)
	fmt.Fprintf(stdout, "  DoH server : %s\n", dohURL)

	failed := false
	ips, err := resolver.LookupIP(ctx, domain)
	if err != nil {
		fmt.Fprintf(stdout, "  A/AAAA     : lookup failed - %v\n", err)
		failed = true
	} else {
		var v4, v6 []string
		for _, ip := range ips {
			if ip.To4() != nil {
				v4 = append(v4, ip.String())
			} else {
				v6 = append(v6, ip.String())
			}
		}
		fmt.Fprintf(stdout, "  A          : %s\n", listOrNone(v4))
		fmt.Fprintf(stdout, "  AAAA       : %s\n", listOrNone(v6))
	}

	info, err := core.CheckECH(ctx, resolver, domain)
	if err != nil {
		fmt.Fprintf(stdout, "  HTTPS      : lookup failed - %v\n", err)
		fmt.Fprintln(stdout, "  ECH        : unknown (lookup failed)")
	} else {
		if len(info.HTTPSRecords) == 0 {
			fmt.Fprintln(stdout, "  HTTPS      : no record")
		} else {
			for _, rec := range info.HTTPSRecords {
				fmt.Fprintf(stdout, "  HTTPS      : %s\n", rec.Data)
			}
		}
		if info.AdvertisesECH {
			fmt.Fprintf(stdout, "  ECH        : advertised - ech=%s\n", info.ECHConfigList)
			fmt.Fprintln(stdout, "               (v0.1 only checks the advertisement; it does not perform an encrypted ECH handshake)")
		} else {
			fmt.Fprintln(stdout, "  ECH        : not advertised - connects with standard TLS")
		}
	}

	if failed {
		return 1
	}
	return 0
}

func listOrNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}
