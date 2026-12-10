package island

import (
	"dynamicisland/internal/screenrec"
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	recordCloseXIcon  = svg(`<path d="M7 7l10 10M17 7 7 17" stroke-width="2.4"/>`)
	recordChevronIcon = svg(`<path d="m7 10 5 5 5-5" stroke-width="2"/>`)
	recordFullIcon    = svg(`<rect x="3" y="5" width="18" height="14" rx="2.5"/><path d="M3 9h18M8 15h8"/>`)
	recordAreaIcon    = svg(`<rect x="3.5" y="5.5" width="17" height="13" rx="2" stroke-dasharray="3 2.2"/>`)
)

func recordHUDColors(dark, vibrant bool) (bg, border, text, muted, activeBg, hoverBg, divider ui.Color) {
	if dark {
		if vibrant {
			bg = ui.RGBA(44, 46, 52, 0.56)
		} else {
			bg = ui.RGBA(44, 46, 52, 0.94)
		}
		border = ui.RGBA(255, 255, 255, 0.16)
		text = ui.RGB(242, 244, 248)
		muted = ui.RGBA(242, 244, 248, 0.45)
		activeBg = ui.RGBA(255, 255, 255, 0.18)
		hoverBg = ui.RGBA(255, 255, 255, 0.10)
		divider = ui.RGBA(255, 255, 255, 0.16)
		return
	}
	if vibrant {
		bg = ui.RGBA(224, 226, 230, 0.58)
	} else {
		bg = ui.RGBA(218, 220, 224, 0.95)
	}
	border = ui.RGBA(255, 255, 255, 0.42)
	text = ui.RGB(20, 22, 26)
	muted = ui.RGBA(20, 22, 26, 0.38)
	activeBg = ui.RGBA(0, 0, 0, 0.13)
	hoverBg = ui.RGBA(0, 0, 0, 0.07)
	divider = ui.RGBA(0, 0, 0, 0.14)
	return
}

