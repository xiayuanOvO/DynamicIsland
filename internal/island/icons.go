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
	backIcon     = svg(`<path d="M15 6l-6 6 6 6" stroke-width="2"/>`)
	plusIcon     = svg(`<path d="M12 5v14M5 12h14"/>`)
	minusIcon    = svg(`<path d="M6 12h12" stroke-width="2.2"/>`)
	todoIcon     = svg(`<rect x="3" y="3" width="18" height="18" rx="5"/><path d="m7 12 3 3 7-7"/>`)
	bellIcon     = svg(`<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>`)
	imageIcon    = svg(`<rect x="3" y="3" width="18" height="18" rx="3"/><circle cx="8" cy="8" r="1.5"/><path d="m3 17 5-5 4 4 4-6 5 7"/>`)
	mediaIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M18.6 3.2 9.4 5.4A1.5 1.5 0 0 0 8.25 6.86v8.88a3.6 3.6 0 0 0-1.65-.39c-1.82 0-3.3 1.25-3.3 2.8s1.48 2.8 3.3 2.8 3.3-1.25 3.3-2.8V10.1l8.45-2.02v5.46a3.6 3.6 0 0 0-1.65-.39c-1.82 0-3.3 1.25-3.3 2.8s1.48 2.8 3.3 2.8 3.3-1.25 3.3-2.8V4.66a1.5 1.5 0 0 0-1.4-1.46Z"/></svg>`))
	copyIcon     = svg(`<rect x="8" y="8" width="12" height="13" rx="2"/><path d="M16 8V3H3v13h5"/>`)
	trashIcon    = svg(`<path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7"/>`)
	settingsIcon = svg(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.01a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51h.01a1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.01a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>`)
)

var (
	weatherTabIcon   = svg(`<path d="M12 2v2m7 .9-1.4 1.4M5 4.9l1.4 1.4M3 11h2m14 0h2M8.1 9a4.3 4.3 0 0 1 8 2M7 20a3.5 3.5 0 1 1 .4-7 5 5 0 0 1 9.3 1.6A2.8 2.8 0 1 1 17.5 20Z"/>`)
	clipboardIcon    = svg(`<rect x="8" y="3" width="8" height="4" rx="1.4"/><path d="M8 5H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2M8 12h8m-8 4h6"/>`)
	timerIcon        = svg(`<circle cx="12" cy="13" r="8"/><path d="M12 9v4l2.5 2.5M9 2h6M12 2v3"/>`)
	stopIcon         = svg(`<rect x="6" y="6" width="12" height="12" rx="2.5" fill="currentColor" stroke="none"/>`)
	replayIcon       = svg(`<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/>`)
	speakerIcon      = svg(`<path d="M11 5 6 9H2v6h4l5 4V5Z"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07"/><path d="M19.07 4.93a10 10 0 0 1 0 14.14"/>`)
	speakerLowIcon   = svg(`<path d="M11 5 6 9H2v6h4l5 4V5Z"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07"/>`)
	speakerMuteIcon  = svg(`<path d="M11 5 6 9H2v6h4l5 4V5Z"/><path d="m22 9-6 6"/><path d="m16 9 6 6"/>`)
	airplayAudioIcon = svg(`<path d="M12 15 7 21h10l-5-6Z" fill="currentColor" stroke="none"/><path d="M6.8 16.2a7 7 0 1 1 10.4 0"/><path d="M9.6 13.6a3.5 3.5 0 1 1 4.8 0"/>`)
)

const weatherSVGDefs = `<style>` +
	`.sun{fill:#ffb400}` +
	`.ray{fill:none;stroke:#ffb400;stroke-linecap:round}` +
	`.c{fill:#ffffff}` +
	`.cb{fill:#dbe3ec}` +
	`.cs{fill:#dce3ec}` +
	`.rain{fill:#3b9eff}` +
	`.snow{fill:#38bdf8}` +
	`.bolt{fill:#ffb400}` +
	`.fog-l{fill:none;stroke:#e2e8f0;stroke-linecap:round}` +
	`@media (prefers-color-scheme:dark){` +
	`.c{fill:#ffffff}` +
	`.cb{fill:#c4cfdd}` +
	`.cs{fill:#d5dee8}` +
	`.snow{fill:#60d0ff}` +
	`.fog-l{stroke:#d5dee8}` +
	`}` +
	`</style>`

func weatherSVG(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` + weatherSVGDefs + body + `</svg>`))
}

const weatherUpperCloud = `<path class="c" d="M6.2 14.8h11.6a3.4 3.4 0 0 0 .35-6.78 4.9 4.9 0 0 0-9.35-1.38A3.6 3.6 0 0 0 6.2 14.8Z"/>`

var (
	weatherSunIcon = weatherSVG(
		`<g class="ray" stroke-width="1.85">` +
			`<path d="M12 2.1v1.8M12 20.1v1.8M2.1 12h1.8M20.1 12h1.8M5 5l1.27 1.27M17.73 17.73L19 19M5 19l1.27-1.27M17.73 6.27L19 5"/>` +
			`</g>` +
			`<circle class="sun" cx="12" cy="12" r="5.3"/>`,
	)
	weatherPartlyCloudyIcon = weatherSVG(
		`<g class="ray" stroke-width="1.45">` +
			`<path d="M14.8 1.4v1.3M20.9 8.8h1.3M9.57 3.57l.92.92M20.03 3.57l-.92.92M20.03 14.03l-.92-.92"/>` +
			`</g>` +
			`<circle class="sun" cx="14.8" cy="8.8" r="4.2"/>` +
			`<path class="c" d="M5.2 20.4h10.2a3.3 3.3 0 0 0 .35-6.58 4.7 4.7 0 0 0-8.9-1.35A3.65 3.65 0 0 0 5.2 20.4Z"/>`,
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
