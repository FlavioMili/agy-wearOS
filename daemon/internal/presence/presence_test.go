package presence_test

import (
	"testing"
	"time"

	"github.com/agy-watch/agy-watch/daemon/internal/presence"
)

func TestIsAwayThresholds(t *testing.T) {
	active := presence.Status{IdleDuration: 14 * time.Second, ScreenLocked: false}
	if active.IsAway(presence.DefaultIdleThreshold) {
		t.Fatalf("expected 14s unlocked user to be at desk")
	}

	idleBoundary := presence.Status{IdleDuration: 15 * time.Second, ScreenLocked: false}
	if !idleBoundary.IsAway(presence.DefaultIdleThreshold) {
		t.Fatalf("expected 15s idle user to be away from desk")
	}

	lockedShortIdle := presence.Status{IdleDuration: 2 * time.Second, ScreenLocked: true}
	if !lockedShortIdle.IsAway(presence.DefaultIdleThreshold) {
		t.Fatalf("expected locked screen to be away from desk regardless of idle timer")
	}
}

func TestPlatformParsers(t *testing.T) {
	ioregIdle := `    | |   "HIDIdleTime" = 95000000000`
	dur, ok := presence.ParseDarwinHIDIdle(ioregIdle)
	if !ok || dur != 95*time.Second {
		t.Fatalf("expected 95s from ioreg HIDIdleTime, got ok=%v dur=%v", ok, dur)
	}

	ioregLocked := `<dict><key>CGSSessionScreenIsLocked</key><true/></dict>`
	if !presence.ParseDarwinScreenLocked(ioregLocked) {
		t.Fatalf("expected ParseDarwinScreenLocked=true")
	}

	mutter := `(uint64 104500,)`
	mdur, ok := presence.ParseMutterIdleMillis(mutter)
	if !ok || mdur != 104500*time.Millisecond {
		t.Fatalf("expected 104.5s from Mutter IdleMonitor, got ok=%v dur=%v", ok, mdur)
	}

	loginctl := "LockedHint=no\nIdleHint=yes\nIdleSinceHint=1000000000\n"
	locked, ldur, hasIdle := presence.ParseLoginctlProps(loginctl, 1120000000)
	if locked || !hasIdle || ldur != 120*time.Second {
		t.Fatalf("unexpected loginctl parse: locked=%v hasIdle=%v dur=%v", locked, hasIdle, ldur)
	}
}
