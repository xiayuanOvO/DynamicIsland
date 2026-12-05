//go:build darwin

package island

import (
	"log"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

func startWindowDisplayLink(a *island) func() {
	window := objc.ID(a.win.NativeHandle())
	create := objc.RegisterName("displayLinkWithTarget:selector:")
	if !objc.Send[bool](window, objc.RegisterName("respondsToSelector:"), create) {
		return nil
	}
	tick := objc.RegisterName("islandDisplayTick:")
	pause := objc.RegisterName("setPaused:")
	targetClass, err := objc.RegisterClass("DynamicIslandAnimationTarget", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: tick, Fn: func(_ objc.ID, _ objc.SEL, link objc.ID) {
			a.windowFramePending = a.advanceWindowFrame(time.Now())
			if !a.windowFramePending {
				objc.Send[objc.ID](link, pause, true)
			}
		}},
	})
	if err != nil {
		log.Printf("window display link: %v", err)
		return nil
	}
	target := objc.Send[objc.ID](objc.ID(targetClass), objc.RegisterName("new"))
	link := objc.Send[objc.ID](window, create, target, tick)
	objc.Send[objc.ID](target, objc.RegisterName("release"))
	if link == 0 {
		return nil
	}
	objc.Send[objc.ID](link, objc.RegisterName("retain"))
	objc.Send[objc.ID](link, pause, true)
	runLoop := objc.Send[objc.ID](objc.ID(objc.GetClass("NSRunLoop")), objc.RegisterName("mainRunLoop"))
	commonModes := objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), objc.RegisterName("stringWithUTF8String:"), "kCFRunLoopCommonModes")
	objc.Send[objc.ID](link, objc.RegisterName("addToRunLoop:forMode:"), runLoop, commonModes)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		objc.Send[objc.ID](link, objc.RegisterName("invalidate"))
		objc.Send[objc.ID](link, objc.RegisterName("release"))
	})
	return func() { objc.Send[objc.ID](link, pause, false) }
}

type cocoaWindowRect struct {
	x, y, width, height float64
}

var (
	cocoaFrame           = objc.RegisterName("frame")
	cocoaScreens         = objc.RegisterName("screens")
	cocoaFirstObject     = objc.RegisterName("firstObject")
	cocoaSetFrameDisplay = objc.RegisterName("setFrame:display:")
)

func makeIslandWindowBorderless(win *mygo.Window) {
	window := objc.ID(win.NativeHandle())
	// MyGo hides the title bar for Frameless, but AppKit still clips the
	// titled window's frame outside the content layer and its notch mask.
	// Remove the title bar styles before showing the panel so AppKit uses
	// a square frame. The layer and material still round the floating pill.
	const titled = 1 << 0               // NSWindowStyleMaskTitled
	const fullSizeContentView = 1 << 15 // NSWindowStyleMaskFullSizeContentView
	style := objc.Send[uint](window, objc.RegisterName("styleMask"))
	if borderless := style &^ (titled | fullSizeContentView); borderless != style {
		objc.Send[objc.ID](window, objc.RegisterName("setStyleMask:"), borderless)
	}
}

func excludeWindowFromCapture(win *mygo.Window) {
	window := objc.ID(win.NativeHandle())
	const nsWindowSharingNone uint = 0
	objc.Send[objc.ID](window, objc.RegisterName("setSharingType:"), nsWindowSharingNone)
}

func allowWindowOverMenuBar(win *mygo.Window, bounds mygo.Rectangle) {
	if win == nil {
		return
	}
	window := objc.ID(win.NativeHandle())
	if window == 0 {
		return
	}
	// Raise above the menu bar (NSMainMenuWindowLevel = 24) so AppKit does
	// not push the window below the menu bar when applying its frame.
	const nsStatusWindowLevel = 25
	objc.Send[objc.ID](window, objc.RegisterName("setLevel:"), nsStatusWindowLevel)
	win.SetBounds(bounds)
}

