package island

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"dynamicisland/internal/screenrec"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const recordDragThreshold = 4

const (
	recordScopeFull = iota
	recordScopeArea
)

type screenRecordPhase int

const (
	recordPhaseIdle screenRecordPhase = iota
	recordPhasePrepare
	recordPhaseStarting
	recordPhaseRecording
)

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

type screenRecordComponent struct {
	phase screenRecordPhase

	registeredShortcut string
	prepareHotkeys     []string
	hotkeyFailed       bool
	editingShortcut    bool
	shortcutProblem    string

	overlayWin *mygo.Window
	toolbarWin *mygo.Window
	frameWin   *mygo.Window
	barWin     *mygo.Window

	display       mygo.Display
	scope         int // recordScopeFull or recordScopeArea
	recordingArea *screenrec.Rect
	frameActive   bool

	dragging      bool
	dragMode      recordDragMode
	hoverMode     recordDragMode
	dragOrigin    screenrec.Rect
	dragStartX    float32
	dragStartY    float32
	dragEndX      float32
	dragEndY      float32
	selection     screenrec.Rect
	windowTargets []recordWindowTarget
	probe         *recordSnapProbe
	hoverBounds   screenrec.Rect
	hoverWindow   screenrec.Rect

	audioSources []screenrec.AudioSource
	audioLoading bool
	audioLoaded  bool

	session   *screenrec.Session
	preview   *recordPreviewToast
	startedAt time.Time
	lastSaved string
	errMsg    string

	// Test hooks.
	listAudioFn      func(context.Context) []screenrec.AudioSource
	startFn          func(context.Context, screenrec.Options) (*screenrec.Session, error)
	notifyFn         func(title, body string)
	chooseDirFn      func(current string) string
	writeClipboardFn func(transfer.Data) error
	previewFn        func(path string, display mygo.Display)
	dispatch         func(func())
}

func (a *island) dispatchRecordUI(fn func()) {
	if a.recording.dispatch != nil {
		a.recording.dispatch(fn)
	} else if a.win != nil {
		a.win.Update(fn)
	} else {
		fn()
	}
}

func (a *island) runRecordAsync(work func() func()) {
	if a.win == nil && a.recording.dispatch == nil {
		if apply := work(); apply != nil {
			apply()
		}
		return
	}
	go func() {
		if apply := work(); apply != nil {
			a.dispatchRecordUI(apply)
		}
	}()
}

func (a *island) recordOutputDir() string {
	if dir := strings.TrimSpace(a.settings.RecordOutputDir); dir != "" {
		return dir
	}
	return screenrec.DefaultOutputDir()
}

func (a *island) ensureRecordAudioSources() []screenrec.AudioSource {
	if len(a.recording.audioSources) == 0 {
		a.recording.audioSources = screenrec.DefaultAudioSources()
	}
	return a.recording.audioSources
}

func (a *island) refreshRecordAudioSources() {
	if a.recording.audioLoading {
		return
	}
	a.recording.audioLoading = true
	listFn := a.recording.listAudioFn
	if listFn == nil {
		listFn = screenrec.ListAudioSources
	}
	a.runRecordAsync(func() func() {
		sources := listFn(context.Background())
		return func() {
			a.recording.audioLoading = false
			a.recording.audioLoaded = true
			if len(sources) > 0 {
				a.recording.audioSources = sources
			}
			if a.recording.overlayWin != nil {
				a.recording.overlayWin.Invalidate()
			}
			if a.recording.toolbarWin != nil {
				a.recording.toolbarWin.Invalidate()
			}
			if a.settingsWindow != nil {
				a.settingsWindow.Invalidate()
			}
		}
	})
}

func (a *island) registerRecordShortcut(keys string) error {
	err := mygo.GlobalShortcut.RegisterWith(keys, mygo.GlobalShortcutOptions{Description: "开始 / 停止录屏"}, func() {
		if a.settingsWindow != nil && a.settingsWindow.IsFocused() {
			if a.recording.editingShortcut {
				a.recording.editingShortcut, a.recording.shortcutProblem = false, ""
				a.settingsWindow.Invalidate()
				return
			}
			if a.editingHotkey {
				a.hotkeyProblem = "快捷键已被灵动岛使用"
				a.settingsWindow.Invalidate()
				return
			}
			if a.clipboard.editingShortcut {
				a.clipboard.shortcutProblem = "快捷键已被灵动岛使用"
				a.settingsWindow.Invalidate()
				return
			}
		}
		a.triggerScreenRecord()
	})
	if err != nil {
		log.Printf("register record shortcut: %v", err)
	}
	return err
}

