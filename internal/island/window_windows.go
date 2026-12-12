package island

import (
	"encoding/binary"
	"slices"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

const (
	gwlStyle     = ^uintptr(15) // GWL_STYLE (-16)
	wsCaption    = 0x00c00000
	wsThickFrame = 0x00040000
	wsMaximize   = 0x01000000
)

var (
	user32                = syscall.NewLazyDLL("user32.dll")
	gdi32                 = syscall.NewLazyDLL("gdi32.dll")
	getWindowLong         = user32.NewProc("GetWindowLongW")
	setWindowLong         = user32.NewProc("SetWindowLongW")
	setWindowPos          = user32.NewProc("SetWindowPos")
	getForegroundWindow   = user32.NewProc("GetForegroundWindow")
	getShellWindow        = user32.NewProc("GetShellWindow")
	monitorFromWindow     = user32.NewProc("MonitorFromWindow")
	getMonitorInfo        = user32.NewProc("GetMonitorInfoW")
	dwmapi                = syscall.NewLazyDLL("dwmapi.dll")
	dwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
	dwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	getWindowRect         = user32.NewProc("GetWindowRect")
	getCursorPos          = user32.NewProc("GetCursorPos")
	getAsyncKeyState      = user32.NewProc("GetAsyncKeyState")
	getSystemMetrics      = user32.NewProc("GetSystemMetrics")
	getDPIForWindow       = user32.NewProc("GetDpiForWindow")
	offsetRgn             = gdi32.NewProc("OffsetRgn")
	setWindowRgn          = user32.NewProc("SetWindowRgn")
	createRoundRectRgn    = gdi32.NewProc("CreateRoundRectRgn")
	extCreateRegion       = gdi32.NewProc("ExtCreateRegion")
	deleteObject          = gdi32.NewProc("DeleteObject")
)

var setWindowDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity")

func excludeWindowFromCapture(win *mygo.Window) {
	const excludeFromCapture = 0x11 // WDA_EXCLUDEFROMCAPTURE
	setWindowDisplayAffinity.Call(win.NativeHandle(), excludeFromCapture)
}

func configureFloatingWindow(win *mygo.Window) {
	hwnd := win.NativeHandle()
	// MyGo's frameless panels keep WS_CAPTION. Give these desktop overlays
	// a popup frame while preserving their ownership and input styles.
	const (
		wsPopup         = 0x80000000
		swpFrameChanged = 0x0020
		swpNoSize       = 0x0001
		swpNoMove       = 0x0002
		swpNoZOrder     = 0x0004
		swpNoActivate   = 0x0010
	)
	style, _, _ := getWindowLong.Call(hwnd, gwlStyle)
	if style != 0 {
		setWindowLong.Call(hwnd, gwlStyle, style&^wsCaption|wsPopup)
		setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpFrameChanged|swpNoSize|swpNoMove|swpNoZOrder|swpNoActivate)
	}

	// Clear the extended frame and backdrop for transparent overlays.
	win.SetVibrancy(mygo.VibrancyNone)
	const dwmwaNCRenderingPolicy, dwmwaWindowCornerPreference, dwmwaBorderColor = 2, 33, 34
	disabled := int32(1) // DWMNCRP_DISABLED
	dwmSetWindowAttribute.Call(hwnd, dwmwaNCRenderingPolicy, uintptr(unsafe.Pointer(&disabled)), unsafe.Sizeof(disabled))
	// MyGo requests DWMWCP_ROUND for every panel, even a shadowless text
	// overlay. Opt out of the system's rounded outline and drop shadow.
	noCorners := int32(1) // DWMWCP_DONOTROUND
	dwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&noCorners)), unsafe.Sizeof(noCorners))
	none := uint32(0xfffffffe) // DWMWA_COLOR_NONE
	dwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&none)), unsafe.Sizeof(none))
}

func primaryMouseDown() bool {
	const leftButton, rightButton, swapButton = 0x01, 0x02, 23
	button := uintptr(leftButton)
	if swapped, _, _ := getSystemMetrics.Call(swapButton); swapped != 0 {
		button = rightButton
	}
	state, _, _ := getAsyncKeyState.Call(button)
	return state&0x8000 != 0
}

// Resizing moves the window under a stationary pointer without reliably
// refreshing the UI's cached hover coordinates.
func pointerOverWindow(win *mygo.Window, fallback bool) bool {
	var point struct{ x, y int32 }
	var rect struct{ left, top, right, bottom int32 }
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&point))); ok == 0 {
		return fallback
	}
	if ok, _, _ := getWindowRect.Call(win.NativeHandle(), uintptr(unsafe.Pointer(&rect))); ok == 0 {
		return fallback
	}
	return point.x >= rect.left && point.x < rect.right && point.y >= rect.top && point.y < rect.bottom
}

