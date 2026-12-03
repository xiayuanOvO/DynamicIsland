//go:build !darwin && !windows

package nowplaying

import (
	"context"
	"errors"
)

// ActivateSource is unsupported on this platform.
func ActivateSource(_ context.Context, _ string) error {
	return errors.New("unsupported platform")
}
