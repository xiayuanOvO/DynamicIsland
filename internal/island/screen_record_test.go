package island

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"dynamicisland/internal/screenrec"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestRecordSettingsShortcutAndAudioSave(t *testing.T) {
	a := island{
		statePath: filepath.Join(t.TempDir(), "settings.json"),
		recording: screenRecordComponent{
			audioLoaded: true,
			audioSources: []screenrec.AudioSource{
				{ID: screenrec.AudioNone, Name: "不录音", Kind: screenrec.AudioNone},
				{ID: screenrec.AudioSystem, Name: "系统内录", Kind: screenrec.AudioSystem},
				{ID: "mic:usb", Name: "USB 麦克风", Kind: screenrec.AudioMic, DeviceID: "usb"},
			},
		},
	}

	view := ui.NewTester(a.settingsView, settingsWidth, 480)
	if err := view.Click("录屏"); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage != settingsPageRecord {
		t.Fatalf("expected settingsPageRecord, got %q", a.settingsPage)
	}
	if !view.HasText("快捷键") || !view.HasText("默认音频") || !view.HasText("保存位置") {
		t.Fatalf("record settings missing expected rows: %v", view.Texts())
	}

	if a.settings.RecordAutoCopy {
		t.Fatal("auto copy should default to off")
	}
	const label = "录制结束后自动复制视频"
	view.UseScreenReader()
	for range 20 {
		if view.Focused(label) {
			break
		}
		view.Key(0, ui.KeyTab)
	}
	if !view.Focused(label) {
		t.Fatal("auto copy switch is unreachable by keyboard")
	}
	view.Key(0, ui.KeySpace)
	a.saveSettings()
	if saved, err := loadSettings(a.settingsPath()); err != nil || !saved.RecordAutoCopy {
		t.Fatalf("auto copy not persisted: %+v, %v", saved, err)
	}

	// Change record shortcut via the shortcut button.
	if err := view.Click("修改录屏快捷键 " + formatHotkey(recordHotkey)); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Alt|ui.Shift, ui.KeyK)
	if a.settings.RecordShortcut != "Alt+Shift+K" {
		t.Fatalf("expected Alt+Shift+K, got %q", a.settings.RecordShortcut)
	}
	saved, err := loadSettings(a.settingsPath())
	if err != nil || saved.RecordShortcut != "Alt+Shift+K" {
		t.Fatalf("record shortcut not persisted: %+v, %v", saved, err)
	}
}

