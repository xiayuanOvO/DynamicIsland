//go:build desktoptest

package island

import (
	"fmt"
	"os"
	"testing"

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
	return nil
}
