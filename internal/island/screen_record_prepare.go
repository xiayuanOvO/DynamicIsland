package island

import (
	"dynamicisland/internal/screenrec"
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *island) targetRecordDisplay() mygo.Display {
	if a.listDisplays != nil {
		_, primary := a.listDisplays()
		return primary
	}
	cursor := mygo.Screen.CursorScreenPoint()
	d := mygo.Screen.DisplayNearestPoint(cursor)
	if d.Bounds.Width <= 0 || d.Bounds.Height <= 0 {
		d = mygo.Screen.PrimaryDisplay()
	}
	return d
}

func (a *island) openScreenRecordPrepare() {
	r := &a.recording
	r.phase = recordPhasePrepare
	r.scope = recordScopeFull
	if a.settings.RecordScope == recordScopeArea {
		r.scope = recordScopeArea
	}
	r.clearSelection()
	r.display = a.targetRecordDisplay()
	r.windowTargets = nil
	a.refreshRecordAudioSources()

	if a.win == nil {
		return
	}
	a.closeRecordOverlay()
	if r.scope == recordScopeArea {
		a.previewRecordWindows()
	}
	b := r.display.Bounds
	overlayBounds := mygo.Rectangle{
		X:      b.X,
		Y:      b.Y,
		Width:  max(320, b.Width),
		Height: max(200, b.Height),
	}
	pos := mygo.Point{X: overlayBounds.X, Y: overlayBounds.Y}
	r.overlayWin = mygo.NewWindow(mygo.WindowOptions{
		Title: "录屏准备", Content: ui.View(a.recordPrepareView),
		Position: &pos, Width: overlayBounds.Width, Height: overlayBounds.Height,
		Hidden: true, Frameless: true, Transparent: true, Panel: true, AlwaysOnTop: true,
		SkipTaskbar: true, DisableResize: true, DisableMove: true,
		DisableMaximize: true, DisableMinimize: true, DisableFullScreen: true,
		DisableShadow: true, BackgroundColor: "#00000000",
	})
	makeIslandWindowBorderless(r.overlayWin)
	configureFloatingWindow(r.overlayWin)
	allowWindowOverMenuBar(r.overlayWin, overlayBounds)
	r.overlayWin.OnClosed(func() {
		r.probe = nil
		r.overlayWin = nil
		a.unregisterRecordPrepareHotkeys()
		a.closeRecordToolbar()
		if r.phase == recordPhasePrepare {
			r.phase = recordPhaseIdle
			r.dragging = false
			r.selection = screenrec.Rect{}
		}
	})
	r.overlayWin.Show()
	r.overlayWin.Focus()
	a.openRecordToolbar()
	a.registerRecordPrepareHotkeys()
}

func (a *island) registerRecordPrepareHotkeys() {
	if a.win == nil || (runtime.GOOS != "darwin" && runtime.GOOS != "windows") {
		return
	}
	a.unregisterRecordPrepareHotkeys()
	bind := func(acc string, fn func()) {
		if err := mygo.GlobalShortcut.Register(acc, fn); err == nil {
			a.recording.prepareHotkeys = append(a.recording.prepareHotkeys, acc)
		}
	}
	bind("Escape", func() {
		if a.recording.phase == recordPhasePrepare {
			a.cancelScreenRecordPrepare()
		}
	})
	bind("Return", func() {
		if a.recording.phase == recordPhasePrepare && a.canStartRecording() {
			a.startScreenRecording()
		}
	})
}

func (a *island) unregisterRecordPrepareHotkeys() {
	for _, acc := range a.recording.prepareHotkeys {
		mygo.GlobalShortcut.Unregister(acc)
	}
	a.recording.prepareHotkeys = nil
}

func (a *island) cancelScreenRecordPrepare() {
	r := &a.recording
	r.phase = recordPhaseIdle
	r.clearSelection()
	a.closeRecordOverlay()
}

func (a *island) handleRecordPrepareRightClick(x, y float32) {
	r := &a.recording
	if r.phase != recordPhasePrepare {
		return
	}
	if r.scope == recordScopeArea && (r.selection.Valid() || r.dragging) {
		r.clearSelection()
		r.hoverWindow = a.snapTarget(x, y, true)
		if r.toolbarWin != nil {
			r.toolbarWin.Invalidate()
		}
		return
	}
	a.cancelScreenRecordPrepare()
}

func (a *island) closeRecordOverlay() {
	a.recording.probe = nil
	a.unregisterRecordPrepareHotkeys()
	a.closeRecordToolbar()
	if a.recording.overlayWin != nil {
		w := a.recording.overlayWin
		a.recording.overlayWin = nil
		w.Close()
	}
}

