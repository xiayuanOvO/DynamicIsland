package island

import (
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	panelBodyPadding      = 0
	panelBodyWidth        = panelWidth - 2 - 2*panelBodyPadding
	overviewCardGap       = 1
	overviewToolCardWidth = (panelBodyWidth - overviewCardGap) / 2
	panelCardPreviewEnd   = 0.45
	panelCardDetailEnd    = 0.9
	panelCardInputStart   = 0.85
)

func (a *island) view(c *ui.Context) {
	defer measurePerformance().finish("构建/主窗")
	c.SetTheme(islandThemes[a.resolvedTheme()])
	c.Root().Background(ui.Transparent)
	frame := a.shownFrame
	w, h := int(frame.width), int(frame.height)
	notch := frame.notch
	topNotch := notch > 0.001
	root := ui.Column(c.Key("island")).MinWidth(0).MinHeight(0)
	if topNotch {
		ear, _, _ := notchMorphMetrics(frame.width, frame.height, notch)
		root.Padding(0, ear)
	} else {
		root.Radius(islandCornerRadius(frame.height)).Clip()
	}
	hovered := false
	if a.canvas.bounds.Width > 0 {
		width, height := c.Size()
		if int(width) == a.canvas.bounds.Width && int(height) == a.canvas.bounds.Height {
			a.canvas.warming = false
		}
		bounds := a.windowBounds(w, h)
		region := a.canvas.contentRect(bounds)
		root.Absolute().Left(float32(region.X)).Top(float32(region.Y)).Size(float32(w), float32(h))
		point := mygo.Screen.CursorScreenPoint()
		hovered = point.X >= bounds.X && point.X < bounds.X+w && point.Y >= bounds.Y && point.Y < bounds.Y+h
	} else {
		root.Fill()
		hovered = pointerOverWindow(a.win, root.Hovered())
	}
	if topNotch {
		glassNotchSurface(c, root, a.hasWindowBackdrop || c.Vibrancy(), notch)
	} else {
		glassSurface(c, root, a.hasWindowBackdrop || c.Vibrancy(), a.canvas.restore != nil)
	}
	if a.expanded && frame.content > 0.05 && a.settings.CoverStyle == coverStyleVinyl && a.resolvedStage() == widgetMedia && a.media.artworkColor.A > 0 && !a.todos.open && !a.clipboard.open && !a.idle.weatherOpen {
		auraAlpha := float32(0.18) * frame.content
		if c.Theme().Dark {
			auraAlpha = 0.28 * frame.content
		}
		auraColor := a.media.artworkColor.Alpha(auraAlpha)
		root.Draw(func(p *ui.Painter, r ui.Rect) {
			rad := islandCornerRadius(r.H)
			p.Clip(r, rad, func() {
				p.FillRadialGradient(r, ui.RadialGradient{
					Center: ui.Point{X: 0.14, Y: 0.36},
					Radius: r.W * 0.68,
					Stops: []ui.GradientStop{
						{Color: auraColor, At: 0},
						{Color: ui.Transparent, At: 1},
					},
				}, rad)
			})
		})
	}
	a.finishMove(c)
	if !a.moving {
		clipboardFocused := a.clipboard.open && c.WindowActive() && (a.clipboard.openedByShortcut || root.FocusWithin())
		a.hover(c, hovered || clipboardFocused)
	}

	a.updateMedia(c)
	a.updateBattery()
	a.updateIdleWeather()
	a.advanceCapsuleAlert(c.Now())
	if !a.moving {
		a.animation.retarget(a.targetFrame(), c.Now())
		a.scheduleWindowFrame(time.Now().Add(windowFrameInterval))
	}
	a.updateLyrics(c, frame, w, h)
	root.ContextMenu(a.menu)
	showWave := false
	root.Children(func() {
		showWave = a.header(c, frame.open)
		if a.expanded || h > compactHeight+1 {
			bodyWave := a.body(c, frame)
			showWave = showWave || bodyWave
		}
	})
	needWave := showWave || (a.mode() == islandModePlayback && (a.settings.RimGlow == rimGlowReactive || a.settings.RimGlow == rimGlowGradientWave) && !c.Preferences().ReduceMotion)
	a.updateWave(c, needWave && a.win != nil && a.win.IsVisible())
	a.paintPlaybackRimGlow(c, root, notch)
	a.shortcuts(c)
}

