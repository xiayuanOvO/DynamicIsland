package island

import (
	"math"
	"os"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type cgBounds struct{ X, Y, Width, Height float64 }

var (
	copyOnscreenWindows              func(uint32, uint32) objc.ID
	windowDictionaryRect             func(objc.ID, *cgBounds) bool
	releaseCF                        func(objc.ID)
	layerKey, ownerPIDKey, boundsKey objc.ID

	sharedWorkspace      = objc.RegisterName("sharedWorkspace")
	frontmostApplication = objc.RegisterName("frontmostApplication")
	processIdentifier    = objc.RegisterName("processIdentifier")
	objectForKey         = objc.RegisterName("objectForKey:")
	objectAtIndex        = objc.RegisterName("objectAtIndex:")
	arrayCount           = objc.RegisterName("count")
	integerValue         = objc.RegisterName("integerValue")
)

func init() {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return
	}
	var stringCF func(uintptr, string, uint32) objc.ID
	purego.RegisterLibFunc(&stringCF, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&releaseCF, cf, "CFRelease")
	const utf8 = 0x08000100
	layerKey = stringCF(0, "kCGWindowLayer", utf8)
	ownerPIDKey = stringCF(0, "kCGWindowOwnerPID", utf8)
	boundsKey = stringCF(0, "kCGWindowBounds", utf8)
	purego.RegisterLibFunc(&windowDictionaryRect, cg, "CGRectMakeWithDictionaryRepresentation")
	purego.RegisterLibFunc(&copyOnscreenWindows, cg, "CGWindowListCopyWindowInfo")
}

func foregroundApplicationPID() int32 {
	workspace := objc.ID(objc.GetClass("NSWorkspace")).Send(sharedWorkspace)
	front := workspace.Send(frontmostApplication)
	return objc.Send[int32](front, processIdentifier)
}

func foregroundFullscreen() bool {
	pid := int(foregroundApplicationPID())
	if pid <= 0 || pid == os.Getpid() {
		return false
	}
	displays := mygo.Screen.Displays()
	for bounds := range macWindowBounds(pid) {
		for _, display := range displays {
			if windowCoversMacDisplay(bounds, display) {
				return true
			}
		}
	}
	return false
}

func recordWindowTargets(display mygo.Display) []recordWindowTarget {
	var targets []recordWindowTarget
	canInspect := axTrusted != nil && axTrusted()
	for bounds, pid := range macWindowBounds(0) {
		if rect := recordWindowRect(bounds, display.Bounds, display.Bounds); rect.Valid() {
			target := recordWindowTarget{bounds: rect}
			if canInspect {
				target.regions = macRecordRegions(pid, display.Bounds)
			}
			targets = append(targets, target)
		}
	}
	return targets
}

// A zero PID includes all other apps, in front-to-back order.
func macWindowBounds(pid int) func(func(mygo.Rectangle, int) bool) {
	return func(yield func(mygo.Rectangle, int) bool) {
		if copyOnscreenWindows == nil {
			return
		}
		const onscreenWithoutDesktop = 1 | 16
		windows := copyOnscreenWindows(onscreenWithoutDesktop, 0)
		if windows == 0 {
			return
		}
		defer releaseCF(windows)
		count := objc.Send[uint](windows, arrayCount)
		for i := range count {
			item := windows.Send(objectAtIndex, i)
			owner := objc.Send[int](item.Send(objectForKey, ownerPIDKey), integerValue)
			if owner == os.Getpid() || (pid != 0 && owner != pid) ||
				objc.Send[int](item.Send(objectForKey, layerKey), integerValue) != 0 {
				continue
			}
			var rect cgBounds
			if !windowDictionaryRect(item.Send(objectForKey, boundsKey), &rect) {
				continue
			}
			bounds := mygo.Rectangle{
				X: int(math.Round(rect.X)), Y: int(math.Round(rect.Y)),
				Width: int(math.Round(rect.Width)), Height: int(math.Round(rect.Height)),
			}
			if !yield(bounds, owner) {
				return
			}
		}
	}
}

func windowCoversMacDisplay(window mygo.Rectangle, display mygo.Display) bool {
	screen, work := display.Bounds, display.WorkArea
	// On notched displays AppKit can start a fullscreen window a few points
	// below the safe area. The work area then spans the other three edges.
	const fullscreenTopGap = 8
	if work.Y > screen.Y && work.X == screen.X && work.Width == screen.Width &&
		work.Y+work.Height == screen.Y+screen.Height && window.Y > work.Y && window.Y <= work.Y+fullscreenTopGap {
		screen.Height -= window.Y - screen.Y
		screen.Y = window.Y
	}
	return windowCoversDisplay(window, screen)
}
