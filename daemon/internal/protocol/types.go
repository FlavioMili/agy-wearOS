package protocol

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// SessionStatus represents the lifecycle state of an Antigravity conversation.
type SessionStatus string

const (
	StatusRunning  SessionStatus = "RUNNING"
	StatusBlocked  SessionStatus = "BLOCKED"
	StatusIdle     SessionStatus = "IDLE"
	StatusFinished SessionStatus = "FINISHED"
)

// EventType identifies the latest state transition broadcast to companion clients.
const (
	EventSessionStart = "SESSION_START"
	EventActivity     = "ACTIVITY"
	EventBlocked      = "BLOCKED"
	EventResolved     = "RESOLVED"
	EventTaskFinished = "TASK_FINISHED"
)

// PendingApproval describes a blocked PreToolUse call awaiting user triage on the watch.
type PendingApproval struct {
	RequestID       string `json:"requestId"`
	ConversationID  string `json:"conversationId"`
	WorkspaceName   string `json:"workspaceName"`
	ToolName        string `json:"toolName"`
	Summary         string `json:"summary"`
	CreatedAtUnixMs int64  `json:"createdAtUnixMs"`
	ExpiresAtUnixMs int64  `json:"expiresAtUnixMs"`
}

// ConversationMessage represents a single user or assistant turn readable on phone and watch.
type ConversationMessage struct {
	Role            string `json:"role"` // "user" or "assistant"
	Text            string `json:"text"`
	CreatedAtUnixMs int64  `json:"createdAtUnixMs"`
}

// SessionInfo tracks an active, blocked, or recent Antigravity workspace session.
type SessionInfo struct {
	ConversationID  string                `json:"conversationId"`
	WorkspaceName   string                `json:"workspaceName"`
	WorkspacePath   string                `json:"workspacePath"`
	Title           string                `json:"title,omitempty"`
	Source          string                `json:"source,omitempty"` // "Antigravity App", "Antigravity CLI", "Antigravity IDE"
	Status          SessionStatus         `json:"status"`
	LastToolName    string                `json:"lastToolName,omitempty"`
	UpdatedAtUnixMs int64                 `json:"updatedAtUnixMs"`
	PendingApproval *PendingApproval      `json:"pendingApproval,omitempty"`
	RecentMessages  []ConversationMessage `json:"recentMessages,omitempty"`
}

// AgentState is the canonical state snapshot synced over WebSocket and Wear DataClient (/agent_state).
type AgentState struct {
	RunningCount     int               `json:"runningCount"`
	BlockedCount     int               `json:"blockedCount"`
	WatchAlways      bool              `json:"watchAlways"`
	Sessions         []SessionInfo     `json:"sessions"`
	PendingApprovals []PendingApproval `json:"pendingApprovals"`
	LastEvent        string            `json:"lastEvent"`
	LastNotification string            `json:"lastNotification,omitempty"`
	UpdatedAtUnixMs  int64             `json:"updatedAtUnixMs"`
}

// ApprovalDecision is sent from the watch (/decision) through the phone companion back to the daemon.
type ApprovalDecision struct {
	RequestID      string `json:"requestId"`
	ConversationID string `json:"conversationId,omitempty"`
	Decision       string `json:"decision"` // "allow" or "deny"
	Reason         string `json:"reason,omitempty"`
}

// PromptRequest is sent from the watch (voice/keyboard RemoteInput) through the phone to run a prompt in `agy`.
type PromptRequest struct {
	ConversationID string `json:"conversationId,omitempty"`
	WorkspaceName  string `json:"workspaceName,omitempty"`
	WorkspacePath  string `json:"workspacePath,omitempty"`
	Text           string `json:"text"`
}

// WsEnvelope wraps messages exchanged over the authenticated companion WebSocket.
type WsEnvelope struct {
	Type        string            `json:"type"` // "agent_state", "decision", "set_mode", "prompt", "ping", "pong"
	State       *AgentState       `json:"state,omitempty"`
	Decision    *ApprovalDecision `json:"decision,omitempty"`
	Prompt      *PromptRequest    `json:"prompt,omitempty"`
	WatchAlways *bool             `json:"watchAlways,omitempty"`
}

// PairingPayload is encoded into the ASCII QR code printed by `agy-watch pair`.
type PairingPayload struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// HookInput matches Antigravity's camelCase stdin payload for lifecycle hooks.
type HookInput struct {
	ConversationID string    `json:"conversationId"`
	WorkspacePaths []string  `json:"workspacePaths"`
	Cwd            string    `json:"cwd"`
	HookEventName  string    `json:"hookEventName"`
	LastUserInput  string    `json:"lastUserInput"`
	StepIdx        int       `json:"stepIdx"`
	ToolCall       *ToolCall `json:"toolCall,omitempty"`
}

// ToolCall describes the tool invocation inspected by PreToolUse.
type ToolCall struct {
	ID   string                 `json:"id"`
	Name string                 `json:"name"`
	Args map[string]interface{} `json:"args"`
}

// HookOutput is written to stdout by `agy-watch hook <event>`.
// When Decision is empty, MarshalJSON emits `{}` ("no opinion").
type HookOutput struct {
	Decision            string   `json:"decision,omitempty"`
	Reason              string   `json:"reason,omitempty"`
	PermissionOverrides []string `json:"permissionOverrides,omitempty"`
}

