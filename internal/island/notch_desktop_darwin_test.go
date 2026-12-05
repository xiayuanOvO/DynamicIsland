//go:build desktoptest

package island

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"dynamicisland/internal/screenrec"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Run on a macOS desktop with go test -count=1 -tags desktoptest ./internal/island.
func TestMain(m *testing.M) {
	if code := m.Run(); code != 0 {
		os.Exit(code)
	}
	result := fmt.Errorf("the desktop test closed before checking the notch")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.WhenReady(func() {
		result = checkDesktopNotch()
		mygo.App.Quit()
	})
	if err := mygo.App.Run(); err != nil {
		result = err
	}
	if result != nil {
		fmt.Fprintln(os.Stderr, result)
		os.Exit(1)
	}
}

func checkDesktopNotch() error {
	area := mygo.Screen.PrimaryDisplay().WorkArea
	bounds := mygo.Rectangle{X: area.X + area.Width/2 - 100, Y: area.Y, Width: 200, Height: idleCapsuleHeight}
	win := mygo.NewWindow(mygo.WindowOptions{
		X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: bounds.Height,
		Frameless: true, Hidden: true, Transparent: true, Panel: true,
		DisableResize: true, DisableMaximize: true, DisableMinimize: true, DisableFullScreen: true,
		CornerRadius: windowRadius, BackgroundColor: "#00000000", Vibrancy: mygo.VibrancyGlass,
		Content: ui.View(func(c *ui.Context) { c.Root().Background(ui.Transparent) }),
	})
	window := objc.ID(win.NativeHandle())
	collection := objc.RegisterName("collectionBehavior")
	behavior := objc.Send[uint](window, collection)
	makeIslandWindowBorderless(win)

	const titleBarStyles = 1 | 1<<15
	const nonactivatingPanel = 1 << 7
	if style := objc.Send[uint](window, objc.RegisterName("styleMask")); style&titleBarStyles != 0 || style&nonactivatingPanel == 0 {
		return fmt.Errorf("island should be a borderless nonactivating panel, got style %#x", style)
	}
	if win.Bounds() != bounds || objc.Send[uint](window, collection) != behavior ||
		!objc.Send[bool](window, objc.RegisterName("canBecomeKeyWindow")) {
		return fmt.Errorf("removing the frame changed the panel's placement, Space behavior, or keyboard access")
	}

	content := objc.Send[objc.ID](window, cocoaContentView)
	layer := objc.Send[objc.ID](content, cocoaLayer)
	effect, material := islandWindowMaterial(content)
	if layer == 0 || effect == 0 || material == 0 {
		return fmt.Errorf("the borderless panel lost its content layer or glass")
	}
	corner := objc.RegisterName("cornerRadius")
	for _, notch := range []float32{1, 0.5, 0, 1} {
		if notch == 0.5 {
			bounds.Width += 40
			bounds.Height += 20
			setIslandWindowBounds(win, bounds, true)
		}
		setIslandWindowShape(win, bounds.Width, bounds.Height, notch)
		if win.Bounds() != bounds {
			return fmt.Errorf("notch %.1f: window bounds = %v, want %v", notch, win.Bounds(), bounds)
		}
		mask := objc.Send[objc.ID](layer, cocoaLayerMask)
		if notch > 0 {
			if mask == 0 || objc.Send[uintptr](mask, objc.RegisterName("path")) == 0 || objc.Send[float64](layer, corner) != 0 {
				return fmt.Errorf("notch %.1f: expected a custom mask on a square content layer", notch)
			}
		} else {
			radius := float64(islandCornerRadius(float32(bounds.Height)))
			if mask != 0 || objc.Send[float64](layer, corner) != radius || objc.Send[float64](material, corner) != radius ||
				objc.Send[cocoaWindowRect](effect, cocoaFrame) != objc.Send[cocoaWindowRect](content, cocoaBounds) {
				return fmt.Errorf("floating capsule did not restore its rounded material")
			}
		}
	}
	if err := checkDesktopNotchDrag(win, layer); err != nil {
		return err
	}
	return checkDesktopRecordOverlayAndFrame(win)
}

