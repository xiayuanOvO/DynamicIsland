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

// List returns active audio output devices on the current system.
func List() ([]Device, error) {
	return listDevices()
}

// SetDefault switches the system default audio output device to id.
func SetDefault(id string) error {
	return setDefaultDevice(id)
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
