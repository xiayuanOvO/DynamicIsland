package island

import (
	"runtime"
	"time"

	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	compactWidth           = 244
	compactMediaWidth      = 200
	compactMediaLyricWidth = 276
	compactHeight          = 52
	panelHeaderHeight      = 12
	panelBodyBottomPadding = 0
	panelWidth             = 548
	windowRadius           = 24
	hotkey            = "CmdOrCtrl+Alt+Space"
	recordHotkey      = "Alt+Shift+R"
)

// Background checks run on the UI thread without scheduling a paint.
type refreshTimer struct {
	timer *time.Timer
}

func (r *refreshTimer) schedule(delay time.Duration, check func()) {
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if r.timer == timer {
				r.timer = nil
				check()
			}
		})
	})
	r.timer = timer
}

func (r *refreshTimer) stop() {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

type island struct {
	win                   *mygo.Window
	hasWindowBackdrop     bool
	refreshWindowRegion   func(mygo.Rectangle)
	tray                  *mygo.Tray
	statePath             string
	previews              map[string]*cachedPreview
	previewJobs           chan previewJob
	previewClock          uint64
	animation             islandAnimation
	media                 islandMedia
	player                *fullscreenPlayer
	fullscreenCheck       refreshTimer
	battery               islandBattery
	lyrics                lyricOverlay
	idle                  idleInfo
	face                  idleFaceState
	alert                 capsuleAlert
	alertQueue            []capsuleAlert
	alertState            alertState
	alertHoldUntil        time.Time
	alertWake             refreshTimer
	expanded              bool
	hiddenForFullscreen   bool
	hiddenByUser          bool
	leaveSince            time.Time
	hotkeyFailed          bool
	registeredHotkey      string
	editingHotkey         bool
	hotkeyProblem         string
	centerX               int
	top                   int
	dock                  edgeDock
	wasTopNotch           bool
	moving                bool
	press                 *capsulePress
	resizing              bool
	windowFramePending    bool
	wakeWindowDisplayLink func()
	shownFrame            islandFrame

	canvas transitionCanvas

	todos              todoComponent
	clipboard          clipboardComponent
	recording          screenRecordComponent
	timer              timerComponent
	audioOut           audioOutputComponent
	widgetDrag         widgetDragState
	editingWidgets     bool
	activeStage        panelWidgetID
	settings           appSettings
	updates            appUpdates
	citySearch         weatherCitySearch
	idleSettingsList   ui.ListState
	settingsPage       string
	settingsWindow     *mygo.Window
	lyricMgr           lyricManager
	settingsSaveAt     time.Time
	settingsSaveFailed bool
	openAtLogin        bool
	openAtLoginErr     string
	getOpenAtLogin     func() bool
	setOpenAtLogin     func(bool) error
	isSystemDark       func() bool
	listDisplays       func() ([]mygo.Display, mygo.Display)
	appLogErr          string
	performanceLogErr  string
	versionClicks      int
	versionClickAt     time.Time
	debugUnlocked      bool
}

func (a *island) start() {
	a.applyTheme()
	a.alertHoldUntil = time.Now().Add(startupAlertDelay)
	displays, primary := a.connectedDisplays()
	a.centerX, a.top, a.dock = resolvePlacement(a.settings, displays, primary)
	frame := a.targetFrame()
	a.shownFrame = frame
	a.animation = islandAnimation{from: frame, to: frame, started: time.Now()}
	bounds := a.windowBounds(int(frame.width), int(frame.height))
	options := mygo.WindowOptions{
		Title: "灵动岛", Content: ui.View(a.view),
		X: bounds.X, Y: bounds.Y,
		Width: int(frame.width), Height: int(frame.height), MinWidth: compactHeight, MinHeight: idleCapsuleHeight,
		Frameless: true, Transparent: true, Panel: true, AlwaysOnTop: true,
		Hidden: true, SkipTaskbar: true, DisableResize: true, DisableMaximize: true,
		DisableMinimize: true, DisableFullScreen: true, CornerRadius: windowRadius,
		BackgroundColor: "#00000000", Vibrancy: mygo.VibrancyGlass,
	}
	if runtime.GOOS == "windows" {
		// The Windows backdrop is clipped inside the composition tree.
		options.Vibrancy = mygo.VibrancyNone
		options.DisableShadow = true
	}
	a.win = mygo.NewWindow(options)
	makeIslandWindowBorderless(a.win)
	a.wasTopNotch = frame.notch > 0.001
	setIslandWindowShape(a.win, int(frame.width), int(frame.height), frame.notch)
	configureFloatingWindow(a.win)
	a.wakeWindowDisplayLink = startWindowDisplayLink(a)
	a.media.adapter = nowplaying.Adapter()
	a.startPreviews()
	a.win.SetActiveAppearance(true)
	a.hasWindowBackdrop, a.refreshWindowRegion = configureWindowGlass(a.win, windowRadius, func() float32 {
		return a.shownFrame.notch
	})
	if a.refreshWindowRegion != nil {
		a.applyWindowFrame(frame, false)
	}
	a.win.OnMove(a.windowMoved)
	a.win.OnBlur(a.clipboardWindowBlurred)
	mygo.Screen.OnDisplaysChanged(a.restorePlacement)
	mygo.Theme.OnUpdated(func() {
		if a.settings.Theme != themeSystem {
			return
		}
		if a.win != nil {
			a.win.Invalidate()
		}
		if a.settingsWindow != nil {
			a.settingsWindow.Invalidate()
		}
		if a.lyricMgr.win != nil {
			a.lyricMgr.win.Invalidate()
		}
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		defer flushLogs()
		defer setPerformanceLogging(false)
		a.saveSettings()
		if a.clipboard.stop != nil {
			a.clipboard.stop()
		}
		if a.clipboard.store != nil {
			a.clipboard.store.Close()
			a.clipboard.store = nil
		}
		if a.media.stopWatch != nil {
			a.media.stopWatch()
			a.media.stopWatch = nil
		}
		a.media.stopWave()
		a.battery.refresh.stop()
		a.idle.refresh.stop()
		a.alertWake.stop()
		a.face.cursorWatch.stop()
		a.audioOut.stopVolumeWatch()
		a.timer.stopWatch()
		a.shutdownScreenRecord()
		close(a.previewJobs)
		mygo.GlobalShortcut.UnregisterAll()
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
	if keys := a.settings.toggleHotkey(); a.registerToggleShortcut(keys) != nil {
		a.hotkeyFailed = true
		if a.settingsWindow != nil {
			a.settingsWindow.Invalidate()
		}
		if a.lyricMgr.win != nil {
			a.lyricMgr.win.Invalidate()
		}
	} else {
		a.registeredHotkey = keys
	}
	if keys := a.settings.recordHotkey(); a.registerRecordShortcut(keys) != nil {
		a.recording.hotkeyFailed = true
		if a.settingsWindow != nil {
			a.settingsWindow.Invalidate()
		}
	} else {
		a.recording.registeredShortcut = keys
	}
	a.createTray()
	a.syncClipboardRecording()
	a.watchMedia()
	a.watchSystemVolume()
	a.watchTodoReminders()
	a.watchFullscreen()
	a.refreshBattery()
	if !a.hiddenForFullscreen {
		a.win.ShowInactive()
	}
}

func (a *island) trayMenu() *mygo.Menu {
	visibility := &mygo.MenuItem{
		ID:    "toggle-visibility",
		Label: "隐藏灵动岛",
		Click: func(*mygo.MenuItem, *mygo.Window) { a.hide() },
	}
	if a.hiddenByUser {
		visibility.Label = "显示灵动岛"
		visibility.Click = func(*mygo.MenuItem, *mygo.Window) { a.show() }
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "回到屏幕顶部", Click: func(*mygo.MenuItem, *mygo.Window) { a.recenter() }},
		visibility,
		mygo.Separator(),
		{Label: "设置…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings() }},
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

func (a *island) syncTrayMenu() {
	if a.tray != nil {
		a.tray.SetMenu(a.trayMenu())
	}
}

func (a *island) createTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "dynamic-island", Icon: trayIcon(), IconIsTemplate: true, ToolTip: "灵动岛", Menu: a.trayMenu(),
	})
	if err != nil {
		return
	}
	a.tray = tray
	a.tray.OnClick(a.toggle)
}

func (a *island) toolsPreviewHeight() int {
	height := a.todos.previewHeight()
	if a.clipboard.Recording {
		height = max(height, a.clipboard.previewHeight())
	}
	return height
}

func (a *island) overviewFooterHeight() int {
	h := panelFooterHeight
	if a.panelWidgetLayout().height > 0 {
		h += panelFooterGap
	}
	if a.editingWidgets && len(a.hiddenWidgets()) > 0 {
		h += widgetAddBarHeight + panelFooterGap
	}
	return h
}

func (a *island) overviewHeight() int {
	return a.stageOverviewHeight()
}

func (a *island) panelHeight() int {
	if a.todos.open {
		return panelHeaderHeight + panelBodyBottomPadding + a.todos.detailHeight()
	}
	if a.clipboard.open {
		return panelHeaderHeight + panelBodyBottomPadding + clipboardPanelHeight
	}
	if a.idle.weatherOpen {
		return panelHeaderHeight + panelBodyBottomPadding + weatherDetailHeight
	}
	return a.overviewHeight()
}

func (a *island) setExpanded(expanded bool) {
	if a.moving {
		return
	}
	a.expanded = expanded
	if !expanded {
		a.activeStage = ""
		a.widgetDrag.cancel(a)
		a.editingWidgets = false
		a.todos.open = false
		a.todos.draft, a.todos.leaving = nil, nil
		a.clipboard.open, a.clipboard.confirmClear = false, false
		a.clipboard.pendingPaste = nil
		a.idle.weatherOpen = false
	}
	a.media.scrubbing = false
	now := time.Now()
	if !expanded {
		a.advanceCapsuleAlert(now)
	}
	a.leaveSince = now
	if expanded {
		// Hovering clears this grace; external opens remain reachable.
		a.leaveSince = now.Add(800 * time.Millisecond)
	}
	a.animation.retarget(a.targetFrame(), now)
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) hide() {
	a.hiddenByUser = true
	a.hideWindows()
	a.syncTrayMenu()
}

func (a *island) hideWindows() {
	if a.moving {
		a.moving = false
		a.animation.resume(time.Now())
	}
	a.lyrics.rows = [3]string{}
	if a.lyrics.win != nil {
		a.lyrics.win.Hide()
	}
	a.face = idleFaceState{}
	a.media.stopWave()
	if a.win != nil {
		a.win.Hide()
	}
}

func (a *island) show() {
	a.hiddenByUser = false
	a.syncTrayMenu()
	if a.hiddenForFullscreen {
		return
	}
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
	a.setExpanded(true)
}

func (a *island) showPanel() {
	wasHidden := a.hiddenByUser
	a.hiddenByUser = false
	if a.win != nil && !a.win.IsVisible() && !a.hiddenForFullscreen {
		a.show()
		return
	}
	if wasHidden {
		a.syncTrayMenu()
	}
	a.setExpanded(true)
	if a.win != nil && !a.hiddenForFullscreen {
		a.win.Update(a.win.Focus)
	}
}

func (a *island) toggle() {
	if a.win.IsVisible() && a.expanded {
		a.setExpanded(false)
		return
	}
	a.show()
}

func (a *island) recenter() {
	displays, primary := a.connectedDisplays()
	target := primary
	if d, ok := findDisplayByID(displays, a.settings.DisplayID); ok {
		target = d
	}
	area := target.WorkArea
	a.dock = edgeDock{}
	a.centerX, a.top = area.X+area.Width/2, area.Y+14
	a.settings.Position = islandPosition{}
	if a.statePath != "" {
		_ = a.settings.save(a.settingsPath())
	}
	if a.win != nil {
		a.applyWindowFrame(a.shownFrame, false)
		a.win.Invalidate()
	}
}

func (a *island) applyWindowFrame(frame islandFrame, animated bool) {
	previous := a.shownFrame
	a.shownFrame = frame
	bounds := a.windowBounds(int(frame.width), int(frame.height))
	nativeBounds := bounds
	if a.refreshWindowRegion != nil {
		// Windows can present the old surface at the new origin for one
		// refresh. Reserve the overview before the first click and keep
		// the same HWND bounds through expansion and collapse.
		a.canvas.bounds = mygo.Rectangle{}
		region := mygo.Rectangle{}
		if !a.dock.side.isSide() {
			width := panelWidth
			if a.dock.side.isTop() {
				width += 2 * notchEar
			}
			nativeBounds = a.windowBounds(max(width, bounds.Width), max(a.overviewHeight(), bounds.Height))
			a.canvas.bounds = nativeBounds
			region = a.canvas.contentRect(bounds)
		}
		if a.win.Bounds() != nativeBounds {
			a.resizing = true
			a.win.SetBounds(nativeBounds)
			a.resizing = false
		}
		a.refreshWindowRegion(region)
		return
	}
	usingCanvas := false
	keepExpandedCanvas := a.clipboard.Recording && a.animation.to.open == 1
	topNotch := frame.notch > 0.001
	morphingNotch := frame.notch != a.animation.to.notch
	if animated && (frame != a.animation.to || keepExpandedCanvas) && !a.dock.side.isSide() && !morphingNotch {
		starting := a.canvas.restore == nil
		if starting && (keepExpandedCanvas || a.animation.from.open != a.animation.to.open || a.animation.from.todo != a.animation.to.todo ||
			a.animation.from.clipboard != a.animation.to.clipboard || a.animation.from.weather != a.animation.to.weather) {
			a.canvas = startTransitionCanvas(a.win, topNotch)
			if a.canvas.restore != nil {
				target := a.transitionCanvasBounds(a.canvas.bounds, keepExpandedCanvas)
				if a.canvas.bounds != target {
					// Paint the current island at the larger backing size
					// before starting the visible transition.
					a.canvas.warming = true
					a.shownFrame = previous
					bounds = a.windowBounds(int(previous.width), int(previous.height))
					a.animation.started = a.animation.lastTick
				}
				a.canvas.bounds = target
			}
		}
		if a.canvas.restore != nil && a.canvas.contains(bounds) {
			usingCanvas = true
			nativeBounds = a.canvas.bounds
			if starting || frame.width != previous.width || frame.height != previous.height {
				region := a.canvas.contentRect(bounds)
				a.canvas.reshape(region, nativeBounds.Height)
				a.win.SetInputRegion([]mygo.Rectangle{region})
			}
		}
	}
	var restore func()
	if !usingCanvas {
		restore = a.canvas.restore
		a.canvas = transitionCanvas{}
	}
	if a.win.Bounds() != nativeBounds {
		a.resizing = true
		setIslandWindowBounds(a.win, nativeBounds, animated)
		a.resizing = false
	}
	if restore != nil {
		restore()
		a.win.SetInputRegion(nil)
	}
	if !usingCanvas && (topNotch || a.wasTopNotch || restore != nil || islandCornerRadius(frame.height) != islandCornerRadius(previous.height)) {
		setIslandWindowShape(a.win, int(frame.width), int(frame.height), frame.notch)
		a.wasTopNotch = topNotch
	}
}
