package transcript

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/agy-watch/agy-watch/daemon/internal/protocol"
)

const (
	maxSessionsToSync  = 6
	maxMessagesPerConv = 16
	maxMessageRunes    = 4000
	activeWindow       = 5 * time.Minute
	recentWindow       = 24 * time.Hour
)

// RootDir pairs a filesystem brain directory with a human-readable Antigravity product label.
type RootDir struct {
	Path   string
	Source string
}

// DefaultBrainRoots returns the standard Antigravity Desktop App, CLI, and IDE brain directories.
func DefaultBrainRoots() []RootDir {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []RootDir{
		{Path: filepath.Join(home, ".gemini", "antigravity", "brain"), Source: "Antigravity App"},
		{Path: filepath.Join(home, ".gemini", "antigravity-cli", "brain"), Source: "Antigravity CLI"},
		{Path: filepath.Join(home, ".gemini", "antigravity-ide", "brain"), Source: "Antigravity IDE"},
	}
}

type rawStep struct {
	Source    string `json:"source"`
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
	Content   string `json:"content"`
	ToolCalls []struct {
		Name string                 `json:"name"`
		Args map[string]interface{} `json:"args"`
	} `json:"tool_calls"`
}

type candidateFile struct {
	convID  string
	path    string
	source  string
	modTime time.Time
	size    int64
}

// Scanner caches parsed transcript snapshots by (modTime, size) so polling is essentially free.
type Scanner struct {
	roots []RootDir
	cache map[string]cachedEntry
}

type cachedEntry struct {
	modTime time.Time
	size    int64
	session protocol.SessionInfo
}

// NewScanner creates a transcript scanner for the given brain root directories.
func NewScanner(roots []RootDir) *Scanner {
	if len(roots) == 0 {
		roots = DefaultBrainRoots()
	}
	return &Scanner{
		roots: roots,
		cache: make(map[string]cachedEntry),
	}
}

// Scan discovers recently active conversations across Antigravity App, CLI, and IDE.
// Returns the updated list of sessions and whether anything changed since the previous scan.
func (s *Scanner) Scan(now time.Time) ([]protocol.SessionInfo, bool) {
	var found []candidateFile

	for _, root := range s.roots {
		entries, err := os.ReadDir(root.Path)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			convID := entry.Name()
			txPath := filepath.Join(root.Path, convID, ".system_generated", "logs", "transcript.jsonl")
			st, err := os.Stat(txPath)
			if err != nil || st.IsDir() || st.Size() == 0 {
				continue
			}
			if now.Sub(st.ModTime()) > recentWindow {
				continue
			}
			found = append(found, candidateFile{
				convID:  convID,
				path:    txPath,
				source:  root.Source,
				modTime: st.ModTime(),
				size:    st.Size(),
			})
		}
	}

	sort.Slice(found, func(i, j int) bool {
		return found[i].modTime.After(found[j].modTime)
	})
	if len(found) > maxSessionsToSync {
		found = found[:maxSessionsToSync]
	}

	changed := false
	seen := make(map[string]struct{}, len(found))
	sessions := make([]protocol.SessionInfo, 0, len(found))

	for _, cand := range found {
		seen[cand.convID] = struct{}{}
		status := protocol.StatusIdle
		if now.Sub(cand.modTime) <= activeWindow {
			status = protocol.StatusRunning
		}

		if cached, ok := s.cache[cand.convID]; ok && cached.modTime.Equal(cand.modTime) && cached.size == cand.size {
			sess := cached.session
			if sess.Status != status {
				sess.Status = status
				cached.session = sess
				s.cache[cand.convID] = cached
				changed = true
			}
			sessions = append(sessions, sess)
			continue
		}

		parsed, err := ParseTranscriptFile(cand.path, cand.convID, cand.source, cand.modTime, status)
		if err != nil {
			continue
		}
		s.cache[cand.convID] = cachedEntry{
			modTime: cand.modTime,
			size:    cand.size,
			session: parsed,
		}
		sessions = append(sessions, parsed)
		changed = true
	}

	for id := range s.cache {
		if _, ok := seen[id]; !ok {
			delete(s.cache, id)
			changed = true
		}
	}

	return sessions, changed
}

