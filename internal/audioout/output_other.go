//go:build !darwin && !windows

package audioout

import "errors"

func listDevices() ([]Device, error) {
	return nil, nil
}

func setDefaultDevice(string) error {
	return errors.New("audio output switching is not supported on this platform")
}

func getDefaultVolume() (VolumeState, error) {
	return VolumeState{}, errors.New("audio volume control is not supported on this platform")
}

func setDefaultVolume(float32) error {
	return errors.New("audio volume control is not supported on this platform")
}

func setDefaultMuted(bool) error {
	return errors.New("audio volume control is not supported on this platform")
}
