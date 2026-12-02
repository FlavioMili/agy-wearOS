package presence

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultIdleThreshold is the away-from-desk idle duration cutoff (15 seconds).
const DefaultIdleThreshold = 15 * time.Second

// Status describes the current user presence on the workstation.
type Status struct {
	IdleDuration time.Duration
	ScreenLocked bool
	Source       string
}

// IsAway returns true when the screen is locked or user input has been idle
// for at least threshold (defaulting to 90s when threshold <= 0).
func (s Status) IsAway(threshold time.Duration) bool {
	if threshold <= 0 {
		threshold = DefaultIdleThreshold
	}
	return s.ScreenLocked || s.IdleDuration >= threshold
}

// Detector probes workstation user activity and lock-screen state.
type Detector interface {
	Detect(ctx context.Context) (Status, error)
}

// StaticDetector returns a fixed presence Status (used in unit tests).
type StaticDetector struct {
	Status Status
	Err    error
}

// Detect implements Detector.
func (d StaticDetector) Detect(_ context.Context) (Status, error) {
	return d.Status, d.Err
}

// OSDetector probes the underlying operating system for idle duration and screen lock state.
type OSDetector struct{}

// NewDetector returns the default cross-platform OS presence detector.
func NewDetector() Detector {
	return OSDetector{}
}

// Detect checks AGY_WATCH_FORCE_STATE first (for testing/simulation) before querying the OS.
func (OSDetector) Detect(ctx context.Context) (Status, error) {
	if forced := strings.ToLower(strings.TrimSpace(os.Getenv("AGY_WATCH_FORCE_STATE"))); forced != "" {
		switch forced {
		case "active":
			return Status{IdleDuration: 0, ScreenLocked: false, Source: "env:active"}, nil
		case "idle":
			return Status{IdleDuration: DefaultIdleThreshold + 10*time.Second, ScreenLocked: false, Source: "env:idle"}, nil
		case "locked":
			return Status{IdleDuration: DefaultIdleThreshold + 10*time.Second, ScreenLocked: true, Source: "env:locked"}, nil
		}
	}
	return detectOS(ctx)
}

var (
	reMacHIDIdleTime = regexp.MustCompile(`"HIDIdleTime"\s*=\s*(\d+)`)
	reMacScreenLock  = regexp.MustCompile(`(?s)<key>CGSSessionScreenIsLocked</key>\s*<true\s*/>|"CGSSessionScreenIsLocked"\s*=\s*(?:Yes|true|1)`)
	reUint64Value    = regexp.MustCompile(`uint64\s+(\d+)`)
)

// ParseDarwinHIDIdle extracts idle duration from `ioreg -c IOHIDSystem` output.
func ParseDarwinHIDIdle(out string) (time.Duration, bool) {
	m := reMacHIDIdleTime.FindStringSubmatch(out)
	if len(m) < 2 {
		return 0, false
	}
	ns, err := strconv.ParseUint(m[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(ns) * time.Nanosecond, true
}

// ParseDarwinScreenLocked inspects `ioreg -n Root -d1 -a` output for CGSSessionScreenIsLocked.
func ParseDarwinScreenLocked(out string) bool {
	return reMacScreenLock.MatchString(out)
}

// ParseMutterIdleMillis parses gdbus `GetIdletime` output like `(uint64 94210,)`.
func ParseMutterIdleMillis(out string) (time.Duration, bool) {
	m := reUint64Value.FindStringSubmatch(out)
	if len(m) < 2 {
		return 0, false
	}
	ms, err := strconv.ParseUint(m[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(ms) * time.Millisecond, true
}

// ParsePlainMillis parses integer milliseconds output such as `xprintidle` or `xssstate -i`.
func ParsePlainMillis(out string) (time.Duration, bool) {
	ms, err := strconv.ParseUint(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(ms) * time.Millisecond, true
}

// ParseLoginctlProps parses `key=value` lines from `loginctl show-session`.
func ParseLoginctlProps(out string, nowUnixMicros uint64) (locked bool, idle time.Duration, hasIdle bool) {
	var idleHint bool
	var idleSinceUSec uint64
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "LockedHint":
			locked = strings.EqualFold(v, "yes") || strings.EqualFold(v, "true") || v == "1"
		case "IdleHint":
			idleHint = strings.EqualFold(v, "yes") || strings.EqualFold(v, "true") || v == "1"
		case "IdleSinceHint":
			if parsed, err := strconv.ParseUint(v, 10, 64); err == nil {
				idleSinceUSec = parsed
			}
		}
	}
	if idleHint {
		if idleSinceUSec > 0 && nowUnixMicros > idleSinceUSec {
			return locked, time.Duration(nowUnixMicros-idleSinceUSec) * time.Microsecond, true
		}
		return locked, DefaultIdleThreshold, true
	}
	return locked, 0, false
}
