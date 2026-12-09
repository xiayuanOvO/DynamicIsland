//go:build darwin

package audioout

import (
	"testing"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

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

func TestVolumeNotificationsRebindAndStop(t *testing.T) {
	if err := initCoreAudio(); err != nil {
		t.Fatal(err)
	}
	add, remove, get, has := addListener, removeListener, audioObjectGetPropertyData, audioObjectHasProperty
	defer func() {
		addListener, removeListener, audioObjectGetPropertyData, audioObjectHasProperty = add, remove, get, has
	}()
	device := uint32(10)
	audioObjectGetPropertyData = func(_ uint32, _ *audioObjectPropertyAddress, _ uint32, _ unsafe.Pointer, _ *uint32, out unsafe.Pointer) int32 {
		*(*uint32)(out) = device
		return 0
	}
	audioObjectHasProperty = func(_ uint32, addr *audioObjectPropertyAddress) bool {
		return addr.selector == propVolumeScalar && addr.element == 1 || addr.selector == propMute && addr.element == 0
	}
	type binding struct {
		id   uint32
		addr audioObjectPropertyAddress
	}
	active := map[binding]objc.Block{}
	addListener = func(id uint32, addr *audioObjectPropertyAddress, _ uintptr, b objc.Block) int32 {
		active[binding{id, *addr}] = b
		return 0
	}
	removeListener = func(id uint32, addr *audioObjectPropertyAddress, _ uintptr, b objc.Block) int32 {
		k := binding{id, *addr}
		if active[k] != b {
			t.Fatalf("unmatched removal: %v", k)
		}
		delete(active, k)
		return 0
	}
	stop := make(chan struct{})
	reads := 0
	ok := WatchVolumeChanges(stop, func() {
		reads++
		if len(active) != 3 {
			t.Fatalf("unexpected subscriptions: %v", active)
		}
		addr := audioObjectPropertyAddress{propVolumeScalar, scopeOutput, 1}
		if active[binding{device, addr}] == 0 {
			t.Fatal("not listening on the current device")
		}
		switch reads {
		case 1:
			device++
			addr = audioObjectPropertyAddress{propDefaultOutput, scopeGlobal, 0}
			active[binding{kAudioObjectSystemObject, addr}].Invoke(uint32(1), &addr)
		case 2:
			active[binding{device, addr}].Invoke(uint32(1), &addr)
		default:
			close(stop)
		}
	})
	if !ok || reads != 3 || len(active) != 0 {
		t.Fatalf("watch=%v reads=%d remaining=%v", ok, reads, active)
	}
}
