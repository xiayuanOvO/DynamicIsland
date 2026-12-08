package island

import (
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"dynamicisland/internal/audioout"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

func TestMediaStageAudioOutputSwitch(t *testing.T) {
	devices := []audioout.Device{
		{ID: "builtin", Name: "MacBook Pro 扬声器", Transport: audioout.TransportBuiltin, Default: true},
		{ID: "airpods", Name: "AirPods Pro", Transport: audioout.TransportBluetooth, Default: false},
	}
	var popped []audioout.Device
	var switchedTo string

	a := island{
		expanded:    true,
		activeStage: widgetMedia,
		media: islandMedia{
			track: nowplaying.Track{
				Title:   "晴天",
				Artist:  "周杰伦",
				Playing: true,
				Toggle:  true,
			},
		},
		audioOut: audioOutputComponent{
			listFn: func() ([]audioout.Device, error) {
				out := make([]audioout.Device, len(devices))
				copy(out, devices)
				return out, nil
			},
			setFn: func(id string) error {
				switchedTo = id
				return nil
			},
			popupFn: func(list []audioout.Device) {
				popped = list
			},
		},
	}
	a.shownFrame = a.targetFrame()

	view := ui.NewTester(func(c *ui.Context) {
		a.stageBody(c, a.shownFrame)
	}, panelWidth, a.stageOverviewHeight()+panelBodyBottomPadding)

	icon, label := a.audioOutputIcon()
	if icon != airplayAudioIcon || label != "切换音频输出 · MacBook Pro 扬声器" {
		t.Fatalf("unexpected initial audio output icon/label: %q", label)
	}

	// Click audio output button triggers refresh and popup menu.
	if err := view.Click(label); err != nil {
		t.Fatal(err)
	}
	if len(popped) != 2 || popped[1].ID != "airpods" {
		t.Fatalf("expected 2 output devices in menu, got %+v", popped)
	}

	// Selecting Bluetooth headset updates default state and switches icon to headphones.
	a.selectAudioOutput("airpods")
	if switchedTo != "airpods" {
		t.Fatalf("expected SetDefault(\"airpods\"), got %q", switchedTo)
	}
	icon, label = a.audioOutputIcon()
	if icon != headphonesIcon || label != "切换音频输出 · AirPods Pro" {
		t.Fatalf("expected headphones icon after switch, got %q", label)
	}
}

func TestAudioOutputSwitchErrorPreservesDefault(t *testing.T) {
	a := island{
		audioOut: audioOutputComponent{
			devices: []audioout.Device{
				{ID: "a", Name: "扬声器", Default: true},
				{ID: "b", Name: "耳机", Default: false},
			},
			setFn: func(string) error {
				return errors.New("device unavailable")
			},
		},
	}
	a.selectAudioOutput("b")
	cur, ok := audioout.DefaultDevice(a.audioOut.devices)
	if !ok || cur.ID != "a" {
		t.Fatalf("failed switch should preserve previous default, got %+v", cur)
	}
}

func TestMediaStageVolumeControlAndMute(t *testing.T) {
	var setLevels []float32
	var setMutes []bool
	failMute := false

	a := island{
		expanded:    true,
		activeStage: widgetMedia,
		media: islandMedia{
			track: nowplaying.Track{
				Title:   "稻香",
				Artist:  "周杰伦",
				Playing: true,
				Toggle:  true,
			},
		},
		audioOut: audioOutputComponent{
			listFn: func() ([]audioout.Device, error) {
				return []audioout.Device{{ID: "builtin", Name: "扬声器", Transport: audioout.TransportBuiltin, Default: true}}, nil
			},
			getVolFn: func() (audioout.VolumeState, error) {
				return audioout.VolumeState{Level: 0.42, Muted: false}, nil
			},
			setVolFn: func(level float32) error {
				setLevels = append(setLevels, level)
				return nil
			},
			setMuteFn: func(muted bool) error {
				if failMute {
					return errors.New("mute failed")
				}
				setMutes = append(setMutes, muted)
				return nil
			},
		},
	}
	a.shownFrame = a.targetFrame()

	view := ui.NewTester(func(c *ui.Context) {
		a.stageBody(c, a.shownFrame)
	}, panelWidth, a.stageOverviewHeight()+panelBodyBottomPadding)

	// Slider and percentage stay collapsed until hovered.
	if view.HasText("42%") {
		t.Fatalf("expected inline volume slider hidden before hover, got %v", view.Texts())
	}

	// Hovering the volume icon expands the inline slider and percentage.
	muteRect, ok := view.Find("静音")
	if !ok {
		t.Fatalf("expected 静音 button in media controls, got %v", view.Texts())
	}
	view.Move(muteRect.X+muteRect.W/2, muteRect.Y+muteRect.H/2)
	view.Advance(volumeExpandDuration + 20*time.Millisecond)
	if !view.HasText("42%") {
		t.Fatalf("expected 42%% volume label while hovered, got %v", view.Texts())
	}

	// Click mute button toggles system mute.
	if err := view.Click("静音"); err != nil {
		t.Fatal(err)
	}
	if len(setMutes) != 1 || !setMutes[0] || !a.audioOut.volume.Muted {
		t.Fatalf("expected muted=true, got setMutes=%v state=%+v", setMutes, a.audioOut.volume)
	}
	if !view.HasText("静音") {
		t.Fatalf("expected 静音 label while muted, got %v", view.Texts())
	}

	// Setting positive volume unmutes and updates percentage.
	a.setSystemVolume(0.75, view.Now())
	view.Frame()
	if len(setLevels) != 1 || math.Abs(float64(setLevels[0]-0.75)) > 0.001 {
		t.Fatalf("expected setVolFn(0.75), got %v", setLevels)
	}
	if a.audioOut.volume.Muted || !view.HasText("75%") {
		t.Fatalf("expected unmuted 75%%, got state=%+v texts=%v", a.audioOut.volume, view.Texts())
	}

	// Moving cursor away retracts the inline slider after hover grace.
	view.Move(1, 1)
	view.Advance(volumeHoverCloseGrace + volumeExpandDuration + 40*time.Millisecond)
	if view.HasText("75%") {
		t.Fatalf("expected inline volume slider to retract after mouse leaves, got %v", view.Texts())
	}

	// Failed mute rolls back optimistic mute state.
	failMute = true
	a.toggleSystemMute(view.Now())
	if a.audioOut.volume.Muted {
		t.Fatalf("expected failed mute to roll back to unmuted, got %+v", a.audioOut.volume)
	}
}

func TestSystemVolumeCapsuleHUD(t *testing.T) {
	a := island{}
	view := ui.NewTester(func(c *ui.Context) {
		a.header(c, 0)
	}, capsuleAlertVolumeWidth, idleCapsuleHeight)

	// First baseline observation must not show HUD.
	a.applyObservedVolume(audioout.VolumeState{Level: 0.40, Muted: false}, view.Now(), true)
	if a.alert.kind != capsuleAlertNone {
		t.Fatalf("baseline volume read should not trigger HUD, got kind=%v", a.alert.kind)
	}

	// External volume change while collapsed triggers HUD.
	a.applyObservedVolume(audioout.VolumeState{Level: 0.68, Muted: false}, view.Now(), true)
	if a.alert.kind != capsuleAlertVolume {
		t.Fatalf("expected capsuleAlertVolume, got %v", a.alert.kind)
	}
	view.Frame()
	view.Advance(capsuleVolumeEnter)
	if !view.HasText("68%") {
		t.Fatalf("expected 68%% in volume HUD, got %v", view.Texts())
	}

	// Continuous volume adjustment keeps settled startedAt and extends hold without replaying enter.
	firstUntil := a.alert.until
	view.Advance(400 * time.Millisecond)
	a.applyObservedVolume(audioout.VolumeState{Level: 0.80, Muted: false}, view.Now(), true)
	if !a.alert.until.After(firstUntil) {
		t.Fatalf("expected continuous adjustment to extend HUD until (%v -> %v)", firstUntil, a.alert.until)
	}
	active, progress, exiting := a.activeCapsuleAlert(view.Now(), false)
	if !active || exiting || progress < 0.99 {
		t.Fatalf("expected settled HUD without enter replay, got active=%v progress=%.2f exiting=%v", active, progress, exiting)
	}
	view.Frame()
	if !view.HasText("80%") {
		t.Fatalf("expected updated 80%% in volume HUD, got %v", view.Texts())
	}

	// Mute shows 静音 in HUD.
	a.applyObservedVolume(audioout.VolumeState{Level: 0.80, Muted: true}, view.Now(), true)
	view.Frame()
	if !view.HasText("静音") {
		t.Fatalf("expected 静音 in volume HUD, got %v", view.Texts())
	}

	// HUD expires cleanly after hold + exit.
	view.Advance(capsuleVolumeHold + capsuleVolumeExit + 50*time.Millisecond)
	if active, _, _ := a.activeCapsuleAlert(view.Now(), false); active {
		t.Fatal("expected volume HUD to expire after hold + exit")
	}

	// Expanded panel suppresses capsule HUD while still updating volume state.
	a.expanded = true
	a.applyObservedVolume(audioout.VolumeState{Level: 0.55, Muted: false}, view.Now(), true)
	if a.audioOut.volume.Muted || math.Abs(float64(a.audioOut.volume.Level-0.55)) > 0.001 {
		t.Fatalf("expected expanded volume state update to 0.55, got %+v", a.audioOut.volume)
	}
	if active, _, _ := a.activeCapsuleAlert(view.Now(), false); active {
		t.Fatal("expected volume HUD to stay suppressed when expanded")
	}

	// Active slider drag ignores external poll updates.
	a.audioOut.volumeDragging = true
	a.applyObservedVolume(audioout.VolumeState{Level: 0.20, Muted: false}, view.Now(), true)
	if math.Abs(float64(a.audioOut.volume.Level-0.55)) > 0.001 {
		t.Fatalf("expected dragging slider to ignore external poll, got %+v", a.audioOut.volume)
	}
}

func TestWatchSystemVolumeSkipsUnchangedPolls(t *testing.T) {
	origInterval := volumeWatchInterval
	volumeWatchInterval = 10 * time.Millisecond
	t.Cleanup(func() { volumeWatchInterval = origInterval })

	var polls atomic.Int32
	var dispatches atomic.Int32
	var level atomic.Int32
	level.Store(50)

	done := make(chan struct{})
	a := island{
		audioOut: audioOutputComponent{
			getVolFn: func() (audioout.VolumeState, error) {
				n := polls.Add(1)
				if n == 6 {
					level.Store(70)
				}
				return audioout.VolumeState{Level: float32(level.Load()) / 100}, nil
			},
			dispatch: func(fn func()) {
				fn()
				if dispatches.Add(1) == 2 {
					select {
					case <-done:
					default:
						close(done)
					}
				}
			},
		},
	}
	a.watchSystemVolume()
	t.Cleanup(a.audioOut.stopVolumeWatch)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for changed volume dispatch (polls=%d dispatches=%d)", polls.Load(), dispatches.Load())
	}
	a.audioOut.stopVolumeWatch()

	if got := dispatches.Load(); got != 2 {
		t.Fatalf("expected exactly 2 dispatches (baseline + 1 change), got %d across %d polls", got, polls.Load())
	}
}