func checkDesktopNotchDrag(win *mygo.Window, layer objc.ID) error {
	display := mygo.Screen.PrimaryDisplay()
	area := display.WorkArea
	a := island{
		win: win, expanded: true, wasTopNotch: true,
		centerX: area.X + area.Width/2, top: area.Y,
		dock: edgeDock{side: dockTop, display: display},
	}
	a.clipboard.Recording = true
	// The clipboard keeps a larger backing window while the panel is open.
	docked := a.targetFrame()
	a.shownFrame = docked
	now := time.Now()
	a.animation = islandAnimation{from: docked, to: docked, started: now}
	bounds := a.windowBounds(int(docked.width), int(docked.height))
	win.SetBounds(bounds)
	setIslandWindowShape(win, bounds.Width, bounds.Height, docked.notch)
	a.applyWindowFrame(docked, true)
	if a.canvas.restore == nil || !a.canvas.contains(bounds) {
		return fmt.Errorf("expanded docked panel did not retain its transition canvas")
	}
	off := win.OnMove(a.windowMoved)
	defer off()
	win.SetPosition(a.canvas.bounds.X, area.Y+64)
	if a.dock.side != dockNone || a.shownFrame.notch != 0 || a.top != area.Y+64 {
		return fmt.Errorf("moving below the top edge did not leave the dock: bounds %v, dock %v, notch %g", win.Bounds(), a.dock.side, a.shownFrame.notch)
	}
	if win.Bounds().Y != area.Y+64 {
		return fmt.Errorf("detaching the panel moved it away from the drag position: bounds %v", win.Bounds())
	}
	ui.NewTester(func(c *ui.Context) { a.finishMove(c) }, 1, 1)
	if a.moving || !a.expanded || !a.settings.Position.Saved || a.settings.Position.DockSide != int(dockNone) {
		return fmt.Errorf("the moved panel did not finish as an expanded floating panel")
	}
	floating := a.targetFrame()
	a.animation.retarget(floating, time.Now())
	a.applyWindowFrame(floating, true)
	mask := objc.Send[objc.ID](layer, cocoaLayerMask)
	if mask != 0 && objc.Send[bool](mask, cocoaIsKindOf, objc.GetClass("CAShapeLayer")) {
		return fmt.Errorf("the expanded floating panel reused the concave transition mask")
	}
	if radius := objc.Send[float64](layer, objc.RegisterName("cornerRadius")); radius != float64(islandCornerRadius(floating.height)) {
		return fmt.Errorf("expanded floating panel has corner radius %g", radius)
	}
	return nil
}

func checkDesktopRecordOverlayAndFrame(host *mygo.Window) error {
	display := mygo.Screen.PrimaryDisplay()
	a := island{
		win: host,
		listDisplays: func() ([]mygo.Display, mygo.Display) {
			return []mygo.Display{display}, display
		},
		recording: screenRecordComponent{
			audioLoaded:  true,
			audioSources: screenrec.DefaultAudioSources(),
			listAudioFn:  func(context.Context) []screenrec.AudioSource { return screenrec.DefaultAudioSources() },
		},
	}
	a.openScreenRecordPrepare()
	defer a.closeRecordOverlay()
	if a.recording.overlayWin == nil {
		return fmt.Errorf("expected recording overlay window to open")
	}
	if got := a.recording.overlayWin.Bounds(); got != display.Bounds {
		return fmt.Errorf("recording overlay bounds = %+v, want %+v", got, display.Bounds)
	}

	// Verify active recording frame stays pinned to the exact selected bounds even inside the menu bar region.
	for _, area := range []screenrec.Rect{
		{X: 100, Y: 0, Width: 300, Height: 200},
		{X: 100, Y: 10, Width: 300, Height: 200},
		{X: 200, Y: 200, Width: 300, Height: 200},
	} {
		a.openRecordFrame(area)
		if a.recording.frameWin == nil {
			return fmt.Errorf("expected recording frame window for area %+v", area)
		}
		want := recordFrameBounds(display.Bounds, area)
		got := a.recording.frameWin.Bounds()
		a.closeRecordFrame()
		if got != want {
			return fmt.Errorf("recording frame bounds for area %+v = %+v, want %+v", area, got, want)
		}
	}
	return nil
}
