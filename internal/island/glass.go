package island

import (
	"image"
	"image/color"
	"runtime"

	"github.com/egoist/mygo/ui"
)

var grain = frostGrain()

const widgetCardRadius = 0

func islandCornerRadius(height float32) float32 {
	return min(windowRadius, height/2)
}

func glassGradientColors(dark, vibrant bool) (start, end ui.Color) {
	switch {
	case dark:
		start, end = ui.Hex("#0f1014"), ui.Hex("#0b0c0f")
		if vibrant {
			return start.Alpha(0.95), end.Alpha(0.94)
		}
		return start, end
	case runtime.GOOS == "windows" && vibrant:
		return ui.Hex("#f6f5f1").Alpha(0.70), ui.Hex("#efeee9").Alpha(0.65)
	case vibrant:
		return ui.Hex("#f6f5f1").Alpha(0.94), ui.Hex("#efeee9").Alpha(0.92)
	default:
		return ui.Hex("#f6f5f1"), ui.Hex("#efeee9")
	}
}

func glassNotchSurface(c *ui.Context, element ui.Element, vibrant bool, notch float32) {
	start, end := glassGradientColors(c.Theme().Dark, vibrant)
	edge := ink.Alpha(0.11)
	if c.Theme().Dark {
		edge = white.Alpha(0.11)
	}
	element.Draw(func(p *ui.Painter, r ui.Rect) {
		fillPath := notchOutlinePath(r, 0, notch, true)
		p.FillPathGradient(fillPath, ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{
				{Color: start, At: 0},
				{Color: end, At: 1},
			},
		})
		borderPath := notchOutlinePath(r, 0.5, notch, false)
		topBorder := edge
		if notch > notchFlattenPhase {
			u := (notch - notchFlattenPhase) / (1 - notchFlattenPhase)
			topBorder = edge.Alpha(1 - u)
		}
		p.ClipPath(fillPath, func() {
			p.StrokePathGradient(borderPath, 1, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: topBorder, At: 0},
					{Color: edge, At: 0.30},
					{Color: edge, At: 1},
				},
			})
		})
	})
}

func glassSurface(c *ui.Context, element ui.Element, vibrant, movingGlass bool) {
	start, end := glassGradientColors(c.Theme().Dark, vibrant)
	edge := ink.Alpha(0.12)
	if c.Theme().Dark {
		edge = white.Alpha(0.11)
	}
	backdrop := element
	if movingGlass {
		backdrop = c.Root()
	}
	backdrop.Gradient(start, end, 180)
	element.BorderWidth(1)
	if movingGlass {
		return
	}
	element.BorderColor(edge)
}

func fadeColor(c ui.Color, factor float32) ui.Color {
	return c.Alpha(float32(c.A) / 255 * factor)
}

func styleWidgetCard(c *ui.Context, el ui.Element) ui.Element {
	return el.Clip()
}

func paintFrost(p *ui.Painter, r ui.Rect) {
	radius := islandCornerRadius(r.H)
	light := white.Alpha(0.18)
	if p.Theme().Dark {
		light = white.Alpha(0.03)
	}
	p.Clip(r, radius, func() {
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.12, Y: 0.02}, Radius: r.W * 0.9,
			Stops: []ui.GradientStop{
				{Color: light, At: 0},
				{Color: ui.Transparent, At: 1},
			},
		}, radius)
		// A small stationary texture avoids a perfectly flat digital surface.
		for y := r.Y; y < r.Y+r.H; y += 128 {
			for x := r.X; x < r.X+r.W; x += 128 {
				p.Image(grain, ui.Rect{X: x, Y: y, W: 128, H: 128}, ui.Contain)
			}
		}
	})
}

func frostGrain() *ui.Bitmap {
	texture := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	seed := uint32(0x6d2b79f5)
	for y := range 128 {
		for x := range 128 {
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			value := uint8((seed & 1) * 255)
			texture.SetNRGBA(x, y, color.NRGBA{R: value, G: value, B: value, A: uint8(1 + seed%3)})
		}
	}
	return ui.NewBitmap(texture)
}
