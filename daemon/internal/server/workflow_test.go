package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agy-watch/agy-watch/daemon/internal/hooks"
	"github.com/agy-watch/agy-watch/daemon/internal/presence"
	"github.com/agy-watch/agy-watch/daemon/internal/protocol"
	"github.com/agy-watch/agy-watch/daemon/internal/server"
	"github.com/agy-watch/agy-watch/daemon/internal/ws"
)

const samplePreToolStdin = `{
  "conversationId": "conv-alpha-01",
  "workspacePaths": ["/home/dev/agy-watch"],
  "hookEventName": "PreToolUse",
  "toolCall": {
    "id": "toolu_42",
    "name": "run_command",
    "args": {
      "CommandLine": "rm -rf build && make release"
    }
  }
}`

func assertSingleValidJSONObject(t *testing.T, raw string) map[string]interface{} {
	t.Helper()
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		t.Fatalf("expected non-empty JSON output on stdout, got empty string")
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly one JSON line on stdout, got %d lines: %q", len(lines), raw)
	}
	var obj map[string]interface{}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	if err := dec.Decode(&obj); err != nil {
		t.Fatalf("stdout is not a valid JSON object (%q): %v", trimmed, err)
	}
	if obj == nil {
		t.Fatalf("expected non-null JSON object, got %q", trimmed)
	}
	return obj
}

// 1. Active-user `{}` pass-through (with silent Tile state sync, and even when daemon is offline).
func TestActiveUserPassThrough(t *testing.T) {
	daemon := server.New(server.Config{
		Token:           "test-secret-bearer-token-0123456789abcdef",
		ApprovalTimeout: 5 * time.Second,
	})
	defer daemon.Shutdown()

	ts := httptest.NewServer(daemon.Handler())
	defer ts.Close()

	var stdout bytes.Buffer
	hooks.Run(context.Background(), "pre-tool", strings.NewReader(samplePreToolStdin), &stdout, hooks.RunnerConfig{
		ServerURL:       ts.URL,
		IdleThreshold:   90 * time.Second,
		ApprovalTimeout: 2 * time.Second,
		Detector: presence.StaticDetector{
			Status: presence.Status{
				IdleDuration: 12 * time.Second,
				ScreenLocked: false,
			},
		},
	})

	obj := assertSingleValidJSONObject(t, stdout.String())
	if len(obj) != 0 {
		t.Fatalf("expected exact `{}` for active user at desk, got %s", strings.TrimSpace(stdout.String()))
	}

	// Verify silent background sync updated running count without blocking.
	snap := daemon.Snapshot()
	if snap.RunningCount != 1 || snap.BlockedCount != 0 {
		t.Fatalf("expected 1 running and 0 blocked session after active sync, got running=%d blocked=%d", snap.RunningCount, snap.BlockedCount)
	}
	if snap.LastEvent != protocol.EventActivity {
		t.Fatalf("expected LastEvent=%q, got %q", protocol.EventActivity, snap.LastEvent)
	}

	// Verify active user still gets `{}` when daemon is completely offline.
	var offlineOut bytes.Buffer
	hooks.Run(context.Background(), "pre-tool", strings.NewReader(samplePreToolStdin), &offlineOut, hooks.RunnerConfig{
		ServerURL:     "http://127.0.0.1:1", // closed port
		IdleThreshold: 90 * time.Second,
		NotifyTimeout: 50 * time.Millisecond,
		Detector: presence.StaticDetector{
			Status: presence.Status{IdleDuration: 0, ScreenLocked: false},
		},
	})
	offlineObj := assertSingleValidJSONObject(t, offlineOut.String())
	if len(offlineObj) != 0 {
		t.Fatalf("expected `{}` when active even if daemon is offline, got %v", offlineObj)
	}
}

