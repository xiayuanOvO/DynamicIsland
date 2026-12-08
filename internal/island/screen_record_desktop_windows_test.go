//go:build desktoptest && windows && amd64

package island

import (
	"fmt"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

// The preparation overlay takes focus on scope changes and selection drags.
// Check native hit testing: a transparent overlay can intercept a visible button.
func checkRecordToolbar(overlay *mygo.Window) error {
	a := island{win: overlay}
	r := &a.recording
	ready := make(chan struct{})
	mygo.RunOnMain(func() {
		area := mygo.Screen.PrimaryDisplay().WorkArea
		bounds := mygo.Rectangle{X: area.X + area.Width/2 - 320, Y: area.Y + 80, Width: 640, Height: 360}
		overlay.SetBounds(bounds)
		r.display = mygo.Display{Bounds: bounds, WorkArea: bounds}
		r.phase, r.overlayWin = recordPhasePrepare, overlay
		a.openRecordToolbar()
		r.toolbarWin.Focus()
		overlay.Focus()
		close(ready)
	})
	<-ready
	time.Sleep(400 * time.Millisecond)
	done := make(chan error, 1)
	mygo.RunOnMain(func() {
		defer a.closeRecordToolbar()
		hwnd := r.toolbarWin.NativeHandle()
		var rect struct{ left, top, right, bottom int32 }
		getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
		for _, control := range []struct {
			name string
			x    int32
		}{{"cancel", 24}, {"full screen", 80}, {"area", 150}, {"audio", 260}, {"start", 410}} {
			x := rect.left + (rect.right-rect.left)*control.x/446
			y := (rect.top + rect.bottom) / 2
			point := uintptr(uint32(x)) | uintptr(uint32(y))<<32
			hit, _, _ := user32.NewProc("WindowFromPoint").Call(point)
			const gaRoot = 2
			if root, _, _ := user32.NewProc("GetAncestor").Call(hit, gaRoot); root != hwnd {
				done <- fmt.Errorf("record toolbar %s button lost clicks after overlay focus", control.name)
				return
			}
		}
		done <- nil
	})
	return <-done
}
