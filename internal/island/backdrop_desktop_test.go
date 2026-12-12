//go:build windows && amd64 && desktoptest

package island

import (
	"fmt"
	"math"
	"os"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestMain(m *testing.M) {
	if code := m.Run(); code != 0 {
		os.Exit(code)
	}
	if err := checkDesktopBackdrop(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Run on a Windows x64 desktop with transparency enabled:
// go test -count=1 -tags desktoptest ./internal/island
func checkDesktopBackdrop() error {
	result := make(chan error, 1)
	mygo.App.WhenReady(func() {
		area := mygo.Screen.PrimaryDisplay().WorkArea
		x, y := area.X+area.Width/2, area.Y+200
		background := mygo.NewWindow(mygo.WindowOptions{
			X: x - 360, Y: y - 70, Width: 720, Height: 350,
			Frameless: true, AlwaysOnTop: true, DisableShadow: true,
			Content: ui.View(func(c *ui.Context) {
				ui.Row(c).Fill().Children(func() {
					ui.Box(c).Width(360).FillHeight().Background(ui.Hex("#0c1b39"))
					ui.Box(c).Width(360).FillHeight().Background(ui.Hex("#621406"))
				})
			}),
		})
		time.AfterFunc(800*time.Millisecond, func() {
			mygo.RunOnMain(func() {
				backdrop := false
				var notch float32
				win := mygo.NewWindow(mygo.WindowOptions{
					// Keep the glass above its reference colors even if the background gets focus.
					Parent: background, X: x - 100, Y: y, Width: 200, Height: compactHeight,
					Frameless: true, Panel: true, AlwaysOnTop: true, Hidden: true,
					// Match the island: invisible resize borders would put the
					// 52x52 samples on the rim instead of inside the glass.
					DisableResize: true,
					Transparent:   true, DisableShadow: true, BackgroundColor: "#00000000",
					Content: ui.View(func(c *ui.Context) {
						c.Root().Background(ui.Transparent)
						if notch > 0 {
							glassNotchSurface(c, ui.Box(c).Fill(), backdrop, notch)
							return
						}
						_, height := c.Size()
						surface := ui.Box(c).Fill().Radius(islandCornerRadius(height)).Clip()
						glassSurface(c, surface, backdrop, false)
					}),
				})
				configureFloatingWindow(win)
				var refreshRegion func(mygo.Rectangle)
				backdrop, refreshRegion = configureWindowGlass(win, windowRadius, func() float32 { return notch })
				win.ShowInactive()
				if err := checkIdleExpansion(win, refreshRegion); err != nil {
					result <- err
					mygo.App.Quit()
					return
				}
				win.Invalidate()
				frames := [...]struct {
					width, height int
					notch         float32
				}{
					{200, idleCapsuleHeight, 0},
					{200, idleCapsuleHeight, notchFlattenPhase},
					{200, idleCapsuleHeight, 1},
					{panelWidth, 170, 1},
					{panelWidth, 170, 0},
					{compactHeight, compactHeight, 0},
				}
				go func() {
					defer mygo.App.Quit()
					for _, frame := range frames {
						mygo.RunOnMain(func() {
							notch = frame.notch
							win.SetBounds(mygo.Rectangle{X: x - frame.width/2, Y: y, Width: frame.width, Height: frame.height})
							refreshRegion(mygo.Rectangle{})
							win.Invalidate()
						})
						// Changing the HWND region and presenting the new glass happen
						// separately. Require two consecutive samples to pass.
						deadline := time.Now().Add(2 * time.Second)
						for passes := 0; passes < 2; {
							time.Sleep(100 * time.Millisecond)
							var err error
							mygo.RunOnMain(func() { err = checkBackdropPixels(win.NativeHandle(), frame.notch) })
							if err == nil {
								passes++
								continue
							}
							passes = 0
							if time.Now().After(deadline) {
								result <- fmt.Errorf("%dx%d notch=%g did not settle: %w", frame.width, frame.height, frame.notch, err)
								return
							}
						}
					}
					result <- checkRecordToolbar(win)
				}()
			})
		})
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	select {
	case err := <-result:
		return err
	default:
		return fmt.Errorf("the desktop test closed before checking the backdrop")
	}
}

func checkBackdropPixels(hwnd uintptr, notch float32) error {
	var bounds struct{ left, top, right, bottom int32 }
	getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds)))
	var client struct{ left, top, right, bottom int32 }
	user32.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&client)))
	if client.right != bounds.right-bounds.left || client.bottom != bounds.bottom-bounds.top {
		return fmt.Errorf("glass client area %dx%d does not fill the %dx%d window", client.right, client.bottom, bounds.right-bounds.left, bounds.bottom-bounds.top)
	}
	dc, _, _ := user32.NewProc("GetDC").Call(0)
	defer user32.NewProc("ReleaseDC").Call(0, dc)
	// Read the whole test area once. Individual desktop GetPixel calls
	// can span multiple compositor frames, including a change of focus.
	const margin = 10
	width, height := uintptr(client.right), uintptr(client.bottom+margin)
	snapshot, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(dc)
	defer gdi32.NewProc("DeleteDC").Call(snapshot)
	bitmap, _, _ := gdi32.NewProc("CreateCompatibleBitmap").Call(dc, width, height)
	defer deleteObject.Call(bitmap)
	selectObject := gdi32.NewProc("SelectObject")
	old, _, _ := selectObject.Call(snapshot, bitmap)
	defer selectObject.Call(snapshot, old)
	const srcCopy = 0x00cc0020
	if ok, _, err := gdi32.NewProc("BitBlt").Call(snapshot, 0, 0, width, height, dc, uintptr(bounds.left), uintptr(bounds.top-margin), srcCopy); ok == 0 {
		return fmt.Errorf("capture glass pixels: %w", err)
	}
	getPixel := gdi32.NewProc("GetPixel")
	pixel := func(x, y int32) uint32 {
		value, _, _ := getPixel.Call(snapshot, uintptr(x-bounds.left), uintptr(y-bounds.top+margin))
		return uint32(value)
	}
	left, right := bounds.left+1, bounds.right-2
	top, bottom := bounds.top+1, bounds.bottom-2
	for _, x := range []int32{left, right} {
		background := pixel(x, bounds.top-margin)
		if color := pixel(x, bottom); color != background || color == 0xffffffff {
			return fmt.Errorf("blur leaked outside the bottom corner at (%d, %d)", x, bottom)
		}
		if notch == 0 && pixel(x, top) != background {
			return fmt.Errorf("blur leaked outside the floating top corner at (%d, %d)", x, top)
		}
	}
	if notch > 0 {
		dpi, _, _ := getDPIForWindow.Call(hwnd)
		scale := float64(dpi) / 96
		earX := int32(math.Round(6 * scale))
		belowEar := bounds.top + int32(math.Round((notchEar+2)*scale))
		for _, x := range []int32{bounds.left + earX, bounds.right - 1 - earX} {
			background := pixel(x, bounds.top-margin)
			if color := pixel(x, bounds.top); color == background || color == 0xffffffff {
				return fmt.Errorf("the notch tip at x=%d was cut off", x)
			}
			if notch == 1 && pixel(x, belowEar) != background {
				return fmt.Errorf("blur leaked into the cutout below the ear at x=%d", x)
			}
		}
	}

	// The background has a sharp color boundary. Inside the island it
	// should turn into a gradual change spread across multiple pixels.
	mid := (left + right) / 2
	row := (top + bottom) / 2
	point := uintptr(uint64(uint32(mid)) | uint64(uint32(row))<<32)
	hit, _, _ := user32.NewProc("WindowFromPoint").Call(point)
	const gaRoot = 2
	if root, _, _ := user32.NewProc("GetAncestor").Call(hit, gaRoot); root != hwnd {
		return fmt.Errorf("the island no longer receives input at its center")
	}
	if pixel(mid-22, bounds.top-margin) == pixel(mid+24, bounds.top-margin) {
		return fmt.Errorf("the two-color test background is obscured")
	}
	span := min(int32(24), (right-left)/2-5)
	chroma := func(color uint32) float64 {
		return float64(color&255) - float64(color>>16&255)
	}
	previous := chroma(pixel(mid-span, row))
	start, largestStep := previous, 0.0
	for x := mid - span + 1; x <= mid+span; x++ {
		current := chroma(pixel(x, row))
		largestStep = max(largestStep, math.Abs(current-previous))
		previous = current
	}
	if math.Abs(previous-start) < 6 || largestStep > 9 {
		return fmt.Errorf("background transition is missing or sharp, total change %.0f, largest pixel step %.0f", previous-start, largestStep)
	}
	return nil
}