func TestScreenRecordPrepareFullAndAreaSelection(t *testing.T) {
	var capturedOpts screenrec.Options
	started := make(chan struct{}, 1)
	stopped := make(chan struct{}, 1)
	saved := make(chan string, 1)
	notified := make(chan string, 1)
	uiUpdates := make(chan func(), 8)
	runNextUI := func() {
		t.Helper()
		select {
		case fn := <-uiUpdates:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for recording UI update")
		}
	}

	a := island{
		statePath: filepath.Join(t.TempDir(), "settings.json"),
		listDisplays: func() ([]mygo.Display, mygo.Display) {
			d := mygo.Display{
				ID:       42,
				Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 800},
				WorkArea: mygo.Rectangle{X: 0, Y: 28, Width: 1280, Height: 772},
			}
			return []mygo.Display{d}, d
		},
		recording: screenRecordComponent{
			audioLoaded: true,
			audioSources: []screenrec.AudioSource{
				{ID: screenrec.AudioNone, Name: "不录音", Kind: screenrec.AudioNone},
				{ID: screenrec.AudioSystem, Name: "系统内录", Kind: screenrec.AudioSystem},
				{ID: "mic:air", Name: "MacBook 麦克风", Kind: screenrec.AudioMic, DeviceID: "air"},
			},
			listAudioFn: func(context.Context) []screenrec.AudioSource {
				return []screenrec.AudioSource{
					{ID: screenrec.AudioNone, Name: "不录音", Kind: screenrec.AudioNone},
					{ID: screenrec.AudioSystem, Name: "系统内录", Kind: screenrec.AudioSystem},
					{ID: "mic:air", Name: "MacBook 麦克风", Kind: screenrec.AudioMic, DeviceID: "air"},
				}
			},
			startFn: func(_ context.Context, opts screenrec.Options) (*screenrec.Session, error) {
				capturedOpts = opts
				started <- struct{}{}
				done := make(chan screenrec.Result, 1)
				return screenrec.NewTestSession("/tmp/demo.mp4", func() (string, error) {
					stopped <- struct{}{}
					close(done)
					return "/tmp/demo.mp4", nil
				}, done), nil
			},
			notifyFn: func(title, body string) {
				notified <- title + " / " + body
			},
			previewFn: func(path string, display mygo.Display) {
				if display.ID != 42 {
					t.Errorf("preview on display %d, want 42", display.ID)
				}
				saved <- path
			},
			dispatch: func(fn func()) { uiUpdates <- fn },
		},
	}
	a.settings.RecordAudioID = screenrec.AudioSystem

	// Press shortcut -> enters prepare phase defaulting to fullscreen.
	a.triggerScreenRecord()
	runNextUI()
	if a.recording.phase != recordPhasePrepare || a.recording.scope != recordScopeFull {
		t.Fatalf("expected prepare phase with fullscreen default, got phase=%v scope=%v", a.recording.phase, a.recording.scope)
	}
	if !a.canStartRecording() {
		t.Fatal("fullscreen mode should allow starting immediately")
	}

	toolbar := ui.NewTester(a.recordToolbarView, 446, 50)
	view := ui.NewTester(a.recordPrepareView, 1280, 800)
	if !toolbar.HasText("全屏") || !toolbar.HasText("范围") || !toolbar.HasText("录制") {
		t.Fatalf("prepare toolbar missing controls: %v", toolbar.Texts())
	}

	// Switch to area mode.
	if err := toolbar.Click("范围"); err != nil {
		t.Fatal(err)
	}
	if a.recording.scope != recordScopeArea {
		t.Fatalf("expected area scope, got %v", a.recording.scope)
	}
	if a.canStartRecording() {
		t.Fatal("area mode should require a selection before starting")
	}

	// Drag to select region (200, 180) -> (500, 380).
	view.Press(200, 180)
	view.Move(500, 380)
	view.Release(500, 380)
	if a.recording.selection != (screenrec.Rect{X: 200, Y: 180, Width: 300, Height: 200}) {
		t.Fatalf("unexpected selected rect: %+v", a.recording.selection)
	}
	if !view.HasText("300 × 200") {
		t.Fatalf("expected selection size badge, got %v", view.Texts())
	}
	if !a.canStartRecording() {
		t.Fatal("expected start to be enabled after valid area selection")
	}

	// Start recording.
	if err := toolbar.Click("开始录制"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for recording to start")
	}
	if capturedOpts.Area == nil || *capturedOpts.Area != (screenrec.Rect{X: 200, Y: 180, Width: 300, Height: 200}) {
		t.Fatalf("unexpected captured area: %+v", capturedOpts.Area)
	}
	if capturedOpts.Audio.ID != screenrec.AudioSystem {
		t.Fatalf("expected system audio, got %+v", capturedOpts.Audio)
	}

	// Apply start callback on UI thread to enter recording phase.
	runNextUI()
	if a.recording.phase != recordPhaseRecording {
		t.Fatalf("expected recording phase, got %v", a.recording.phase)
	}
	if !a.recording.frameActive {
		t.Fatal("expected recording frame to remain active after opening record bar")
	}

	// Trigger shortcut again to stop recording.
	a.triggerScreenRecord()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for recording to stop")
	}
	runNextUI()
	if a.recording.frameActive {
		t.Fatal("expected recording frame to close when recording stops")
	}
	if a.recording.recordingArea != nil {
		t.Fatalf("expected recordingArea cleared after stop, got %+v", a.recording.recordingArea)
	}
	select {
	case path := <-saved:
		if path != "/tmp/demo.mp4" || a.recording.lastSaved != path {
			t.Fatalf("unexpected recording preview: %q (last saved %q)", path, a.recording.lastSaved)
		}
	case notice := <-notified:
		t.Fatalf("unexpected save notification: %s", notice)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the saved recording preview")
	}
	select {
	case notice := <-notified:
		t.Fatalf("unexpected save notification: %s", notice)
	default:
	}
}

