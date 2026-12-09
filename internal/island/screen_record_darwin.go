package island

import (
	"math"

	"dynamicisland/internal/screenrec"
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

var (
	axTrusted                    func() bool
	axApplication                func(int32) objc.ID
	axElementAt                  func(objc.ID, float32, float32, *objc.ID) int32
	axAttribute                  func(objc.ID, objc.ID, *objc.ID) int32
	axValue                      func(objc.ID, uint32, *[2]float64) bool
	axTimeout                    func(objc.ID, float32) int32
	axPosition, axSize, axParent objc.ID
)

func init() {
	lib, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return
	}
	var stringCF func(uintptr, string, uint32) objc.ID
	purego.RegisterLibFunc(&stringCF, lib, "CFStringCreateWithCString")
	const utf8 = 0x08000100
	axPosition = stringCF(0, "AXPosition", utf8)
	axSize = stringCF(0, "AXSize", utf8)
	axParent = stringCF(0, "AXParent", utf8)
	purego.RegisterLibFunc(&axTrusted, lib, "AXIsProcessTrusted")
	purego.RegisterLibFunc(&axApplication, lib, "AXUIElementCreateApplication")
	purego.RegisterLibFunc(&axElementAt, lib, "AXUIElementCopyElementAtPosition")
	purego.RegisterLibFunc(&axAttribute, lib, "AXUIElementCopyAttributeValue")
	purego.RegisterLibFunc(&axValue, lib, "AXValueGetValue")
	purego.RegisterLibFunc(&axTimeout, lib, "AXUIElementSetMessagingTimeout")
}

func recordAXPair(element, key objc.ID, kind uint32, pair *[2]float64) bool {
	var value objc.ID
	if axAttribute(element, key, &value) != 0 {
		return false
	}
	defer releaseCF(value)
	return axValue(value, kind, pair)
}

// Hit-test the app beneath the overlay. Only read geometry and parent links.
func macRecordRegions(pid int, display mygo.Rectangle) func(int, int) []screenrec.Rect {
	return func(x, y int) []screenrec.Rect {
		app := axApplication(int32(pid))
		if app == 0 {
			return nil
		}
		defer releaseCF(app)
		axTimeout(app, 0.15)
		var element objc.ID
		if axElementAt(app, float32(display.X+x), float32(display.Y+y), &element) != 0 {
			return nil
		}
		var regions []screenrec.Rect
		for depth := 0; element != 0 && depth < 12; depth++ {
			axTimeout(element, 0.15)
			var pos, size [2]float64
			const pointType, sizeType = 1, 2
			if recordAXPair(element, axPosition, pointType, &pos) && recordAXPair(element, axSize, sizeType, &size) {
				bounds := mygo.Rectangle{
					X: int(math.Round(pos[0])), Y: int(math.Round(pos[1])),
					Width: int(math.Round(size[0])), Height: int(math.Round(size[1])),
				}
				regions = append(regions, recordWindowRect(bounds, display, display))
			}
			var parent objc.ID
			axAttribute(element, axParent, &parent)
			releaseCF(element)
			element = parent
		}
		if element != 0 {
			releaseCF(element)
		}
		return regions
	}
}