func (a *island) recordToolbarView(c *ui.Context) {
	dark := a.resolvedTheme() == themeDark
	c.SetTheme(islandThemes[a.resolvedTheme()])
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

	bg, border, text, muted, activeBg, hoverBg, divider := recordHUDColors(dark, c.Vibrancy())
	closeCircleBg := ui.RGB(32, 34, 40)
	closeCrossColor := ui.RGB(224, 227, 232)
	if dark {
		closeCircleBg = ui.RGB(214, 218, 226)
		closeCrossColor = ui.RGB(28, 30, 36)
	}

	ui.Row(c.Key("record-toolbar")).Fill().Radius(14).Clip().DragWindow().
		Background(bg).Border(1, border).AlignItems(ui.Center).Children(func() {
		// Left close button (solid circle with crisp x).
		closeBtn := ui.ButtonBase(c.Key("record-cancel")).Row().Size(36, 36).MarginLeft(6).
			Justify(ui.Center).AlignItems(ui.Center).Radius(8).Cursor(ui.CursorPointer).Label("取消")
		if closeBtn.Hovered() {
			closeBtn.Background(hoverBg)
		}
		closeBtn.Children(func() {
			ui.Box(c).Size(18, 18).Radius(9).Background(closeCircleBg).
				Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, recordCloseXIcon).Size(11, 11).TextColor(closeCrossColor)
			})
		})
		if closeBtn.Clicked() {
			a.cancelScreenRecordPrepare()
			return
		}

		// Scope mode buttons: full screen / area selection.
		scopeBtn := func(key, label string, icon *ui.SVG, target int) {
			selected := r.scope == target
			btn := ui.ButtonBase(c.Key(key)).Row().Height(36).Padding(0, 10).Gap(5).
				Justify(ui.Center).AlignItems(ui.Center).Radius(8).Cursor(ui.CursorPointer).Label(label)
			if selected {
				btn.Background(activeBg)
			} else if btn.Hovered() {
				btn.Background(hoverBg)
			}
			btn.Children(func() {
				ui.Icon(c, icon).Size(18, 18).TextColor(text)
				ui.Text(c, label).FontSize(12).FontWeight(520).TextColor(text).SingleLine()
			})
			if btn.Clicked() && (r.scope != target || target == recordScopeArea) {
				r.scope = target
				r.clearSelection()
				r.windowTargets = nil
				if target == recordScopeArea && r.overlayWin != nil {
					a.previewRecordWindows()
				}
				if a.settings.RecordScope != target {
					a.settings.RecordScope = target
					a.persistRecordSettings()
				}
				if r.overlayWin != nil {
					r.overlayWin.Invalidate()
					r.overlayWin.Show()
					r.overlayWin.Focus()
					raiseWindowAbove(r.toolbarWin, r.overlayWin)
				}
			}
		}

		ui.Row(c).Gap(2).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			scopeBtn("record-scope-full", "全屏", recordFullIcon, recordScopeFull)
			scopeBtn("record-scope-area", "范围", recordAreaIcon, recordScopeArea)
		})

		// Vertical separator.
		ui.Box(c).Width(1).Height(26).Shrink(0).Background(divider)

		// Audio selector via native popup menu (never clipped by the compact 50px toolbar window).
		sources := a.ensureRecordAudioSources()
		currentAudio := screenrec.ResolveAudioSource(sources, a.settings.RecordAudioID)
		audioBtn := ui.ButtonBase(c.Key("record-audio")).Row().Grow(1).MinWidth(0).Height(36).
			Margin(0, 6).Padding(0, 10).Gap(4).Justify(ui.Center).AlignItems(ui.Center).
			Radius(8).Cursor(ui.CursorPointer).Label("录制音频 " + currentAudio.Name)
		if audioBtn.Hovered() {
			audioBtn.Background(hoverBg)
		}
		audioBtn.Children(func() {
			ui.Text(c, currentAudio.Name).FontSize(12).FontWeight(520).TextColor(text).SingleLine().Ellipsis("…")
			ui.Icon(c, recordChevronIcon).Size(13, 13).Shrink(0).TextColor(text)
		})
		if audioBtn.Clicked() {
			a.popupRecordAudioMenu()
		}

		// Vertical separator before action button.
		ui.Box(c).Width(1).FillHeight().Shrink(0).Background(divider)

		// Right-side primary record action area matching macOS screenshot bar.
		canStart := a.canStartRecording()
		startLabel := "录制"
		if r.phase == recordPhaseStarting {
			startLabel = "启动中…"
		}
		startBtn := ui.ButtonBase(c.Key("record-start")).Row().Width(76).FillHeight().
			Justify(ui.Center).AlignItems(ui.Center).Label("开始录制")
		if canStart {
			startBtn.Cursor(ui.CursorPointer)
			if startBtn.Hovered() {
				startBtn.Background(hoverBg)
			}
		}
		startColor := text
		if !canStart {
			startColor = muted
		}
		startBtn.Children(func() {
			ui.Text(c, startLabel).FontSize(13).FontWeight(560).TextColor(startColor).SingleLine()
		})
		if canStart && startBtn.Clicked() {
			a.startScreenRecording()
		}
	})
}

func (a *island) popupRecordAudioMenu() {
	if a.recording.toolbarWin == nil {
		return
	}
	sources := a.ensureRecordAudioSources()
	current := screenrec.ResolveAudioSource(sources, a.settings.RecordAudioID)
	items := make([]*mygo.MenuItem, 0, len(sources))
	for _, src := range sources {
		s := src
		items = append(items, &mygo.MenuItem{
			Label:   s.Name,
			Type:    mygo.MenuItemRadio,
			Checked: s.ID == current.ID,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.settings.RecordAudioID = s.ID
				a.settingsSaveAt = time.Now()
				a.saveSettings()
				if a.recording.toolbarWin != nil {
					a.recording.toolbarWin.Invalidate()
				}
				if a.settingsWindow != nil {
					a.settingsWindow.Invalidate()
				}
			},
		})
	}
	a.unregisterRecordPrepareHotkeys()
	mygo.NewMenu(items).Popup(a.recording.toolbarWin)
	if a.recording.phase == recordPhasePrepare && a.recording.overlayWin != nil {
		a.registerRecordPrepareHotkeys()
		a.recording.overlayWin.Focus()
		raiseWindowAbove(a.recording.toolbarWin, a.recording.overlayWin)
	}
}