func TestScreenRecordResizeSelectionByEdgesAndCorners(t *testing.T) {
	a := island{
		statePath: filepath.Join(t.TempDir(), "settings.json"),
		listDisplays: func() ([]mygo.Display, mygo.Display) {
			d := mygo.Display{
				ID:       1,
				Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 800},
				WorkArea: mygo.Rectangle{X: 0, Y: 28, Width: 1280, Height: 772},
			}
			return []mygo.Display{d}, d
		},
		recording: screenRecordComponent{
			audioLoaded:  true,
			audioSources: screenrec.DefaultAudioSources(),
			listAudioFn:  func(context.Context) []screenrec.AudioSource { return screenrec.DefaultAudioSources() },
		},
	}

	a.triggerScreenRecord()
	toolbar := ui.NewTester(a.recordToolbarView, 446, 50)
	view := ui.NewTester(a.recordPrepareView, 1280, 800)
	if err := toolbar.Click("范围"); err != nil {
		t.Fatal(err)
	}

	// Initial selection: (200, 180) -> (500, 380) => 300x200.
	view.Press(200, 180)
	view.Move(500, 380)
	view.Release(500, 380)
	if a.recording.selection != (screenrec.Rect{X: 200, Y: 180, Width: 300, Height: 200}) {
		t.Fatalf("unexpected initial selection: %+v", a.recording.selection)
	}

	// Drag right edge (x=500, y=280) to x=620 => width becomes 420.
	view.Press(500, 280)
	view.Move(620, 280)
	view.Release(620, 280)
	if a.recording.selection != (screenrec.Rect{X: 200, Y: 180, Width: 420, Height: 200}) {
		t.Fatalf("expected width 420 after dragging right edge, got %+v", a.recording.selection)
	}

	// Drag bottom edge (x=400, y=380) to y=460 => height becomes 280.
	view.Press(400, 380)
	view.Move(400, 460)
	view.Release(400, 460)
	if a.recording.selection != (screenrec.Rect{X: 200, Y: 180, Width: 420, Height: 280}) {
		t.Fatalf("expected height 280 after dragging bottom edge, got %+v", a.recording.selection)
	}

	// Drag top-left corner (200, 180) to (160, 150) => x=160, y=150, 460x310.
	view.Press(200, 180)
	view.Move(160, 150)
	view.Release(160, 150)
	if a.recording.selection != (screenrec.Rect{X: 160, Y: 150, Width: 460, Height: 310}) {
		t.Fatalf("expected resized rect after dragging NW corner, got %+v", a.recording.selection)
	}

	// Drag inside selection to move it without changing size.
	view.Press(300, 300)
	view.Move(350, 340)
	view.Release(350, 340)
	if a.recording.selection != (screenrec.Rect{X: 210, Y: 190, Width: 460, Height: 310}) {
		t.Fatalf("expected moved rect keeping size, got %+v", a.recording.selection)
	}

	// Clicking or tiny micro-dragging outside keeps the existing selection visible without flickering.
	wantSel := screenrec.Rect{X: 210, Y: 190, Width: 460, Height: 310}
	view.Press(50, 50)
	if a.recording.isDraggingNewSelection(1280, 800) {
		t.Fatal("pointer down outside should not hide existing selection handles")
	}
	if got := a.recording.currentSelection(1280, 800); got != wantSel {
		t.Fatalf("pointer down outside should keep currentSelection=%+v, got %+v", wantSel, got)
	}
	view.Move(58, 56)
	if a.recording.isDraggingNewSelection(1280, 800) {
		t.Fatal("micro-drag smaller than valid selection should not hide existing selection")
	}
	if got := a.recording.currentSelection(1280, 800); got != wantSel {
		t.Fatalf("micro-drag outside should keep currentSelection=%+v, got %+v", wantSel, got)
	}
	view.Release(58, 56)
	if a.recording.selection != wantSel {
		t.Fatalf("single click or micro-drag outside should keep existing selection, got %+v", a.recording.selection)
	}

	// Drag outside selection to start a fresh selection.
	view.Press(800, 500)
	view.Move(950, 620)
	view.Release(950, 620)
	if a.recording.selection != (screenrec.Rect{X: 800, Y: 500, Width: 150, Height: 120}) {
		t.Fatalf("expected fresh selection outside previous rect, got %+v", a.recording.selection)
	}

	// First right-click clears the selection and stays in prepare phase so user can drag again.
	view.PressButton(1, 850, 550)
	view.Release(850, 550)
	if a.recording.phase != recordPhasePrepare || a.recording.selection.Valid() {
		t.Fatalf("first right-click should clear selection and keep prepare open, got phase=%v sel=%+v", a.recording.phase, a.recording.selection)
	}

	// Left-drag can re-select immediately after clearing.
	view.Press(100, 100)
	view.Move(260, 220)
	view.Release(260, 220)
	if a.recording.selection != (screenrec.Rect{X: 100, Y: 100, Width: 160, Height: 120}) {
		t.Fatalf("expected re-selection after right-click clear, got %+v", a.recording.selection)
	}

	// Two consecutive right-clicks: first clears selection, second exits recording prepare.
	view.PressButton(1, 300, 300)
	view.Release(300, 300)
	if a.recording.phase != recordPhasePrepare || a.recording.selection.Valid() {
		t.Fatalf("expected selection cleared on first right-click, got phase=%v sel=%+v", a.recording.phase, a.recording.selection)
	}
	view.PressButton(1, 300, 300)
	view.Release(300, 300)
	if a.recording.phase != recordPhaseIdle {
		t.Fatalf("expected second right-click to exit prepare, got phase=%v", a.recording.phase)
	}

	// Right-click in fullscreen mode exits prepare immediately.
	a.triggerScreenRecord()
	if a.recording.phase != recordPhasePrepare || a.recording.scope != recordScopeArea {
		t.Fatalf("expected remembered area prepare, got phase=%v scope=%v", a.recording.phase, a.recording.scope)
	}
	if err := toolbar.Click("全屏"); err != nil {
		t.Fatal(err)
	}
	if a.recording.scope != recordScopeFull {
		t.Fatalf("expected fullscreen scope, got %v", a.recording.scope)
	}
	view.PressButton(1, 400, 400)
	view.Release(400, 400)
	if a.recording.phase != recordPhaseIdle {
		t.Fatalf("expected right-click in fullscreen prepare to exit, got phase=%v", a.recording.phase)
	}
}

