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
	targets          []recordWindowTarget
}

var (
	getClientRect        = user32.NewProc("GetClientRect")
	clientToScreen       = user32.NewProc("ClientToScreen")
	childWindowFromPoint = user32.NewProc("ChildWindowFromPointEx")
	isIconic             = user32.NewProc("IsIconic")
	enumRecordWindow     = windows.NewCallback(func(hwnd windows.HWND, param unsafe.Pointer) uintptr {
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
		if _, err := windows.GetClassName(hwnd, &class[0], int32(len(class))); err != nil {
			return 1
		}
		switch windows.UTF16ToString(class[:]) {
		case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
			return 1
		}
		if rect := recordWindowRect(windowFrameBounds(uintptr(hwnd)), list.monitor, list.display); rect.Valid() {
			list.targets = append(list.targets, recordWindowTarget{
				bounds: rect, regions: windowsRecordRegions(uintptr(hwnd), list.monitor, list.display),
			})
		}
		return 1
	})
)

func recordWindowTargets(display mygo.Display) []recordWindowTarget {
	list := recordWindowList{monitor: monitorBounds(uintptr(display.ID)), display: display.Bounds}
	list.shell, _, _ = getShellWindow.Call()
	if err := windows.EnumWindows(enumRecordWindow, unsafe.Pointer(&list)); err != nil {
		return nil
	}
	return list.targets
}

// Walk the native child hierarchy from the chosen window, bypassing the overlay.
func windowsRecordRegions(root uintptr, monitor, display mygo.Rectangle) func(int, int) []screenrec.Rect {
	return func(x, y int) []screenrec.Rect {
		px := monitor.X + (x*monitor.Width+display.Width/2)/display.Width
		py := monitor.Y + (y*monitor.Height+display.Height/2)/display.Height
		var regions []screenrec.Rect
		hwnd := root
		for depth := 0; depth < 12; depth++ {
			var client windows.Rect
			if ok, _, _ := getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client))); ok == 0 {
				break
			}
			var origin struct{ x, y int32 }
			if ok, _, _ := clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); ok == 0 {
				break
			}
			bounds := mygo.Rectangle{X: int(origin.x), Y: int(origin.y), Width: int(client.Right), Height: int(client.Bottom)}
			regions = append(regions, recordWindowRect(bounds, monitor, display))
			const skipInvisibleAndTransparent = 1 | 4
			point := uint64(uint32(px-bounds.X)) | uint64(uint32(py-bounds.Y))<<32
			child, _, _ := childWindowFromPoint.Call(hwnd, uintptr(point), skipInvisibleAndTransparent)
			if child == 0 || child == hwnd {
				break
			}
			var class [256]uint16
			if _, err := windows.GetClassName(windows.HWND(child), &class[0], int32(len(class))); err != nil {
				break
			}
			switch windows.UTF16ToString(class[:]) {
			case "Button", "ScrollBar", "SysLink", "msctls_trackbar32":
				return regions
			}
			regions = append(regions, recordWindowRect(windowFrameBounds(child), monitor, display))
			hwnd = child
		}
		return regions
	}
}