func (a *island) hover(c *ui.Context, hovered bool) {
	if hovered {
		a.leaveSince = time.Time{}
		return
	}
	if !a.expanded || a.media.scrubbing || a.todos.draft != nil || a.widgetDrag.active() || a.editingWidgets {
		return
	}
	now := c.Now()
	if a.leaveSince.IsZero() {
		a.leaveSince = now
	}
	remaining := 200*time.Millisecond - now.Sub(a.leaveSince)
	if remaining <= 0 {
		a.setExpanded(false)
	} else {
		c.After(remaining)
	}
}

func (a *island) header(c *ui.Context, open float32) bool {
	docked := a.dock.side.isSide()
	now := c.Now()
	a.checkTimer(now)
	mode := a.mode()
	track := a.media.track
	alertActive, alertProgress, alertExiting := false, float32(0), false
	if !docked && !a.expanded {
		alertActive, alertProgress, alertExiting = a.activeCapsuleAlert(now, c.Preferences().ReduceMotion)
		if !alertActive && len(a.alertQueue) > 0 && now.Before(a.alertHoldUntil) {
			c.After(a.alertHoldUntil.Sub(now))
		}
	}
	height := float32(compactHeight)
	if !docked && (mode != islandModeTodo || alertActive) {
		height = idleCapsuleHeight
	}
	height += (panelHeaderHeight - height) * open
	var offset float32
	if docked {
		offset = -float32(a.dock.side) * (dockTuck / 2.0) * (1 - open)
	}
	compactAlpha := 1 - animationPhase(open, 0, 0.6)
	baseAlpha := compactAlpha * (1 - alertProgress)
	baseShiftY := -7 * alertProgress
	showIdle := baseAlpha > 0.01 && mode == islandModeIdle
	showFace := showIdle && a.settings.showsIdleItem(idleItemFace)
	if !showFace {
		a.face = idleFaceState{}
	}
	header := ui.Row(c.Key("header")).FillWidth().Height(height).Shrink(0).
		Padding(0, 22).Gap(8).AlignItems(ui.Center)
	if a.expanded {
		header.DragWindow().Cursor(ui.CursorGrab)
	} else {
		header.HandleInput(a.capsuleInput).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label("展开灵动岛")
		press := a.press
		// MyGo can deliver the release a frame before it reports the click.
		if _, held := header.PressedButton(); press != nil && press.released && !held {
			a.press = nil
		}
		if header.Clicked() && (press == nil || (press.released && !press.moved)) {
			if alertActive && a.alert.kind == capsuleAlertTodo {
				a.clearCapsuleAlert()
				a.openTodos()
			} else if alertActive && a.alert.kind == capsuleAlertTimer {
				a.clearCapsuleAlert()
				a.openTimer()
			} else if alertActive && a.alert.kind == capsuleAlertTomorrowRain {
				a.clearCapsuleAlert()
				if a.idle.weather.condition != "" {
					a.openWeather()
				} else {
					a.showPanel()
				}
			} else if alertActive && a.alert.kind == capsuleAlertLowBattery {
				a.clearCapsuleAlert()
				a.openBattery()
			} else {
				var clickX float32
				if press != nil {
					clickX = press.localX
				}
				a.openFromCapsuleClick(clickX)
			}
		}
	}
	showWave := false
	header.Children(func() {
		if compactAlpha > 0 && alertActive {
			a.scheduleCapsuleAlert(c)
			if alertProgress > 0.01 {
				a.capsuleAlertView(c, compactAlpha*alertProgress, alertProgress, alertExiting)
			}
		}
		if showIdle {
			if docked {
				if showFace {
					slot := ui.Box(c.Key("idle-face")).Absolute().Left(0).Right(0).Top(0).Height(compactHeight).
						Translate(offset, 0).Opacity(baseAlpha)
					a.drawIdleFace(c, slot, baseAlpha, offset)
				}
			} else {
				a.idleCapsule(c, baseAlpha, baseShiftY)
			}
			return
		}
		if baseAlpha > 0.01 && mode == islandModePlayback {
			const coverSize, timeWidth, waveHeight = 26, 42, 20
			mediaHeight := float32(idleCapsuleHeight)
			showLyric := a.usesCompactLyrics()
			mediaWidth, waveInset, bandsPerBar := float32(compactMediaWidth-20), float32(46), 4
			if showLyric {
				mediaWidth = float32(compactMediaLyricWidth - 20)
			}
			if docked {
				mediaHeight = compactHeight
				mediaWidth, waveInset, bandsPerBar = 18, 0, 13
			} else if !showLyric && track.Rate > 0 {
				position := track.Elapsed(now)
				next := float64(int(position) + 1)
				if track.Duration <= 0 || next <= track.Duration {
					c.After(max(time.Millisecond, time.Duration((next-position)/track.Rate*float64(time.Second))))
				}
			}
			ui.Box(c.Key("compact-media")).Absolute().Left(0).Right(0).Top(0).Height(mediaHeight).
				Opacity(baseAlpha).Translate(offset, baseShiftY).IgnoreInput(true).Center().Children(func() {
				if showLyric {
					line := strings.TrimSpace(a.lyrics.rows[1])
					if line == "" {
						line = track.Title
					}
					if a.usesCompactLyricWave() {
						showWave = true
						a.media.updateWavePeaks(c, a.settings.waveFrameInterval())
						var fraction float32
						duration := track.Duration
						if duration <= 0 && a.media.catalogDuration > 0 {
							duration = a.media.catalogDuration
						}
						if duration > 0 {
							fraction = float32(min(1, max(0, track.Elapsed(now)/duration)))
							if track.Rate > 0 && fraction < 1 {
								c.After(200 * time.Millisecond)
							}
						}
						ui.Box(c.Key("compact-lyric-wave")).Absolute().Right(6).Bottom(0).
							Size(156, 26).IgnoreInput(true).Label("歌词律动").
							Draw(func(p *ui.Painter, r ui.Rect) {
								paintCompactBlurredPeakSpectrum(p, r, a.media.wave[:], a.media.wavePeaks[:], fraction, a.settings.waveColor(a.media.artworkColor, c.Theme().Dark))
							})
					}
					ui.Row(c.Key("compact-lyric-row")).Size(mediaWidth, mediaHeight).Shrink(0).
						Gap(8).AlignItems(ui.Center).Children(func() {
						a.media.cover(c.Key("compact-cover"), coverSize)
						a.compactLyricContent(c, line, max(1, mediaWidth-coverSize-8), mediaHeight)
					})
					return
				}
				showWave = true
				ui.Box(c).Size(mediaWidth, mediaHeight).Shrink(0).Children(func() {
					ui.Box(c.Key("compact-wave")).Absolute().Left(waveInset).Right(waveInset).
						Top((mediaHeight - waveHeight) / 2).Height(waveHeight).Label("播放律动").
						Draw(func(p *ui.Painter, r ui.Rect) {
							paintMediaBars(p, r, a.media.wave[:], bandsPerBar, 1, a.settings.waveColor(a.media.artworkColor, c.Theme().Dark))
						})
					if !docked {
						a.media.cover(c.Key("compact-cover"), coverSize).
							Absolute().Left(0).Top((mediaHeight - coverSize) / 2)
						ui.Text(c.Key("compact-time"), mediaTime(track.Elapsed(now))).
							Absolute().Right(0).Top((mediaHeight-16)/2).Size(timeWidth, 16).
							SingleLine().TextAlign(ui.Center).FontSize(11.5).FontWeight(600).TextColor(c.Theme().Text.Alpha(0.72))
					}
				})
			})
		}
		if baseAlpha > 0.01 && mode == islandModeTimer {
			a.compactTimerView(c, docked, baseAlpha, offset, baseShiftY)
		}
		if baseAlpha > 0.01 && mode == islandModeTodo {
			item := a.todos.next()
			width := float32(compactWidth)
			if docked {
				width = compactHeight
			}
			ui.Box(c.Key("compact-summary")).Absolute().Top(0).Left(0).Right(0).Height(compactHeight).
				Opacity(baseAlpha).Translate(offset, baseShiftY).IgnoreInput(true).Center().Children(func() {
				row := ui.Row(c).Size(width, compactHeight).Shrink(0).Gap(8).AlignItems(ui.Center)
				if docked {
					row.Justify(ui.Center)
				} else {
					row.Padding(0, 22)
				}
				row.Children(func() {
					ui.Icon(c, todoIcon).Size(16, 16).Shrink(0).TextColor(c.Theme().Accent)
					if !docked {
						ui.Text(c, item.Title).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(12).TextColor(c.Theme().Text)
					}
				})
			})
		}
	})
	return showWave
}

