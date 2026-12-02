package island

import (
	"bytes"
	"image"
	"image/color"
	"image/png"

	"github.com/egoist/mygo/ui"
)

func svg(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

var (
	backIcon     = svg(`<path d="m11 6-6 6 6 6m-6-6h14"/>`)
	plusIcon     = svg(`<path d="M12 5v14M5 12h14"/>`)
	minusIcon    = svg(`<path d="M6 12h12" stroke-width="2.2"/>`)
	todoIcon     = svg(`<rect x="3" y="3" width="18" height="18" rx="5"/><path d="m7 12 3 3 7-7"/>`)
	imageIcon    = svg(`<rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="8" cy="8" r="1.5"/><path d="m3 17 5-5 4 4 4-6 5 7"/>`)
	mediaIcon    = svg(`<rect x="3" y="3" width="18" height="18" rx="4"/><path d="m10 8 6 4-6 4V8Z"/>`)
	copyIcon     = svg(`<rect x="8" y="8" width="12" height="13" rx="2"/><path d="M16 8V3H3v13h5"/>`)
	trashIcon    = svg(`<path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7"/>`)
	settingsIcon = svg(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.01a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51h.01a1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.01a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>`)
)

var clipboardIcon = svg(`<rect x="8" y="3" width="8" height="4" rx="1.4"/><path d="M8 5H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2M8 12h8m-8 4h6"/>`)

const weatherSVGDefs = `<style>` +
	`.sun{fill:#ffbe1a}` +
	`.ray{fill:none;stroke:#ffbe1a;stroke-linecap:round}` +
	`.c{fill:#c7d2e0}` +
	`.cb{fill:#9aaabf}` +
	`.cs{fill:#94a3b8}` +
	`.rain{fill:#3b9eff}` +
	`.snow{fill:#38bdf8}` +
	`.bolt{fill:#ffb800}` +
	`.fog-l{fill:none;stroke:#94a3b8;stroke-linecap:round}` +
	`@media (prefers-color-scheme:dark){` +
	`.c{fill:#f1f5f9}` +
	`.cb{fill:#b6c3d4}` +
	`.cs{fill:#cbd5e1}` +
	`.snow{fill:#60d0ff}` +
	`.fog-l{stroke:#cbd5e1}` +
	`}` +
	`</style>`

func weatherSVG(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` + weatherSVGDefs + body + `</svg>`))
}

const weatherUpperCloud = `<path class="c" d="M6.2 14.8h11.6a3.4 3.4 0 0 0 .35-6.78 4.9 4.9 0 0 0-9.35-1.38A3.6 3.6 0 0 0 6.2 14.8Z"/>`

var (
	weatherSunIcon = weatherSVG(
		`<g class="ray" stroke-width="2">` +
			`<path d="M12 1.8v2.4M12 19.8v2.4M1.8 12h2.4M19.8 12h2.4M4.8 4.8l1.7 1.7M17.5 17.5l1.7 1.7M4.8 19.2l1.7-1.7M17.5 6.5l1.7-1.7"/>` +
			`</g>` +
			`<circle class="sun" cx="12" cy="12" r="5.2"/>`,
	)
	weatherPartlyCloudyIcon = weatherSVG(
		`<g class="ray" stroke-width="1.7">` +
			`<path d="M15.4 1.6v2.1M22.4 8.6h-2.1M10.5 3.7l1.5 1.5M20.3 3.7l-1.5 1.5M20.3 13.5l-1.5-1.5"/>` +
			`</g>` +
			`<circle class="sun" cx="15.4" cy="8.6" r="4.1"/>` +
			`<path class="c" d="M5.4 20.2h9.6a3.2 3.2 0 0 0 .35-6.38 4.6 4.6 0 0 0-8.7-1.32A3.6 3.6 0 0 0 5.4 20.2Z"/>`,
	)
	weatherCloudIcon = weatherSVG(
		`<path class="cb" d="M10.2 14.6h8.2a2.6 2.6 0 0 0 .25-5.18 3.7 3.7 0 0 0-7.05-1.05A2.75 2.75 0 0 0 10.2 14.6Z"/>` +
			`<path class="c" d="M5.6 19.2h11.4a3.4 3.4 0 0 0 .35-6.78 4.9 4.9 0 0 0-9.35-1.38A3.6 3.6 0 0 0 5.6 19.2Z"/>`,
	)
	weatherRainIcon = weatherSVG(
		weatherUpperCloud +
			`<g class="rain">` +
			`<path d="M8.5 16.5c.4-.6 1.3-.3 1.1.4l-1.1 3.7c-.2.7-1.1 1-1.6.6-.4-.3-.5-.9-.2-1.4z"/>` +
			`<path d="M12.9 16.5c.4-.6 1.3-.3 1.1.4l-1.1 3.7c-.2.7-1.1 1-1.6.6-.4-.3-.5-.9-.2-1.4z"/>` +
			`<path d="M17.3 16.5c.4-.6 1.3-.3 1.1.4l-1.1 3.7c-.2.7-1.1 1-1.6.6-.4-.3-.5-.9-.2-1.4z"/>` +
			`</g>`,
	)
	weatherSnowIcon = weatherSVG(
		weatherUpperCloud +
			`<g class="snow">` +
			`<circle cx="7.8" cy="18.2" r="1.45"/>` +
			`<circle cx="12.2" cy="20.4" r="1.55"/>` +
			`<circle cx="16.6" cy="18.2" r="1.45"/>` +
			`</g>`,
	)
	weatherThunderIcon = weatherSVG(
		`<path class="cs" d="M6.2 14.5h11.6a3.4 3.4 0 0 0 .35-6.78 4.9 4.9 0 0 0-9.35-1.38A3.6 3.6 0 0 0 6.2 14.5Z"/>` +
			`<path class="bolt" d="M13.3 12 8.5 17.5h3.5l-1.3 4.8 5.6-6.2h-3.5L14.5 12Z"/>`,
	)
	weatherFogIcon = weatherSVG(
		`<path class="c" d="M6.2 14.2h11.6a3.4 3.4 0 0 0 .35-6.78 4.9 4.9 0 0 0-9.35-1.38A3.6 3.6 0 0 0 6.2 14.2Z"/>` +
			`<g class="fog-l" stroke-width="2.0">` +
			`<path d="M4.2 17.4h15.6M6.4 20.8h11.2"/>` +
			`</g>`,
	)
	weatherUnknownIcon = weatherSVG(
		`<path class="c" d="M9.6 13.8V5.2a2.4 2.4 0 0 1 4.8 0v8.6a4.4 4.4 0 1 1-4.8 0Z"/>` +
			`<path d="M12 9.2v7.2" stroke="#ef4444" stroke-width="2" stroke-linecap="round"/>` +
			`<circle cx="12" cy="17.2" r="2.3" fill="#ef4444"/>`,
	)
	locationArrowIcon = svg(`<path d="m3 11 18-8-8 18-2-8-8-2Z" fill="currentColor" stroke-width="1.2"/>`)
	sunriseIcon       = weatherSVG(
		`<path class="ray" stroke-width="1.8" stroke-linejoin="round" d="M12 9.2V3.2M9.2 5.8 12 3l2.8 2.8"/>` +
			`<path class="sun" d="M6.4 17.6a5.6 5.6 0 0 1 11.2 0Z"/>` +
			`<path d="M3.2 17.8h17.6" stroke="#ffbe1a" stroke-width="1.8" stroke-linecap="round"/>` +
			`<path d="M6 20.8h12" stroke="#f59e0b" stroke-width="1.6" stroke-linecap="round"/>`,
	)
	sunsetIcon = weatherSVG(
		`<path class="ray" stroke-width="1.8" stroke-linejoin="round" d="M12 3.2v6M9.2 6.6 12 9.4l2.8-2.8"/>` +
			`<path fill="#f59e0b" d="M6.4 17.6a5.6 5.6 0 0 1 11.2 0Z"/>` +
			`<path d="M3.2 17.8h17.6" stroke="#f59e0b" stroke-width="1.8" stroke-linecap="round"/>` +
			`<path d="M6 20.8h12" stroke="#ea580c" stroke-width="1.6" stroke-linecap="round"/>`,
	)
)

var weatherDarkIcons = map[*ui.SVG]*ui.SVG{
	weatherSunIcon:          weatherSunIcon.WithDark(true),
	weatherPartlyCloudyIcon: weatherPartlyCloudyIcon.WithDark(true),
	weatherCloudIcon:        weatherCloudIcon.WithDark(true),
	weatherRainIcon:         weatherRainIcon.WithDark(true),
	weatherSnowIcon:         weatherSnowIcon.WithDark(true),
	weatherThunderIcon:      weatherThunderIcon.WithDark(true),
	weatherFogIcon:          weatherFogIcon.WithDark(true),
	weatherUnknownIcon:      weatherUnknownIcon.WithDark(true),
	sunriseIcon:             sunriseIcon.WithDark(true),
	sunsetIcon:              sunsetIcon.WithDark(true),
}

// weatherCardIcon returns the dark-surface variant of a colorful weather SVG
// for colored weather widget cards, avoiding per-frame allocations.
func weatherCardIcon(icon *ui.SVG) *ui.SVG {
	if dark, ok := weatherDarkIcons[icon]; ok {
		return dark
	}
	return icon
}

func trayIcon() []byte {
	icon := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 6; y < 26; y++ {
		for x := 1; x < 31; x++ {
			cx := min(max(x, 11), 20)
			dx, dy := x-cx, y-16
			if dx*dx+dy*dy < 100 {
				icon.SetNRGBA(x, y, color.NRGBA{R: 48, G: 52, B: 59, A: 255})
			}
		}
	}
	for y := 14; y < 18; y++ {
		for x := 8; x < 14; x++ {
			icon.SetNRGBA(x, y, color.NRGBA{})
		}
		for x := 20; x < 24; x++ {
			icon.SetNRGBA(x, y, color.NRGBA{})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, icon); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
