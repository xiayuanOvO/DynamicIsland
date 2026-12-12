package island

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func TestTaskbarDockDrop(t *testing.T) {
	screen := mygo.Rectangle{X: -1600, Y: -900, Width: 1600, Height: 900}
	for _, tt := range []struct {
		name   string
		work   mygo.Rectangle
		drop   mygo.Point
		center int
		inside bool
	}{
		{"bottom taskbar", mygo.Rectangle{X: -1600, Y: -900, Width: 1600, Height: 852}, mygo.Point{X: -600, Y: -30}, -24, true},
		{"top taskbar", mygo.Rectangle{X: -1600, Y: -852, Width: 1600, Height: 852}, mygo.Point{X: -600, Y: -880}, -876, true},
		{"drop above bottom taskbar", mygo.Rectangle{X: -1600, Y: -900, Width: 1600, Height: 852}, mygo.Point{X: -600, Y: -49}, 0, false},
		{"drop beyond bottom taskbar", mygo.Rectangle{X: -1600, Y: -900, Width: 1600, Height: 852}, mygo.Point{X: -600, Y: 0}, 0, false},
		{"vertical taskbar", mygo.Rectangle{X: -1552, Y: -900, Width: 1552, Height: 900}, mygo.Point{X: -600, Y: -30}, 0, false},
		{"no reserved taskbar", screen, mygo.Point{X: -600, Y: -30}, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			display := mygo.Display{Bounds: screen, WorkArea: tt.work}
			if center, inside := taskbarCenterAt(display, tt.drop); inside != tt.inside || inside && center != tt.center {
				t.Fatalf("taskbar center = %d, inside = %v, want %d, %v", center, inside, tt.center, tt.inside)
			}
		})
	}
}

func TestTaskbarDockRestoresCenteredAtDifferentHeights(t *testing.T) {
	display := mygo.Display{
		ID: 1, Bounds: mygo.Rectangle{X: -1600, Y: -900, Width: 1600, Height: 900},
		WorkArea: mygo.Rectangle{X: -1600, Y: -900, Width: 1600, Height: 852},
	}
	settings := appSettings{Position: islandPosition{Saved: true, DisplayID: display.ID, CenterX: 0.625, Top: 876, DockSide: int(dockTaskbar)}}
	var a island
	a.centerX, a.top, a.dock = resolvePlacement(settings, []mygo.Display{display}, display)
	if a.dock.side != dockTaskbar {
		t.Fatalf("saved taskbar dock restored as %v", a.dock.side)
	}
	for _, height := range []int{idleCapsuleHeight, compactHeight} {
		bounds := a.windowBounds(200, height)
		if bounds.X != -700 || bounds.Y+height/2 != -24 {
			t.Fatalf("capsule height %d restored at %+v, want center (-600, -24)", height, bounds)
		}
	}
	if panel := a.windowBounds(panelWidth, 270); panel.Y != -270 {
		t.Fatalf("expanded panel at %+v, want bottom edge aligned with the display", panel)
	}
	display.WorkArea.Height = 836
	a.centerX, a.top, a.dock = resolvePlacement(settings, []mygo.Display{display}, display)
	if bounds := a.windowBounds(200, idleCapsuleHeight); bounds.Y+idleCapsuleHeight/2 != -32 {
		t.Fatalf("capsule did not follow the resized taskbar: %+v", bounds)
	}
	display.WorkArea = display.Bounds
	_, top, dock := resolvePlacement(settings, []mygo.Display{display}, display)
	if dock.side != dockNone || top+idleCapsuleHeight > display.Bounds.Y+display.Bounds.Height {
		t.Fatalf("removed taskbar left the island at Y=%d with dock %v", top, dock.side)
	}
}

func TestRestoreIslandAboveOverlappingTaskbar(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Model a taskbar raise with two off-screen Win32 popup windows.
	createWindow := user32.NewProc("CreateWindowExW")
	destroyWindow := user32.NewProc("DestroyWindow")
	class, _ := windows.UTF16PtrFromString("STATIC")
	const wsPopupVisible = 0x90000000
	const wsExNoActivateToolWindow = 0x08000080
	offscreen := int32(-30000)
	newPopup := func() uintptr {
		hwnd, _, err := createWindow.Call(wsExNoActivateToolWindow, uintptr(unsafe.Pointer(class)), 0,
			wsPopupVisible, uintptr(offscreen), uintptr(offscreen), 240, 40, 0, 0, 0, 0)
		if hwnd == 0 {
			t.Fatalf("create popup: %v", err)
		}
		return hwnd
	}
	island := newPopup()
	defer destroyWindow.Call(island)
	taskbar := newPopup()
	defer destroyWindow.Call(taskbar)

	const hwndTopmost = ^uintptr(0)
	const swpNoSize, swpNoMove, swpNoActivate = 0x0001, 0x0002, 0x0010
	for _, hwnd := range []uintptr{island, taskbar} {
		if ok, _, err := setWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate); ok == 0 {
			t.Fatalf("set popup topmost: %v", err)
		}
	}
	islandAboveTaskbar := func() bool {
		const gwHwndNext = 2
		for below := island; below != 0; {
			below, _, _ = getWindow.Call(below, gwHwndNext)
			if below == taskbar {
				return true
			}
		}
		return false
	}
	if islandAboveTaskbar() {
		t.Fatal("taskbar raise did not occlude the island")
	}
	var bounds windows.Rect
	if ok, _, err := getWindowRect.Call(island, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		t.Fatalf("read island bounds: %v", err)
	}
	outside := bounds
	outside.Bottom = bounds.Top
	outside.Top -= 40
	if keepAboveTaskbar(island, outside, taskbar) || islandAboveTaskbar() {
		t.Fatal("taskbar touching the edge should not change the island's Z order")
	}
	foreground, _, _ := getForegroundWindow.Call()
	if !keepAboveTaskbar(island, bounds, taskbar) || !islandAboveTaskbar() {
		t.Fatal("overlapping island should return above the taskbar")
	}
	if active, _, _ := getForegroundWindow.Call(); active != foreground {
		t.Fatal("restoring the island's Z order changed the foreground window")
	}
	var after windows.Rect
	if ok, _, err := getWindowRect.Call(island, uintptr(unsafe.Pointer(&after))); ok == 0 || after != bounds {
		t.Fatalf("restoring the island's Z order changed its bounds: got %+v, want %+v (%v)", after, bounds, err)
	}
}