func (a *island) body(c *ui.Context, frame islandFrame) bool {
	return a.stageBody(c, frame)
}

func (a *island) gridBody(c *ui.Context, frame islandFrame) bool {
	opacity := frame.content
	todo, clipboard, weather := frame.todo, frame.clipboard, frame.weather
	if c.Preferences().ReduceMotion {
		todo, clipboard, weather = 0, 0, 0
		if a.todos.open {
			todo = 1
		}
		if a.clipboard.open {
			clipboard = 1
		}
		if a.idle.weatherOpen {
			weather = 1
		}
	}
	if !a.clipboard.Recording {
		clipboard = 0
	}
	progress := max(todo, clipboard, weather)
	detailOpen := a.todos.open || a.clipboard.open || a.idle.weatherOpen
	overviewOpacity := 1 - animationPhase(progress, 0, panelCardPreviewEnd)
	grid := a.panelWidgetLayout()

	body := ui.Column(c.Key("body")).Width(panelWidth-2).Shrink(0).Padding(0, panelBodyPadding, panelBodyBottomPadding).
		Opacity(opacity).Translate(0, 10*(1-opacity)).IgnoreInput(!a.expanded || opacity < 0.80)
	showWave := false
	body.Children(func() {
		containerHeight := grid.height
		if todo > 0 {
			detailHeight := float32(a.todos.detailHeight())
			if todo == 1 && frame.open == 1 {
				detailHeight = frame.height - panelHeaderHeight - panelBodyBottomPadding
			}
			containerHeight = grid.height + (detailHeight-grid.height)*todo
		} else if clipboard > 0 {
			containerHeight = grid.height + (clipboardPanelHeight-grid.height)*clipboard
		} else if weather > 0 {
			containerHeight = grid.height + (weatherDetailHeight-grid.height)*weather
		}

		gridBox := ui.Box(c.Key("widgets-grid")).FillWidth().Height(containerHeight).Shrink(0)
		gridBox.ObserveInput(func(ev ui.InputEvent) {
			if ev.Button != 0 {
				return
			}
			switch ev.Kind {
			case ui.InputPointerDown:
				if progress == 0 && !detailOpen {
					a.widgetDrag.beginPress(a, grid, ev.X, ev.Y, ev.Time)
				}
			case ui.InputPointerUp:
				a.widgetDrag.endPress(a, ev.Canceled)
			default:
			}
		})
		if a.widgetDrag.pressing || a.widgetDrag.dragging {
			px, py, _ := gridBox.PointerPosition()
			if remaining := a.widgetDrag.updatePointer(a, px, py, c.Now()); remaining > 0 {
				c.After(remaining)
			}
			grid = a.panelWidgetLayout()
			if a.widgetDrag.active() {
				gridBox.Cursor(ui.CursorGrabbing)
				if containerHeight < grid.height {
					gridBox.Height(grid.height)
				}
			}
		}

		dragging := a.widgetDrag.active()
		canConfigure := progress == 0 && !detailOpen && !dragging

		if a.editingWidgets && !dragging && progress == 0 && !detailOpen {
			gridBox.Cursor(ui.CursorGrab)
		}

		if progress < panelCardPreviewEnd && len(grid.slots) > 1 {
			slotsSnap := grid.slots
			lineColor := fadeColor(colorsFor(c.Theme().Dark).hairline, overviewOpacity)
			gridBox.DrawOver(func(p *ui.Painter, r ui.Rect) {
				for _, s := range slotsSnap {
					if s.col+s.cols < widgetGridCols {
						x := r.X + s.rect.X + s.rect.W
						p.Fill(ui.Rect{X: x, Y: r.Y + s.rect.Y, W: 1, H: s.rect.H}, lineColor, 0)
					}
					if s.rect.Y+s.rect.H+1 < r.H {
						y := r.Y + s.rect.Y + s.rect.H
						p.Fill(ui.Rect{X: r.X + s.rect.X, Y: y, W: s.rect.W, H: 1}, lineColor, 0)
					}
				}
			})
		}

		gridBox.Children(func() {
			if dragging {
				if target, ok := grid.slot(a.widgetDrag.id); ok {
					ui.Box(c.Key("widget-drop-slot")).Absolute().
						Left(target.rect.X).Top(target.rect.Y).Size(target.rect.W, target.rect.H).
						Radius(widgetCardRadius).Background(c.Theme().Accent.Alpha(0.12)).
						Border(1.5, c.Theme().Accent.Alpha(0.55)).IgnoreInput(true)
				}
			}

			for _, slot := range grid.slots {
				isDragged := dragging && a.widgetDrag.id == slot.id
				dx := a.widgetDrag.pointerX - a.widgetDrag.startX
				dy := a.widgetDrag.pointerY - a.widgetDrag.startY

				switch slot.id {
				case widgetTimer:
					continue
				case widgetBattery, widgetMedia:
					if progress >= panelCardPreviewEnd {
						continue
					}
					rect := slot.rect
					if isDragged {
						rect = a.widgetDrag.originRect
						rect.X += dx
						rect.Y += dy
					}
					wrapper := ui.Box(c.Key("widget-"+string(slot.id))).Absolute().
						Left(rect.X).Top(rect.Y).Size(rect.W, rect.H)
					if canConfigure {
						id := slot.id
						wrapper.ContextMenu(func(m *ui.Menu) { a.widgetSizeMenu(m, id) })
					}
					if isDragged {
						wrapper.ZIndex(20).Scale(1.03, 1.03).Opacity(0.95).Radius(16).
							Border(1.5, c.Theme().Accent.Alpha(0.55))
					} else {
						wrapper.Opacity(overviewOpacity).
							IgnoreInput(progress > 0 || detailOpen || dragging)
					}
					wrapper.Children(func() {
						if slot.id == widgetBattery {
							a.batteryWidget(c, slot.size, rect.W, rect.H)
						} else {
							showWave = a.mediaWidget(c, slot.size, rect.W, rect.H) && opacity > 0
						}
					})

				case widgetWeather:
					if !(weather > 0 || max(todo, clipboard) < panelCardPreviewEnd) {
						continue
					}
					weatherFade := max(0, max(todo, clipboard)-weather)
					cardOpacity := 1 - animationPhase(weatherFade, 0, panelCardPreviewEnd)
					left := slot.rect.X * (1 - weather)
					top := slot.rect.Y * (1 - weather)
					renderSlot := slot
					if isDragged {
						renderSlot.rect = a.widgetDrag.originRect
						left = a.widgetDrag.originRect.X + dx
						top = a.widgetDrag.originRect.Y + dy
					}
					card := a.weatherCardInSlot(c, renderSlot, weather, cardOpacity).
						Absolute().Left(left).Top(top)
					if canConfigure {
						card.ContextMenu(func(m *ui.Menu) { a.widgetSizeMenu(m, widgetWeather) })
					}
					if isDragged {
						card.ZIndex(20).Scale(1.03, 1.03).Opacity(0.95).
							Border(1.5, c.Theme().Accent.Alpha(0.55))
					} else if weather > 0 {
						card.ZIndex(5)
					}

				case widgetTodo:
					if !(todo > 0 || max(clipboard, weather) < panelCardPreviewEnd) {
						continue
					}
					todoFade := max(0, max(clipboard, weather)-todo)
					cardOpacity := 1 - animationPhase(todoFade, 0, panelCardPreviewEnd)
					left := slot.rect.X * (1 - todo)
					top := slot.rect.Y * (1 - todo)
					renderSlot := slot
					if isDragged {
						renderSlot.rect = a.widgetDrag.originRect
						left = a.widgetDrag.originRect.X + dx
						top = a.widgetDrag.originRect.Y + dy
					}
					card := a.todoCardInSlot(c, renderSlot, todo, cardOpacity, frame).
						Absolute().Left(left).Top(top)
					if canConfigure {
						card.ContextMenu(func(m *ui.Menu) { a.widgetSizeMenu(m, widgetTodo) })
					}
					if isDragged {
						card.ZIndex(20).Scale(1.03, 1.03).Opacity(0.95).
							Border(1.5, c.Theme().Accent.Alpha(0.55))
					} else if todo > 0 {
						card.ZIndex(5)
					}

				case widgetClipboard:
					if !(a.clipboard.Recording && (clipboard > 0 || max(todo, weather) < panelCardPreviewEnd)) {
						continue
					}
					clipboardFade := max(0, max(todo, weather)-clipboard)
					cardOpacity := 1 - animationPhase(clipboardFade, 0, panelCardPreviewEnd)
					left := slot.rect.X * (1 - clipboard)
					top := slot.rect.Y * (1 - clipboard)
					renderSlot := slot
					if isDragged {
						renderSlot.rect = a.widgetDrag.originRect
						left = a.widgetDrag.originRect.X + dx
						top = a.widgetDrag.originRect.Y + dy
					}
					card := a.clipboardCardInSlot(c, renderSlot, clipboard, cardOpacity, a.expanded && opacity >= 0.80).
						Absolute().Left(left).Top(top)
					if canConfigure {
						card.ContextMenu(func(m *ui.Menu) { a.widgetSizeMenu(m, widgetClipboard) })
					}
					if isDragged {
						card.ZIndex(20).Scale(1.03, 1.03).Opacity(0.95).
							Border(1.5, c.Theme().Accent.Alpha(0.55))
					} else if clipboard > 0 {
						card.ZIndex(5)
					}
				}

				if a.editingWidgets && canConfigure && !isDragged {
					id := slot.id
					name := widgetDisplayName(id)
					colors := colorsFor(c.Theme().Dark)
					closeBtn := ui.ButtonBase(c.Key("close-widget-"+string(id))).
						Absolute().Left(slot.rect.X+slot.rect.W-28).Top(slot.rect.Y+8).
						Size(20, 20).Radius(10).ZIndex(15).Center().
						Background(colors.pillBg).Border(0.75, colors.hairline).
						TextColor(c.Theme().TextMuted).Cursor(ui.CursorPointer).
						Label("关闭" + name)
					if closeBtn.Hovered() {
						closeBtn.Background(colors.problem).Border(0.75, colors.problem).TextColor(white)
					}
					closeBtn.Children(func() {
						ui.Icon(c, minusIcon).Size(10, 10)
					})
					if closeBtn.Clicked() {
						a.setWidgetHidden(id, true)
					}
				}
			}
		})

		if progress < panelCardPreviewEnd {
			footerH := float32(a.overviewFooterHeight())
			footerWrap := ui.Column(c.Key("overview-footer-wrap")).FillWidth().
				Height(footerH * (1 - progress)).Shrink(0).Justify(ui.End).
				Opacity(overviewOpacity).IgnoreInput(progress > 0 || detailOpen || dragging)
			footerWrap.Children(func() {
				a.overviewFooter(c)
			})
		}
	})
	a.widgetDrag.suppressClick = false
	return showWave
}

