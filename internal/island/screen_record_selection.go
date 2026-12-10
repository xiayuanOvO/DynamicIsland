package island

import (
	"dynamicisland/internal/screenrec"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const recordDragThreshold = 4

type recordDragMode int

const (
	recordDragNone recordDragMode = iota
	recordDragNew
	recordDragMove
	recordDragN
	recordDragS
	recordDragW
	recordDragE
	recordDragNW
	recordDragNE
	recordDragSW
	recordDragSE
)

type recordWindowTarget struct {
	bounds  screenrec.Rect
	regions func(x, y int) []screenrec.Rect
	known   []screenrec.Rect
}

type recordSnapProbe struct {
	window *recordWindowTarget
	x, y   float32
}

func (r *screenRecordComponent) clearSelection() {
	r.probe = nil
	r.dragging = false
	r.dragMode = recordDragNone
	r.hoverMode = recordDragNone
	r.selection = screenrec.Rect{}
	r.hoverWindow = screenrec.Rect{}
	r.errMsg = ""
}

// Clip in native desktop coordinates, then convert both edges to overlay units.
// On Windows the monitor's physical origin can differ from its logical origin.
func recordWindowRect(window, monitor, display mygo.Rectangle) screenrec.Rect {
	if monitor.Width <= 0 || monitor.Height <= 0 {
		return screenrec.Rect{}
	}
	left := max(0, window.X-monitor.X)
	top := max(0, window.Y-monitor.Y)
	right := min(monitor.Width, window.X+window.Width-monitor.X)
	bottom := min(monitor.Height, window.Y+window.Height-monitor.Y)
	if right <= left || bottom <= top {
		return screenrec.Rect{}
	}
	x := (left*display.Width + monitor.Width/2) / monitor.Width
	y := (top*display.Height + monitor.Height/2) / monitor.Height
	return screenrec.Rect{X: x, Y: y,
		Width:  (right*display.Width+monitor.Width/2)/monitor.Width - x,
		Height: (bottom*display.Height+monitor.Height/2)/monitor.Height - y}
}

func (a *island) previewRecordWindows() {
	r := &a.recording
	r.windowTargets = recordWindowTargets(r.display)
	cursor := mygo.Screen.CursorScreenPoint()
	r.hoverWindow = a.snapTarget(float32(cursor.X-r.display.Bounds.X), float32(cursor.Y-r.display.Bounds.Y), true)
}

func containsRecordPoint(w screenrec.Rect, x, y float32) bool {
	return x >= float32(w.X) && x < float32(w.X+w.Width) && y >= float32(w.Y) && y < float32(w.Y+w.Height)
}

func (w *recordWindowTarget) rememberRegions(regions []screenrec.Rect) {
	window := w.bounds
	for _, region := range regions {
		left, top := max(window.X, region.X), max(window.Y, region.Y)
		right := min(window.X+window.Width, region.X+region.Width)
		bottom := min(window.Y+window.Height, region.Y+region.Height)
		part := screenrec.Rect{X: left, Y: top, Width: right - left, Height: bottom - top}
		// Skip individual buttons, text lines and near-duplicates of the window.
		if part.Width < 80 || part.Height < 48 || (window.Width-part.Width < 16 && window.Height-part.Height < 16) {
			continue
		}
		if !slices.Contains(w.known, part) {
			w.known = append(w.known, part)
		}
	}
}

func (w *recordWindowTarget) regionAt(x, y float32) screenrec.Rect {
	best := w.bounds
	for _, part := range w.known {
		if containsRecordPoint(part, x, y) && part.Width*part.Height < best.Width*best.Height {
			best = part
		}
	}
	return best
}

func (a *island) snapTarget(x, y float32, refine bool) screenrec.Rect {
	r := &a.recording
	if r.selection.Valid() {
		return screenrec.Rect{}
	}
	for i := range r.windowTargets {
		w := &r.windowTargets[i]
		if !containsRecordPoint(w.bounds, x, y) {
			continue
		}
		// Reserve the title bar even when a custom toolbar or sidebar reaches the top.
		const wholeWindowHeight = 36
		if y < float32(w.bounds.Y+wholeWindowHeight) {
			r.probe = nil
			return w.bounds
		}
		if !refine || w.regions == nil {
			r.probe = nil
		} else if r.probe != nil && r.probe.window == w {
			// While the app is answering, keep only the latest pointer position.
			r.probe.x, r.probe.y = x, y
		} else {
			r.probe = &recordSnapProbe{window: w, x: x, y: y}
			a.inspectRecordRegions(r.probe)
		}
		return w.regionAt(x, y)
	}
	r.probe = nil
	return screenrec.Rect{}
}

func (a *island) inspectRecordRegions(probe *recordSnapProbe) {
	w, x, y := probe.window, probe.x, probe.y
	dispatch := a.recording.dispatch
	if dispatch == nil {
		dispatch = mygo.RunOnMain
	}
	go func() {
		regions := w.regions(int(x), int(y))
		dispatch(func() {
			r := &a.recording
			if r.probe != probe {
				return
			}
			w.rememberRegions(regions)
			// A result for an earlier point may still contain the current pointer.
			target := w.regionAt(probe.x, probe.y)
			if target != r.hoverWindow {
				r.hoverWindow = target
				if r.overlayWin != nil {
					r.overlayWin.Invalidate()
				}
			}
			if int(probe.x) != int(x) || int(probe.y) != int(y) {
				a.inspectRecordRegions(probe)
			} else {
				r.probe = nil
			}
		})
	}()
}

func (r *screenRecordComponent) isDraggingNewSelection(maxW, maxH int) bool {
	if !r.dragging || r.dragMode != recordDragNew {
		return false
	}
	dx := r.dragEndX - r.dragStartX
	dy := r.dragEndY - r.dragStartY
	if dx*dx+dy*dy < recordDragThreshold*recordDragThreshold {
		return false
	}
	if r.dragOrigin.Valid() {
		next := screenrec.NormalizeFromPoints(
			int(r.dragStartX), int(r.dragStartY),
			int(r.dragEndX), int(r.dragEndY),
			maxW, maxH,
		)
		return next.Valid()
	}
	return true
}

func (r *screenRecordComponent) currentSelection(maxW, maxH int) screenrec.Rect {
	if r.hoverWindow.Valid() {
		return r.hoverWindow
	}
	if r.dragging {
		if r.dragMode == recordDragNew {
			if !r.isDraggingNewSelection(maxW, maxH) {
				return r.dragOrigin
			}
			return screenrec.NormalizeFromPoints(
				int(r.dragStartX), int(r.dragStartY),
				int(r.dragEndX), int(r.dragEndY),
				maxW, maxH,
			)
		}
		return applySelectionDrag(
			r.dragOrigin, r.dragMode,
			int(r.dragEndX-r.dragStartX), int(r.dragEndY-r.dragStartY),
			maxW, maxH,
		)
	}
	return r.selection
}

func hitTestSelectionEdge(sel screenrec.Rect, x, y float32) recordDragMode {
	if !sel.Valid() {
		return recordDragNew
	}
	const hit = float32(8)
	left := float32(sel.X)
	right := float32(sel.X + sel.Width)
	top := float32(sel.Y)
	bottom := float32(sel.Y + sel.Height)

	nearL := x >= left-hit && x <= left+hit
	nearR := x >= right-hit && x <= right+hit
	nearT := y >= top-hit && y <= top+hit
	nearB := y >= bottom-hit && y <= bottom+hit
	inX := x >= left-hit && x <= right+hit
	inY := y >= top-hit && y <= bottom+hit

	switch {
	case nearL && nearT:
		return recordDragNW
	case nearR && nearT:
		return recordDragNE
	case nearL && nearB:
		return recordDragSW
	case nearR && nearB:
		return recordDragSE
	case nearT && inX:
		return recordDragN
	case nearB && inX:
		return recordDragS
	case nearL && inY:
		return recordDragW
	case nearR && inY:
		return recordDragE
	case x > left && x < right && y > top && y < bottom:
		return recordDragMove
	default:
		return recordDragNew
	}
}

func recordOverlayHitRect(_ int, _ bool, _ screenrec.Rect, bounds ui.Rect) ui.Rect {
	return bounds
}

func cursorForRecordDrag(mode recordDragMode, hasSelection bool) ui.Cursor {
	switch mode {
	case recordDragW, recordDragE:
		return ui.CursorResizeEW
	case recordDragN, recordDragS:
		return ui.CursorResizeNS
	case recordDragNW, recordDragSE:
		return ui.CursorResizeNWSE
	case recordDragNE, recordDragSW:
		return ui.CursorResizeNESW
	case recordDragMove:
		return ui.CursorMove
	default:
		if hasSelection {
			return ui.CursorDefault
		}
		return ui.CursorCrosshair
	}
}

func applySelectionDrag(orig screenrec.Rect, mode recordDragMode, dx, dy, maxW, maxH int) screenrec.Rect {
	const minSize = 16
	x1, y1 := orig.X, orig.Y
	x2, y2 := orig.X+orig.Width, orig.Y+orig.Height

	clampX := func(v int) int {
		if maxW > 0 {
			return max(0, min(maxW, v))
		}
		return max(0, v)
	}
	clampY := func(v int) int {
		if maxH > 0 {
			return max(0, min(maxH, v))
		}
		return max(0, v)
	}

	if mode == recordDragMove {
		nx := orig.X + dx
		ny := orig.Y + dy
		if maxW > 0 {
			nx = max(0, min(maxW-orig.Width, nx))
		} else {
			nx = max(0, nx)
		}
		if maxH > 0 {
			ny = max(0, min(maxH-orig.Height, ny))
		} else {
			ny = max(0, ny)
		}
		return screenrec.Rect{X: nx, Y: ny, Width: orig.Width, Height: orig.Height}
	}
	switch mode {
	case recordDragW, recordDragNW, recordDragSW:
		x1 = min(x2-minSize, clampX(orig.X+dx))
	default:
	}
	switch mode {
	case recordDragE, recordDragNE, recordDragSE:
		x2 = max(x1+minSize, clampX(orig.X+orig.Width+dx))
	default:
	}
	switch mode {
	case recordDragN, recordDragNW, recordDragNE:
		y1 = min(y2-minSize, clampY(orig.Y+dy))
	default:
	}
	switch mode {
	case recordDragS, recordDragSW, recordDragSE:
		y2 = max(y1+minSize, clampY(orig.Y+orig.Height+dy))
	default:
	}
	return screenrec.Rect{X: x1, Y: y1, Width: x2 - x1, Height: y2 - y1}
}

func drawSelectionHandles(p *ui.Painter, rect ui.Rect, accent ui.Color) {
	const size = float32(9)
	half := size / 2
	midX := rect.X + rect.W/2
	midY := rect.Y + rect.H/2
	points := [8][2]float32{
		{rect.X, rect.Y},
		{midX, rect.Y},
		{rect.X + rect.W, rect.Y},
		{rect.X + rect.W, midY},
		{rect.X + rect.W, rect.Y + rect.H},
		{midX, rect.Y + rect.H},
		{rect.X, rect.Y + rect.H},
		{rect.X, midY},
	}
	for _, pt := range points {
		dot := ui.Rect{X: pt[0] - half, Y: pt[1] - half, W: size, H: size}
		p.Fill(dot, ui.RGB(255, 255, 255), half)
		p.Stroke(dot, accent, half, 2)
	}
}
