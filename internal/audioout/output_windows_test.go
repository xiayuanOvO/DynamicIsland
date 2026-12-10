package audioout

import (
	"syscall"
	"testing"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

func TestEndpointMutedReadsWin32BOOL(t *testing.T) {
	var value int32
	var status uintptr
	vtbl := wca.IAudioEndpointVolumeVtbl{GetMute: syscall.NewCallback(func(_ uintptr, out *int32) uintptr {
		*out = value
		return status
	})}
	var ev wca.IAudioEndpointVolume
	ev.RawVTable = (*interface{})(unsafe.Pointer(&vtbl))
	for _, value = range []int32{0, 1, 0x100, -1} {
		if got, err := endpointMuted(&ev); err != nil || got != (value != 0) {
			t.Fatalf("BOOL %d returned %v, %v", value, got, err)
		}
	}
	status = 0x80004005
	if _, err := endpointMuted(&ev); err == nil {
		t.Fatal("ignored GetMute failure")
	}
}

func TestMissingDeviceStrings(t *testing.T) {
	var status uintptr
	vtbl := wca.IMMDeviceVtbl{GetId: syscall.NewCallback(func(_ uintptr, out **uint16) uintptr {
		*out = nil
		return status
	})}
	var dev wca.IMMDevice
	dev.RawVTable = (*interface{})(unsafe.Pointer(&vtbl))
	for _, status = range []uintptr{0, 0x80004005} {
		if _, err := deviceID(&dev); err == nil {
			t.Fatalf("accepted nil ID with HRESULT %#x", status)
		}
	}
	var pv wca.PROPVARIANT
	pv.VT = ole.VT_LPWSTR
	if friendlyName(&pv) != "" {
		t.Fatal("accepted nil name")
	}
	pv.VT, pv.Val = ole.VT_I4, 1
	if friendlyName(&pv) != "" {
		t.Fatal("accepted non-string name")
	}
}
