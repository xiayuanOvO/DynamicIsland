//go:build !darwin && !windows

package island

import "github.com/egoist/mygo"

func excludeWindowFromCapture(*mygo.Window) {}
