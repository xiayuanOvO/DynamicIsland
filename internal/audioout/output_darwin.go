//go:build darwin

package audioout

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type audioObjectPropertyAddress struct {
	selector uint32
	scope    uint32
	element  uint32
}

const (
	kAudioObjectSystemObject  = uint32(1)
	kAudioObjectPropertyMain  = uint32(0)
	kCFStringEncodingUTF8     = uint32(0x08000100)
	kAudioHardwareNoError     = int32(0)
	kAudioBufferListHeaderLen = 8
	kAudioBufferStride        = 16 // uint32 mNumberChannels + uint32 mDataByteSize + void* mData
)

func fourCC(s string) uint32 {
	return binary.BigEndian.Uint32([]byte(s))
}

var (
	propDevices             = fourCC("dev#")
	propDefaultOutput       = fourCC("dOut")
	propDefaultSystemOutput = fourCC("sOut")
	propStreamConfig        = fourCC("slay")
	propObjectName          = fourCC("lnam")
	propDeviceUID           = fourCC("uid ")
	propTransportType       = fourCC("tran")
	propVirtualMainVolume   = fourCC("vmvc")
	propVolumeScalar        = fourCC("volm")
	propMute                = fourCC("mute")

	scopeGlobal = fourCC("glob")
	scopeOutput = fourCC("outp")

	transBuiltIn     = fourCC("bltn")
	transBluetooth   = fourCC("blue")
	transBluetoothLE = fourCC("blle")
	transUSB         = fourCC("usb ")
	transAirPlay     = fourCC("airp")
	transHDMI        = fourCC("hdmi")
	transDisplayPort = fourCC("dprt")
)

var (
	caOnce sync.Once
	caErr  error

	addListener, removeListener    func(uint32, *audioObjectPropertyAddress, uintptr, objc.Block) int32
	audioObjectHasProperty         func(uint32, *audioObjectPropertyAddress) bool
	audioObjectGetPropertyDataSize func(uint32, *audioObjectPropertyAddress, uint32, unsafe.Pointer, *uint32) int32
	audioObjectGetPropertyData     func(uint32, *audioObjectPropertyAddress, uint32, unsafe.Pointer, *uint32, unsafe.Pointer) int32
	audioObjectSetPropertyData     func(uint32, *audioObjectPropertyAddress, uint32, unsafe.Pointer, uint32, unsafe.Pointer) int32
	cfStringGetCString             func(uintptr, *byte, int64, uint32) bool
	cfStringGetLength              func(uintptr) int64
	cfStringGetMaxSizeForEncoding  func(int64, uint32) int64
	cfRelease                      func(uintptr)
)

func initCoreAudio() error {
	caOnce.Do(func() {
		ca, err := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_LAZY|purego.RTLD_LOCAL)
		if err != nil {
			caErr = err
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_LOCAL)
		if err != nil {
			caErr = err
			return
		}
		purego.RegisterLibFunc(&addListener, ca, "AudioObjectAddPropertyListenerBlock")
		purego.RegisterLibFunc(&removeListener, ca, "AudioObjectRemovePropertyListenerBlock")
		purego.RegisterLibFunc(&audioObjectHasProperty, ca, "AudioObjectHasProperty")
		purego.RegisterLibFunc(&audioObjectGetPropertyDataSize, ca, "AudioObjectGetPropertyDataSize")
		purego.RegisterLibFunc(&audioObjectGetPropertyData, ca, "AudioObjectGetPropertyData")
		purego.RegisterLibFunc(&audioObjectSetPropertyData, ca, "AudioObjectSetPropertyData")
		purego.RegisterLibFunc(&cfStringGetCString, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&cfStringGetLength, cf, "CFStringGetLength")
		purego.RegisterLibFunc(&cfStringGetMaxSizeForEncoding, cf, "CFStringGetMaximumSizeForEncoding")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
	})
	return caErr
}

