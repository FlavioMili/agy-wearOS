//go:build darwin

package presence

import (
	"context"
	"os/exec"
	"time"
)

func detectOS(ctx context.Context) (Status, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	status := Status{Source: "darwin"}

	// 1. Check macOS CGSession screen lock flag via ioreg Root plist.
	if out, err := exec.CommandContext(probeCtx, "/usr/sbin/ioreg", "-n", "Root", "-d1", "-a").Output(); err == nil {
		if ParseDarwinScreenLocked(string(out)) {
			status.ScreenLocked = true
			status.Source = "darwin:cgsession-locked"
			return status, nil
		}
	}

	// 2. Read HIDIdleTime (nanoseconds) from IOHIDSystem.
	if out, err := exec.CommandContext(probeCtx, "/usr/sbin/ioreg", "-c", "IOHIDSystem", "-d", "4").Output(); err == nil {
		if idle, ok := ParseDarwinHIDIdle(string(out)); ok {
			status.IdleDuration = idle
			status.Source = "darwin:iohidsystem"
			return status, nil
		}
	}

	return status, nil
}