func (a *island) recordPrepareView(c *ui.Context) {
	c.SetTheme(settingsThemes[a.resolvedTheme()])
	c.Root().Background(ui.Transparent)
	r := &a.recording

	if c.Shortcut(0, ui.KeyEscape) {
		a.cancelScreenRecordPrepare()
		return
	}
	if c.Shortcut(0, ui.KeyEnter) && a.canStartRecording() {
		a.startScreenRecording()
		return
	}

	ui.Box(c.Key("record-prepare-root")).Fill().Children(func() {
		handlePointer := func(ev ui.InputEvent, offX, offY float32) bool {
			if ev.Kind == ui.InputPointerDown && ev.Button == 1 {
				a.handleRecordPrepareRightClick(ev.X+offX, ev.Y+offY)
				return true
			}
			if r.scope != recordScopeArea {
				return false
			}
			x, y := ev.X+offX, ev.Y+offY
			maxW := max(0, r.display.Bounds.Width)
			maxH := max(0, r.display.Bounds.Height)
			switch ev.Kind {
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				mode := hitTestSelectionEdge(r.selection, x, y)
				r.hoverWindow = a.snapTarget(x, y, false)
				r.dragging = true
				r.dragMode = mode
				r.hoverMode = mode
				r.dragOrigin = r.selection
				r.dragStartX, r.dragStartY = x, y
				r.dragEndX, r.dragEndY = x, y
				r.errMsg = ""
				return true
			case ui.InputPointerMove:
				if !r.dragging {
					mode := hitTestSelectionEdge(r.selection, x, y)
					target := a.snapTarget(x, y, true)
					if mode != r.hoverMode || target != r.hoverWindow {
						r.hoverWindow = target
						r.hoverMode = mode
						if r.overlayWin != nil {
							r.overlayWin.Invalidate()
						}
						return true
					}
					return false
				}
				r.dragEndX, r.dragEndY = x, y
				if r.isDraggingNewSelection(maxW, maxH) {
					r.hoverWindow = screenrec.Rect{}
				}
				return true
			case ui.InputPointerUp:
				if !r.dragging {
					return false
				}
				mode := r.dragMode
				target := r.hoverWindow
				r.hoverWindow = screenrec.Rect{}
				r.dragging = false
				r.dragMode = recordDragNone
				if ev.Canceled {
					if mode != recordDragNew {
						r.selection = r.dragOrigin
					}
					return true
				}
				r.dragEndX, r.dragEndY = x, y
				var rect screenrec.Rect
				dx, dy := x-r.dragStartX, y-r.dragStartY
				if mode == recordDragNew && dx*dx+dy*dy < recordDragThreshold*recordDragThreshold {
					rect = target
				} else if mode == recordDragNew {
					rect = screenrec.NormalizeFromPoints(
						int(r.dragStartX), int(r.dragStartY),
						int(r.dragEndX), int(r.dragEndY),
						maxW, maxH,
					)
				} else {
					rect = applySelectionDrag(
						r.dragOrigin, mode,
						int(dx), int(dy), maxW, maxH,
					)
				}
				if rect.Valid() {
					r.selection = rect
				}
				r.hoverMode = hitTestSelectionEdge(r.selection, x, y)
				if r.toolbarWin != nil {
					r.toolbarWin.Invalidate()
				}
				return true
			default:
				return false
			}
		}

		// Fullscreen canvas for area selection when in area mode, or subtle frame in full mode.
		canvas := ui.Box(c.Key("record-canvas")).Fill()
		if r.scope == recordScopeArea {
			mode := r.hoverMode
			hasSelection := r.selection.Valid()
			if r.dragging {
				mode = r.dragMode
				if mode == recordDragNew {
					hasSelection = false
				}
			}
			canvas.Cursor(cursorForRecordDrag(mode, hasSelection))
		}
		canvas.Draw(func(p *ui.Painter, bounds ui.Rect) {
			if r.scope == recordScopeFull {
				// Keep a near-zero alpha hit layer so right-click to cancel works anywhere on screen.
				p.Fill(bounds, ui.RGBA(0, 0, 0, 0.005), 0)
				return
			}
			sel := r.currentSelection(int(bounds.W), int(bounds.H))
			// Keep a near-zero alpha hit layer across the full screen so dragging outside
			// an existing selection immediately starts a new selection.
			hitRect := recordOverlayHitRect(r.scope, r.dragging, sel, bounds)
			p.Fill(hitRect, ui.RGBA(0, 0, 0, 0.005), 0)
			if !sel.Valid() {
				return
			}
			rect := ui.Rect{X: float32(sel.X), Y: float32(sel.Y), W: float32(sel.Width), H: float32(sel.Height)}
			shade := ui.RGBA(5, 12, 24, 0.38)
			p.Fill(ui.Rect{W: bounds.W, H: rect.Y}, shade, 0)
			p.Fill(ui.Rect{Y: rect.Y + rect.H, W: bounds.W, H: bounds.H - rect.Y - rect.H}, shade, 0)
			p.Fill(ui.Rect{Y: rect.Y, W: rect.X, H: rect.H}, shade, 0)
			p.Fill(ui.Rect{X: rect.X + rect.W, Y: rect.Y, W: bounds.W - rect.X - rect.W, H: rect.H}, shade, 0)
			accent := ui.RGB(32, 174, 255)
			outer := ui.Rect{X: rect.X - 1, Y: rect.Y - 1, W: rect.W + 2, H: rect.H + 2}
			p.Stroke(outer, ui.RGBA(2, 24, 49, 0.85), 0, 4)
			p.Stroke(rect, accent, 0, 2)
			drawSelectionHandles(p, rect, accent)
		})
		canvas.HandleInput(func(ev ui.InputEvent) bool {
			return handlePointer(ev, 0, 0)
		})

		// Dedicated transparent hit zones for selection interior, edges, and corners so the native cursor updates immediately on hover.
		// Keep the zones anchored to dragOrigin while resizing/moving so the active element stays mounted until pointer release.
		hitSel := r.selection
		if r.dragging && r.dragMode != recordDragNew {
			hitSel = r.dragOrigin
		}
		if r.scope == recordScopeArea && !(r.dragging && r.dragMode == recordDragNew) && hitSel.Valid() {
			sel := hitSel
			const edge = float32(8)
			const corner = float32(16)
			sx, sy := float32(sel.X), float32(sel.Y)
			sw, sh := float32(sel.Width), float32(sel.Height)

			addHitZone := func(key string, x, y, w, h float32, cursor ui.Cursor) {
				if w <= 0 || h <= 0 {
					return
				}
				zone := ui.Box(c.Key(key)).Absolute().Left(x).Top(y).Size(w, h).Cursor(cursor)
				zone.HandleInput(func(ev ui.InputEvent) bool {
					return handlePointer(ev, x, y)
				})
			}

			// Interior move zone.
			addHitZone("record-hit-move", sx+edge, sy+edge, sw-2*edge, sh-2*edge, ui.CursorMove)
			// Edges.
			addHitZone("record-hit-n", sx+edge, sy-edge, sw-2*edge, 2*edge, ui.CursorResizeNS)
			addHitZone("record-hit-s", sx+edge, sy+sh-edge, sw-2*edge, 2*edge, ui.CursorResizeNS)
			addHitZone("record-hit-w", sx-edge, sy+edge, 2*edge, sh-2*edge, ui.CursorResizeEW)
			addHitZone("record-hit-e", sx+sw-edge, sy+edge, 2*edge, sh-2*edge, ui.CursorResizeEW)
			// Corners (on top of edges for priority).
			addHitZone("record-hit-nw", sx-edge, sy-edge, corner, corner, ui.CursorResizeNWSE)
			addHitZone("record-hit-ne", sx+sw-edge, sy-edge, corner, corner, ui.CursorResizeNESW)
			addHitZone("record-hit-sw", sx-edge, sy+sh-edge, corner, corner, ui.CursorResizeNESW)
			addHitZone("record-hit-se", sx+sw-edge, sy+sh-edge, corner, corner, ui.CursorResizeNWSE)
		}

		// Show dimensions badge for active area selection.
		if r.scope == recordScopeArea {
			sel := r.currentSelection(r.display.Bounds.Width, r.display.Bounds.Height)
			if sel.Valid() {
				badgeY := float32(sel.Y - 28)
				if badgeY < 8 {
					badgeY = float32(sel.Y + 8)
				}
				label := fmt.Sprintf("%d × %d", sel.Width, sel.Height)
				textWidth, _ := c.MeasureText(0, ui.Span{Text: label, Size: 12, Weight: 600})
				badgeX := min(float32(sel.X), max(0, float32(r.display.Bounds.Width)-textWidth-24))
				ui.Box(c.Key("record-size-badge")).IgnoreInput(true).Absolute().Left(badgeX).Top(badgeY).
					Padding(4, 8).Radius(6).Background(ui.RGBA(5, 27, 51, 0.94)).Children(func() {
					ui.Text(c, label).
						FontSize(12).FontWeight(600).FontFeatures("tnum").TextColor(ui.RGB(245, 250, 255)).SingleLine()
				})
			}
		}
	})
}
