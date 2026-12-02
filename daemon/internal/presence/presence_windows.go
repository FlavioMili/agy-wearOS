//go:build windows

package presence

import (
	"context"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                     = syscall.NewLazyDLL("user32.dll")
	kernel32                   = syscall.NewLazyDLL("kernel32.dll")
	procGetLastInputInfo       = user32.NewProc("GetLastInputInfo")
	procOpenInputDesktop       = user32.NewProc("OpenInputDesktop")
	procCloseDesktop           = user32.NewProc("CloseDesktop")
	procGetUserObjectInfoW     = user32.NewProc("GetUserObjectInformationW")
	procGetTickCount           = kernel32.NewProc("GetTickCount")
)

const (
	desktopSwitchDesktop = 0x0100
	uoiName              = 2
)

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

func detectOS(_ context.Context) (Status, error) {
	status := Status{Source: "windows"}

	if isWindowsDesktopLocked() {
		status.ScreenLocked = true
		status.Source = "windows:desktop-locked"
		return status, nil
	}

	var lii lastInputInfo
	lii.cbSize = uint32(unsafe.Sizeof(lii))
	ret, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii)))
	if ret != 0 {
		tick, _, _ := procGetTickCount.Call()
		elapsedMillis := uint32(tick) - lii.dwTime
		status.IdleDuration = time.Duration(elapsedMillis) * time.Millisecond
		status.Source = "windows:lastinputinfo"
	}

	return status, nil
}

func isWindowsDesktopLocked() bool {
	hDesk, _, _ := procOpenInputDesktop.Call(0, 0, desktopSwitchDesktop)
	if hDesk == 0 {
		// When Winlogon owns the active desktop (locked workstation), OpenInputDesktop fails.
		return true
	}
	defer procCloseDesktop.Call(hDesk)

	buf := make([]uint16, 256)
	var needed uint32
	ret, _, _ := procGetUserObjectInfoW.Call(
		hDesk,
		uoiName,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&needed)),
	)
	if ret == 0 {
		return false
	}
	name := syscall.UTF16ToString(buf)
	return name != "" && !strings.EqualFold(name, "Default")
}
