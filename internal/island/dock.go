package island

import (
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type dockSide int

const (
	dockLeft    dockSide = -1
	dockNone    dockSide = 0
	dockRight   dockSide = 1
	dockTop     dockSide = 2
	dockTaskbar dockSide = 3
	dockTuck             = compactHeight / 2
)

func (s dockSide) isSide() bool {
	return s == dockLeft || s == dockRight
}

func (s dockSide) isTop() bool {
	return s == dockTop
}

func (a *island) notchEarWidth() float32 {
	ear, _, _ := notchMorphMetrics(a.shownFrame.width, a.shownFrame.height, a.shownFrame.notch)
	return ear
}

type edgeDock struct {
	side       dockSide
	display    mygo.Display
	topFrom    int
	hasTopFrom bool
}

type capsulePress struct {
	point    mygo.Point
	origin   mygo.Point
	localX   float32
	moved    bool
	released bool
}

func (a *island) capsuleInput(ev ui.InputEvent) bool {
	if ev.Button != 0 {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		a.press = &capsulePress{point: mygo.Point{X: int(ev.X), Y: int(ev.Y)}, localX: ev.X}
		if a.win != nil {
			a.press.point = mygo.Screen.CursorScreenPoint()
			bounds := a.win.Bounds()
			a.press.origin = mygo.Point{X: bounds.X, Y: bounds.Y}
		}
		return true
	case ui.InputPointerMove, ui.InputPointerUp:
		press := a.press
		if press == nil {
			return false
		}
		point := mygo.Point{X: int(ev.X), Y: int(ev.Y)}
		if a.win != nil {
			point = mygo.Screen.CursorScreenPoint()
		}
		dx, dy := point.X-press.point.X, point.Y-press.point.Y
		press.moved = press.moved || dx*dx+dy*dy >= 25
		if ev.Kind == ui.InputPointerUp {
			press.released = true
		} else if press.moved && a.win != nil {
			a.win.SetPosition(press.origin.X+dx, press.origin.Y+dy)
		}
		return true
	default:
		return false
	}
}

func dockSideFor(window, display mygo.Rectangle) dockSide {
	const distance = 22
	if display.Width <= 0 {
		return dockNone
	}
	left := window.X - display.X
	right := (display.X + display.Width) - (window.X + window.Width)
	if left <= distance && left < right {
		return dockLeft
	}
	if right <= distance {
		return dockRight
	}
	return dockNone
}

func dockFor(window mygo.Rectangle, display mygo.Display) dockSide {
	if side := dockSideFor(window, display.Bounds); side != dockNone {
		return side
	}
	const topDistance = 22
	if display.WorkArea.Height > 0 && window.Y-display.WorkArea.Y <= topDistance {
		return dockTop
	}
	return dockNone
}

func (a *island) windowBounds(width, height int) mygo.Rectangle {
	bounds := mygo.Rectangle{X: a.centerX - width/2, Y: a.top, Width: width, Height: height}
	if a.dock.side == dockNone {
		return bounds
	}
	display, work := a.dock.display.Bounds, a.dock.display.WorkArea
	if a.dock.side == dockTaskbar {
		bounds.Y = a.top - height/2
		// Center the capsule, then keep taller frames on the display as they open.
		if height > compactHeight {
			bounds.Y = max(display.Y, min(bounds.Y, display.Y+display.Height-height))
		}
		return bounds
	}
	if a.dock.side.isTop() {
		bounds.Y = work.Y
		if a.dock.hasTopFrom && a.shownFrame.notch < 1 {
			t := min(1, max(0, a.shownFrame.notch))
			bounds.Y = int(math.Round(float64(a.dock.topFrom) + float64(work.Y-a.dock.topFrom)*float64(t)))
		}
		if work.Width > 0 {
			bounds.X = min(max(bounds.X, work.X), max(work.X, work.X+work.Width-width))
		}
		return bounds
	}
	tuck := max(0, dockTuck-max(0, height-compactHeight)/2)
	bounds.X = work.X - (work.X-display.X+dockTuck)*tuck/dockTuck
	if a.dock.side == dockRight {
		displayRight, workRight := display.X+display.Width, work.X+work.Width
		bounds.X = workRight - width + (displayRight-workRight+dockTuck)*tuck/dockTuck
	}
	bounds.Y = min(max(bounds.Y, work.Y), max(work.Y, work.Y+work.Height-height))
	return bounds
}

func (a *island) windowMoved() {
	if a.resizing {
		return
	}
	bounds := a.win.Bounds()
	expected := a.windowBounds(bounds.Width, bounds.Height)
	hasCanvas := a.refreshWindowRegion != nil && a.canvas.bounds.Width > 0
	if hasCanvas {
		expected = a.canvas.bounds
	}
	if bounds.X == expected.X && bounds.Y == expected.Y {
		return
	}
	top := bounds.Y
	if hasCanvas {
		// The canvas may be clamped to the work area. Move the visible
		// capsule by the actual drag distance when leaving a dock.
		visible := a.windowBounds(int(a.shownFrame.width), int(a.shownFrame.height))
		a.centerX = visible.X + visible.Width/2 + bounds.X - a.canvas.bounds.X
		top = visible.Y + bounds.Y - a.canvas.bounds.Y
	} else {
		a.centerX = bounds.X + bounds.Width/2
	}
	wasTop := a.dock.side.isTop() || a.shownFrame.notch > 0
	a.hoverGraceBounds = mygo.Rectangle{}
	a.dock = edgeDock{}
	a.top = top
	if !a.moving && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") {
		a.moving = true
		a.animation.pause(time.Now())
		a.leaveSince = time.Time{}
	}
	if wasTop {
		a.shownFrame.notch = 0
		a.animation.from.notch = 0
		a.animation.to.notch = 0
		a.animation.velocity.notch = 0
		// The expanded panel can retain a canvas whose reshape still uses
		// the docked outline. Restore it before drawing the floating panel.
		a.applyWindowFrame(a.shownFrame, false)
	} else if a.canvas.bounds.Width > 0 {
		a.canvas.bounds = bounds
	}
	a.win.Invalidate()
}

