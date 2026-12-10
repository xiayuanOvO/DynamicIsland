package winaudio

import (
	"syscall"
	"testing"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

func TestActivateArgumentsAndResult(t *testing.T) {
	var dev wca.IMMDevice
	var result *wca.IAudioEndpointVolume
	var status uintptr
	vtbl := wca.IMMDeviceVtbl{Activate: syscall.NewCallback(func(this *wca.IMMDevice, iid *ole.GUID, ctx, params uintptr, out **wca.IAudioEndpointVolume) uintptr {
		if this != &dev || iid != wca.IID_IAudioEndpointVolume || ctx != wca.CLSCTX_ALL || params != 0 {
			t.Errorf("unexpected Activate arguments: %p %p %#x %#x", this, iid, ctx, params)
		}
		*out = result
		return status
	})}
	dev.RawVTable = (*interface{})(unsafe.Pointer(&vtbl))
	if _, err := Activate[wca.IAudioEndpointVolume](&dev, wca.IID_IAudioEndpointVolume); err == nil {
		t.Fatal("accepted a nil interface")
	}
	result = new(wca.IAudioEndpointVolume)
	if got, err := Activate[wca.IAudioEndpointVolume](&dev, wca.IID_IAudioEndpointVolume); err != nil || got != result {
		t.Fatalf("Activate returned %p, %v", got, err)
	}
	status = 0x80004005
	if got, err := Activate[wca.IAudioEndpointVolume](&dev, wca.IID_IAudioEndpointVolume); err == nil || got != nil {
		t.Fatal("ignored failed HRESULT")
	}
}
