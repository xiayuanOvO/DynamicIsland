package island

import (
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	findWindowEx    = user32.NewProc("FindWindowExW")
	getWindow       = user32.NewProc("GetWindow")
	getWindowRgnBox = user32.NewProc("GetWindowRgnBox")
)

// MyGo reports display bounds and its work area in the same DPI coordinates as drag events.
func horizontalTaskbar(display mygo.Display) mygo.Rectangle {
	screen, work := display.Bounds, display.WorkArea
	if work.Width <= 0 || work.Height <= 0 {
		return mygo.Rectangle{}
	}
	if work.Y > screen.Y {
		return mygo.Rectangle{X: work.X, Y: screen.Y, Width: work.Width, Height: work.Y - screen.Y}
	}
	if bottom, workBottom := screen.Y+screen.Height, work.Y+work.Height; bottom > workBottom {
		return mygo.Rectangle{X: work.X, Y: workBottom, Width: work.Width, Height: bottom - workBottom}
	}
	return mygo.Rectangle{}
}

func watchTaskbarOverlap(win *mygo.Window) func() {
	const checkInterval = 100 * time.Millisecond
	primaryClass, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	secondaryClass, _ := windows.UTF16PtrFromString("Shell_SecondaryTrayWnd")
	var timer refreshTimer
	var check func()
	check = func() {
		if !win.IsVisible() {
			return
		}
		hwnd := win.NativeHandle()
		var bounds windows.Rect
		if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
			return
		}
		// The backing canvas can extend past the visible capsule. Use the
		// region in screen coordinates to check what the taskbar can cover.
		var region windows.Rect
		if kind, _, _ := getWindowRgnBox.Call(hwnd, uintptr(unsafe.Pointer(&region))); kind != 0 {
			region.Left, region.Right = region.Left+bounds.Left, region.Right+bounds.Left
			region.Top, region.Bottom = region.Top+bounds.Top, region.Bottom+bounds.Top
			bounds = region
		}
		overlap := false
		for _, class := range [...]*uint16{primaryClass, secondaryClass} {
			for taskbar := uintptr(0); ; {
				taskbar, _, _ = findWindowEx.Call(0, taskbar, uintptr(unsafe.Pointer(class)), 0)
				if taskbar == 0 {
					break
				}
				if keepAboveTaskbar(hwnd, bounds, taskbar) {
					overlap = true
				}
			}
		}
		// Explorer can raise a taskbar without changing the foreground window.
		if overlap {
			timer.schedule(checkInterval, check)
		}
	}
	wake := func() {
		if timer.timer == nil {
			timer.schedule(checkInterval, check)
		}
	}
	win.OnShow(wake)
	win.OnMove(wake)
	win.OnHide(timer.stop)
	offDisplaysChanged := mygo.Screen.OnDisplaysChanged(wake)
	win.OnClosed(func() {
		offDisplaysChanged()
		timer.stop()
	})
	return wake
}

// keepAboveTaskbar reports whether the visible taskbar overlaps bounds and restores the island's Z order if covered.
func keepAboveTaskbar(hwnd uintptr, bounds windows.Rect, taskbar uintptr) bool {
	var bar windows.Rect
	if !windows.IsWindowVisible(windows.HWND(taskbar)) {
		return false
	}
	if ok, _, _ := getWindowRect.Call(taskbar, uintptr(unsafe.Pointer(&bar))); ok == 0 ||
		max(bounds.Left, bar.Left) >= min(bounds.Right, bar.Right) ||
		max(bounds.Top, bar.Top) >= min(bounds.Bottom, bar.Bottom) {
		return false
	}

	const gwHwndPrev = 3
	for above := hwnd; ; {
		above, _, _ = getWindow.Call(above, gwHwndPrev)
		if above == 0 {
			break
		}
		if above == taskbar {
			const hwndTopmost = ^uintptr(0)
			const swpNoSize, swpNoMove, swpNoActivate = 0x0001, 0x0002, 0x0010
			setWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate)
			break
		}
	}
	return true
}
