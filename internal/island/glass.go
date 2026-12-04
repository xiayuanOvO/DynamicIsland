package island

import (
	"image"
	"image/color"
	"runtime"

	"github.com/egoist/mygo/ui"
)

var grain = frostGrain()

const widgetCardRadius = 18

func islandCornerRadius(height float32) float32 {
	return min(windowRadius, height/2)
}

func glassGradientColors(dark, vibrant bool) (start, end ui.Color) {
	switch {
	case dark:
		start, end = ui.Hex("#14151a"), ui.Hex("#0d0e12")
		if vibrant {
			return start.Alpha(0.92), end.Alpha(0.88)
		}
		return start, end
	case runtime.GOOS == "windows" && vibrant:
		return white.Alpha(0.80), ui.Hex("#f5f4f0").Alpha(0.72)
	case vibrant:
		// The system blurs the desktop. A warm porcelain wash preserves legibility.
		return white.Alpha(0.32), ui.Hex("#f5f4f0").Alpha(0.15)
	case runtime.GOOS == "windows":
		return ui.Hex("#f4f3ef"), ui.Hex("#dfddd6")
	default:
		return ui.Hex("#f8f7f4"), ui.Hex("#eceae4")
	}
}

func glassNotchSurface(c *ui.Context, element ui.Element, vibrant bool, notch float32) {
	start, end := glassGradientColors(c.Theme().Dark, vibrant)
	edge, middle, bottom := white.Alpha(0.82), white.Alpha(0.28), white.Alpha(0.56)
	if c.Theme().Dark {
		edge, middle, bottom = white.Alpha(0.20), white.Alpha(0.07), white.Alpha(0.14)
	}
	dark := c.Theme().Dark
	drawFrost := runtime.GOOS != "windows" || !vibrant
	element.Draw(func(p *ui.Painter, r ui.Rect) {
		fillPath := notchOutlinePath(r, 0, notch, true)
		p.FillPathGradient(fillPath, ui.LinearGradient{
			Angle: 160,
			Stops: []ui.GradientStop{
				{Color: start, At: 0},
				{Color: end, At: 1},
			},
		})
		if drawFrost {
			light := white.Alpha(0.22)
			if dark {
				light = white.Alpha(0.045)
			}
			p.ClipPath(fillPath, func() {
				p.FillRadialGradient(r, ui.RadialGradient{
					Center: ui.Point{X: 0.16, Y: 0.0}, Radius: r.W * 0.92,
					Stops: []ui.GradientStop{
						{Color: light, At: 0},
						{Color: ui.Transparent, At: 1},
					},
				}, 0)
				for y := r.Y; y < r.Y+r.H; y += 128 {
					for x := r.X; x < r.X+r.W; x += 128 {
						p.Image(grain, ui.Rect{X: x, Y: y, W: 128, H: 128}, ui.Contain)
					}
				}
			})
		}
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
					{Color: edge, At: 0.28},
					{Color: middle, At: 0.62},
					{Color: bottom, At: 1},
				},
			})
		})
	})
}

func glassSurface(c *ui.Context, element ui.Element, vibrant, movingGlass bool) {
	start, end := glassGradientColors(c.Theme().Dark, vibrant)
	edge, middle, bottom, shine := white.Alpha(0.84), white.Alpha(0.30), white.Alpha(0.58), white.Alpha(0.56)
	if c.Theme().Dark {
		edge, middle, bottom, shine = white.Alpha(0.20), white.Alpha(0.07), white.Alpha(0.14), white.Alpha(0.12)
	}
	backdrop := element
	if movingGlass {
		// The native mask can move before the next Metal frame arrives.
		// Paint past the current capsule so it can't expose an untinted band.
		backdrop = c.Root()
	}
	backdrop.Gradient(start, end, 160)
	// Keep the same content inset when the native glass draws the rim.
	element.BorderWidth(0.75)
	if runtime.GOOS != "windows" || !vibrant {
		backdrop.Draw(paintFrost)
	}
	if movingGlass {
		// The native glass rim follows the mask. A rim in the last Metal
		// frame can sit a refresh behind it and look like a second outline.
		return
	}
	element.BorderColor(edge).BorderLinearGradient(ui.LinearGradient{
		Angle: 160, Stops: []ui.GradientStop{
			{Color: edge, At: 0},
			{Color: middle, At: 0.46},
			{Color: bottom, At: 1},
		},
	}).InsetShadow(0, 1, 1, 0, shine).
		InsetShadow(0, -1, 2, 0, ink.Alpha(0.045))
}

func fadeColor(c ui.Color, factor float32) ui.Color {
	return c.Alpha(float32(c.A) / 255 * factor)
}

func styleWidgetCard(c *ui.Context, el ui.Element) ui.Element {
	colors := colorsFor(c.Theme().Dark)
	return el.Radius(widgetCardRadius).Clip().
		Gradient(colors.cardTop, colors.cardBottom, 165).
		Border(0.75, colors.cardBorder).
		InsetShadow(0, 1, 0, 0, colors.cardHighlight)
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
