//go:build windows

package nowplaying

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	activateUser32              = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows             = activateUser32.NewProc("EnumWindows")
	procIsWindowVisible         = activateUser32.NewProc("IsWindowVisible")
	procIsIconic                = activateUser32.NewProc("IsIconic")
	procShowWindow              = activateUser32.NewProc("ShowWindow")
	procSetForegroundWindow     = activateUser32.NewProc("SetForegroundWindow")
	procGetWindowThreadProcID   = activateUser32.NewProc("GetWindowThreadProcessId")
	procGetWindow               = activateUser32.NewProc("GetWindow")
)

const (
	swRestore = 9
	gwOwner   = 4
)

func normalizeWindowsSource(source string) string {
	s := strings.TrimSpace(source)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return ""
	}
	return s
}

func isWindowsAUMID(source string) bool {
	return strings.Contains(source, "!")
}

// ActivateSource brings the Windows media source application to the foreground.
func ActivateSource(ctx context.Context, source string) error {
	src := normalizeWindowsSource(source)
	if src == "" {
		return errors.New("invalid media source")
	}
	if isWindowsAUMID(src) {
		return exec.CommandContext(ctx, "explorer.exe", `shell:AppsFolder\`+src).Start()
	}
	target := filepath.Base(src)
	if !strings.HasSuffix(strings.ToLower(target), ".exe") {
		target += ".exe"
	}
	hwnd := findTopLevelWindowByExe(target)
	if hwnd == 0 {
		return errors.New("media source window not found")
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		procShowWindow.Call(hwnd, swRestore)
	}
	procSetForegroundWindow.Call(hwnd)
	return nil
}

func findTopLevelWindowByExe(targetExe string) uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if r, _, _ := procIsWindowVisible.Call(hwnd); r == 0 {
			return 1
		}
		if owner, _, _ := procGetWindow.Call(hwnd, gwOwner); owner != 0 {
			return 1
		}
		var pid uint32
		procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			return 1
		}
		if strings.EqualFold(processExeName(pid), targetExe) {
			found = hwnd
			return 0
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return found
}

func processExeName(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 512)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:size]))
}