func raiseWindowAbove(win, below *mygo.Window) {
	if win == nil || below == nil {
		return
	}
	topWin := objc.ID(win.NativeHandle())
	belowWin := objc.ID(below.NativeHandle())
	if topWin == 0 || belowWin == 0 {
		return
	}
	level := objc.Send[int](belowWin, objc.RegisterName("level"))
	objc.Send[objc.ID](topWin, objc.RegisterName("setLevel:"), level+1)
	objc.Send[objc.ID](topWin, objc.RegisterName("orderFrontRegardless"))
}

func setIslandWindowBounds(win *mygo.Window, bounds mygo.Rectangle, animated bool) {
	window := objc.ID(win.NativeHandle())
	content := objc.Send[objc.ID](window, cocoaContentView)
	views := objc.Send[objc.ID](content, cocoaSubviews)
	for i := range objc.Send[uint](views, cocoaCount) {
		view := objc.Send[objc.ID](views, cocoaObjectAt, i)
		if anchorMetalContents(objc.Send[objc.ID](view, cocoaLayer)) {
			break
		}
	}
	if !animated {
		win.SetBounds(bounds)
		return
	}
	// Keep AppKit from forcing a synchronous display at the new size.
	// MyGo's view resize event and display link schedule the paint.
	screens := objc.Send[objc.ID](objc.ID(objc.GetClass("NSScreen")), cocoaScreens)
	mainScreen := objc.Send[objc.ID](screens, cocoaFirstObject)
	screen := objc.Send[cocoaWindowRect](mainScreen, cocoaFrame)
	frame := cocoaWindowRect{
		x: float64(bounds.X), y: screen.height - float64(bounds.Y+bounds.Height),
		width: float64(bounds.Width), height: float64(bounds.Height),
	}
	objc.Send[objc.ID](window, cocoaSetFrameDisplay, frame, false)
}

var (
	cocoaContentView     = objc.RegisterName("contentView")
	cocoaSubviews        = objc.RegisterName("subviews")
	cocoaCount           = objc.RegisterName("count")
	cocoaObjectAt        = objc.RegisterName("objectAtIndex:")
	cocoaIsKindOf        = objc.RegisterName("isKindOfClass:")
	cocoaBounds          = objc.RegisterName("bounds")
	cocoaSetFrame        = objc.RegisterName("setFrame:")
	cocoaMask            = objc.RegisterName("autoresizingMask")
	cocoaSetMask         = objc.RegisterName("setAutoresizingMask:")
	cocoaLayer           = objc.RegisterName("layer")
	cocoaSublayers       = objc.RegisterName("sublayers")
	cocoaContentsFlipped = objc.RegisterName("contentsAreFlipped")
	cocoaSetGravity      = objc.RegisterName("setContentsGravity:")
	cocoaLayerMask       = objc.RegisterName("mask")
	cocoaSetLayerMask    = objc.RegisterName("setMask:")
	cocoaGeometryFlipped = objc.RegisterName("isGeometryFlipped")
	cocoaBlackColor      = objc.RegisterName("blackColor")
	cocoaCGColor         = objc.RegisterName("CGColor")
	cocoaSetColor        = objc.RegisterName("setBackgroundColor:")
	cocoaSetFillColor    = objc.RegisterName("setFillColor:")
	cocoaSetPath         = objc.RegisterName("setPath:")
	cocoaSetCorner       = objc.RegisterName("setCornerRadius:")
	cocoaBegin           = objc.RegisterName("begin")
	cocoaDisableActions  = objc.RegisterName("setDisableActions:")
	cocoaCommit          = objc.RegisterName("commit")
	cocoaRetain          = objc.RegisterName("retain")
	cocoaRelease         = objc.RegisterName("release")
)

func anchorMetalContents(parent objc.ID) bool {
	layers := objc.Send[objc.ID](parent, cocoaSublayers)
	metal := objc.GetClass("CAMetalLayer")
	for i := range objc.Send[uint](layers, cocoaCount) {
		layer := objc.Send[objc.ID](layers, cocoaObjectAt, i)
		if metal == 0 || !objc.Send[bool](layer, cocoaIsKindOf, metal) {
			continue
		}
		// Keep the last drawable at its original scale and aligned to the
		// island's top center until MyGo presents one at the new size.
		gravity := "top"
		if objc.Send[bool](layer, cocoaContentsFlipped) {
			gravity = "bottom"
		}
		value := objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), objc.RegisterName("stringWithUTF8String:"), gravity)
		objc.Send[objc.ID](layer, cocoaSetGravity, value)
		return true
	}
	return false
}

