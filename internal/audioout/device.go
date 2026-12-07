package audioout

const (
	TransportBuiltin   = "builtin"
	TransportBluetooth = "bluetooth"
	TransportUSB       = "usb"
	TransportAirPlay   = "airplay"
	TransportHDMI      = "hdmi"
	TransportOther     = "other"
)

// Device describes an available system audio output endpoint.
type Device struct {
	ID        string
	Name      string
	Transport string
	Default   bool
}

// VolumeState describes the volume level (0..1) and mute state of the default output device.
type VolumeState struct {
	Level float32
	Muted bool
}

// List returns active audio output devices on the current system.
func List() ([]Device, error) {
	return listDevices()
}

// SetDefault switches the system default audio output device to id.
func SetDefault(id string) error {
	return setDefaultDevice(id)
}

// GetVolume returns the volume and mute state of the default audio output device.
func GetVolume() (VolumeState, error) {
	return getDefaultVolume()
}

// SetVolume sets the default audio output device volume (clamped to [0, 1]).
// Setting a positive volume also unmutes if currently muted.
func SetVolume(level float32) error {
	level = clampVolume(level)
	return setDefaultVolume(level)
}

// SetMuted sets the mute state of the default audio output device.
func SetMuted(muted bool) error {
	return setDefaultMuted(muted)
}

func clampVolume(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// DefaultDevice returns the currently selected output device from a list.
func DefaultDevice(devices []Device) (Device, bool) {
	for _, dev := range devices {
		if dev.Default {
			return dev, true
		}
	}
	if len(devices) > 0 {
		return devices[0], true
	}
	return Device{}, false
}
