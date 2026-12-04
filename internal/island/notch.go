package island

import (
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
)

const (
	notchEar             = 8
	notchCircleKappa     = 0.5522847498
	notchCompactBottomR  = 14
	notchExpandedBottomR = 22
	notchFlattenPhase    = 0.35
)

func notchBottomRadius(h float32) float32 {
	if h > compactHeight {
		return notchExpandedBottomR
	}
	return notchCompactBottomR
}

// notchMorphMetrics computes the top concave ear width, top convex corner radius,
// and bottom convex corner radius for a morph progress in [0, 1] (0 = floating pill,
// 1 = top-edge concave-ear notch).
func notchMorphMetrics(w, h, notch float32) (ear, topR, botR float32) {
	if w <= 0 || h <= 0 {
		return 0, 0, 0
	}
	t := min(1, max(0, notch))
	pillR := islandCornerRadius(h)
	maxEar := min(float32(notchEar), w/4, h/2)
	targetBotR := min(notchBottomRadius(h), max(0, h-maxEar), max(0, (w-2*maxEar)/2))
	botR = pillR + (targetBotR-pillR)*t

	if t < notchFlattenPhase {
		return 0, pillR * (1 - t/notchFlattenPhase), botR
	}
	u := (t - notchFlattenPhase) / (1 - notchFlattenPhase)
	ear = min(float32(notchEar)*u, w/4, h/2)
	return ear, 0, botR
}

// notchPixelBands converts the same outline used to paint the glass into
// sorted, nonoverlapping device-pixel rectangles for the Windows HWND region.
func notchPixelBands(dst [][4]int32, width, height int32, scale, notch float32) [][4]int32 {
	r := ui.Rect{W: float32(width) / scale, H: float32(height) / scale}
	path := notchOutlinePath(r, 0, notch, true)
	ear, topR, botR := notchMorphMetrics(r.W, r.H, notch)
	topRows := int32(math.Ceil(float64(max(ear, topR) * scale)))
	bottomStart := height - int32(math.Ceil(float64(botR*scale)))
	middle := width / 2
	// Neighboring rows share nearly the same boundary. Start at the last
	// edge pixel and walk to the new edge, using the painted path as before.
	leftAt := func(y, left int32) int32 {
		py := (float32(y) + 0.5) / scale
		inside := func(x int32) bool { return path.Contains((float32(x)+0.5)/scale, py) }
		if inside(left) {
			for left > 0 && inside(left-1) {
				left--
			}
		} else {
			for left < middle {
				left++
				if inside(left) {
					break
				}
			}
		}
		return left
	}

	bands := slices.Grow(dst[:0], int(topRows+height-bottomStart+1))
	appendBand := func(left, top, bottom int32) {
		if n := len(bands); n > 0 && bands[n-1][0] == left {
			bands[n-1][3] = bottom
		} else {
			bands = append(bands, [4]int32{left, top, width - left, bottom})
		}
	}
	left := min(middle, int32(math.Ceil(float64(topR*scale))))
	for y := int32(0); y < topRows; y++ {
		left = leftAt(y, left)
		appendBand(left, y, y+1)
	}
	left = leftAt(height/2, min(middle, int32(math.Ceil(float64(ear*scale)))))
	if topRows < bottomStart {
		appendBand(left, topRows, bottomStart)
	}
	for y := max(topRows, bottomStart); y < height; y++ {
		left = leftAt(y, left)
		appendBand(left, y, y+1)
	}
	return bands
}

// notchOutlinePath builds the morphing top-edge notch silhouette.
// When closed is true, the top edge is closed for filling/clipping;
// when false, the top edge is left open once topR reaches 0 so the rim
// merges seamlessly into the top edge of the screen.
func notchOutlinePath(r ui.Rect, inset, notch float32, closed bool) *ui.Path {
	ear, topR, botR := notchMorphMetrics(r.W, r.H, notch)
	x0, y0 := r.X, r.Y
	x1, y1 := r.X+r.W, r.Y+r.H-inset
	k := float32(notchCircleKappa)

	p := &ui.Path{}
	if ear > 0.05 {
		// Exact parallel offset of the concave quarter-circle centered at (x0, y0+ear)
		// and (x1, y0+ear): offsetting inward by inset increases the concave radius to
		// ear+inset, so the stroke stays uniformly parallel and meets y=0 cleanly.
		earR := ear + inset
		leftX := x0 + earR
		rightX := x1 - earR
		earY := y0 + ear
		topY := y0 - inset
		p.MoveTo(x0, topY)
		// Top-left concave ear curving smoothly from top edge into left side.
		p.CubeTo(
			x0+earR*k, topY,
			leftX, earY-earR*k,
			leftX, earY,
		)
		p.LineTo(leftX, y1-botR)
		// Bottom-left convex corner.
		p.CubeTo(
			leftX, y1-botR*(1-k),
			leftX+botR*(1-k), y1,
			leftX+botR, y1,
		)
		p.LineTo(rightX-botR, y1)
		// Bottom-right convex corner.
		p.CubeTo(
			rightX-botR*(1-k), y1,
			rightX, y1-botR*(1-k),
			rightX, y1-botR,
		)
		p.LineTo(rightX, earY)
		// Top-right concave ear flaring smoothly back out to the top edge.
		p.CubeTo(
			rightX, earY-earR*k,
			x1-earR*k, topY,
			x1, topY,
		)
		if closed {
			p.Close()
		}
		return p
	}

	// Flatten phase: morphing from rounded capsule to flat-top tab before ears flare.
	leftX := x0 + inset
	rightX := x1 - inset
	topY := y0 + inset
	if closed {
		p.MoveTo(leftX+topR, topY)
		p.LineTo(rightX-topR, topY)
		if topR > 0.05 {
			p.CubeTo(rightX-topR*(1-k), topY, rightX, topY+topR*(1-k), rightX, topY+topR)
		}
	} else {
		p.MoveTo(leftX, topY+topR)
	}
	if !closed {
		p.LineTo(leftX, y1-botR)
		p.CubeTo(leftX, y1-botR*(1-k), leftX+botR*(1-k), y1, leftX+botR, y1)
		p.LineTo(rightX-botR, y1)
		p.CubeTo(rightX-botR*(1-k), y1, rightX, y1-botR*(1-k), rightX, y1-botR)
		p.LineTo(rightX, topY+topR)
		if topR > 0.05 {
			p.CubeTo(rightX, topY+topR*(1-k), rightX-topR*(1-k), topY, rightX-topR, topY)
			p.LineTo(leftX+topR, topY)
			p.CubeTo(leftX+topR*(1-k), topY, leftX, topY+topR*(1-k), leftX, topY+topR)
		}
		return p
	}
	p.LineTo(rightX, y1-botR)
	p.CubeTo(rightX, y1-botR*(1-k), rightX-botR*(1-k), y1, rightX-botR, y1)
	p.LineTo(leftX+botR, y1)
	p.CubeTo(leftX+botR*(1-k), y1, leftX, y1-botR*(1-k), leftX, y1-botR)
	p.LineTo(leftX, topY+topR)
	if topR > 0.05 {
		p.CubeTo(leftX, topY+topR*(1-k), leftX+topR*(1-k), topY, leftX+topR, topY)
	}
	p.Close()
	return p
}
