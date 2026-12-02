package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultHooksConfigPath returns `~/.gemini/config/hooks.json`.
func DefaultHooksConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gemini", "config", "hooks.json"), nil
}

// PreToolMatcher matches command execution and file mutation tools in Antigravity.
const PreToolMatcher = "run_command|write_to_file|replace_file_content|multi_replace_file_content"

// HookCommandHandler represents a single command entry in Antigravity's hooks.json.
type HookCommandHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// HookMatcherGroup wraps tool-scoped handlers with a regex matcher.
type HookMatcherGroup struct {
	Matcher string               `json:"matcher"`
	Hooks   []HookCommandHandler `json:"hooks"`
}

// AgyWatchHookSpec matches the exact Antigravity lifecycle hook schema for agy-watch.
type AgyWatchHookSpec struct {
	SessionStart []HookCommandHandler `json:"SessionStart"`
	PreToolUse   []HookMatcherGroup   `json:"PreToolUse"`
	Stop         []HookCommandHandler `json:"Stop"`
}

// BuildHookSpec constructs the canonical `"agy-watch"` entry for hooks.json.
func BuildHookSpec(binaryCmd string) AgyWatchHookSpec {
	bin := strings.TrimSpace(binaryCmd)
	if bin == "" {
		bin = "agy-watch"
	}
	return AgyWatchHookSpec{
		SessionStart: []HookCommandHandler{
			{
				Type:    "command",
				Command: bin + " hook session-start",
				Timeout: 5,
			},
		},
		PreToolUse: []HookMatcherGroup{
			{
				Matcher: PreToolMatcher,
				Hooks: []HookCommandHandler{
					{
						Type:    "command",
						Command: bin + " hook pre-tool",
						Timeout: 300,
					},
				},
			},
		},
		Stop: []HookCommandHandler{
			{
				Type:    "command",
				Command: bin + " hook stop",
				Timeout: 10,
			},
		},
	}
}

// Install safely merges the `"agy-watch"` hook specification into targetPath
// while preserving any other existing named hook configurations.
func Install(targetPath string, binaryCmd string) error {
	if strings.TrimSpace(targetPath) == "" {
		var err error
		targetPath, err = DefaultHooksConfigPath()
		if err != nil {
			return err
		}
	}

	topLevel := make(map[string]json.RawMessage)
	if existing, err := os.ReadFile(targetPath); err == nil {
		trimmed := bytes.TrimSpace(existing)
		if len(trimmed) > 0 {
			if err := json.Unmarshal(trimmed, &topLevel); err != nil {
				return fmt.Errorf("hooks: existing %s contains invalid JSON: %w", targetPath, err)
			}
			if topLevel == nil {
				return fmt.Errorf("hooks: existing %s must be a JSON object", targetPath)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("hooks: failed to read %s: %w", targetPath, err)
	}

	entryBytes, err := json.Marshal(BuildHookSpec(binaryCmd))
	if err != nil {
		return err
	}
	topLevel["agy-watch"] = entryBytes

	formatted, err := json.MarshalIndent(topLevel, "", "  ")
	if err != nil {
		return err
	}
	formatted = append(formatted, '\n')

	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("hooks: failed to create directory %s: %w", dir, err)
	}

	perm := os.FileMode(0o644)
	if st, err := os.Stat(targetPath); err == nil {
		perm = st.Mode().Perm()
	}

	tmpPath := targetPath + ".tmp"
	if err := os.WriteFile(tmpPath, formatted, perm); err != nil {
		return fmt.Errorf("hooks: failed to write temporary file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("hooks: failed to atomically replace %s: %w", targetPath, err)
	}
	return nil
}
