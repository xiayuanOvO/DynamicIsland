//go:build !darwin && !windows

package audioout

import "errors"

func listDevices() ([]Device, error) {
	return nil, nil
}

func setDefaultDevice(string) error {
	return errors.New("audio output switching is not supported on this platform")
}
