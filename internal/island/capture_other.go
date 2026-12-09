//go:build !darwin && !windows

package island

import (
	"dynamicisland/internal/screenrec"
	"github.com/egoist/mygo"
)

func excludeWindowFromCapture(*mygo.Window) {}

func recordWindowTargets(mygo.Display) []screenrec.Rect { return nil }