func configureWindowGlass(win *mygo.Window, radius int, notchProgress func() float32) (bool, func(mygo.Rectangle)) {
	resizeBackdrop := startWindowBackdrop(win)
	wakeTaskbarCheck := watchTaskbarOverlap(win)
	type windowShape struct {
		x, y, width, height, diameter int32
		dpi                           uintptr
		notch                         float32
	}
	var lastWindowShape windowShape
	var lastBands, bands [][4]int32
	var regionData []byte
	var content mygo.Rectangle
	update := func() {
		hwnd := win.NativeHandle()
		if hwnd == 0 {
			return
		}
		var rect struct{ left, top, right, bottom int32 }
		if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 {
			return
		}
		dpi, _, _ := getDPIForWindow.Call(hwnd)
		if dpi == 0 {
			dpi = 96
		}
		width, height := rect.right-rect.left, rect.bottom-rect.top
		var x, y int32
		if content.Width > 0 {
			pixel := func(v int) int32 { return int32((v*int(dpi) + 48) / 96) }
			x, y = pixel(content.X), pixel(content.Y)
			width, height = pixel(content.Width), pixel(content.Height)
		}
		if width <= 0 || height <= 0 {
			return
		}
		notch := notchProgress()
		var diameter int32
		if notch <= 0.001 {
			notch = 0
			diameter = min(int32(uintptr(radius*2)*dpi/96), width, height)
		}
		shape := windowShape{x: x, y: y, width: width, height: height, diameter: diameter, dpi: dpi, notch: notch}
		if shape == lastWindowShape {
			return
		}
		var region uintptr
		if notch > 0 {
			bands = notchPixelBands(bands, width, height, float32(dpi)/96, notch)
			// Fractional progress can leave the device-pixel region unchanged.
			if x == lastWindowShape.x && y == lastWindowShape.y && slices.Equal(lastBands, bands) {
				lastWindowShape = shape
				return
			}
			left := width / 2
			for _, band := range bands {
				left = min(left, band[0])
			}
			const headerSize, rectSize, rectangles = 32, 16, 1 // RGNDATAHEADER, RECT, RDH_RECTANGLES
			regionData = slices.Grow(regionData[:0], headerSize+rectSize*len(bands))
			for _, value := range [...]uint32{headerSize, rectangles, uint32(len(bands)), uint32(rectSize * len(bands)), uint32(left), 0, uint32(width - left), uint32(height)} {
				regionData = binary.LittleEndian.AppendUint32(regionData, value)
			}
			for _, band := range bands {
				for _, value := range band {
					regionData = binary.LittleEndian.AppendUint32(regionData, uint32(value))
				}
			}
			region, _, _ = extCreateRegion.Call(0, uintptr(len(regionData)), uintptr(unsafe.Pointer(&regionData[0])))
		} else {
			// Leave two device pixels for the composition visual's antialiasing.
			const outset = 2
			region, _, _ = createRoundRectRgn.Call(^uintptr(outset-1), ^uintptr(outset-1),
				uintptr(width+1+outset), uintptr(height+1+outset), uintptr(diameter+2*outset), uintptr(diameter+2*outset))
		}
		if region == 0 {
			return
		}
		if x != 0 || y != 0 {
			offsetRgn.Call(region, uintptr(x), uintptr(y))
		}
		// SetWindowRgn sends window-position messages, so cache first to
		// avoid applying the same region again from a nested resize event.
		previous := lastWindowShape
		lastWindowShape = shape
		lastBands = lastBands[:0]
		if notch > 0 {
			lastBands = append(lastBands, bands...)
		}
		// On success Windows owns the region; on failure we must release it.
		if ok, _, _ := setWindowRgn.Call(hwnd, region, 1); ok == 0 {
			deleteObject.Call(region)
			lastWindowShape = windowShape{}
			lastBands = lastBands[:0]
			return
		}
		wakeTaskbarCheck()
		if resizeBackdrop != nil && (x != previous.x || y != previous.y || width != previous.width || height != previous.height || diameter != previous.diameter) {
			// In the notch morph, the HWND region clips both the UI and its
			// child blur visual. A second rounded clip would cut off the ears.
			resizeBackdrop(x, y, float32(width), float32(height), float32(diameter)/2)
		}
	}
	win.OnResize(func() { mygo.RunOnMain(update) })
	update()
	// An empty region restores clipping to the native window bounds.
	return resizeBackdrop != nil, func(r mygo.Rectangle) {
		content = r
		update()
	}
}

func foregroundFullscreen() bool {
	hwnd, _, _ := getForegroundWindow.Call()
	shell, _, _ := getShellWindow.Call()
	if hwnd == 0 || hwnd == shell {
		return false
	}
	style, _, _ := getWindowLong.Call(hwnd, gwlStyle)
	monitor, _, _ := monitorFromWindow.Call(hwnd, 0)
	if monitor == 0 {
		return false
	}
	display := monitorBounds(monitor)
	return display.Width > 0 && windowCoversWindowsDisplay(windowFrameBounds(hwnd), display, style)
}

func monitorBounds(monitor uintptr) mygo.Rectangle {
	var info struct {
		size          uint32
		monitor, work windows.Rect
		flags         uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return mygo.Rectangle{}
	}
	r := info.monitor
	return mygo.Rectangle{X: int(r.Left), Y: int(r.Top), Width: int(r.Right - r.Left), Height: int(r.Bottom - r.Top)}
}

func windowFrameBounds(hwnd uintptr) mygo.Rectangle {
	var r windows.Rect
	const extendedFrameBounds = 9
	status, _, _ := dwmGetWindowAttribute.Call(hwnd, extendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r))
	if int32(status) < 0 {
		if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
			return mygo.Rectangle{}
		}
	}
	return mygo.Rectangle{X: int(r.Left), Y: int(r.Top), Width: int(r.Right - r.Left), Height: int(r.Bottom - r.Top)}
}

func windowCoversWindowsDisplay(window, display mygo.Rectangle, style uintptr) bool {
	// Borderless fullscreen can retain WS_MAXIMIZE when entered from maximized.
	// A maximized window with a frame can fill the display when the taskbar auto-hides.
	framedMaximized := style&wsMaximize != 0 && style&(wsCaption|wsThickFrame) != 0
	return !framedMaximized && windowCoversDisplay(window, display)
}