func (a *island) overviewFooter(c *ui.Context) {
	colors := colorsFor(c.Theme().Dark)
	if a.editingWidgets {
		if hidden := a.hiddenWidgets(); len(hidden) > 0 {
			ui.Row(c.Key("hidden-widgets-bar")).FillWidth().Height(widgetAddBarHeight).Shrink(0).
				Justify(ui.Center).AlignItems(ui.Center).Gap(10).
				DrawOver(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, colors.hairline, 0)
				}).Children(func() {
				for _, id := range hidden {
					name := widgetDisplayName(id)
					addBtn := ui.ButtonBase(c.Key("add-widget-"+string(id))).Row().Height(24).Shrink(0).
						Padding(0, 8).Gap(4).Radius(6).AlignItems(ui.Center).
						TextColor(c.Theme().Accent).Cursor(ui.CursorPointer).Label("添加" + name)
					if addBtn.Hovered() {
						addBtn.Background(c.Theme().Accent.Alpha(0.12))
					}
					addBtn.Children(func() {
						ui.Icon(c, plusIcon).Size(11, 11).TextColor(c.Theme().Accent)
						ui.Text(c, name).FontSize(11).FontWeight(600).SingleLine()
					})
					if addBtn.Clicked() {
						a.setWidgetHidden(id, false)
					}
				}
			})
		}
	}

	ui.Row(c.Key("overview-footer")).FillWidth().Height(panelFooterHeight).Shrink(0).
		Justify(ui.Center).AlignItems(ui.Center).Gap(12).
		DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, colors.hairline, 0)
		}).Children(func() {
		editLabel := "编辑组件"
		if a.editingWidgets {
			editLabel = "完成"
		}
		editBtn := ui.ButtonBase(c.Key("edit-widgets")).Height(24).Shrink(0).
			Padding(0, 10).Radius(6).Center().
			Cursor(ui.CursorPointer).Label(editLabel)
		if a.editingWidgets {
			editBtn.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
			if editBtn.Hovered() {
				editBtn.Background(c.Theme().AccentHover)
			}
		} else {
			editBtn.TextColor(c.Theme().TextMuted)
			if editBtn.Hovered() {
				editBtn.Background(colors.cardHover).TextColor(c.Theme().Text)
			}
		}
		editBtn.Children(func() {
			ui.Text(c, editLabel).FontSize(11.5).FontWeight(600).SingleLine()
		})
		if editBtn.Clicked() {
			a.editingWidgets = !a.editingWidgets
			now := time.Now()
			a.leaveSince = now.Add(800 * time.Millisecond)
			a.animation.retarget(a.targetFrame(), now)
		}

		ui.Box(c).Size(1, 12).Shrink(0).Background(colors.hairline)

		settingsBtn := ui.ButtonBase(c.Key("open-settings")).Size(26, 24).Shrink(0).
			Radius(6).Center().
			TextColor(c.Theme().TextMuted).Cursor(ui.CursorPointer).Label("设置")
		if settingsBtn.Hovered() {
			settingsBtn.Background(colors.cardHover).TextColor(c.Theme().Text)
		}
		settingsBtn.Children(func() {
			ui.Icon(c, settingsIcon).Size(14, 14)
		})
		if settingsBtn.Clicked() {
			a.openSettings()
		}
	})
}

