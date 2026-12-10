//go:build windows

package audioout

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"dynamicisland/internal/winaudio"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"golang.org/x/sys/windows"
)

var (
	clsidPolicyConfigClient = ole.NewGUID("{870af99c-171d-4f9e-af0d-e63df40c2bc9}")
	iidPolicyConfig         = ole.NewGUID("{f8679f50-850a-41cf-9c72-430f290290c8}")
)

type iPolicyConfig struct {
	ole.IUnknown
}

type iPolicyConfigVtbl struct {
	ole.IUnknownVtbl
	GetMixFormat          uintptr
	GetDeviceFormat       uintptr
	ResetDeviceFormat     uintptr
	SetDeviceFormat       uintptr
	GetProcessingPeriod   uintptr
	SetProcessingPeriod   uintptr
	GetShareMode          uintptr
	SetShareMode          uintptr
	GetPropertyValue      uintptr
	SetPropertyValue      uintptr
	SetDefaultEndpoint    uintptr
	SetEndpointVisibility uintptr
}

func (p *iPolicyConfig) setDefaultEndpoint(deviceID string, role uint32) error {
	utf16, err := syscall.UTF16PtrFromString(deviceID)
	if err != nil {
		return err
	}
	vtbl := (*iPolicyConfigVtbl)(unsafe.Pointer(p.RawVTable))
	hr, _, _ := syscall.SyscallN(
		vtbl.SetDefaultEndpoint,
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(utf16)),
		uintptr(role),
	)
	if int32(hr) < 0 {
		return ole.NewError(hr)
	}
	return nil
}

func withCOM(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		var code *ole.OleError
		if !errors.As(err, &code) || code.Code() != 1 {
			return err
		}
	}
	defer ole.CoUninitialize()
	return fn()
}

func guessWindowsTransport(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "bluetooth"), strings.Contains(lower, "airpods"), strings.Contains(lower, "buds"), strings.Contains(lower, "headset"), strings.Contains(lower, "hands-free"):
		return TransportBluetooth
	case strings.Contains(lower, "usb"):
		return TransportUSB
	case strings.Contains(lower, "hdmi"), strings.Contains(lower, "displayport"), strings.Contains(lower, "nvidia"), strings.Contains(lower, "amd high definition"):
		return TransportHDMI
	case strings.Contains(lower, "speaker"), strings.Contains(lower, "扬声器"), strings.Contains(lower, "realtek"):
		return TransportBuiltin
	default:
		return TransportOther
	}
}

func listDevices() ([]Device, error) {
	var devices []Device
	err := withCOM(func() error {
		enumerator, err := winaudio.NewEnumerator()
		if err != nil {
			return err
		}
		defer enumerator.Release()

		var defaultID string
		var defaultDev *wca.IMMDevice
		if enumerator.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &defaultDev) == nil && defaultDev != nil {
			defaultID, _ = deviceID(defaultDev)
			defaultDev.Release()
		}

		var collection *wca.IMMDeviceCollection
		if err := enumerator.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &collection); err != nil {
			return err
		}
		if collection == nil {
			return errors.New("missing audio device collection")
		}
		defer collection.Release()

		var count uint32
		if err := collection.GetCount(&count); err != nil {
			return err
		}
		devices = make([]Device, 0, count)
		for i := range count {
			var dev *wca.IMMDevice
			if collection.Item(i, &dev) != nil || dev == nil {
				continue
			}
			id, idErr := deviceID(dev)
			var name string
			var store *wca.IPropertyStore
			if dev.OpenPropertyStore(wca.STGM_READ, &store) == nil && store != nil {
				var pv wca.PROPVARIANT
				if store.GetValue(&wca.PKEY_Device_FriendlyName, &pv) == nil {
					name = friendlyName(&pv)
					propVariantClear.Call(uintptr(unsafe.Pointer(&pv)))
				}
				store.Release()
			}
			dev.Release()
			if idErr != nil || id == "" || name == "" {
				continue
			}
			devices = append(devices, Device{
				ID:        id,
				Name:      name,
				Transport: guessWindowsTransport(name),
				Default:   id == defaultID,
			})
		}
		return nil
	})
	return devices, err
}