func islandWindowMaterial(content objc.ID) (view, radiusTarget objc.ID) {
	views := objc.Send[objc.ID](content, cocoaSubviews)
	glass, visualEffect := objc.GetClass("NSGlassEffectView"), objc.GetClass("NSVisualEffectView")
	for i := range objc.Send[uint](views, cocoaCount) {
		effect := objc.Send[objc.ID](views, cocoaObjectAt, i)
		if glass != 0 && objc.Send[bool](effect, cocoaIsKindOf, glass) {
			return effect, effect
		}
		if objc.Send[bool](effect, cocoaIsKindOf, visualEffect) {
			return effect, objc.Send[objc.ID](effect, cocoaLayer)
		}
	}
	return 0, 0
}

var (
	cgPathOnce     sync.Once
	cgPathCreate   func() uintptr
	cgPathMoveTo   func(path, transform uintptr, x, y float64)
	cgPathLineTo   func(path, transform uintptr, x, y float64)
	cgPathCurveTo  func(path, transform uintptr, cp1x, cp1y, cp2x, cp2y, x, y float64)
	cgPathClose    func(path uintptr)
	cgPathRelease  func(path uintptr)
	cgPathLoadedOK bool
)

func loadCoreGraphicsPath() bool {
	cgPathOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
		if err != nil {
			log.Printf("load CoreGraphics: %v", err)
			return
		}
		purego.RegisterLibFunc(&cgPathCreate, cg, "CGPathCreateMutable")
		purego.RegisterLibFunc(&cgPathMoveTo, cg, "CGPathMoveToPoint")
		purego.RegisterLibFunc(&cgPathLineTo, cg, "CGPathAddLineToPoint")
		purego.RegisterLibFunc(&cgPathCurveTo, cg, "CGPathAddCurveToPoint")
		purego.RegisterLibFunc(&cgPathClose, cg, "CGPathCloseSubpath")
		purego.RegisterLibFunc(&cgPathRelease, cg, "CGPathRelease")
		cgPathLoadedOK = true
	})
	return cgPathLoadedOK
}

func notchCGPath(r mygo.Rectangle, containerHeight int, flipped bool, notch float32) uintptr {
	if !loadCoreGraphicsPath() || r.Width <= 0 || r.Height <= 0 {
		return 0
	}
	earF, topRF, botRF := notchMorphMetrics(float32(r.Width), float32(r.Height), notch)
	ear, topR, botR := float64(earF), float64(topRF), float64(botRF)
	x0, y0 := float64(r.X), float64(r.Y)
	x1, y1 := float64(r.X+r.Width), float64(r.Y+r.Height)
	k := float64(notchCircleKappa)
	my := func(py float64) float64 {
		if flipped {
			return py
		}
		return float64(containerHeight) - py
	}

	path := cgPathCreate()
	if ear > 0.05 {
		leftX, rightX := x0+ear, x1-ear
		earY := y0 + ear
		cgPathMoveTo(path, 0, x0, my(y0))
		cgPathCurveTo(path, 0, x0+ear*k, my(y0), leftX, my(earY-ear*k), leftX, my(earY))
		cgPathLineTo(path, 0, leftX, my(y1-botR))
		cgPathCurveTo(path, 0, leftX, my(y1-botR*(1-k)), leftX+botR*(1-k), my(y1), leftX+botR, my(y1))
		cgPathLineTo(path, 0, rightX-botR, my(y1))
		cgPathCurveTo(path, 0, rightX-botR*(1-k), my(y1), rightX, my(y1-botR*(1-k)), rightX, my(y1-botR))
		cgPathLineTo(path, 0, rightX, my(earY))
		cgPathCurveTo(path, 0, rightX, my(earY-ear*k), x1-ear*k, my(y0), x1, my(y0))
		cgPathClose(path)
		return path
	}

	cgPathMoveTo(path, 0, x0+topR, my(y0))
	cgPathLineTo(path, 0, x1-topR, my(y0))
	if topR > 0.05 {
		cgPathCurveTo(path, 0, x1-topR*(1-k), my(y0), x1, my(y0+topR*(1-k)), x1, my(y0+topR))
	}
	cgPathLineTo(path, 0, x1, my(y1-botR))
	cgPathCurveTo(path, 0, x1, my(y1-botR*(1-k)), x1-botR*(1-k), my(y1), x1-botR, my(y1))
	cgPathLineTo(path, 0, x0+botR, my(y1))
	cgPathCurveTo(path, 0, x0+botR*(1-k), my(y1), x0, my(y1-botR*(1-k)), x0, my(y1-botR))
	cgPathLineTo(path, 0, x0, my(y0+topR))
	if topR > 0.05 {
		cgPathCurveTo(path, 0, x0, my(y0+topR*(1-k)), x0+topR*(1-k), my(y0), x0+topR, my(y0))
	}
	cgPathClose(path)
	return path
}

