package island

import (
	"os"
	"unsafe"

	"dynamicisland/internal/screenrec"
	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

type recordWindowList struct {
	monitor, display mygo.Rectangle
	shell            uintptr
	targets          []screenrec.Rect
}

var (
	isIconic         = user32.NewProc("IsIconic")
	enumRecordWindow = windows.NewCallback(func(hwnd windows.HWND, param unsafe.Pointer) uintptr {
		list := (*recordWindowList)(param)
		if uintptr(hwnd) == list.shell || !windows.IsWindowVisible(hwnd) {
			return 1
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == uint32(os.Getpid()) {
			return 1
		}
		if minimized, _, _ := isIconic.Call(uintptr(hwnd)); minimized != 0 {
			return 1
		}
		const gwlExStyle, wsExToolWindow = ^uintptr(19), 0x80
		if style, _, _ := getWindowLong.Call(uintptr(hwnd), gwlExStyle); style&wsExToolWindow != 0 {
			return 1
		}
		const dwmwaCloaked = 14
		var cloaked uint32
		dwmGetWindowAttribute.Call(uintptr(hwnd), dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
		if cloaked != 0 {
			return 1
		}
		var class [256]uint16
		windows.GetClassName(hwnd, &class[0], int32(len(class)))
		switch windows.UTF16ToString(class[:]) {
		case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
			return 1
		}
		if rect := recordWindowRect(windowFrameBounds(uintptr(hwnd)), list.monitor, list.display); rect.Valid() {
			list.targets = append(list.targets, rect)
		}
		return 1
	})
)

func recordWindowTargets(display mygo.Display) []screenrec.Rect {
	list := recordWindowList{monitor: monitorBounds(uintptr(display.ID)), display: display.Bounds}
	list.shell, _, _ = getShellWindow.Call()
	windows.EnumWindows(enumRecordWindow, unsafe.Pointer(&list))
	return list.targets
}
