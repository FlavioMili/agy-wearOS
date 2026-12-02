package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/agy-watch/agy-watch/daemon/internal/presence"
	"github.com/agy-watch/agy-watch/daemon/internal/protocol"
)

const (
	// DefaultApprovalTimeout is the 290s client block limit (10s inside Antigravity's 300s PreToolUse timeout).
	DefaultApprovalTimeout = 290 * time.Second
	defaultNotifyTimeout   = 200 * time.Millisecond
	maxStdinBytes          = 4 << 20 // 4 MiB
)

// RunnerConfig configures `agy-watch hook <event>` execution.
type RunnerConfig struct {
	ServerURL       string
	IdleThreshold   time.Duration
	ApprovalTimeout time.Duration
	NotifyTimeout   time.Duration
	ActiveDecision  string // "" -> `{}` (no opinion); "ask" -> `{"decision":"ask"}` for Antigravity 2.0 desktop
	Detector        presence.Detector
	HTTPClient      *http.Client
}

// Run executes the requested hook event, reading Antigravity's camelCase JSON envelope from r
// and writing guaranteed-valid single-object JSON to w on every code path.
func Run(ctx context.Context, event string, r io.Reader, w io.Writer, cfg RunnerConfig) {
	normalizedEvent := normalizeEvent(event)
	isPreTool := normalizedEvent == "pre-tool"

	var once sync.Once
	emit := func(out protocol.HookOutput) {
		once.Do(func() {
			line := append(out.MarshalSingleLine(), '\n')
			_, _ = w.Write(line)
		})
	}

	// Panic safety net: fail closed on pre-tool, no-opinion `{}` on informational events.
	defer func() {
		if rec := recover(); rec != nil {
			if isPreTool {
				emit(protocol.DenyOutput("Watch approval timed out"))
			} else {
				emit(protocol.NoOpinionOutput())
			}
		}
	}()

	if cfg.ServerURL == "" {
		cfg.ServerURL = "http://127.0.0.1:8765"
	}
	cfg.ServerURL = strings.TrimRight(cfg.ServerURL, "/")
	if cfg.IdleThreshold <= 0 {
		cfg.IdleThreshold = presence.DefaultIdleThreshold
	}
	if cfg.ApprovalTimeout <= 0 {
		cfg.ApprovalTimeout = DefaultApprovalTimeout
	}
	if cfg.NotifyTimeout <= 0 {
		cfg.NotifyTimeout = defaultNotifyTimeout
	}
	if cfg.Detector == nil {
		cfg.Detector = presence.NewDetector()
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{}
	}

	input, ok := decodeHookStdin(r)
	if !ok {
		if isPreTool {
			emit(protocol.DenyOutput("Watch approval timed out"))
		} else {
			emit(protocol.NoOpinionOutput())
		}
		return
	}

	convID := strings.TrimSpace(input.ConversationID)
	if convID == "" {
		convID = "default-session"
	}
	wsPath, wsName := input.ResolveWorkspace()

	switch normalizedEvent {
	case "session-start":
		notifyAsync(ctx, cfg, "/api/v1/hook/session-start", protocol.HookCallbackRequest{
			Event:          "session-start",
			ConversationID: convID,
			WorkspaceName:  wsName,
			WorkspacePath:  wsPath,
		})
		emit(protocol.NoOpinionOutput())

	case "stop":
		status, err := cfg.Detector.Detect(ctx)
		isIdle := err == nil && status.IsAway(cfg.IdleThreshold)
		notifyAsync(ctx, cfg, "/api/v1/hook/stop", protocol.HookCallbackRequest{
			Event:          "stop",
			ConversationID: convID,
			WorkspaceName:  wsName,
			WorkspacePath:  wsPath,
			UserIdle:       isIdle,
		})
		emit(protocol.NoOpinionOutput())

	case "pre-tool":
		status, err := cfg.Detector.Detect(ctx)
		// Fail closed if presence probing errors out; otherwise check 90s idle / lock threshold
		// OR check if user toggled "Always route to Watch" on their phone.
		isAway := err != nil || status.IsAway(cfg.IdleThreshold)
		if !isAway && isWatchAlwaysEnabled(ctx, cfg) {
			isAway = true
		}
		toolName, summary := protocol.SummarizeToolCall(input.ToolCall, wsPath)

		if !isAway {
			// User is at desk: emit `{}` immediately after firing a bounded loopback telemetry update.
			done := make(chan struct{})
			go func() {
				defer close(done)
				notifyAsync(ctx, cfg, "/api/v1/hook/activity", protocol.HookCallbackRequest{
					Event:          "activity",
					ConversationID: convID,
					WorkspaceName:  wsName,
					WorkspacePath:  wsPath,
					ToolName:       toolName,
					Summary:        summary,
					UserIdle:       false,
				})
			}()
			if dec := strings.TrimSpace(cfg.ActiveDecision); dec != "" {
				emit(protocol.HookOutput{Decision: dec})
			} else {
				emit(protocol.NoOpinionOutput())
			}
			<-done
			return
		}

		// User is away from desk (idle >= 90s or screen locked) or watchAlways enabled: block up to 290s.
		out := requestWatchApproval(ctx, cfg, protocol.HookCallbackRequest{
			Event:          "pre-tool",
			ConversationID: convID,
			WorkspaceName:  wsName,
			WorkspacePath:  wsPath,
			ToolName:       toolName,
			Summary:        summary,
			UserIdle:       true,
		})
		if out.Decision == "allow" {
			out.PermissionOverrides = protocol.BuildPermissionOverrides(input.ToolCall)
		}
		emit(out)

	default:
		// Unknown event: emit `{}` so non-gated hooks stay harmless.
		emit(protocol.NoOpinionOutput())
	}
}

