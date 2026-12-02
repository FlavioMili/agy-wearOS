package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/agy-watch/agy-watch/daemon/internal/auth"
	"github.com/agy-watch/agy-watch/daemon/internal/hooks"
	"github.com/agy-watch/agy-watch/daemon/internal/presence"
	"github.com/agy-watch/agy-watch/daemon/internal/protocol"
	"github.com/agy-watch/agy-watch/daemon/internal/qr"
	"github.com/agy-watch/agy-watch/daemon/internal/server"
	"github.com/agy-watch/agy-watch/daemon/internal/transcript"
)

func main() {
	if len(os.Args) < 2 {
		printUsage(os.Stderr)
		os.Exit(2)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	switch sub {
	case "serve":
		if err := cmdServe(args); err != nil {
			fmt.Fprintf(os.Stderr, "agy-watch serve: %v\n", err)
			os.Exit(1)
		}
	case "pair":
		if err := cmdPair(args); err != nil {
			fmt.Fprintf(os.Stderr, "agy-watch pair: %v\n", err)
			os.Exit(1)
		}
	case "install-hooks":
		if err := cmdInstallHooks(args); err != nil {
			fmt.Fprintf(os.Stderr, "agy-watch install-hooks: %v\n", err)
			os.Exit(1)
		}
	case "hook":
		// Note: `hook` ALWAYS exits 0 and writes a single JSON object to stdout.
		cmdHook(args)
	case "-h", "--help", "help":
		printUsage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", sub)
		printUsage(os.Stderr)
		os.Exit(2)
	}
}

func printUsage(w *os.File) {
	fmt.Fprintf(w, `agy-watch — Presence-aware Wear OS companion for Google Antigravity CLI

Usage:
  agy-watch <command> [flags]

Commands:
  serve           Start local hook HTTP server (127.0.0.1:8765) and companion WebSocket relay
  pair            Generate/load bearer token and display ASCII QR code for Android companion pairing
  install-hooks   Safely merge agy-watch lifecycle hooks into ~/.gemini/config/hooks.json
  hook <event>    Execute an Antigravity lifecycle hook (session-start | pre-tool | stop)
`)
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8765", "Local HTTP + WebSocket listen address")
	wsAddr := fs.String("ws-addr", "", "Optional additional LAN/Tailscale WebSocket relay address (e.g. 0.0.0.0:8766)")
	tokenPath := fs.String("token-file", "", "Path to bearer token file (default ~/.config/agy-watch/token)")
	approvalTimeout := fs.Duration("approval-timeout", hooks.DefaultApprovalTimeout, "Maximum wait duration for watch approval")
	if err := fs.Parse(args); err != nil {
		return err
	}

	token, err := auth.LoadOrCreateToken(*tokenPath, false)
	if err != nil {
		return err
	}

	logger := log.New(os.Stderr, "[agy-watch] ", log.LstdFlags)
	daemon := server.New(server.Config{
		Token:           token,
		ApprovalTimeout: *approvalTimeout,
		Logger:          logger,
	})

	primarySrv := &http.Server{
		Addr:              *addr,
		Handler:           daemon.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	var relaySrv *http.Server
	if strings.TrimSpace(*wsAddr) != "" && strings.TrimSpace(*wsAddr) != strings.TrimSpace(*addr) {
		relaySrv = &http.Server{
			Addr:              strings.TrimSpace(*wsAddr),
			Handler:           daemon.RelayHandler(),
			ReadHeaderTimeout: 5 * time.Second,
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Continuously mirror Antigravity Desktop App, CLI, and IDE conversations from ~/.gemini/*/brain.
	scanner := transcript.NewScanner(nil)
	if initialSessions, _ := scanner.Scan(time.Now()); len(initialSessions) > 0 {
		daemon.SyncTranscriptSessions(initialSessions)
	}
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if sessions, changed := scanner.Scan(now); changed {
					daemon.SyncTranscriptSessions(sessions)
				}
			}
		}
	}()

	errCh := make(chan error, 2)
	go func() {
		logger.Printf("hook & WebSocket server listening on http://%s (ws://%s/ws)", *addr, *addr)
		if err := primarySrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	if relaySrv != nil {
		go func() {
			logger.Printf("external companion WebSocket relay listening on ws://%s/ws", relaySrv.Addr)
			if err := relaySrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}

	select {
	case <-ctx.Done():
		logger.Printf("shutting down agy-watch daemon...")
	case err := <-errCh:
		daemon.Shutdown()
		return err
	}

	daemon.Shutdown()
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = primarySrv.Shutdown(shutCtx)
	if relaySrv != nil {
		_ = relaySrv.Shutdown(shutCtx)
	}
	return nil
}

func cmdPair(args []string) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	host := fs.String("host", "", "Host/IP advertised in QR code (auto-detects Tailscale/LAN IP if omitted)")
	port := fs.Int("port", 8765, "WebSocket port advertised in QR code")
	tokenPath := fs.String("token-file", "", "Path to bearer token file (default ~/.config/agy-watch/token)")
	regenerate := fs.Bool("regenerate", false, "Generate a fresh bearer token, invalidating prior pairings")
	if err := fs.Parse(args); err != nil {
		return err
	}

	token, err := auth.LoadOrCreateToken(*tokenPath, *regenerate)
	if err != nil {
		return err
	}

	advHost := strings.TrimSpace(*host)
	if advHost == "" {
		advHost = auth.DetectPreferredHost()
	}
	wsURL := fmt.Sprintf("ws://%s:%d/ws", advHost, *port)

	payload := protocol.PairingPayload{
		URL:   wsURL,
		Token: token,
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	matrix, err := qr.Encode(payloadJSON)
	if err != nil {
		return err
	}

	fmt.Println()
	fmt.Println("Scan this QR code in the agy-watch Android app:")
	fmt.Println()
	fmt.Print(matrix.RenderTerminalUTF8(2))
	fmt.Println()
	fmt.Printf("  WebSocket URL : %s\n", wsURL)
	fmt.Printf("  Bearer Token  : %s\n", token)
	if advHost != "127.0.0.1" && advHost != "localhost" {
		fmt.Printf("\nTip: Start daemon with `--ws-addr %s:%d` (or `--addr %s:%d`) so your phone can reach it.\n", advHost, *port, advHost, *port)
	}
	return nil
}

func cmdInstallHooks(args []string) error {
	fs := flag.NewFlagSet("install-hooks", flag.ContinueOnError)
	targetPath := fs.String("path", "", "Path to hooks.json (default ~/.gemini/config/hooks.json)")
	binaryCmd := fs.String("binary", "agy-watch", "Command binary name or path written into hook handlers")
	if err := fs.Parse(args); err != nil {
		return err
	}

	resolved := strings.TrimSpace(*targetPath)
	if resolved == "" {
		var err error
		resolved, err = hooks.DefaultHooksConfigPath()
		if err != nil {
			return err
		}
	}

	if err := hooks.Install(resolved, *binaryCmd); err != nil {
		return err
	}
	fmt.Printf("Installed \"agy-watch\" hooks into %s\n", resolved)
	return nil
}

func cmdHook(args []string) {
	var event string
	var flagArgs []string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		event = args[0]
		flagArgs = args[1:]
	}

	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	serverURL := fs.String("server", envOrDefault("AGY_WATCH_SERVER_URL", "http://127.0.0.1:8765"), "Local agy-watch daemon HTTP URL")
	idleThreshold := fs.Duration("idle-threshold", parseDurationEnv("AGY_WATCH_IDLE_THRESHOLD", presence.DefaultIdleThreshold), "Idle duration threshold for away-from-desk triage")
	approvalTimeout := fs.Duration("timeout", parseDurationEnv("AGY_WATCH_APPROVAL_TIMEOUT", hooks.DefaultApprovalTimeout), "Maximum block duration waiting for watch decision")
	activeDecision := fs.String("active-decision", envOrDefault("AGY_WATCH_ACTIVE_DECISION", ""), "Decision emitted when active at desk (empty for {}, or \"ask\" for Antigravity 2.0 desktop)")
	_ = fs.Parse(flagArgs)

	if event == "" && fs.NArg() > 0 {
		event = fs.Arg(0)
	}

	hooks.Run(context.Background(), event, os.Stdin, os.Stdout, hooks.RunnerConfig{
		ServerURL:       *serverURL,
		IdleThreshold:   *idleThreshold,
		ApprovalTimeout: *approvalTimeout,
		ActiveDecision:  *activeDecision,
	})
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func parseDurationEnv(key string, def time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return def
}