func widgetHeaderBadge(c *ui.Context, icon *ui.SVG, size float32) {
	ui.Icon(c, icon).Size(size, size).Shrink(0).TextColor(c.Theme().Accent)
}

func panelCardSurface(c *ui.Context, progress, previewWidth, height float32) ui.Element {
	return ui.Box(c).Size(previewWidth+(panelBodyWidth-previewWidth)*progress, height).Shrink(0).Clip()
}

func (a *island) lyricMenu(m *ui.Menu, showOffset bool) {
	if showOffset {
		song := songForTrack(a.media.track)
		offset := a.lyricOffset(song)
		if m.Item("歌词提前 0.5 秒").Disabled(offset >= lyricOffsetMax).Chosen() {
			a.setLyricOffset(song, offset+lyricOffsetStep)
		}
		if m.Item("歌词延后 0.5 秒").Disabled(offset <= -lyricOffsetMax).Chosen() {
			a.setLyricOffset(song, offset-lyricOffsetStep)
		}
		if offset != 0 && m.Item("重置歌词偏移 ("+formatLyricOffset(offset)+")").Chosen() {
			a.setLyricOffset(song, 0)
		}
	}
	if m.Item("歌词管理…").Chosen() {
		if a.win != nil {
			a.win.Update(a.openLyricManager)
		} else {
			a.openLyricManager()
		}
	}
}

