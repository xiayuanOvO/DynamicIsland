package island

import (
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *island) view(c *ui.Context) {
	defer measurePerformance().finish("构建/主窗")
	c.SetTheme(islandThemes[a.resolvedTheme()])
	c.Root().Background(ui.Transparent)
	if a.monitor != nil {
		c.Root().DrawOver(func(p *ui.Painter, _ ui.Rect) { a.monitor.frame(p.Now()) })
	}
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
		hovered = screenPointInBounds(a.cursorScreenPoint(), bounds)
	} else {
		root.Fill()
		hovered = pointerOverWindow(a.win, root.Hovered())
	}
	var baseDraw, auraDraw func(*ui.Painter, ui.Rect)
	if topNotch {
		baseDraw = glassNotchPainter(c, a.hasWindowBackdrop || c.Vibrancy(), notch)
	} else {
		baseDraw = configureGlassSurface(c, root, a.hasWindowBackdrop || c.Vibrancy(), a.canvas.restore != nil)
	}
	if a.expanded && frame.content > 0.05 && a.settings.CoverStyle == coverStyleVinyl && a.resolvedStage() == widgetMedia && a.media.artworkColor.A > 0 && !a.todos.open && !a.clipboard.open {
		auraAlpha := float32(0.18) * frame.content
		if c.Theme().Dark {
			auraAlpha = 0.28 * frame.content
		}
		auraColor := a.media.artworkColor.Alpha(auraAlpha)
		auraDraw = func(p *ui.Painter, r ui.Rect) {
			paintVinylAura(p, r, auraColor)
		}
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
	// Release deleted rows on time even if the user left the todo panel.
	if undo := a.todos.pendingUndo(c.Now()); undo != nil {
		c.After(undo.expires.Sub(c.Now()))
	}
	if !a.moving {
		a.retargetWindow(c.Now())
		a.scheduleWindowFrame(time.Now().Add(windowFrameInterval))
	}
	a.updateLyrics(c, frame, w, h)
	root.ContextMenu(a.menu)
	showWave := false
	root.Children(func() {
		showWave = a.header(c, frame.open)
		if a.expanded || h > compactHeight+1 {
			bodyWave := a.stageBody(c, frame)
			showWave = showWave || bodyWave
		}
	})
	needWave := showWave || (a.mode() == islandModePlayback && (a.settings.RimGlow == rimGlowReactive || a.settings.RimGlow == rimGlowGradientWave) && !c.Preferences().ReduceMotion)
	a.updateWave(c, needWave && a.win != nil && a.win.IsVisible())
	waveDraw := a.paintPlaybackRimGlow(c, root, notch)
	if baseDraw != nil || auraDraw != nil || waveDraw != nil {
		setSurfaceDraw(root, notch, a.canvas.restore != nil, baseDraw, auraDraw, waveDraw)
	}
	a.shortcuts(c)
}

func paintVinylAura(p *ui.Painter, r ui.Rect, auraColor ui.Color) {
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.14, Y: 0.36},
		Radius: r.W * 0.68,
		Stops: []ui.GradientStop{
			{Color: auraColor, At: 0},
			{Color: ui.Transparent, At: 1},
		},
	}, 0)
}

func (a *island) cursorScreenPoint() mygo.Point {
	if a.cursorPoint != nil {
		return a.cursorPoint()
	}
	return mygo.Screen.CursorScreenPoint()
}

func screenPointInBounds(point mygo.Point, bounds mygo.Rectangle) bool {
	return point.X >= bounds.X && point.X < bounds.X+bounds.Width &&
		point.Y >= bounds.Y && point.Y < bounds.Y+bounds.Height
}