func setIslandWindowShape(win *mygo.Window, width, height int, notch float32) {
	if win == nil {
		return
	}
	content := objc.Send[objc.ID](objc.ID(win.NativeHandle()), cocoaContentView)
	layer := objc.Send[objc.ID](content, cocoaLayer)
	effect, material := islandWindowMaterial(content)
	transaction := objc.ID(objc.GetClass("CATransaction"))
	objc.Send[objc.ID](transaction, cocoaBegin)
	objc.Send[objc.ID](transaction, cocoaDisableActions, true)
	defer objc.Send[objc.ID](transaction, cocoaCommit)
	if notch <= 0.001 {
		radius := float64(islandCornerRadius(float32(height)))
		if effect != 0 {
			const nsViewWidthHeightSizable = uint(18) // NSViewWidthSizable | NSViewHeightSizable
			objc.Send[objc.ID](effect, cocoaSetMask, nsViewWidthHeightSizable)
			objc.Send[objc.ID](effect, cocoaSetFrame, objc.Send[cocoaWindowRect](content, cocoaBounds))
		}
		objc.Send[objc.ID](layer, cocoaSetLayerMask, objc.ID(0))
		objc.Send[objc.ID](layer, cocoaSetCorner, radius)
		objc.Send[objc.ID](material, cocoaSetCorner, radius)
		return
	}
	// Expand the native glass view beyond the window bounds (and disable its
	// autoresizing mask so AppKit doesn't snap it back on layout) so its
	// built-in corner refraction never clips the concave notch ear tips.
	const glassBleed = 24.0
	if effect != 0 {
		objc.Send[objc.ID](effect, cocoaSetMask, uint(0))
		objc.Send[objc.ID](effect, cocoaSetFrame, cocoaWindowRect{
			x: -glassBleed, y: -glassBleed,
			width: float64(width) + 2*glassBleed, height: float64(height) + 2*glassBleed,
		})
	}
	objc.Send[objc.ID](layer, cocoaSetCorner, float64(0))
	objc.Send[objc.ID](material, cocoaSetCorner, float64(0))
	shapeClass := objc.GetClass("CAShapeLayer")
	shape := objc.Send[objc.ID](layer, cocoaLayerMask)
	if shape == 0 || !objc.Send[bool](shape, cocoaIsKindOf, shapeClass) {
		shape = objc.Send[objc.ID](objc.ID(shapeClass), cocoaLayer)
		black := objc.Send[objc.ID](objc.ID(objc.GetClass("NSColor")), cocoaBlackColor)
		objc.Send[objc.ID](shape, cocoaSetFillColor, objc.Send[objc.ID](black, cocoaCGColor))
		objc.Send[objc.ID](layer, cocoaSetLayerMask, shape)
	}
	flipped := objc.Send[bool](layer, cocoaGeometryFlipped)
	if cgPath := notchCGPath(mygo.Rectangle{Width: width, Height: height}, height, flipped, notch); cgPath != 0 {
		objc.Send[objc.ID](shape, cocoaSetPath, cgPath)
		cgPathRelease(cgPath)
	}
}