func (a *island) menu(m *ui.Menu) {
	if !a.expanded && a.hasDismissibleCapsuleAlert(time.Now()) {
		if m.Item("关闭当前提醒").Chosen() {
			a.clearCapsuleAlert()
		}
		m.Separator()
	}
	if a.mode() == islandModePlayback {
		a.lyricMenu(m, a.usesPlaybackLyrics())
		m.Separator()
	}
	if m.Item("回到屏幕顶部").Chosen() {
		a.recenter()
	}
	if m.Item("隐藏灵动岛").Chosen() {
		a.hide()
	}
	m.Separator()
	if m.Item("设置…").Chosen() {
		a.win.Update(a.openSettings)
	}
	if m.Item("退出").Chosen() {
		mygo.App.Quit()
	}
}

func (a *island) shortcuts(c *ui.Context) {
	if a.expanded && a.widgetDrag.active() {
		if c.Shortcut(0, ui.KeyEscape) {
			a.widgetDrag.cancel(a)
		}
		return
	}
	if a.expanded && a.editingWidgets {
		if c.Shortcut(0, ui.KeyEscape) {
			a.editingWidgets = false
		}
		return
	}
	if a.expanded && a.clipboard.open {
		a.clipboardShortcuts(c)
		return
	}
	if a.expanded && a.todos.open {
		if c.Shortcut(0, ui.KeyEscape) {
			if a.todos.draft != nil {
				a.todos.closeEditor()
			} else {
				a.todos.open = false
				a.extendHoverGrace()
			}
		}
		return
	}
	if a.expanded && a.idle.weatherOpen {
		if c.Shortcut(0, ui.KeyEscape) {
			a.idle.weatherOpen = false
			a.extendHoverGrace()
		}
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		if !a.expanded && a.hasDismissibleCapsuleAlert(c.Now()) {
			a.clearCapsuleAlert()
		} else {
			a.setExpanded(false)
		}
	}
}

func iconButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	button := ui.ButtonBase(c).Size(26, 26).Shrink(0).Radius(8).Center().
		TextColor(c.Theme().TextMuted).Label(label).Cursor(ui.CursorPointer)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
	}
	button.Children(func() {
		ui.Icon(c, icon).Size(15, 15)
	})
	return button
}
