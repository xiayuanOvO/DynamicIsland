package island

import (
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
	var notifiedTitle, notifiedBody string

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
				notifiedTitle, notifiedBody = title, body
			},
		},
	}
	a.settings.RecordAudioID = screenrec.AudioSystem

	// Press shortcut -> enters prepare phase defaulting to fullscreen.
	a.triggerScreenRecord()
	if a.recording.phase != recordPhasePrepare || a.recording.scope != recordScopeFull {
		t.Fatalf("expected prepare phase with fullscreen default, got phase=%v scope=%v", a.recording.phase, a.recording.scope)
	}
	if !a.canStartRecording() {
		t.Fatal("fullscreen mode should allow starting immediately")
	}

	view := ui.NewTester(a.recordPrepareView, 1280, 800)
	if !view.HasText("全屏") || !view.HasText("范围") || !view.HasText("开始录制") {
		t.Fatalf("prepare toolbar missing controls: %v", view.Texts())
	}

	// Switch to area mode.
	if err := view.Click("范围"); err != nil {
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
	if err := view.Click("开始录制"); err != nil {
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

	// Wait briefly for start callback to set phase to recording.
	deadline := time.Now().Add(time.Second)
	for a.recording.phase != recordPhaseRecording && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if a.recording.phase != recordPhaseRecording {
		t.Fatalf("expected recording phase, got %v", a.recording.phase)
	}

	// Trigger shortcut again to stop recording.
	a.triggerScreenRecord()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for recording to stop")
	}
	deadline = time.Now().Add(time.Second)
	for notifiedTitle == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if notifiedTitle != "录屏已保存" || notifiedBody != "demo.mp4" {
		t.Fatalf("unexpected save notification: %q / %q", notifiedTitle, notifiedBody)
	}
}
