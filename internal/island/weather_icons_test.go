package island

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWeatherSVGsSupportedAndColorful(t *testing.T) {
	icons := []struct {
		name string
		svg  *ui.SVG
		want func(c color.RGBA) bool
		desc string
	}{
		{"sun", weatherSunIcon, isWarmYellow, "warm yellow sun"},
		{"partly-cloudy", weatherPartlyCloudyIcon, isWarmYellow, "warm yellow sun behind cloud"},
		{"cloud", weatherCloudIcon, isCloudShade, "shaded cloud"},
		{"rain", weatherRainIcon, isSkyBlue, "blue raindrop"},
		{"snow", weatherSnowIcon, isCyanBlue, "cyan-blue snow"},
		{"thunder", weatherThunderIcon, isWarmYellow, "yellow lightning bolt"},
		{"fog", weatherFogIcon, isCloudShade, "shaded fog cloud"},
		{"unknown", weatherUnknownIcon, isWarmRed, "red thermometer bulb"},
		{"sunrise", sunriseIcon, isWarmYellow, "warm yellow sunrise"},
		{"sunset", sunsetIcon, isWarmYellow, "warm yellow sunset"},
	}

	for _, tc := range icons {
		t.Run(tc.name, func(t *testing.T) {
			if missing := tc.svg.Unsupported(); len(missing) != 0 {
				t.Fatalf("%s SVG has unsupported features: %v", tc.name, missing)
			}
			dark := weatherCardIcon(tc.svg)
			if dark == tc.svg {
				t.Fatalf("%s missing cached dark variant", tc.name)
			}
			for _, variant := range []struct {
				label string
				s     *ui.SVG
			}{{"light", tc.svg}, {"dark", dark}} {
				img := variant.s.Image(48, 48, nil)
				if !imageHasPixel(img, tc.want) {
					t.Errorf("%s (%s) rendered without expected %s pixels", tc.name, variant.label, tc.desc)
				}
			}
		})
	}

	// Verify partly-cloudy also has bright white/silver cloud pixels on dark surface.
	if !imageHasPixel(weatherCardIcon(weatherPartlyCloudyIcon).Image(48, 48, nil), isBrightCloud) {
		t.Error("partly-cloudy (dark) rendered without bright cloud pixels")
	}

	// Verify the idle capsule actually renders the colorful icon instead of monochrome tinting.
	a := island{}
	a.idle.weather = idleWeather{condition: "多云", temperature: 24, icon: weatherPartlyCloudyIcon}
	a.shownFrame = a.targetFrame()
	width := int(a.shownFrame.width)
	view := ui.NewTester(func(c *ui.Context) { a.header(c, 0) }, width, idleCapsuleHeight)
	view.SetDark(true)
	view.Frame()
	iconRect, ok := view.Find("多云")
	if !ok {
		t.Fatal("missing weather icon in dark idle capsule")
	}
	if !regionHasPixel(view.Image(), iconRect, isWarmYellow) {
		t.Errorf("idle capsule weather icon in %+v should render colorful sun pixels", iconRect)
	}
	if !regionHasPixel(view.Image(), iconRect, isBrightCloud) {
		t.Errorf("idle capsule weather icon in %+v should render bright cloud pixels", iconRect)
	}
}

func isWarmYellow(c color.RGBA) bool {
	return c.A > 180 && c.R > 210 && c.G > 140 && c.B < 120
}

func isSkyBlue(c color.RGBA) bool {
	return c.A > 180 && c.B > 180 && c.R < 130
}

func isCyanBlue(c color.RGBA) bool {
	return c.A > 180 && c.B > 190 && c.G > 160 && c.R < 190
}

func isWarmRed(c color.RGBA) bool {
	return c.A > 180 && c.R > 200 && c.G < 110 && c.B < 110
}

func isBrightCloud(c color.RGBA) bool {
	return c.A > 180 && c.R > 215 && c.G > 220 && c.B > 225
}

func isCloudShade(c color.RGBA) bool {
	return c.A > 180 && c.R > 160 && c.G > 170 && c.B > 185 && int(c.B)-int(c.R) >= 5
}

func imageHasPixel(img *image.RGBA, match func(color.RGBA) bool) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if match(img.RGBAAt(x, y)) {
				return true
			}
		}
	}
	return false
}

func regionHasPixel(img *image.RGBA, r ui.Rect, match func(color.RGBA) bool) bool {
	b := img.Bounds()
	x0, y0 := max(b.Min.X, int(r.X)), max(b.Min.Y, int(r.Y))
	x1, y1 := min(b.Max.X, int(r.X+r.W+1)), min(b.Max.Y, int(r.Y+r.H+1))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if match(img.RGBAAt(x, y)) {
				return true
			}
		}
	}
	return false
}