func (a *island) finishMove(c *ui.Context) {
	if !a.moving {
		return
	}
	if (a.press != nil && !a.press.released) || primaryMouseDown() {
		c.After(32 * time.Millisecond)
		return
	}
	a.moving = false
	a.animation.resume(c.Now())
	bounds := a.win.Bounds()
	if a.refreshWindowRegion != nil && a.canvas.bounds.Width > 0 {
		bounds = a.windowBounds(int(a.shownFrame.width), int(a.shownFrame.height))
	}
	display := mygo.Screen.DisplayMatching(bounds)
	side := dockFor(bounds, display)
	if runtime.GOOS == "windows" {
		drop := mygo.Screen.CursorScreenPoint()
		dropDisplay := mygo.Screen.DisplayNearestPoint(drop)
		if center, ok := taskbarCenterAt(dropDisplay, drop); ok {
			display, side, a.top = dropDisplay, dockTaskbar, center
		}
	}
	if side != dockNone {
		a.dock = edgeDock{side: side, display: display}
		switch {
		case side == dockTaskbar:
			a.win.Update(func() { a.applyWindowFrame(a.shownFrame, false) })
		case side.isSide():
			a.setExpanded(false)
			a.win.Update(func() { a.applyWindowFrame(a.shownFrame, false) })
		case side.isTop():
			a.dock.topFrom = bounds.Y
			a.dock.hasTopFrom = true
			a.top = display.WorkArea.Y
			a.animation.retarget(a.targetFrame(), c.Now())
			a.scheduleWindowFrame(time.Now())
			a.win.Invalidate()
		}
	} else if a.refreshWindowRegion != nil && a.canvas.bounds.Width > 0 && a.canvas.bounds.Y != a.top {
		// A drag from the taskbar retains the old canvas offset until release.
		a.win.Update(func() { a.applyWindowFrame(a.shownFrame, false) })
	}
	a.saveCurrentPosition(display)
}