func cfStringToGo(ref uintptr) string {
	if ref == 0 {
		return ""
	}
	defer cfRelease(ref)
	length := cfStringGetLength(ref)
	if length <= 0 {
		return ""
	}
	maxSize := cfStringGetMaxSizeForEncoding(length, kCFStringEncodingUTF8) + 1
	if maxSize <= 1 {
		return ""
	}
	buf := make([]byte, maxSize)
	if !cfStringGetCString(ref, &buf[0], maxSize, kCFStringEncodingUTF8) {
		return ""
	}
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

func getDeviceStringProp(deviceID uint32, selector uint32) string {
	addr := audioObjectPropertyAddress{
		selector: selector,
		scope:    scopeGlobal,
		element:  kAudioObjectPropertyMain,
	}
	var ref uintptr
	size := uint32(unsafe.Sizeof(ref))
	if audioObjectGetPropertyData(deviceID, &addr, 0, nil, &size, unsafe.Pointer(&ref)) != kAudioHardwareNoError {
		return ""
	}
	return cfStringToGo(ref)
}

func hasOutputChannels(deviceID uint32) bool {
	addr := audioObjectPropertyAddress{
		selector: propStreamConfig,
		scope:    scopeOutput,
		element:  kAudioObjectPropertyMain,
	}
	var size uint32
	if audioObjectGetPropertyDataSize(deviceID, &addr, 0, nil, &size) != kAudioHardwareNoError || size < kAudioBufferListHeaderLen {
		return false
	}
	buf := make([]byte, size)
	if audioObjectGetPropertyData(deviceID, &addr, 0, nil, &size, unsafe.Pointer(&buf[0])) != kAudioHardwareNoError {
		return false
	}
	numBuffers := binary.LittleEndian.Uint32(buf[0:4])
	for i := range numBuffers {
		offset := kAudioBufferListHeaderLen + int(i)*kAudioBufferStride
		if offset+4 > len(buf) {
			break
		}
		if binary.LittleEndian.Uint32(buf[offset:offset+4]) > 0 {
			return true
		}
	}
	return false
}

func deviceTransport(deviceID uint32) string {
	addr := audioObjectPropertyAddress{
		selector: propTransportType,
		scope:    scopeGlobal,
		element:  kAudioObjectPropertyMain,
	}
	var transport uint32
	size := uint32(unsafe.Sizeof(transport))
	if audioObjectGetPropertyData(deviceID, &addr, 0, nil, &size, unsafe.Pointer(&transport)) != kAudioHardwareNoError {
		return TransportOther
	}
	switch transport {
	case transBuiltIn:
		return TransportBuiltin
	case transBluetooth, transBluetoothLE:
		return TransportBluetooth
	case transUSB:
		return TransportUSB
	case transAirPlay:
		return TransportAirPlay
	case transHDMI, transDisplayPort:
		return TransportHDMI
	default:
		return TransportOther
	}
}

func enumerateAudioObjectIDs() ([]uint32, error) {
	addr := audioObjectPropertyAddress{
		selector: propDevices,
		scope:    scopeGlobal,
		element:  kAudioObjectPropertyMain,
	}
	var size uint32
	if status := audioObjectGetPropertyDataSize(kAudioObjectSystemObject, &addr, 0, nil, &size); status != kAudioHardwareNoError {
		return nil, fmt.Errorf("coreaudio get devices size: %d", status)
	}
	count := size / 4
	if count == 0 {
		return nil, nil
	}
	ids := make([]uint32, count)
	if status := audioObjectGetPropertyData(kAudioObjectSystemObject, &addr, 0, nil, &size, unsafe.Pointer(&ids[0])); status != kAudioHardwareNoError {
		return nil, fmt.Errorf("coreaudio get devices: %d", status)
	}
	return ids[:size/4], nil
}

func defaultOutputDeviceID() uint32 {
	addr := audioObjectPropertyAddress{
		selector: propDefaultOutput,
		scope:    scopeGlobal,
		element:  kAudioObjectPropertyMain,
	}
	var id uint32
	size := uint32(unsafe.Sizeof(id))
	if audioObjectGetPropertyData(kAudioObjectSystemObject, &addr, 0, nil, &size, unsafe.Pointer(&id)) != kAudioHardwareNoError {
		return 0
	}
	return id
}

func listDevices() ([]Device, error) {
	if err := initCoreAudio(); err != nil {
		return nil, err
	}
	ids, err := enumerateAudioObjectIDs()
	if err != nil {
		return nil, err
	}
	defaultID := defaultOutputDeviceID()
	devices := make([]Device, 0, len(ids))
	for _, devID := range ids {
		if !hasOutputChannels(devID) {
			continue
		}
		name := getDeviceStringProp(devID, propObjectName)
		if name == "" {
			continue
		}
		uid := getDeviceStringProp(devID, propDeviceUID)
		if uid == "" {
			uid = strconv.FormatUint(uint64(devID), 10)
		}
		devices = append(devices, Device{
			ID:        uid,
			Name:      name,
			Transport: deviceTransport(devID),
			Default:   devID == defaultID,
		})
	}
	return devices, nil
}

func setDefaultDevice(id string) error {
	if id == "" {
		return errors.New("empty audio device id")
	}
	if err := initCoreAudio(); err != nil {
		return err
	}
	ids, err := enumerateAudioObjectIDs()
	if err != nil {
		return err
	}
	var target uint32
	for _, devID := range ids {
		if !hasOutputChannels(devID) {
			continue
		}
		uid := getDeviceStringProp(devID, propDeviceUID)
		if uid == id || strconv.FormatUint(uint64(devID), 10) == id {
			target = devID
			break
		}
	}
	if target == 0 {
		return fmt.Errorf("audio output device not found: %s", id)
	}

	outAddr := audioObjectPropertyAddress{
		selector: propDefaultOutput,
		scope:    scopeGlobal,
		element:  kAudioObjectPropertyMain,
	}
	size := uint32(unsafe.Sizeof(target))
	if status := audioObjectSetPropertyData(kAudioObjectSystemObject, &outAddr, 0, nil, size, unsafe.Pointer(&target)); status != kAudioHardwareNoError {
		return fmt.Errorf("coreaudio set default output: %d", status)
	}

	// Best-effort sync of system alert audio output alongside media output.
	sysAddr := audioObjectPropertyAddress{
		selector: propDefaultSystemOutput,
		scope:    scopeGlobal,
		element:  kAudioObjectPropertyMain,
	}
	_ = audioObjectSetPropertyData(kAudioObjectSystemObject, &sysAddr, 0, nil, size, unsafe.Pointer(&target))
	return nil
}

func getDeviceFloat32Prop(deviceID, selector, element uint32) (float32, bool) {
	addr := audioObjectPropertyAddress{
		selector: selector,
		scope:    scopeOutput,
		element:  element,
	}
	if !audioObjectHasProperty(deviceID, &addr) {
		return 0, false
	}
	var val float32
	size := uint32(unsafe.Sizeof(val))
	if audioObjectGetPropertyData(deviceID, &addr, 0, nil, &size, unsafe.Pointer(&val)) != kAudioHardwareNoError {
		return 0, false
	}
	return val, true
}

func setDeviceFloat32Prop(deviceID, selector, element uint32, val float32) bool {
	addr := audioObjectPropertyAddress{
		selector: selector,
		scope:    scopeOutput,
		element:  element,
	}
	if !audioObjectHasProperty(deviceID, &addr) {
		return false
	}
	size := uint32(unsafe.Sizeof(val))
	return audioObjectSetPropertyData(deviceID, &addr, 0, nil, size, unsafe.Pointer(&val)) == kAudioHardwareNoError
}

func getDeviceMuted(deviceID uint32) (bool, bool) {
	for _, elem := range []uint32{kAudioObjectPropertyMain, 1} {
		addr := audioObjectPropertyAddress{
			selector: propMute,
			scope:    scopeOutput,
			element:  elem,
		}
		if !audioObjectHasProperty(deviceID, &addr) {
			continue
		}
		var muted uint32
		size := uint32(unsafe.Sizeof(muted))
		if audioObjectGetPropertyData(deviceID, &addr, 0, nil, &size, unsafe.Pointer(&muted)) == kAudioHardwareNoError {
			return muted != 0, true
		}
	}
	return false, false
}

func setDeviceMuted(deviceID uint32, muted bool) bool {
	var raw uint32
	if muted {
		raw = 1
	}
	size := uint32(unsafe.Sizeof(raw))
	for _, elem := range []uint32{kAudioObjectPropertyMain, 1} {
		addr := audioObjectPropertyAddress{
			selector: propMute,
			scope:    scopeOutput,
			element:  elem,
		}
		if !audioObjectHasProperty(deviceID, &addr) {
			continue
		}
		if audioObjectSetPropertyData(deviceID, &addr, 0, nil, size, unsafe.Pointer(&raw)) == kAudioHardwareNoError {
			return true
		}
	}
	return false
}

func getDefaultVolume() (VolumeState, error) {
	if err := initCoreAudio(); err != nil {
		return VolumeState{}, err
	}
	devID := defaultOutputDeviceID()
	if devID == 0 {
		return VolumeState{}, errors.New("no default audio output device")
	}

	var level float32
	var ok bool
	if level, ok = getDeviceFloat32Prop(devID, propVirtualMainVolume, kAudioObjectPropertyMain); !ok {
		if level, ok = getDeviceFloat32Prop(devID, propVolumeScalar, kAudioObjectPropertyMain); !ok {
			l1, ok1 := getDeviceFloat32Prop(devID, propVolumeScalar, 1)
			l2, ok2 := getDeviceFloat32Prop(devID, propVolumeScalar, 2)
			switch {
			case ok1 && ok2:
				level, ok = (l1+l2)/2, true
			case ok1:
				level, ok = l1, true
			case ok2:
				level, ok = l2, true
			}
		}
	}
	if !ok {
		return VolumeState{}, errors.New("audio device does not expose output volume")
	}
	muted, _ := getDeviceMuted(devID)
	return VolumeState{
		Level: clampVolume(level),
		Muted: muted,
	}, nil
}

func setDefaultVolume(level float32) error {
	if err := initCoreAudio(); err != nil {
		return err
	}
	devID := defaultOutputDeviceID()
	if devID == 0 {
		return errors.New("no default audio output device")
	}
	ok := setDeviceFloat32Prop(devID, propVirtualMainVolume, kAudioObjectPropertyMain, level)
	if !ok {
		ok = setDeviceFloat32Prop(devID, propVolumeScalar, kAudioObjectPropertyMain, level)
	}
	if !ok {
		ok1 := setDeviceFloat32Prop(devID, propVolumeScalar, 1, level)
		ok2 := setDeviceFloat32Prop(devID, propVolumeScalar, 2, level)
		ok = ok1 || ok2
	}
	if !ok {
		return errors.New("failed to set audio output volume")
	}
	if level > 0 {
		_ = setDeviceMuted(devID, false)
	}
	return nil
}

func setDefaultMuted(muted bool) error {
	if err := initCoreAudio(); err != nil {
		return err
	}
	devID := defaultOutputDeviceID()
	if devID == 0 {
		return errors.New("no default audio output device")
	}
	if !setDeviceMuted(devID, muted) {
		return errors.New("failed to set audio output mute")
	}
	return nil
}

// WatchVolumeChanges refreshes once per binding and on device notifications.
// It returns false if the caller needs to fall back to polling.
func WatchVolumeChanges(stop <-chan struct{}, refresh func()) bool {
	if initCoreAudio() != nil {
		return false
	}
	changed := make(chan struct{}, 1)
	listener := objc.NewBlock(func(_ objc.Block, _ uint32, _ *audioObjectPropertyAddress) {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer listener.Release()
	output := audioObjectPropertyAddress{selector: propDefaultOutput, scope: scopeGlobal}
	if addListener(kAudioObjectSystemObject, &output, 0, listener) != 0 {
		return false
	}
	defer removeListener(kAudioObjectSystemObject, &output, 0, listener)

	var device uint32
	var bound []audioObjectPropertyAddress
	unbind := func() {
		for _, addr := range bound {
			removeListener(device, &addr, 0, listener)
		}
		bound = bound[:0]
	}
	defer unbind()
	for {
		if id := defaultOutputDeviceID(); id != device {
			unbind()
			device = id
			for _, addr := range []audioObjectPropertyAddress{
				{propVirtualMainVolume, scopeOutput, 0},
				{propVolumeScalar, scopeOutput, 0}, {propVolumeScalar, scopeOutput, 1}, {propVolumeScalar, scopeOutput, 2},
				{propMute, scopeOutput, 0}, {propMute, scopeOutput, 1},
			} {
				if !audioObjectHasProperty(device, &addr) {
					continue
				}
				if addListener(device, &addr, 0, listener) != 0 {
					return false
				}
				bound = append(bound, addr)
			}
		}
		refresh()
		select {
		case <-stop:
			return true
		case <-changed:
		}
	}
}
