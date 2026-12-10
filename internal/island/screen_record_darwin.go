package island

import (
	"math"
	"runtime"

	"dynamicisland/internal/screenrec"
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

var (
	axTrusted                                func() bool
	axApplication                            func(int32) objc.ID
	axElementAt                              func(objc.ID, float32, float32, *objc.ID) int32
	axAttributes                             func(objc.ID, objc.ID, uint32, *objc.ID) int32
	axValue                                  func(objc.ID, uint32, *[2]float64) bool
	axTimeout                                func(objc.ID, float32) int32
	axTypeID                                 func(objc.ID) uintptr
	axKeys                                   objc.ID
	axElementType, axValueType, axStringType uintptr
)

func init() {
	lib, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return
	}
	var stringCF func(uintptr, string, uint32) objc.ID
	var arrayCF func(uintptr, *objc.ID, int, uintptr) objc.ID
	purego.RegisterLibFunc(&stringCF, lib, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&arrayCF, lib, "CFArrayCreate")
	const utf8 = 0x08000100
	keys := [...]objc.ID{stringCF(0, "AXPosition", utf8), stringCF(0, "AXSize", utf8), stringCF(0, "AXRole", utf8), stringCF(0, "AXParent", utf8)}
	for _, key := range keys {
		if key == 0 {
			return
		}
	}
	axKeys = arrayCF(0, &keys[0], len(keys), 0)
	purego.RegisterLibFunc(&axTypeID, lib, "CFGetTypeID")
	var typeID func() uintptr
	purego.RegisterLibFunc(&typeID, lib, "AXUIElementGetTypeID")
	axElementType = typeID()
	purego.RegisterLibFunc(&typeID, lib, "AXValueGetTypeID")
	axValueType = typeID()
	purego.RegisterLibFunc(&typeID, lib, "CFStringGetTypeID")
	axStringType = typeID()
	purego.RegisterLibFunc(&axTrusted, lib, "AXIsProcessTrusted")
	purego.RegisterLibFunc(&axApplication, lib, "AXUIElementCreateApplication")
	purego.RegisterLibFunc(&axElementAt, lib, "AXUIElementCopyElementAtPosition")
	purego.RegisterLibFunc(&axAttributes, lib, "AXUIElementCopyMultipleAttributeValues")
	purego.RegisterLibFunc(&axValue, lib, "AXValueGetValue")
	purego.RegisterLibFunc(&axTimeout, lib, "AXUIElementSetMessagingTimeout")
}

// Read only geometry, role and parent in one round trip per level.
func macRecordRegions(pid int, display mygo.Rectangle) func(int, int) []screenrec.Rect {
	return func(x, y int) []screenrec.Rect {
		if axKeys == 0 || axApplication == nil || releaseCF == nil {
			return nil
		}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
		if pool == 0 {
			return nil
		}
		defer pool.Send(objc.RegisterName("drain"))

		app := axApplication(int32(pid))
		if app == 0 {
			return nil
		}
		defer releaseCF(app)
		axTimeout(app, 0.05)
		var element objc.ID
		if axElementAt(app, float32(display.X+x), float32(display.Y+y), &element) != 0 || element == 0 {
			return nil
		}
		defer releaseCF(element)
		var regions []screenrec.Rect
		for range 12 {
			axTimeout(element, 0.05)
			var values objc.ID
			if axAttributes(element, axKeys, 0, &values) != 0 || values == 0 {
				break
			}
			// The array owns its parent element. Missing attributes can be CFNull or AX errors.
			defer releaseCF(values)
			if objc.Send[uint](values, arrayCount) < 4 {
				break
			}
			position, size := values.Send(objectAtIndex, 0), values.Send(objectAtIndex, 1)
			role, parent := values.Send(objectAtIndex, 2), values.Send(objectAtIndex, 3)
			var name string
			if role != 0 && axTypeID(role) == axStringType {
				name = objc.Send[string](role, objc.RegisterName("UTF8String"))
			}
			if name == "AXWindow" || name == "AXApplication" {
				break
			}
			switch name {
			case "AXStaticText", "AXButton", "AXRow", "AXCell", "AXLink", "AXMenuItem", "AXCheckBox", "AXRadioButton", "AXScrollBar":
				// Let the containing list, editor or pane own the selection.
			default:
				var pos, extent [2]float64
				const pointType, sizeType = 1, 2
				if position != 0 && size != 0 && axTypeID(position) == axValueType && axTypeID(size) == axValueType &&
					axValue(position, pointType, &pos) && axValue(size, sizeType, &extent) {
					bounds := mygo.Rectangle{
						X: int(math.Round(pos[0])), Y: int(math.Round(pos[1])),
						Width: int(math.Round(extent[0])), Height: int(math.Round(extent[1])),
					}
					regions = append(regions, recordWindowRect(bounds, display, display))
				}
			}
			if parent == 0 || axTypeID(parent) != axElementType {
				break
			}
			element = parent
		}
		return regions
	}
}