// Exercise the actual HWND and its clip. A centered child can jump if the
// compositor presents the previous frame after the window has moved.
func checkIdleExpansion(win *mygo.Window, refresh func(mygo.Rectangle)) error {
	b := win.Bounds()
	a := island{win: win, centerX: b.X + b.Width/2, top: b.Y, refreshWindowRegion: refresh}
	compact := a.targetFrame()
	a.shownFrame = compact
	a.animation = islandAnimation{from: compact, to: compact, started: time.Now()}
	a.applyWindowFrame(compact, false)
	canvas := win.Bounds()
	a.openFromCapsuleClick(0)
	target := a.animation.to
	if canvas != a.windowBounds(int(target.width), int(target.height)) {
		return fmt.Errorf("idle window %v would have to move on click to fit %v", canvas, target)
	}
	getRegion := user32.NewProc("GetWindowRgnBox")
	dpi, _, _ := getDPIForWindow.Call(win.NativeHandle())
	for _, elapsed := range []time.Duration{16, 80, 160, 300} {
		frame, _ := a.animation.sample(a.animation.started.Add(elapsed * time.Millisecond))
		a.applyWindowFrame(frame.aligned(), true)
		if got := win.Bounds(); got != canvas {
			return fmt.Errorf("idle expansion at %d ms moved the window to %+v, want %+v", elapsed, got, canvas)
		}
		var clip [4]int32
		getRegion.Call(win.NativeHandle(), uintptr(unsafe.Pointer(&clip)))
		scale := float64(dpi) / 96
		center := float64(clip[0]+clip[2]) / 2
		width := float64(clip[2] - clip[0])
		// The round region includes two pixels of antialiasing on each edge.
		if math.Abs(center-float64(canvas.Width)*scale/2) > 1 || math.Abs(width-float64(a.shownFrame.width)*scale-4) > 1 {
			return fmt.Errorf("idle expansion at %d ms: clip %v on %+v, visible width %g", elapsed, clip, canvas, a.shownFrame.width)
		}
	}
	a.applyWindowFrame(target, true)
	if win.Bounds() != canvas {
		return fmt.Errorf("idle expansion did not settle at %+v", canvas)
	}
	a.applyWindowFrame(compact, true)
	if got := win.Bounds(); got != canvas {
		return fmt.Errorf("collapse moved the window from %v to %v", canvas, got)
	}
	// A click outside the visible capsule must pass through the canvas.
	var clip [4]int32
	getRegion.Call(win.NativeHandle(), uintptr(unsafe.Pointer(&clip)))
	if clip[0] <= 0 || clip[2]-clip[0] > int32(compact.width*float32(dpi)/96)+5 {
		return fmt.Errorf("collapse left the expanded input region in place: %v", clip)
	}
	win.SetPosition(canvas.X+30, canvas.Y+10)
	a.windowMoved()
	if a.centerX != b.X+b.Width/2+30 || a.top != b.Y+10 {
		return fmt.Errorf("drag moved the capsule anchor to (%d, %d)", a.centerX, a.top)
	}

	// A bottom taskbar keeps the compact capsule near the bottom of its
	// backing canvas so the panel has space to open upward.
	display := mygo.Display{
		Bounds:   mygo.Rectangle{X: b.X - 100, Y: b.Y - 200, Width: 800, Height: 600},
		WorkArea: mygo.Rectangle{X: b.X - 100, Y: b.Y - 200, Width: 800, Height: 552},
	}
	a.moving = false
	a.dock = edgeDock{side: dockTaskbar, display: display}
	a.top = display.WorkArea.Y + display.WorkArea.Height + 24
	a.applyWindowFrame(compact, false)
	visible := a.windowBounds(int(compact.width), int(compact.height))
	canvas = win.Bounds()
	if canvas.Y >= visible.Y {
		return fmt.Errorf("taskbar canvas %v has no space above the capsule %v", canvas, visible)
	}
	win.SetPosition(canvas.X+30, canvas.Y-80)
	a.windowMoved()
	if a.dock.side != dockNone || a.centerX != visible.X+visible.Width/2+30 || a.top != visible.Y-80 {
		return fmt.Errorf("drag from the taskbar moved the capsule anchor to (%d, %d) with dock %d", a.centerX, a.top, a.dock.side)
	}
	return nil
}
