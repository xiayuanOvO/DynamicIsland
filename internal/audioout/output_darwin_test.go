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