func (a *island) openRecordToolbar() {
	if a.win == nil {
		return
	}
	a.closeRecordToolbar()
	r := &a.recording
	const toolbarW, toolbarH = 446, 50
	bottom := int(a.recordToolbarBottomInset())
	pos := mygo.Point{
		X: r.display.Bounds.X + (r.display.Bounds.Width-toolbarW)/2,
		Y: r.display.Bounds.Y + r.display.Bounds.Height - toolbarH - bottom,
	}
	options := mygo.WindowOptions{
		Title: "录屏工具条", Content: ui.View(a.recordToolbarView),
		Position: &pos, Width: toolbarW, Height: toolbarH,
		Frameless: true, Transparent: true, Panel: true, AlwaysOnTop: true,
		SkipTaskbar: true, DisableResize: true,
		DisableMaximize: true, DisableMinimize: true, DisableFullScreen: true,
		CornerRadius: 14, BackgroundColor: "#00000000", Vibrancy: mygo.VibrancyHUD,
	}
	if runtime.GOOS == "windows" {
		// Focusing the selection overlay must not put its transparent
		// hit area above the toolbar.
		options.Parent = r.overlayWin
	}
	r.toolbarWin = mygo.NewWindow(options)
	makeIslandWindowBorderless(r.toolbarWin)
	excludeWindowFromCapture(r.toolbarWin)
	configureFloatingWindow(r.toolbarWin)
	r.toolbarWin.SetActiveAppearance(true)
	r.toolbarWin.OnClosed(func() {
		r.toolbarWin = nil
	})
	r.toolbarWin.ShowInactive()
	raiseWindowAbove(r.toolbarWin, r.overlayWin)
}

func (a *island) closeRecordToolbar() {
	if a.recording.toolbarWin != nil {
		w := a.recording.toolbarWin
		a.recording.toolbarWin = nil
		w.Close()
	}
}

func (a *island) openRecordBar() {
	a.closeRecordBar()
	if a.win == nil {
		return
	}
	r := &a.recording
	const barW, barH = 176, 38
	bottom := int(a.recordToolbarBottomInset())
	pos := mygo.Point{
		X: r.display.Bounds.X + (r.display.Bounds.Width-barW)/2,
		Y: r.display.Bounds.Y + r.display.Bounds.Height - barH - bottom,
	}
	r.barWin = mygo.NewWindow(mygo.WindowOptions{
		Title: "正在录屏", Content: ui.View(a.recordBarView),
		Position: &pos, Width: barW, Height: barH,
		Frameless: true, Transparent: true, Panel: true, AlwaysOnTop: true,
		SkipTaskbar: true, DisableResize: true,
		DisableMaximize: true, DisableMinimize: true, DisableFullScreen: true,
		CornerRadius: 14, BackgroundColor: "#00000000", Vibrancy: mygo.VibrancyHUD,
	})
	makeIslandWindowBorderless(r.barWin)
	excludeWindowFromCapture(r.barWin)
	configureFloatingWindow(r.barWin)
	r.barWin.SetActiveAppearance(true)
	r.barWin.OnClosed(func() {
		r.barWin = nil
	})
	r.barWin.ShowInactive()
	raiseWindowAbove(r.barWin, r.frameWin)
}

func (a *island) recordBarView(c *ui.Context) {
	dark := a.resolvedTheme() == themeDark
	c.SetTheme(islandThemes[a.resolvedTheme()])
	c.Root().Background(ui.Transparent)
	r := &a.recording
	elapsed := time.Since(r.startedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	c.After(time.Second)

	mins := int(elapsed.Minutes())
	secs := int(elapsed.Seconds()) % 60
	clock := fmt.Sprintf("%02d:%02d", mins, secs)

	bg, border, text, _, _, hoverBg, divider := recordHUDColors(dark, c.Vibrancy())

	ui.Row(c.Key("record-bar")).Fill().Radius(14).Clip().DragWindow().
		Background(bg).Border(1, border).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).Padding(0, 10, 0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("record-dot")).Size(8, 8).Radius(4).Background(ui.RGB(239, 68, 68))
			ui.Text(c, clock).FontSize(13).FontWeight(600).TextColor(text).SingleLine()
		})
		ui.Box(c).Width(1).FillHeight().Shrink(0).Background(divider)
		stopBtn := ui.ButtonBase(c.Key("record-stop")).Row().Width(58).FillHeight().
			Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label("停止")
		if stopBtn.Hovered() {
			stopBtn.Background(hoverBg)
		}
		stopBtn.Children(func() {
			ui.Text(c, "停止").FontSize(12).FontWeight(560).TextColor(text).SingleLine()
		})
		if stopBtn.Clicked() {
			a.stopScreenRecording()
		}
	})
}