func TestRecordFrameBoundsClampedToDisplay(t *testing.T) {
	display := mygo.Rectangle{X: 100, Y: 50, Width: 1280, Height: 800}

	// Interior selection expands by 2px padding on each side.
	interior := recordFrameBounds(display, screenrec.Rect{X: 200, Y: 180, Width: 300, Height: 200})
	if interior != (mygo.Rectangle{X: 298, Y: 228, Width: 304, Height: 204}) {
		t.Fatalf("unexpected interior frame bounds: %+v", interior)
	}

	// Edge-touching selection stays clamped within display bounds.
	full := recordFrameBounds(display, screenrec.Rect{X: 0, Y: 0, Width: 1280, Height: 800})
	if full != display {
		t.Fatalf("expected edge-touching frame clamped to display %+v, got %+v", display, full)
	}
}

func TestRecordOverlayHitRectAndCursorReleaseAfterSelection(t *testing.T) {
	bounds := ui.Rect{X: 0, Y: 0, W: 1280, H: 800}
	sel := screenrec.Rect{X: 200, Y: 180, Width: 300, Height: 200}

	// Before selection exists, hit layer covers full screen and cursor is crosshair.
	if got := recordOverlayHitRect(recordScopeArea, false, screenrec.Rect{}, bounds); got != bounds {
		t.Fatalf("expected fullscreen hit rect before selection, got %+v", got)
	}
	if got := cursorForRecordDrag(recordDragNew, false); got != ui.CursorCrosshair {
		t.Fatalf("expected crosshair cursor before selection, got %v", got)
	}

	// While dragging, hit layer covers full screen so pointer tracking never drops.
	if got := recordOverlayHitRect(recordScopeArea, true, sel, bounds); got != bounds {
		t.Fatalf("expected fullscreen hit rect while dragging, got %+v", got)
	}

	// Once selection is settled, hit layer remains fullscreen so left-dragging outside starts a fresh selection,
	// while idle cursor outside stays default.
	if got := recordOverlayHitRect(recordScopeArea, false, sel, bounds); got != bounds {
		t.Fatalf("expected fullscreen hit rect %+v after selection, got %+v", bounds, got)
	}
	if got := cursorForRecordDrag(recordDragNew, true); got != ui.CursorDefault {
		t.Fatalf("expected default cursor outside settled selection, got %v", got)
	}
}