func startTransitionCanvas(win *mygo.Window, topNotch bool) transitionCanvas {
	content := objc.Send[objc.ID](objc.ID(win.NativeHandle()), cocoaContentView)
	layer := objc.Send[objc.ID](content, cocoaLayer)
	effect, material := islandWindowMaterial(content)
	if layer == 0 || effect == 0 {
		return transitionCanvas{}
	}
	mask := objc.Send[uint](effect, cocoaMask)
	// Mask both the glass and the last submitted Metal frame. They can
	// reach the compositor on different refreshes during a transition.
	originalMask := objc.Send[objc.ID](layer, cocoaLayerMask)
	objc.Send[objc.ID](originalMask, cocoaRetain)
	var clip objc.ID
	black := objc.Send[objc.ID](objc.ID(objc.GetClass("NSColor")), cocoaBlackColor)
	if topNotch {
		clip = objc.Send[objc.ID](objc.ID(objc.GetClass("CAShapeLayer")), cocoaLayer)
		objc.Send[objc.ID](clip, cocoaRetain)
		objc.Send[objc.ID](clip, cocoaSetFillColor, objc.Send[objc.ID](black, cocoaCGColor))
	} else {
		clip = objc.Send[objc.ID](objc.ID(objc.GetClass("CALayer")), cocoaLayer)
		objc.Send[objc.ID](clip, cocoaRetain)
		objc.Send[objc.ID](clip, cocoaSetColor, objc.Send[objc.ID](black, cocoaCGColor))
	}
	transaction := objc.ID(objc.GetClass("CATransaction"))
	flipped := objc.Send[bool](layer, cocoaGeometryFlipped)
	objc.Send[objc.ID](effect, cocoaSetMask, 0)
	return transitionCanvas{
		bounds: win.Bounds(),
		reshape: func(r mygo.Rectangle, height int) {
			rect := cocoaWindowRect{
				x: float64(r.X), y: float64(height - r.Y - r.Height),
				width: float64(r.Width), height: float64(r.Height),
			}
			objc.Send[objc.ID](transaction, cocoaBegin)
			objc.Send[objc.ID](transaction, cocoaDisableActions, true)
			if topNotch {
				const glassBleed = 24.0
				objc.Send[objc.ID](layer, cocoaSetCorner, float64(0))
				objc.Send[objc.ID](material, cocoaSetCorner, float64(0))
				objc.Send[objc.ID](effect, cocoaSetFrame, cocoaWindowRect{
					x: rect.x - glassBleed, y: rect.y - glassBleed,
					width: rect.width + 2*glassBleed, height: rect.height + 2*glassBleed,
				})
				if cgPath := notchCGPath(r, height, flipped, 1); cgPath != 0 {
					objc.Send[objc.ID](clip, cocoaSetPath, cgPath)
					cgPathRelease(cgPath)
				}
				objc.Send[objc.ID](layer, cocoaSetLayerMask, clip)
			} else {
				radius := float64(islandCornerRadius(float32(r.Height)))
				objc.Send[objc.ID](layer, cocoaSetCorner, radius)
				objc.Send[objc.ID](material, cocoaSetCorner, radius)
				objc.Send[objc.ID](clip, cocoaSetCorner, radius)
				objc.Send[objc.ID](effect, cocoaSetFrame, rect)
				if flipped {
					rect.y = float64(r.Y)
				}
				objc.Send[objc.ID](clip, cocoaSetFrame, rect)
				objc.Send[objc.ID](layer, cocoaSetLayerMask, clip)
			}
			objc.Send[objc.ID](transaction, cocoaCommit)
		},
		restore: func() {
			objc.Send[objc.ID](transaction, cocoaBegin)
			objc.Send[objc.ID](transaction, cocoaDisableActions, true)
			objc.Send[objc.ID](effect, cocoaSetFrame, objc.Send[cocoaWindowRect](content, cocoaBounds))
			objc.Send[objc.ID](effect, cocoaSetMask, mask)
			objc.Send[objc.ID](layer, cocoaSetLayerMask, originalMask)
			objc.Send[objc.ID](originalMask, cocoaRelease)
			objc.Send[objc.ID](clip, cocoaRelease)
			objc.Send[objc.ID](transaction, cocoaCommit)
		},
	}
}
