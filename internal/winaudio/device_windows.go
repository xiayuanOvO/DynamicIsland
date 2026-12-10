// Package winaudio provides shared Windows Core Audio calls.
package winaudio

import (
	"errors"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

func NewEnumerator() (*wca.IMMDeviceEnumerator, error) {
	var e *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &e); err != nil {
		return nil, err
	}
	if e == nil {
		return nil, errors.New("missing audio device enumerator")
	}
	return e, nil
}

// Activate passes dwClsCtx by value. go-wca v0.3.0 passes its address.
func Activate[T wca.IAudioClient | wca.IAudioEndpointVolume](device *wca.IMMDevice, iid *ole.GUID) (*T, error) {
	var result *T
	hr, _, _ := syscall.SyscallN(device.VTable().Activate,
		uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(iid)),
		uintptr(wca.CLSCTX_ALL), 0, uintptr(unsafe.Pointer(&result)))
	if int32(hr) < 0 {
		return nil, ole.NewError(hr)
	}
	if result == nil {
		return nil, errors.New("missing activated audio interface")
	}
	return result, nil
}
