//go:build linux

package presence

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

func detectOS(ctx context.Context) (Status, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	var status Status
	status.Source = "linux"

	// 1. Check systemd-logind session state (works on Wayland, X11, and TTY).
	sessionTarget := strings.TrimSpace(os.Getenv("XDG_SESSION_ID"))
	if sessionTarget == "" {
		sessionTarget = "auto"
	}
	if out, err := runCmd(probeCtx, "loginctl", "show-session", sessionTarget, "-p", "LockedHint", "-p", "IdleHint", "-p", "IdleSinceHint"); err == nil {
		nowUSec := uint64(time.Now().UnixMicro())
		locked, idleDur, hasIdle := ParseLoginctlProps(out, nowUSec)
		status.ScreenLocked = locked
		if locked {
			status.Source = "linux:loginctl-locked"
			return status, nil
		}
		if hasIdle {
			status.IdleDuration = idleDur
			status.Source = "linux:loginctl-idle"
		}
	}

	// 2. Check GNOME / freedesktop ScreenSaver D-Bus lock state if not already marked locked.
	if !status.ScreenLocked {
		for _, dest := range []string{"org.gnome.ScreenSaver", "org.freedesktop.ScreenSaver"} {
			objPath := "/" + strings.ReplaceAll(dest, ".", "/")
			if out, err := runCmd(probeCtx, "gdbus", "call", "--session", "--dest", dest, "--object-path", objPath, "--method", dest+".GetActive"); err == nil {
				if strings.Contains(strings.ToLower(out), "true") {
					status.ScreenLocked = true
					status.Source = "linux:dbus-screensaver"
					return status, nil
				}
			}
		}
	}

	// 3. Query Mutter IdleMonitor over D-Bus (accurate to milliseconds on GNOME Wayland/X11).
	if out, err := runCmd(probeCtx, "gdbus", "call", "--session",
		"--dest", "org.gnome.Mutter.IdleMonitor",
		"--object-path", "/org/gnome/Mutter/IdleMonitor/Core",
		"--method", "org.gnome.Mutter.IdleMonitor.GetIdletime"); err == nil {
		if dur, ok := ParseMutterIdleMillis(out); ok {
			status.IdleDuration = dur
			status.Source = "linux:mutter"
			return status, nil
		}
	}

	// 4. Fallback to X11 idle utilities (`xprintidle` or `xssstate -i`).
	if out, err := runCmd(probeCtx, "xprintidle"); err == nil {
		if dur, ok := ParsePlainMillis(out); ok {
			status.IdleDuration = dur
			status.Source = "linux:xprintidle"
			return status, nil
		}
	}
	if out, err := runCmd(probeCtx, "xssstate", "-i"); err == nil {
		if dur, ok := ParsePlainMillis(out); ok {
			status.IdleDuration = dur
			status.Source = "linux:xssstate"
			return status, nil
		}
	}

	return status, nil
}

func runCmd(ctx context.Context, name string, args ...string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
