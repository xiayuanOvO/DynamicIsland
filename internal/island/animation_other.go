//go:build !darwin

package island

import "github.com/egoist/mygo"

func startWindowDisplayLink(*island) func() { return nil }

func makeIslandWindowBorderless(*mygo.Window) {}

func allowWindowOverMenuBar(*mygo.Window, mygo.Rectangle) {}

func raiseWindowAbove(*mygo.Window, *mygo.Window) {}

func setIslandWindowBounds(win *mygo.Window, bounds mygo.Rectangle, _ bool) { win.SetBounds(bounds) }

func startTransitionCanvas(*mygo.Window, bool) transitionCanvas { return transitionCanvas{} }

func setIslandWindowShape(*mygo.Window, int, int, float32) {}