var (
	reUserRequest  = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
	reMarkdownLink = regexp.MustCompile(`\[([^\]]+)\]\((?:file|https?)://[^)]+\)`)
	reFilePathHint = regexp.MustCompile(`/home/[^/\s"']+/(?:Programming|Projects|Code|Repos|Workspace|src|dev)/([^/\s"']+)`)
)

// ParseTranscriptFile parses an Antigravity `transcript.jsonl` into a compact SessionInfo with readable turns.
func ParseTranscriptFile(path, convID, source string, modTime time.Time, status protocol.SessionStatus) (protocol.SessionInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return protocol.SessionInfo{}, err
	}
	defer f.Close()

	var messages []protocol.ConversationMessage
	var workspaceName string
	var lastTool string
	var title string

	scanner := bufio.NewScanner(f)
	// Support large transcript lines up to 2 MiB.
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || line[0] != '{' {
			continue
		}
		var step rawStep
		if err := json.Unmarshal([]byte(line), &step); err != nil {
			continue
		}

		tsMs := parseTimestampMs(step.CreatedAt, modTime)

		if workspaceName == "" {
			if m := reFilePathHint.FindStringSubmatch(line); len(m) >= 2 {
				workspaceName = m[1]
			}
		}

		switch {
		case step.Type == "USER_INPUT" && step.Source == "USER_EXPLICIT":
			clean := extractUserText(step.Content)
			if clean != "" {
				if title == "" {
					title = truncateRunes(collapseLines(clean), 48)
				}
				messages = append(messages, protocol.ConversationMessage{
					Role:            "user",
					Text:            truncateRunes(clean, maxMessageRunes),
					CreatedAtUnixMs: tsMs,
				})
			}

		case step.Type == "PLANNER_RESPONSE" && step.Source == "MODEL":
			if len(step.ToolCalls) > 0 {
				lastTool = step.ToolCalls[len(step.ToolCalls)-1].Name
			}
			clean := cleanAssistantText(step.Content)
			if clean != "" {
				messages = append(messages, protocol.ConversationMessage{
					Role:            "assistant",
					Text:            truncateRunes(clean, maxMessageRunes),
					CreatedAtUnixMs: tsMs,
				})
			}
		}
	}

	if len(messages) > maxMessagesPerConv {
		messages = messages[len(messages)-maxMessagesPerConv:]
	}

	if workspaceName == "" {
		if title != "" {
			workspaceName = truncateRunes(title, 24)
		} else if len(convID) >= 8 {
			workspaceName = "chat-" + convID[:8]
		} else {
			workspaceName = convID
		}
	}

	return protocol.SessionInfo{
		ConversationID:  convID,
		WorkspaceName:   workspaceName,
		Title:           title,
		Source:          source,
		Status:          status,
		LastToolName:    lastTool,
		UpdatedAtUnixMs: modTime.UnixMilli(),
		RecentMessages:  messages,
	}, nil
}

func extractUserText(raw string) string {
	if m := reUserRequest.FindStringSubmatch(raw); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	if strings.Contains(raw, "<SYSTEM_MESSAGE>") {
		return ""
	}
	return strings.TrimSpace(raw)
}

func cleanAssistantText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	// Replace verbose markdown file:// links with their clean label for mobile/watch readability.
	cleaned := reMarkdownLink.ReplaceAllString(trimmed, "$1")
	return strings.TrimSpace(cleaned)
}

func parseTimestampMs(iso string, fallback time.Time) int64 {
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(iso)); err == nil {
		return t.UnixMilli()
	}
	return fallback.UnixMilli()
}

func collapseLines(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 1 {
		return "…"
	}
	return string(runes[:max-1]) + "…"
}