func (a *island) closeRecordBar() {
	if a.recording.barWin != nil {
		w := a.recording.barWin
		a.recording.barWin = nil
		w.Close()
	}
}

func (a *island) closeRecordActiveUI() {
	a.closeRecordBar()
	a.closeRecordFrame()
	a.recording.recordingArea = nil
}

func recordFrameBounds(display mygo.Rectangle, area screenrec.Rect) mygo.Rectangle {
	const pad = 2
	x1 := display.X + area.X - pad
	y1 := display.Y + area.Y - pad
	x2 := display.X + area.X + area.Width + pad
	y2 := display.Y + area.Y + area.Height + pad
	if display.Width > 0 {
		x1 = max(display.X, x1)
		x2 = min(display.X+display.Width, x2)
	}
	if display.Height > 0 {
		y1 = max(display.Y, y1)
		y2 = min(display.Y+display.Height, y2)
	}
	return mygo.Rectangle{
		X:      x1,
		Y:      y1,
		Width:  max(4, x2-x1),
		Height: max(4, y2-y1),
	}
}

func (a *island) openRecordFrame(area screenrec.Rect) {
	if !area.Valid() {
		return
	}
	a.closeRecordFrame()
	r := &a.recording
	r.frameActive = true
	if a.win == nil {
		return
	}
	bounds := recordFrameBounds(r.display.Bounds, area)
	pos := mygo.Point{X: bounds.X, Y: bounds.Y}
	r.frameWin = mygo.NewWindow(mygo.WindowOptions{
		Title: "录屏边框", Content: ui.View(a.recordFrameView),
		Position: &pos, Width: bounds.Width, Height: bounds.Height,
		Hidden: true, Frameless: true, Transparent: true, Panel: true, AlwaysOnTop: true,
		SkipTaskbar: true, IgnoreMouseEvents: true, DisableResize: true, DisableMove: true,
		DisableMaximize: true, DisableMinimize: true, DisableFullScreen: true,
		DisableShadow: true, BackgroundColor: "#00000000",
	})
	makeIslandWindowBorderless(r.frameWin)
	excludeWindowFromCapture(r.frameWin)
	configureFloatingWindow(r.frameWin)
	allowWindowOverMenuBar(r.frameWin, bounds)
	r.frameWin.OnClosed(func() {
		r.frameWin = nil
		r.frameActive = false
	})
	r.frameWin.ShowInactive()
}

func (a *island) closeRecordFrame() {
	a.recording.frameActive = false
	if a.recording.frameWin != nil {
		w := a.recording.frameWin
		a.recording.frameWin = nil
		w.Close()
	}
}

func (a *island) recordFrameView(c *ui.Context) {
	c.SetTheme(islandThemes[a.resolvedTheme()])
	c.Root().Background(ui.Transparent)
	ui.Box(c.Key("record-active-frame")).Fill().Draw(func(p *ui.Painter, bounds ui.Rect) {
		rect := ui.Rect{X: 1, Y: 1, W: max(0, bounds.W-2), H: max(0, bounds.H-2)}
		p.Stroke(rect, ui.RGBA(239, 68, 68, 0.85), 0, 2)
	})
}

func (a *island) recordToolbarBottomInset() float32 {
	r := &a.recording
	boundsBottom := r.display.Bounds.Y + r.display.Bounds.Height
	workBottom := r.display.WorkArea.Y + r.display.WorkArea.Height
	inset := float32(120)
	if workBottom > 0 && boundsBottom > workBottom {
		inset = max(inset, float32(boundsBottom-workBottom)+28)
	}
	return inset
}
