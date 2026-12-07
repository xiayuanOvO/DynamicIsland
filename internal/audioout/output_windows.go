//go:build windows

package audioout

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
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
		var enumerator *wca.IMMDeviceEnumerator
		if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
			return err
		}
		defer enumerator.Release()

		var defaultID string
		var defaultDev *wca.IMMDevice
		if enumerator.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &defaultDev) == nil && defaultDev != nil {
			_ = defaultDev.GetId(&defaultID)
			defaultDev.Release()
		}

		var collection *wca.IMMDeviceCollection
		if err := enumerator.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &collection); err != nil {
			return err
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
			var id string
			idErr := dev.GetId(&id)
			var name string
			var store *wca.IPropertyStore
			if dev.OpenPropertyStore(wca.STGM_READ, &store) == nil && store != nil {
				var pv wca.PROPVARIANT
				if store.GetValue(&wca.PKEY_Device_FriendlyName, &pv) == nil {
					name = pv.String()
					_ = pv.Clear()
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
		var enumerator *wca.IMMDeviceEnumerator
		if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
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

		var endpointVolume *wca.IAudioEndpointVolume
		if err := defaultDev.Activate(wca.IID_IAudioEndpointVolume, wca.CLSCTX_ALL, nil, &endpointVolume); err != nil || endpointVolume == nil {
			if err != nil {
				return err
			}
			return errors.New("activate audio endpoint volume failed")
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
		var muted bool
		_ = ev.GetMute(&muted)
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