func (a *island) hover(c *ui.Context, hovered bool) {
	if a.expanded && a.hoverGraceBounds.Width > 0 && a.hoverGraceBounds.Height > 0 {
		target := a.targetFrame()
		targetBounds := a.windowBounds(int(target.width), int(target.height))
		point := a.cursorScreenPoint()
		inTarget := screenPointInBounds(point, targetBounds)
		if !inTarget && screenPointInBounds(point, a.hoverGraceBounds) {
			a.leaveSince = time.Time{}
			if !hovered {
				// Once the window shrinks past the pointer, mouse moves may not wake the view.
				c.After(80 * time.Millisecond)
			}
			return
		}
		a.hoverGraceBounds = mygo.Rectangle{}
		hovered = hovered || inTarget
	}
	if hovered {
		a.leaveSince = time.Time{}
		return
	}
	if !a.expanded || a.media.scrubbing || a.todos.draft != nil || a.idle.citySearch != nil {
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
	canClick := true
	if a.expanded {
		header.DragWindow().Cursor(ui.CursorGrab)
	} else {
		header.HandleInput(a.capsuleInput).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label("展开灵动岛")
		press := a.press
		// MyGo can deliver the release a frame before it reports the click.
		if _, held := header.PressedButton(); press != nil && press.released && !held {
			a.press = nil
		}
		canClick = press == nil || (press.released && !press.moved)
		if header.Clicked() && canClick {
			if alertActive && a.alert.kind == capsuleAlertTodo {
				a.openTodoCapsule()
			} else if alertActive && a.alert.kind == capsuleAlertTimer {
				a.clearCapsuleAlert()
				a.openTimer()
			} else if alertActive && a.alert.kind == capsuleAlertTomorrowRain {
				a.clearCapsuleAlert()
				a.openWeather()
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
			var timerInset float32
			var peekTimer bool
			if !docked && a.timer.active() && !a.settings.StageRailHidden[widgetTimer] {
				timerInset, peekTimer = a.mediaTimerButton(c, baseAlpha, baseShiftY, !a.expanded && !alertActive, canClick)
			}
			if docked {
				mediaHeight = compactHeight
				mediaWidth, waveInset, bandsPerBar = 18, 0, 13
			} else if !showLyric && !peekTimer && track.Rate > 0 {
				position := track.Elapsed(now)
				next := float64(int(position) + 1)
				if track.Duration <= 0 || next <= track.Duration {
					c.After(max(time.Millisecond, time.Duration((next-position)/track.Rate*float64(time.Second))))
				}
			}
			ui.Box(c.Key("compact-media")).Absolute().Left(0).Right(0).Top(0).Height(mediaHeight).
				Opacity(baseAlpha).Translate(offset, baseShiftY).IgnoreInput(true).Center().Children(func() {
				if showLyric {
					lineWidth := max(1, mediaWidth-coverSize-8-timerInset)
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
						ui.Box(c.Key("compact-lyric-wave")).Absolute().Right(6+timerInset).Bottom(0).
							Size(min(156, lineWidth), 26).IgnoreInput(true).Label("歌词律动").
							Draw(func(p *ui.Painter, r ui.Rect) {
								paintCompactBlurredPeakSpectrum(p, r, a.media.wave[:], a.media.wavePeaks[:], fraction, a.settings.waveColor(a.media.artworkColor, c.Theme().Dark))
							})
					}
					ui.Row(c.Key("compact-lyric-row")).Size(mediaWidth, mediaHeight).Padding(0, timerInset, 0, 0).Shrink(0).
						Gap(8).AlignItems(ui.Center).Children(func() {
						a.media.cover(c.Key("compact-cover"), coverSize)
						a.compactLyricContent(c, line, lineWidth, mediaHeight)
					})
					return
				}
				showWave = true
				ui.Box(c).Size(mediaWidth, mediaHeight).Shrink(0).Children(func() {
					left, right := waveInset, waveInset+timerInset
					if peekTimer {
						left, right = coverSize+10, timerInset
						if mediaWidth-left-right < 52 {
							// Use the four-bar dock layout when the clock needs more room.
							bandsPerBar = 13
						}
					}
					ui.Box(c.Key("compact-wave")).Absolute().Left(left).Right(right).
						Top((mediaHeight - waveHeight) / 2).Height(waveHeight).Label("播放律动").
						Draw(func(p *ui.Painter, r ui.Rect) {
							paintMediaBars(p, r, a.media.wave[:], bandsPerBar, 1, a.settings.waveColor(a.media.artworkColor, c.Theme().Dark))
						})
					if !docked {
						a.media.cover(c.Key("compact-cover"), coverSize).
							Absolute().Left(0).Top((mediaHeight - coverSize) / 2)
					}
					if !docked && !peekTimer {
						ui.Text(c.Key("compact-time"), mediaTime(track.Elapsed(now))).
							Absolute().Right(timerInset).Top((mediaHeight-16)/2).Size(timeWidth, 16).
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

func widgetHeaderBadge(c *ui.Context, icon *ui.SVG, size float32) {
	ui.Icon(c, icon).Size(size, size).Shrink(0).TextColor(c.Theme().Accent)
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
	if m.Item("隐藏灵动岛").Chosen() {
		a.hide()
	}
	if m.Item("设置…").Chosen() {
		a.win.Update(a.openSettings)
	}
}

func (a *island) shortcuts(c *ui.Context) {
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
	if a.expanded && a.idle.citySearch != nil {
		if c.Shortcut(0, ui.KeyEscape) || a.idle.citySearch.escaped {
			a.idle.citySearch = nil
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
