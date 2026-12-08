//go:build darwin

package audioout

import "testing"

func TestListDarwinAudioOutputs(t *testing.T) {
	devices, err := List()
	if err != nil {
		t.Fatalf("List() error: %v", err)
	}
	defaultCount := 0
	for _, dev := range devices {
		if dev.ID == "" || dev.Name == "" {
			t.Fatalf("device missing ID or Name: %+v", dev)
		}
		if dev.Default {
			defaultCount++
		}
	}
	if defaultCount > 1 {
		t.Fatalf("expected at most 1 default output device, got %d (%+v)", defaultCount, devices)
	}
}

func TestGetDarwinAudioVolume(t *testing.T) {
	vol, err := GetVolume()
	if err != nil {
		// Some headless CI runners or HDMI/virtual devices have no software volume control.
		t.Skipf("GetVolume() unavailable on current output device: %v", err)
	}
	if vol.Level < 0 || vol.Level > 1 {
		t.Fatalf("volume level out of range [0, 1]: %+v", vol)
	}
	t.Logf("current system volume: %.0f%% (muted=%v)", vol.Level*100, vol.Muted)
}
