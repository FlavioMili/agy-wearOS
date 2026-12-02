package hooks_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/agy-watch/agy-watch/daemon/internal/hooks"
)

func TestInstallMergesWithoutClobberingExistingHooks(t *testing.T) {
	dir := t.TempDir()
	hooksPath := filepath.Join(dir, ".gemini", "config", "hooks.json")

	if err := os.MkdirAll(filepath.Dir(hooksPath), 0o755); err != nil {
		t.Fatal(err)
	}

	existing := `{
  "lint-checker": {
    "PostToolUse": [
      {
        "matcher": "run_command",
        "hooks": [
          {
            "type": "command",
            "command": "./scripts/lint.sh",
            "timeout": 10
          }
        ]
      }
    ]
  }
}`
	if err := os.WriteFile(hooksPath, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := hooks.Install(hooksPath, "agy-watch"); err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	mergedBytes, err := os.ReadFile(hooksPath)
	if err != nil {
		t.Fatal(err)
	}

	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(mergedBytes, &parsed); err != nil {
		t.Fatalf("merged hooks.json is invalid JSON: %v", err)
	}

	if _, ok := parsed["lint-checker"]; !ok {
		t.Fatalf("expected existing lint-checker entry to be preserved")
	}

	var spec hooks.AgyWatchHookSpec
	if err := json.Unmarshal(parsed["agy-watch"], &spec); err != nil {
		t.Fatalf("failed decoding agy-watch spec: %v", err)
	}

	if len(spec.SessionStart) != 1 || spec.SessionStart[0].Command != "agy-watch hook session-start" || spec.SessionStart[0].Timeout != 5 {
		t.Fatalf("unexpected SessionStart spec: %+v", spec.SessionStart)
	}
	if len(spec.PreToolUse) != 1 ||
		spec.PreToolUse[0].Matcher != "run_command|write_to_file|replace_file_content|multi_replace_file_content" ||
		len(spec.PreToolUse[0].Hooks) != 1 ||
		spec.PreToolUse[0].Hooks[0].Command != "agy-watch hook pre-tool" ||
		spec.PreToolUse[0].Hooks[0].Timeout != 300 {
		t.Fatalf("unexpected PreToolUse spec: %+v", spec.PreToolUse)
	}
	if len(spec.Stop) != 1 || spec.Stop[0].Command != "agy-watch hook stop" || spec.Stop[0].Timeout != 10 {
		t.Fatalf("unexpected Stop spec: %+v", spec.Stop)
	}
}

func TestInstallRefusesCorruptJSON(t *testing.T) {
	dir := t.TempDir()
	hooksPath := filepath.Join(dir, "hooks.json")
	if err := os.WriteFile(hooksPath, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := hooks.Install(hooksPath, "agy-watch"); err == nil {
		t.Fatalf("expected Install to return error on corrupt existing JSON")
	}
}
