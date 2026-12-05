package island

import (
	"errors"
	"testing"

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
	if icon != speakerIcon || label != "切换音频输出 · MacBook Pro 扬声器" {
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