// 2. Idle-user WebSocket-to-hook approval round-trip (Allow, Deny, Screen-Lock trigger, and Stop notification).
func TestIdleUserWebSocketApprovalRoundTrip(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	daemon := server.New(server.Config{
		Token:           token,
		ApprovalTimeout: 5 * time.Second,
	})
	defer daemon.Shutdown()

	ts := httptest.NewServer(daemon.Handler())
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"

	// Unauthenticated WebSocket connection must be rejected.
	if badConn, err := ws.Dial(wsURL, "wrong-token", time.Second); err == nil {
		_ = badConn.Close()
		t.Fatalf("expected WebSocket dial with invalid bearer token to fail")
	}

	// Connect authenticated companion client.
	companion, err := ws.Dial(wsURL, token, 2*time.Second)
	if err != nil {
		t.Fatalf("failed to dial authenticated companion WebSocket: %v", err)
	}
	defer companion.Close()

	readNextState := func() protocol.AgentState {
		t.Helper()
		raw, err := companion.ReadText()
		if err != nil {
			t.Fatalf("failed reading WebSocket frame: %v", err)
		}
		var env protocol.WsEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("invalid WsEnvelope JSON: %v", err)
		}
		if env.Type != "agent_state" || env.State == nil {
			t.Fatalf("expected agent_state envelope, got %+v", env)
		}
		return *env.State
	}

	// Initial sync snapshot upon connection.
	initState := readNextState()
	if initState.RunningCount != 0 || initState.BlockedCount != 0 {
		t.Fatalf("expected empty initial state, got %+v", initState)
	}

	// Launch idle PreToolUse hook in background goroutine; it must block until watch taps Allow.
	type hookResult struct {
		stdout string
	}
	resCh := make(chan hookResult, 1)
	go func() {
		var out bytes.Buffer
		hooks.Run(context.Background(), "pre-tool", strings.NewReader(samplePreToolStdin), &out, hooks.RunnerConfig{
			ServerURL:       ts.URL,
			IdleThreshold:   90 * time.Second,
			ApprovalTimeout: 5 * time.Second,
			Detector: presence.StaticDetector{
				Status: presence.Status{
					IdleDuration: 125 * time.Second, // >= 90s away from desk
					ScreenLocked: false,
				},
			},
		})
		resCh <- hookResult{stdout: out.String()}
	}()

	// Companion receives BLOCKED triage state over WebSocket.
	blockedState := readNextState()
	if blockedState.BlockedCount != 1 || len(blockedState.PendingApprovals) != 1 {
		t.Fatalf("expected 1 blocked pending approval, got %+v", blockedState)
	}
	if blockedState.LastEvent != protocol.EventBlocked {
		t.Fatalf("expected LastEvent=%q, got %q", protocol.EventBlocked, blockedState.LastEvent)
	}
	pa := blockedState.PendingApprovals[0]
	if pa.WorkspaceName != "agy-watch" || pa.ToolName != "run_command" || pa.Summary != "rm -rf build && make release" {
		t.Fatalf("unexpected triage card fields: %+v", pa)
	}

	// Watch taps "Allow" -> companion relays decision over WebSocket.
	if err := companion.WriteJSON(protocol.WsEnvelope{
		Type: "decision",
		Decision: &protocol.ApprovalDecision{
			RequestID:      pa.RequestID,
			ConversationID: pa.ConversationID,
			Decision:       "allow",
		},
	}); err != nil {
		t.Fatalf("failed sending approval decision over WebSocket: %v", err)
	}

	// Companion receives RESOLVED state (session returns to RUNNING).
	resolvedState := readNextState()
	if resolvedState.BlockedCount != 0 || resolvedState.RunningCount != 1 {
		t.Fatalf("expected 0 blocked, 1 running after allow, got %+v", resolvedState)
	}

	// Blocked hook finishes with `{"decision":"allow","permissionOverrides":["command(...)"]}`.
	select {
	case res := <-resCh:
		obj := assertSingleValidJSONObject(t, res.stdout)
		if obj["decision"] != "allow" {
			t.Fatalf("expected decision=allow, got %v", obj)
		}
		overrides, ok := obj["permissionOverrides"].([]interface{})
		if !ok || len(overrides) != 1 || overrides[0] != "command(rm -rf build && make release)" {
			t.Fatalf("expected scoped permissionOverrides for run_command, got %v", obj["permissionOverrides"])
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for pre-tool hook to unblock after allow")
	}

	// Also verify explicit "Deny" tap from watch when screen is locked (even if idle < 90s).
	denyCh := make(chan hookResult, 1)
	go func() {
		var out bytes.Buffer
		hooks.Run(context.Background(), "pre-tool", strings.NewReader(samplePreToolStdin), &out, hooks.RunnerConfig{
			ServerURL:       ts.URL,
			IdleThreshold:   90 * time.Second,
			ApprovalTimeout: 5 * time.Second,
			Detector: presence.StaticDetector{
				Status: presence.Status{
					IdleDuration: 5 * time.Second,
					ScreenLocked: true, // Locked screen triggers watch triage immediately
				},
			},
		})
		denyCh <- hookResult{stdout: out.String()}
	}()

	lockedBlocked := readNextState()
	if len(lockedBlocked.PendingApprovals) != 1 {
		t.Fatalf("expected blocked approval when screen locked, got %+v", lockedBlocked)
	}
	if err := companion.WriteJSON(protocol.ApprovalDecision{
		RequestID: lockedBlocked.PendingApprovals[0].RequestID,
		Decision:  "deny",
		Reason:    "Rejected from Watch",
	}); err != nil {
		t.Fatalf("failed sending deny decision: %v", err)
	}
	_ = readNextState() // resolved state

	select {
	case res := <-denyCh:
		obj := assertSingleValidJSONObject(t, res.stdout)
		if obj["decision"] != "deny" || obj["reason"] != "Rejected from Watch" {
			t.Fatalf("expected decision=deny with custom reason, got %v", obj)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for pre-tool hook to unblock after deny")
	}

	// Verify `stop` hook while idle clears session and sends lightweight "Task finished" notification.
	var stopOut bytes.Buffer
	hooks.Run(context.Background(), "stop", strings.NewReader(`{"conversationId":"conv-alpha-01","workspacePaths":["/home/dev/agy-watch"]}`), &stopOut, hooks.RunnerConfig{
		ServerURL:     ts.URL,
		IdleThreshold: 90 * time.Second,
		Detector: presence.StaticDetector{
			Status: presence.Status{IdleDuration: 150 * time.Second},
		},
	})
	stopObj := assertSingleValidJSONObject(t, stopOut.String())
	if len(stopObj) != 0 {
		t.Fatalf("expected `{}` from stop hook, got %v", stopObj)
	}

	stopState := readNextState()
	if stopState.RunningCount != 0 || stopState.BlockedCount != 0 || len(stopState.Sessions) != 0 {
		t.Fatalf("expected sessions cleared on stop, got %+v", stopState)
	}
	if stopState.LastEvent != protocol.EventTaskFinished || !strings.Contains(stopState.LastNotification, "Task finished") {
		t.Fatalf("expected TASK_FINISHED notification on idle stop, got event=%q notif=%q", stopState.LastEvent, stopState.LastNotification)
	}
}

// 3. Fail-closed `deny` on timeout, malformed input, daemon unreachable, HTTP 500, and mid-flight daemon disconnect.
func TestFailClosedSafety(t *testing.T) {
	idleDetector := presence.StaticDetector{
		Status: presence.Status{
			IdleDuration: 180 * time.Second,
			ScreenLocked: true,
		},
	}

	assertFailClosed := func(t *testing.T, rawStdout string) {
		t.Helper()
		obj := assertSingleValidJSONObject(t, rawStdout)
		if obj["decision"] != "deny" {
			t.Fatalf("expected fail-closed decision=\"deny\", got %v", obj)
		}
		if obj["reason"] != "Watch approval timed out" {
			t.Fatalf("expected reason=\"Watch approval timed out\", got %v", obj["reason"])
		}
	}

	t.Run("watch approval timeout", func(t *testing.T) {
		daemon := server.New(server.Config{
			Token:           "token-timeout-test-0123456789abcdef",
			ApprovalTimeout: 80 * time.Millisecond,
		})
		defer daemon.Shutdown()
		ts := httptest.NewServer(daemon.Handler())
		defer ts.Close()

		var stdout bytes.Buffer
		hooks.Run(context.Background(), "pre-tool", strings.NewReader(samplePreToolStdin), &stdout, hooks.RunnerConfig{
			ServerURL:       ts.URL,
			IdleThreshold:   90 * time.Second,
			ApprovalTimeout: 250 * time.Millisecond,
			Detector:        idleDetector,
		})
		assertFailClosed(t, stdout.String())
	})

	t.Run("malformed stdin payloads", func(t *testing.T) {
		for _, bad := range []string{"", "   ", "{broken-json", "[]", "null"} {
			var stdout bytes.Buffer
			hooks.Run(context.Background(), "pre-tool", strings.NewReader(bad), &stdout, hooks.RunnerConfig{
				ServerURL: "http://127.0.0.1:8765",
				Detector:  presence.StaticDetector{Status: presence.Status{IdleDuration: 0}}, // Even if active, malformed stdin fails closed!
			})
			assertFailClosed(t, stdout.String())
		}
	})

	t.Run("daemon unreachable", func(t *testing.T) {
		var stdout bytes.Buffer
		hooks.Run(context.Background(), "pre-tool", strings.NewReader(samplePreToolStdin), &stdout, hooks.RunnerConfig{
			ServerURL:       "http://127.0.0.1:1",
			ApprovalTimeout: 200 * time.Millisecond,
			Detector:        idleDetector,
		})
		assertFailClosed(t, stdout.String())
	})

	t.Run("daemon error status", func(t *testing.T) {
		errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "internal error", http.StatusInternalServerError)
		}))
		defer errSrv.Close()

		var stdout bytes.Buffer
		hooks.Run(context.Background(), "pre-tool", strings.NewReader(samplePreToolStdin), &stdout, hooks.RunnerConfig{
			ServerURL:       errSrv.URL,
			ApprovalTimeout: 500 * time.Millisecond,
			Detector:        idleDetector,
		})
		assertFailClosed(t, stdout.String())
	})

	t.Run("daemon shutdown mid-approval", func(t *testing.T) {
		daemon := server.New(server.Config{
			Token:           "token-shutdown-test-0123456789abcdef",
			ApprovalTimeout: 10 * time.Second,
		})
		ts := httptest.NewServer(daemon.Handler())
		defer ts.Close()

		done := make(chan string, 1)
		go func() {
			var stdout bytes.Buffer
			hooks.Run(context.Background(), "pre-tool", strings.NewReader(samplePreToolStdin), &stdout, hooks.RunnerConfig{
				ServerURL:       ts.URL,
				ApprovalTimeout: 5 * time.Second,
				Detector:        idleDetector,
			})
			done <- stdout.String()
		}()

		// Wait until daemon records blocked session, then shut down daemon abruptly.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if daemon.Snapshot().BlockedCount == 1 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		daemon.Shutdown()

		select {
		case out := <-done:
			assertFailClosed(t, out)
		case <-time.After(2 * time.Second):
			t.Fatalf("expected daemon shutdown to fail-close pending hook immediately")
		}
	})
}
