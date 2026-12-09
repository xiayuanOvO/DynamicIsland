//go:build !darwin

package audioout

func WatchVolumeChanges(stop <-chan struct{}, refresh func()) bool { return false }