func (a *island) changeRecordShortcut(keys string) bool {
	previous := a.settings.recordHotkey()
	bind := a.win != nil
	if keys == previous && (!bind || keys == a.recording.registeredShortcut) {
		a.recording.hotkeyFailed = false
		return true
	}
	if bind {
		if err := a.registerRecordShortcut(keys); err != nil {
			a.recording.shortcutProblem = "无法注册此快捷键"
			return false
		}
	}
	if keys != previous {
		next := a.settings
		next.RecordShortcut = keys
		if err := next.save(a.settingsPath()); err != nil {
			if bind {
				mygo.GlobalShortcut.Unregister(keys)
			}
			log.Printf("save record shortcut: %v", err)
			a.recording.shortcutProblem = "快捷键保存失败"
			return false
		}
		a.settings = next
		a.settingsSaveFailed = false
	}
	if bind {
		if a.recording.registeredShortcut != "" {
			mygo.GlobalShortcut.Unregister(a.recording.registeredShortcut)
		}
		a.recording.registeredShortcut = keys
	}
	a.recording.hotkeyFailed = false
	return true
}

func (a *island) recordSettings(c *ui.Context) bool {
	if !a.recording.audioLoaded && !a.recording.audioLoading {
		a.refreshRecordAudioSources()
	}
	changed := false
	settingsSection(c.Key("record-settings"), "录制", func() {
		fallback := ""
		if a.recording.hotkeyFailed {
			fallback = "快捷键被占用"
		}
		shortcutSettingsRow(c, "record-shortcut", "快捷键", "edit-record-shortcut", "修改录屏快捷键",
			a.settings.recordHotkey(), fallback, &a.recording.editingShortcut, &a.recording.shortcutProblem, a.changeRecordShortcut)
		settingsDivider(c)
		settingsRow(c.Key("record-audio-settings")).Children(func() {
			const label = "默认音频"
			ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
			sources := a.ensureRecordAudioSources()
			selected := screenrec.ResolveAudioSource(sources, a.settings.RecordAudioID).Name
			names := audioOptionNames(sources)
			if ui.Select(c.Key("record-audio-select"), &selected, names).
				Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label(label).Changed() {
				if src, ok := findAudioSourceByName(sources, selected); ok {
					a.settings.RecordAudioID = src.ID
					changed = true
				}
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("record-auto-copy-settings")).Children(func() {
			const label = "录制结束后自动复制视频"
			ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
			if ui.Switch(c.Key("record-auto-copy"), &a.settings.RecordAutoCopy).Label(label).Changed() {
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("record-dir-settings")).Children(func() {
			dir := a.recordOutputDir()
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, "保存位置").FontSize(13).TextColor(c.Theme().Text)
				ui.Text(c, compactPath(dir)).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine().Ellipsis("…")
			})
			if ui.Button(c.Key("choose-record-dir"), "选择目录").Height(settingsControlHeight).FontSize(12).Clicked() {
				choose := a.recording.chooseDirFn
				if choose == nil {
					choose = func(current string) string {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title:       "选择录屏保存目录",
							DefaultPath: current,
							Directory:   true,
						})
						if err != nil || len(paths) == 0 {
							return ""
						}
						return paths[0]
					}
				}
				current := dir
				a.runRecordAsync(func() func() {
					picked := choose(current)
					if picked == "" {
						return nil
					}
					return func() {
						a.settings.RecordOutputDir = picked
						a.settingsSaveAt = time.Now()
						a.saveSettings()
						if a.settingsWindow != nil {
							a.settingsWindow.Invalidate()
						}
					}
				})
			}
		})
	})
	return changed
}

func (a *island) triggerScreenRecord() {
	switch a.recording.phase {
	case recordPhaseRecording:
		a.stopScreenRecording()
	case recordPhasePrepare:
		a.cancelScreenRecordPrepare()
	case recordPhaseStarting:
		return
	default:
		a.openScreenRecordPrepare()
	}
}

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