func normalizeEvent(event string) string {
	switch strings.ToLower(strings.TrimSpace(event)) {
	case "session-start", "sessionstart", "session_start":
		return "session-start"
	case "pre-tool", "pretooluse", "pre_tool_use", "pre-tool-use":
		return "pre-tool"
	case "stop":
		return "stop"
	default:
		return strings.ToLower(strings.TrimSpace(event))
	}
}

func decodeHookStdin(r io.Reader) (protocol.HookInput, bool) {
	if r == nil {
		return protocol.HookInput{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxStdinBytes))
	if err != nil {
		return protocol.HookInput{}, false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return protocol.HookInput{}, false
	}
	var input protocol.HookInput
	if err := json.Unmarshal(trimmed, &input); err != nil {
		return protocol.HookInput{}, false
	}
	return input, true
}

func isWatchAlwaysEnabled(parent context.Context, cfg RunnerConfig) bool {
	reqCtx, cancel := context.WithTimeout(parent, cfg.NotifyTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cfg.ServerURL+"/api/v1/state", nil)
	if err != nil {
		return false
	}
	resp, err := cfg.HTTPClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var state protocol.AgentState
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&state); err != nil {
		return false
	}
	return state.WatchAlways
}

func notifyAsync(parent context.Context, cfg RunnerConfig, endpoint string, payload protocol.HookCallbackRequest) {
	reqCtx, cancel := context.WithTimeout(parent, cfg.NotifyTimeout)
	defer cancel()

	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.ServerURL+endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cfg.HTTPClient.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

func requestWatchApproval(parent context.Context, cfg RunnerConfig, payload protocol.HookCallbackRequest) protocol.HookOutput {
	reqCtx, cancel := context.WithTimeout(parent, cfg.ApprovalTimeout)
	defer cancel()

	body, err := json.Marshal(payload)
	if err != nil {
		return protocol.DenyOutput("Watch approval timed out")
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.ServerURL+"/api/v1/hook/pre-tool", bytes.NewReader(body))
	if err != nil {
		return protocol.DenyOutput("Watch approval timed out")
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := cfg.HTTPClient.Do(req)
	if err != nil {
		return protocol.DenyOutput("Watch approval timed out")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return protocol.DenyOutput("Watch approval timed out")
	}

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return protocol.DenyOutput("Watch approval timed out")
	}

	var out protocol.HookOutput
	if err := json.Unmarshal(bytes.TrimSpace(respBytes), &out); err != nil {
		return protocol.DenyOutput("Watch approval timed out")
	}

	switch strings.ToLower(strings.TrimSpace(out.Decision)) {
	case "allow":
		return protocol.AllowOutput()
	case "deny":
		return protocol.DenyOutput(out.Reason)
	default:
		// Fail closed if daemon returned empty or unrecognized decision while user is idle.
		return protocol.DenyOutput("Watch approval timed out")
	}
}