func TestScreenRecordRemembersScopeOnly(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	display := mygo.Display{
		ID:       1,
		Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 800},
		WorkArea: mygo.Rectangle{X: 0, Y: 28, Width: 1280, Height: 772},
	}
	newIsland := func(d mygo.Display, settings appSettings) island {
		return island{
			statePath: statePath,
			settings:  settings,
			listDisplays: func() ([]mygo.Display, mygo.Display) {
				return []mygo.Display{d}, d
			},
			recording: screenRecordComponent{
				audioLoaded:  true,
				audioSources: screenrec.DefaultAudioSources(),
				listAudioFn:  func(context.Context) []screenrec.AudioSource { return screenrec.DefaultAudioSources() },
			},
		}
	}

	// Default starts in fullscreen and stays fullscreen on next open.
	a := newIsland(display, appSettings{})
	a.triggerScreenRecord()
	if a.recording.scope != recordScopeFull {
		t.Fatalf("expected initial fullscreen scope, got %v", a.recording.scope)
	}
	a.cancelScreenRecordPrepare()
	a.triggerScreenRecord()
	if a.recording.scope != recordScopeFull {
		t.Fatalf("expected remembered fullscreen scope, got %v", a.recording.scope)
	}

	// Switch to area mode and select a region.
	toolbar := ui.NewTester(a.recordToolbarView, 446, 50)
	view := ui.NewTester(a.recordPrepareView, 1280, 800)
	if err := toolbar.Click("范围"); err != nil {
		t.Fatal(err)
	}
	view.Press(200, 150)
	view.Move(520, 390)
	view.Release(520, 390)
	want := screenrec.Rect{X: 200, Y: 150, Width: 320, Height: 240}
	if a.recording.selection != want {
		t.Fatalf("expected selection %+v, got %+v", want, a.recording.selection)
	}
	a.cancelScreenRecordPrepare()

	loaded, err := loadSettings(a.settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	b := newIsland(display, loaded)
	b.triggerScreenRecord()
	if b.recording.scope != recordScopeArea || b.recording.selection.Valid() || b.canStartRecording() {
		t.Fatalf("reopening should restore only the mode: scope=%v selection=%+v", b.recording.scope, b.recording.selection)
	}

	toolbarB := ui.NewTester(b.recordToolbarView, 446, 50)
	for _, buttons := range [][]string{{"范围"}, {"全屏", "范围"}} {
		b.recording.selection = want
		for _, button := range buttons {
			if err := toolbarB.Click(button); err != nil {
				t.Fatal(err)
			}
		}
		if b.recording.scope != recordScopeArea || b.recording.selection.Valid() || b.canStartRecording() {
			t.Fatalf("after %v, expected a fresh area selection, got %+v", buttons, b.recording.selection)
		}
	}
	if err := toolbarB.Click("全屏"); err != nil {
		t.Fatal(err)
	}
	b.cancelScreenRecordPrepare()
	b.triggerScreenRecord()
	if b.recording.scope != recordScopeFull {
		t.Fatal("expected fullscreen mode to be remembered")
	}
}

func TestScreenRecordPrepareEscapeAndEnterShortcuts(t *testing.T) {
	started := make(chan screenrec.Options, 1)
	uiUpdates := make(chan func(), 16)
	runNextUI := func() {
		t.Helper()
		select {
		case fn := <-uiUpdates:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for UI update")
		}
	}
	display := mygo.Display{
		ID:       1,
		Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 800},
		WorkArea: mygo.Rectangle{X: 0, Y: 28, Width: 1280, Height: 772},
	}
	a := island{
		statePath: filepath.Join(t.TempDir(), "state.json"),
		listDisplays: func() ([]mygo.Display, mygo.Display) {
			return []mygo.Display{display}, display
		},
		recording: screenRecordComponent{
			audioLoaded:  true,
			audioSources: screenrec.DefaultAudioSources(),
			listAudioFn:  func(context.Context) []screenrec.AudioSource { return screenrec.DefaultAudioSources() },
			startFn: func(_ context.Context, opts screenrec.Options) (*screenrec.Session, error) {
				started <- opts
				done := make(chan screenrec.Result, 1)
				return screenrec.NewTestSession("/tmp/demo.mp4", func() (string, error) {
					close(done)
					return "/tmp/demo.mp4", nil
				}, done), nil
			},
			dispatch: func(fn func()) { uiUpdates <- fn },
		},
	}

	// Escape exits prepare phase.
	a.triggerScreenRecord()
	runNextUI()
	view := ui.NewTester(a.recordPrepareView, 1280, 800)
	toolbar := ui.NewTester(a.recordToolbarView, 446, 50)
	view.Key(0, ui.KeyEscape)
	if a.recording.phase != recordPhaseIdle {
		t.Fatalf("expected Escape to cancel prepare, got phase=%v", a.recording.phase)
	}

	// Area mode without selection ignores Enter; Escape from toolbar exits.
	a.triggerScreenRecord()
	runNextUI()
	if err := toolbar.Click("范围"); err != nil {
		t.Fatal(err)
	}
	view.Key(0, ui.KeyEnter)
	if a.recording.phase != recordPhasePrepare {
		t.Fatalf("expected Enter without selection to stay in prepare, got phase=%v", a.recording.phase)
	}
	toolbar.Key(0, ui.KeyEscape)
	if a.recording.phase != recordPhaseIdle {
		t.Fatalf("expected toolbar Escape to cancel prepare, got phase=%v", a.recording.phase)
	}

	// Area mode with selection starts recording on Enter.
	a.triggerScreenRecord()
	runNextUI()
	view.Press(120, 140)
	view.Move(420, 340)
	view.Release(420, 340)
	view.Key(0, ui.KeyEnter)
	select {
	case opts := <-started:
		want := screenrec.Rect{X: 120, Y: 140, Width: 300, Height: 200}
		if opts.Area == nil || *opts.Area != want {
			t.Fatalf("expected Enter to start area recording with %+v, got %+v", want, opts.Area)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Enter to start recording")
	}
	runNextUI()
	a.stopScreenRecording()
	runNextUI()
}