// BuildPermissionOverrides produces a single-call scoped Antigravity permission grant
// (e.g., `command(npm test)`) so approving from the watch bypasses a redundant local TUI prompt.
func BuildPermissionOverrides(tc *ToolCall) []string {
	if tc == nil || len(tc.Args) == 0 {
		return nil
	}
	name := strings.ToLower(strings.TrimSpace(tc.Name))
	switch name {
	case "run_command":
		for _, key := range []string{"CommandLine", "commandLine", "command", "cmd"} {
			if v, ok := stringArg(tc.Args, key); ok && v != "" {
				return []string{"command(" + v + ")"}
			}
		}
	case "write_to_file", "write_file":
		for _, key := range []string{"TargetFile", "targetFile", "Path", "path", "file_path"} {
			if v, ok := stringArg(tc.Args, key); ok && v != "" {
				return []string{"write_file(" + v + ")"}
			}
		}
	case "replace_file_content", "multi_replace_file_content", "edit_file":
		for _, key := range []string{"TargetFile", "targetFile", "Path", "path", "file_path"} {
			if v, ok := stringArg(tc.Args, key); ok && v != "" {
				return []string{"edit_file(" + v + ")"}
			}
		}
	}
	return nil
}

// NoOpinionOutput returns an empty HookOutput that serializes to `{}`.
func NoOpinionOutput() HookOutput {
	return HookOutput{}
}

// DenyOutput returns a fail-closed HookOutput with decision "deny".
func DenyOutput(reason string) HookOutput {
	if strings.TrimSpace(reason) == "" {
		reason = "Watch approval timed out"
	}
	return HookOutput{
		Decision: "deny",
		Reason:   reason,
	}
}

// AllowOutput returns an explicit approval HookOutput.
func AllowOutput() HookOutput {
	return HookOutput{
		Decision: "allow",
	}
}

// MarshalSingleLine serializes HookOutput as a single compact JSON object.
func (o HookOutput) MarshalSingleLine() []byte {
	if o.Decision == "" {
		return []byte("{}")
	}
	b, err := json.Marshal(o)
	if err != nil {
		return []byte(`{"decision":"deny","reason":"Watch approval timed out"}`)
	}
	return b
}

// HookCallbackRequest is sent from `agy-watch hook` to the local `agy-watch serve` HTTP API.
type HookCallbackRequest struct {
	Event          string `json:"event"` // "session-start", "activity", "pre-tool", "stop"
	ConversationID string `json:"conversationId"`
	WorkspaceName  string `json:"workspaceName"`
	WorkspacePath  string `json:"workspacePath"`
	ToolName       string `json:"toolName,omitempty"`
	Summary        string `json:"summary,omitempty"`
	UserIdle       bool   `json:"userIdle"`
}

// ResolveWorkspace extracts a clean workspace path and short display name from HookInput.
func (in HookInput) ResolveWorkspace() (workspacePath string, workspaceName string) {
	for _, p := range in.WorkspacePaths {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			workspacePath = filepath.Clean(trimmed)
			break
		}
	}
	if workspacePath == "" && strings.TrimSpace(in.Cwd) != "" {
		workspacePath = filepath.Clean(strings.TrimSpace(in.Cwd))
	}
	if workspacePath == "" {
		return "", "default"
	}
	base := filepath.Base(workspacePath)
	if base == "." || base == "/" || base == `\` || base == "" {
		base = workspacePath
	}
	return workspacePath, base
}

// SummarizeToolCall builds the compact second line shown on the Pixel Watch triage screen.
func SummarizeToolCall(tc *ToolCall, workspacePath string) (toolName string, summary string) {
	if tc == nil {
		return "unknown_tool", "(no arguments)"
	}
	toolName = strings.TrimSpace(tc.Name)
	if toolName == "" {
		toolName = "unknown_tool"
	}
	if len(tc.Args) == 0 {
		return toolName, "(no arguments)"
	}

	// Command-execution tools
	for _, key := range []string{"CommandLine", "commandLine", "command", "cmd"} {
		if v, ok := stringArg(tc.Args, key); ok && v != "" {
			return toolName, compactString(v, 80)
		}
	}

	// File-mutation tools
	for _, key := range []string{"TargetFile", "targetFile", "Path", "path", "file_path", "filePath"} {
		if v, ok := stringArg(tc.Args, key); ok && v != "" {
			rel := relativizePath(v, workspacePath)
			return toolName, compactString(rel, 80)
		}
	}

	// Fallback: compact JSON representation of args
	raw, err := json.Marshal(tc.Args)
	if err != nil {
		return toolName, "(arguments)"
	}
	return toolName, compactString(string(raw), 80)
}

func stringArg(args map[string]interface{}, key string) (string, bool) {
	val, exists := args[key]
	if !exists || val == nil {
		return "", false
	}
	s, ok := val.(string)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(s), true
}

func relativizePath(target, workspacePath string) string {
	cleanTarget := filepath.Clean(target)
	if workspacePath != "" {
		if rel, err := filepath.Rel(workspacePath, cleanTarget); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return cleanTarget
}

func compactString(s string, maxRunes int) string {
	fields := strings.Fields(s)
	collapsed := strings.Join(fields, " ")
	runes := []rune(collapsed)
	if len(runes) <= maxRunes {
		return collapsed
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}