func (a *island) persistRecordSettings() {
	if a.statePath == "" {
		return
	}
	a.settingsSaveAt = time.Now()
	a.saveSettings()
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
		r.hoverBounds = w.bounds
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

func (a *island) canStartRecording() bool {
	r := &a.recording
	if r.phase != recordPhasePrepare {
		return false
	}
	if r.scope == recordScopeArea {
		return r.selection.Valid()
	}
	return true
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
				if r.hoverWindow.Valid() && r.hoverBounds.Valid() {
					if sel == r.hoverBounds {
						label += "  ·  整窗"
					} else {
						label += "  ·  移到窗口顶部选整窗"
					}
				}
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

func (a *island) startScreenRecording() {
	r := &a.recording
	if !a.canStartRecording() {
		return
	}
	a.closeRecordPreview()
	preview := &recordPreviewToast{display: r.display}
	r.preview = preview
	var area *screenrec.Rect
	if r.scope == recordScopeArea {
		rect := r.selection
		area = &rect
	}
	if a.settings.RecordScope != r.scope {
		a.settings.RecordScope = r.scope
		a.persistRecordSettings()
	}
	audio := screenrec.ResolveAudioSource(a.ensureRecordAudioSources(), a.settings.RecordAudioID)
	opts := screenrec.Options{
		DisplayID:     r.display.ID,
		DisplayX:      r.display.Bounds.X,
		DisplayY:      r.display.Bounds.Y,
		DisplayWidth:  r.display.Bounds.Width,
		DisplayHeight: r.display.Bounds.Height,
		Area:          area,
		Audio:         audio,
		OutputDir:     a.recordOutputDir(),
		ExcludePID:    os.Getpid(),
	}

	r.phase = recordPhaseStarting
	r.recordingArea = area
	r.errMsg = ""
	a.closeRecordOverlay()

	startFn := r.startFn
	if startFn == nil {
		startFn = screenrec.Start
	}

	go func() {
		timer := measurePerformance()
		sess, err := startFn(context.Background(), opts)
		timer.finish("操作/启动录屏")
		onDone := func() {
			if r.preview != preview {
				if sess != nil {
					go func() { _, _ = sess.Stop() }()
				}
				return
			}
			if err != nil {
				log.Printf("start screen record: %v", err)
				r.phase = recordPhaseIdle
				r.recordingArea = nil
				r.session = nil
				a.closeRecordPreview()
				a.notifyScreenRecord("录屏启动失败", err.Error())
				return
			}
			r.phase = recordPhaseRecording
			r.session = sess
			r.startedAt = time.Now()
			if r.recordingArea != nil {
				a.openRecordFrame(*r.recordingArea)
			}
			a.openRecordBar()
			a.watchRecordSession(sess, preview)
		}
		a.dispatchRecordUI(onDone)
	}()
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

func (a *island) watchRecordSession(sess *screenrec.Session, preview *recordPreviewToast) {
	done := sess.Done()
	if done == nil {
		return
	}
	go func() {
		res, ok := <-done
		if !ok {
			return
		}
		finish := func() {
			if a.recording.session != sess {
				return
			}
			a.recording.session = nil
			a.recording.phase = recordPhaseIdle
			a.closeRecordActiveUI()
			if res.Err != nil {
				log.Printf("screen record ended with error: %v", res.Err)
				a.closeRecordPreview()
				a.notifyScreenRecord("录屏失败", res.Err.Error())
				return
			}
			a.recordSaved(preview, res.Path)
		}
		a.dispatchRecordUI(finish)
	}()
}

func (a *island) stopScreenRecording() {
	r := &a.recording
	sess := r.session
	if sess == nil {
		r.phase = recordPhaseIdle
		a.closeRecordActiveUI()
		return
	}
	r.session = nil
	r.phase = recordPhaseIdle
	preview := r.preview
	a.closeRecordActiveUI()

	go func() {
		timer := measurePerformance()
		path, err := sess.Stop()
		timer.finish("操作/停止录屏")
		finish := func() {
			if err != nil {
				log.Printf("stop screen record: %v", err)
				if r.preview == preview {
					a.closeRecordPreview()
				}
				a.notifyScreenRecord("录屏保存失败", err.Error())
				return
			}
			a.recordSaved(preview, path)
		}
		a.dispatchRecordUI(finish)
	}()
}

func (a *island) shutdownScreenRecord() {
	a.recording.phase = recordPhaseIdle
	a.closeRecordPreview()
	a.closeRecordOverlay()
	a.closeRecordActiveUI()
	if a.recording.session != nil {
		sess := a.recording.session
		a.recording.session = nil
		_, _ = sess.Stop()
	}
}

func (a *island) notifyScreenRecord(title, body string) {
	if a.recording.notifyFn != nil {
		a.recording.notifyFn(title, body)
		return
	}
	notice := mygo.NewNotification(mygo.NotificationOptions{
		ID:    fmt.Sprintf("screenrec-%d", time.Now().UnixNano()),
		Group: "screenrec",
		Title: title,
		Body:  body,
	})
	go func() { _ = notice.Show() }()
}

func (a *island) revealLastRecording() {
	if a.recording.lastSaved != "" {
		mygo.Shell.ShowItemInFolder(a.recording.lastSaved)
	}
}

func audioOptionNames(sources []screenrec.AudioSource) []string {
	names := make([]string, 0, len(sources))
	for _, s := range sources {
		names = append(names, s.Name)
	}
	return names
}

func findAudioSourceByName(sources []screenrec.AudioSource, name string) (screenrec.AudioSource, bool) {
	for _, s := range sources {
		if s.Name == name {
			return s, true
		}
	}
	return screenrec.AudioSource{}, false
}

func compactPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(path, home) {
		rest := strings.TrimPrefix(path, home)
		if rest == "" {
			return "~"
		}
		if strings.HasPrefix(rest, string(filepath.Separator)) {
			return "~" + rest
		}
	}
	return path
}