func TestRecordWindowRect(t *testing.T) {
	monitor := mygo.Rectangle{X: -1920, Y: -300, Width: 1920, Height: 1080}
	display := mygo.Rectangle{X: -1280, Y: -200, Width: 1280, Height: 720}
	for _, tt := range []struct {
		name   string
		window mygo.Rectangle
		want   screenrec.Rect
	}{
		{"150 percent", mygo.Rectangle{X: -1770, Y: -225, Width: 900, Height: 600}, screenrec.Rect{X: 100, Y: 50, Width: 600, Height: 400}},
		{"clip upper left", mygo.Rectangle{X: -2020, Y: -400, Width: 400, Height: 250}, screenrec.Rect{Width: 200, Height: 100}},
		{"clip lower right", mygo.Rectangle{X: -300, Y: 630, Width: 800, Height: 600}, screenrec.Rect{X: 1080, Y: 620, Width: 200, Height: 100}},
		{"adjacent screen", mygo.Rectangle{X: 0, Y: 0, Width: 200, Height: 200}, screenrec.Rect{}},
		{"round edges independently", mygo.Rectangle{X: -1919, Y: -299, Width: 100, Height: 100}, screenrec.Rect{X: 1, Y: 1, Width: 66, Height: 66}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := recordWindowRect(tt.window, monitor, display); got != tt.want {
				t.Fatalf("selection = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRecordWindowSnap(t *testing.T) {
	front := screenrec.Rect{X: 200, Y: 160, Width: 400, Height: 300}
	back := screenrec.Rect{X: 100, Y: 80, Width: 800, Height: 600}
	a := island{recording: screenRecordComponent{
		phase: recordPhasePrepare, scope: recordScopeArea,
		display:       mygo.Display{Bounds: mygo.Rectangle{Width: 1280, Height: 800}},
		windowTargets: []recordWindowTarget{{bounds: front}, {bounds: back}},
	}}
	r := &a.recording
	view := ui.NewTester(a.recordPrepareView, 1280, 800)
	view.Move(300, 250)
	if r.hoverWindow != front || r.selection.Valid() || a.canStartRecording() {
		t.Fatalf("hover must only preview the top window, got %+v, selected %+v", r.hoverWindow, r.selection)
	}
	view.Move(600, 250)
	if r.hoverWindow != back {
		t.Fatalf("expected rear window at front window's right boundary, got %+v", r.hoverWindow)
	}
	view.Move(1000, 250)
	if r.hoverWindow.Valid() {
		t.Fatal("desktop retained a hover target")
	}
	view.Press(300, 250)
	view.Release(302, 251)
	if r.selection != front || !a.canStartRecording() || r.hoverWindow.Valid() {
		t.Fatalf("click did not commit front window: %+v", r.selection)
	}
	view.Press(600, 300)
	view.Move(650, 300)
	view.Release(650, 300)
	if r.selection.Width != 450 {
		t.Fatalf("snapped edge could not resize: %+v", r.selection)
	}
	view.Press(300, 250)
	view.Move(320, 270)
	view.Release(320, 270)
	if r.selection.X != 220 || r.selection.Y != 180 {
		t.Fatalf("snapped selection could not move: %+v", r.selection)
	}
	fixed := r.selection
	view.Move(800, 500)
	if r.hoverWindow.Valid() || r.selection != fixed {
		t.Fatalf("moving outside fixed selection restored preview: %+v", r.hoverWindow)
	}
	view.Press(800, 500)
	if r.hoverWindow.Valid() {
		t.Fatal("press outside fixed selection restored preview")
	}
	view.Release(800, 500)
	if r.selection != fixed {
		t.Fatalf("outside click replaced fixed selection: %+v", r.selection)
	}
	view.PressButton(1, 300, 250)
	view.Release(300, 250)
	if r.selection.Valid() || a.canStartRecording() {
		t.Fatal("right-click did not clear snapped selection")
	}
	if r.hoverWindow != front {
		t.Fatal("clearing the selection did not restore snapping")
	}
	view.Press(300, 250)
	view.Move(450, 350)
	if r.hoverWindow.Valid() {
		t.Fatal("window preview remained during free drag")
	}
	view.Release(450, 350)
	view.Move(800, 500)
	if r.hoverWindow.Valid() {
		t.Fatal("window preview returned after free drag")
	}
	if r.selection != (screenrec.Rect{X: 300, Y: 250, Width: 150, Height: 100}) {
		t.Fatalf("window snap intercepted free drag: %+v", r.selection)
	}
}

func TestRecordSelectionAppearance(t *testing.T) {
	area := screenrec.Rect{X: 64, Y: 68, Width: 248, Height: 132}
	a := island{recording: screenRecordComponent{
		scope: recordScopeArea, phase: recordPhasePrepare, hoverWindow: area,
		display: mygo.Display{Bounds: mygo.Rectangle{Width: 400, Height: 260}},
	}}
	view := ui.NewTester(a.recordPrepareView, 400, 260)
	img := view.Image()
	if !view.HasText("248 × 132") {
		t.Fatalf("preview missing dimensions: %v", view.Texts())
	}
	outside, inside, edge := img.RGBAAt(12, 12), img.RGBAAt(100, 90), img.RGBAAt(108, 68)
	if outside.A < 70 || inside.A > 5 || edge.B < 220 || edge.R > 100 {
		t.Fatalf("unexpected mask or border: outside=%v inside=%v edge=%v", outside, inside, edge)
	}
	preview := bytes.Clone(img.Pix)
	r := &a.recording
	r.hoverWindow = screenrec.Rect{}
	r.dragging, r.dragMode = true, recordDragNew
	r.dragStartX, r.dragStartY, r.dragEndX, r.dragEndY = 64, 68, 312, 200
	view.Frame()
	if !bytes.Equal(preview, view.Image().Pix) {
		t.Fatal("manual drag and hover preview differ")
	}
	r.dragging = false
	r.selection = area
	view.Frame()
	if !bytes.Equal(preview, view.Image().Pix) {
		t.Fatal("fixed selection and hover preview differ")
	}
}

func TestRecordRegionAt(t *testing.T) {
	window := screenrec.Rect{X: 100, Y: 50, Width: 900, Height: 700}
	content := screenrec.Rect{X: 100, Y: 100, Width: 900, Height: 650}
	sidebar := screenrec.Rect{X: 100, Y: 100, Width: 220, Height: 650}
	regions := []screenrec.Rect{
		{X: 102, Y: 52, Width: 896, Height: 696},
		{X: 100, Y: 100, Width: 110, Height: 30},
		{X: 115, Y: 110, Width: 32, Height: 54},
		{X: 70, Y: 100, Width: 250, Height: 800}, content,
	}
	target := recordWindowTarget{bounds: window}
	target.rememberRegions(regions)
	target.rememberRegions(regions)
	if len(target.known) != 2 {
		t.Fatalf("unexpected cached region list: %+v", target.known)
	}
	for _, tt := range []struct {
		x, y float32
		want screenrec.Rect
	}{
		{120, 120, sidebar}, {360, 180, content}, {300, 75, window},
	} {
		if got := target.regionAt(tt.x, tt.y); got != tt.want {
			t.Errorf("at %v,%v got %+v, want %+v", tt.x, tt.y, got, tt.want)
		}
	}
}

func TestRecordRegionPreviewAndCommit(t *testing.T) {
	window := screenrec.Rect{X: 20, Y: 20, Width: 600, Height: 400}
	sidebar := screenrec.Rect{X: 20, Y: 64, Width: 160, Height: 356}
	updates := make(chan func(), 2)
	a := island{recording: screenRecordComponent{
		scope: recordScopeArea, phase: recordPhasePrepare,
		display:  mygo.Display{Bounds: mygo.Rectangle{Width: 720, Height: 480}},
		dispatch: func(fn func()) { updates <- fn },
		windowTargets: []recordWindowTarget{
			{bounds: window, regions: func(x, y int) []screenrec.Rect { return []screenrec.Rect{sidebar} }},
			{bounds: window, regions: func(x, y int) []screenrec.Rect { t.Error("queried obscured window"); return nil }},
		},
	}}
	r := &a.recording
	next := func() func() {
		t.Helper()
		select {
		case apply := <-updates:
			return apply
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for region lookup")
			return nil
		}
	}
	view := ui.NewTester(a.recordPrepareView, 720, 480)
	view.Move(80, 130)
	if r.hoverWindow != window {
		t.Fatal("expected immediate full window preview")
	}
	next()()
	if r.hoverWindow != sidebar || a.canStartRecording() {
		t.Fatalf("wrong refined preview: %+v", r.hoverWindow)
	}
	view.Move(90, 135)
	if r.hoverWindow != sidebar {
		t.Fatal("moving within the sidebar flashed the entire window")
	}
	late := next()
	view.Press(90, 135)
	view.Release(90, 135)
	late()
	if r.selection != sidebar || r.hoverWindow.Valid() || !a.canStartRecording() {
		t.Fatalf("click lost preview or late result restored it: %+v / %+v", r.selection, r.hoverWindow)
	}
}

func TestRecordRegionTracksContinuousMotion(t *testing.T) {
	window := screenrec.Rect{Width: 800, Height: 500}
	left := screenrec.Rect{Y: 40, Width: 240, Height: 460}
	right := screenrec.Rect{X: 240, Y: 40, Width: 560, Height: 460}
	queries := make(chan int, 16)
	updates := make(chan func(), 16)
	a := island{recording: screenRecordComponent{
		scope: recordScopeArea, phase: recordPhasePrepare,
		display:  mygo.Display{Bounds: mygo.Rectangle{Width: 800, Height: 500}},
		dispatch: func(fn func()) { updates <- fn },
		windowTargets: []recordWindowTarget{{bounds: window, regions: func(x, y int) []screenrec.Rect {
			queries <- x
			if x < 240 {
				return []screenrec.Rect{left}
			}
			return []screenrec.Rect{right}
		}}},
	}}
	apply := func(wantX int) {
		t.Helper()
		select {
		case fn := <-updates:
			if x := <-queries; x != wantX {
				t.Fatalf("query for x=%d, want latest position %d", x, wantX)
			}
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("pointer lookup did not finish")
		}
	}
	view := ui.NewTester(a.recordPrepareView, 800, 500)
	view.Move(50, 100)
	for x := 60; x <= 600; x += 10 {
		view.Move(float32(x), 100)
	}
	apply(50)
	if a.recording.hoverWindow != window {
		t.Fatal("old sidebar result followed the pointer into the editor")
	}
	apply(600)
	if a.recording.hoverWindow != right {
		t.Fatal("moving pointer did not reach editor")
	}
	view.Move(80, 120)
	if a.recording.hoverWindow != left {
		t.Fatal("returning to sidebar should be immediate")
	}
	view.Move(320, 120)
	if a.recording.hoverWindow != right {
		t.Fatal("crossing back should not flash full window")
	}
	view.Press(320, 120)
	view.Release(320, 120)
	apply(80)
	if a.recording.selection != right || a.recording.hoverWindow.Valid() || a.recording.probe != nil {
		t.Fatalf("late lookup changed committed area: %+v", a.recording.selection)
	}
}

func TestRecordWholeWindowAtTop(t *testing.T) {
	// A full-height sidebar overlaps the title bar in many borderless apps.
	window := screenrec.Rect{X: 40, Y: 20, Width: 600, Height: 400}
	sidebar := screenrec.Rect{X: 40, Y: 20, Width: 160, Height: 400}
	updates := make(chan func(), 2)
	a := island{recording: screenRecordComponent{
		scope: recordScopeArea, phase: recordPhasePrepare,
		display:  mygo.Display{Bounds: mygo.Rectangle{Width: 720, Height: 480}},
		dispatch: func(fn func()) { updates <- fn },
		windowTargets: []recordWindowTarget{{
			bounds: window, known: []screenrec.Rect{sidebar},
			regions: func(x, y int) []screenrec.Rect { return []screenrec.Rect{sidebar} },
		}},
	}}
	r := &a.recording
	view := ui.NewTester(a.recordPrepareView, 720, 480)
	view.Move(80, 56)
	if r.hoverWindow != sidebar || !view.HasText("160 × 400  ·  移到窗口顶部选整窗") {
		t.Fatalf("missing sidebar preview or guidance: %+v %v", r.hoverWindow, view.Texts())
	}
	view.Move(80, 55)
	select {
	case late := <-updates:
		late()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for sidebar lookup")
	}
	if r.hoverWindow != window || r.probe != nil || !view.HasText("600 × 400  ·  整窗") {
		t.Fatalf("top should keep whole window: %+v %v", r.hoverWindow, view.Texts())
	}
	view.Move(600, 21)
	view.Press(80, 35)
	view.Release(80, 35)
	if r.selection != window || r.hoverWindow.Valid() || !view.HasText("600 × 400") {
		t.Fatalf("title click did not fix whole window: %+v %v", r.selection, view.Texts())
	}
	view.PressButton(1, 80, 35)
	view.Release(80, 35)
	view.Move(80, 100)
	if r.hoverWindow != sidebar {
		t.Fatalf("moving back into window did not restore sidebar: %+v", r.hoverWindow)
	}
	view.Press(80, 35)
	view.Move(280, 165)
	view.Release(280, 165)
	if r.selection != (screenrec.Rect{X: 80, Y: 35, Width: 200, Height: 130}) {
		t.Fatalf("title area intercepted free drag: %+v", r.selection)
	}
}