func setDefaultDevice(id string) error {
	if id == "" {
		return errors.New("empty audio device id")
	}
	return withCOM(func() error {
		unk, err := ole.CreateInstance(clsidPolicyConfigClient, iidPolicyConfig)
		if err != nil {
			return fmt.Errorf("create policy config: %w", err)
		}
		if unk == nil {
			return errors.New("missing policy config")
		}
		defer unk.Release()
		policy := (*iPolicyConfig)(unsafe.Pointer(unk))
		var firstErr error
		for _, role := range []uint32{wca.EConsole, wca.EMultimedia, wca.ECommunications} {
			if err := policy.setDefaultEndpoint(id, role); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	})
}

func withDefaultEndpointVolume(fn func(*wca.IAudioEndpointVolume) error) error {
	return withCOM(func() error {
		enumerator, err := winaudio.NewEnumerator()
		if err != nil {
			return err
		}
		defer enumerator.Release()

		var defaultDev *wca.IMMDevice
		if err := enumerator.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &defaultDev); err != nil || defaultDev == nil {
			if err != nil {
				return err
			}
			return errors.New("no default audio output device")
		}
		defer defaultDev.Release()

		endpointVolume, err := winaudio.Activate[wca.IAudioEndpointVolume](defaultDev, wca.IID_IAudioEndpointVolume)
		if err != nil {
			return err
		}
		defer endpointVolume.Release()

		return fn(endpointVolume)
	})
}

func getDefaultVolume() (VolumeState, error) {
	var state VolumeState
	err := withDefaultEndpointVolume(func(ev *wca.IAudioEndpointVolume) error {
		var level float32
		if err := ev.GetMasterVolumeLevelScalar(&level); err != nil {
			return err
		}
		muted, err := endpointMuted(ev)
		if err != nil {
			return err
		}
		state = VolumeState{
			Level: clampVolume(level),
			Muted: muted,
		}
		return nil
	})
	return state, err
}

func setDefaultVolume(level float32) error {
	return withDefaultEndpointVolume(func(ev *wca.IAudioEndpointVolume) error {
		if err := ev.SetMasterVolumeLevelScalar(level, nil); err != nil {
			return err
		}
		if level > 0 {
			_ = ev.SetMute(false, nil)
		}
		return nil
	})
}

func setDefaultMuted(muted bool) error {
	return withDefaultEndpointVolume(func(ev *wca.IAudioEndpointVolume) error {
		return ev.SetMute(muted, nil)
	})
}

// go-wca v0.3.0 reads the returned string even when GetId fails.
func deviceID(dev *wca.IMMDevice) (string, error) {
	var id *uint16
	hr, _, _ := syscall.SyscallN(dev.VTable().GetId, uintptr(unsafe.Pointer(dev)), uintptr(unsafe.Pointer(&id)))
	if int32(hr) < 0 {
		return "", ole.NewError(hr)
	}
	if id == nil {
		return "", errors.New("missing audio device ID")
	}
	defer ole.CoTaskMemFree(uintptr(unsafe.Pointer(id)))
	return windows.UTF16PtrToString(id), nil
}

var propVariantClear = windows.NewLazySystemDLL("ole32.dll").NewProc("PropVariantClear")

func friendlyName(pv *wca.PROPVARIANT) string {
	if pv.VT != ole.VT_LPWSTR || pv.Val == 0 {
		return ""
	}
	// Read the LPWSTR without taking ownership. PropVariantClear frees it.
	return windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&pv.Val)))
}

func endpointMuted(ev *wca.IAudioEndpointVolume) (bool, error) {
	// Win32 BOOL is four bytes. go-wca v0.3.0 supplies a one-byte Go bool.
	var muted int32
	hr, _, _ := syscall.SyscallN(ev.VTable().GetMute, uintptr(unsafe.Pointer(ev)), uintptr(unsafe.Pointer(&muted)))
	if int32(hr) < 0 {
		return false, ole.NewError(hr)
	}
	return muted != 0, nil
}
