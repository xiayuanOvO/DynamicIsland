package island

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var focusWave = lyricShader("focus")

// Anchor the blur to playback time so seeking never animates through skipped lines.
func (p *fullscreenPlayer) focusLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	defer measurePerformance().finish("构建/全屏聚焦歌词")
	l := a.playerLyrics(c)
	track := a.media.track
	line, _ := l.lines.LineAt(l.index)
	text := strings.TrimSpace(line.Text)
	const weight = 650
	width := min(w*0.80, h*1.55)
	center := h * 0.49
	if text == "" {
		ui.Column(c.Key("focus-title")).Absolute().Top(h * 0.4).Left((w - width) / 2).Width(width).Gap(8).Children(func() { a.media.playerTitle(c, h) })
	} else {
		// Keep short phrases large, then fit longer lines before applying the line clamp.
		box := ui.Box(c.Key("focus-line")).Absolute().Left((w-width)/2).Top(center-h*0.29).Size(width, h*0.58).Center()
		// The wave animates at 30 Hz. Only measure again when the line or viewport changes.
		type fit struct {
			text                string
			width, height, size float32
		}
		cached := ui.Local(box, "fit", func() fit { return fit{} })
		if cached.text != text || cached.width != width || cached.height != h {
			size := min(w*0.062, h*0.105, 108)
			// Let a phrase that just misses the edge stay on one line.
			natural, _ := c.MeasureText(0, ui.Span{Text: text, Size: size, Weight: weight})
			if natural > width && natural <= width*1.14 {
				size *= (width - 1) / natural
			}
			for size > 18 {
				_, height := c.MeasureText(width, ui.Span{Text: text, Size: size, Weight: weight})
				if height <= min(h*0.55, size*2.8) {
					break
				}
				size *= 0.88
			}
			*cached = fit{text, width, h, size}
		}
		size := cached.size
		var blur, amplitude, phase float32
		if !c.Preferences().ReduceMotion && track.Playing && track.Rate > 0 {
			age := l.pos - line.At
			enter, exit := 0.22, 0.15
			if next, ok := l.lines.LineAt(l.index + 1); ok {
				duration := next.At - line.At
				enter, exit = min(enter, duration*0.28), min(exit, duration*0.18)
				blur = float32(max(0, 1-(next.At-l.pos)/exit))
			}
			blur = max(blur, float32(1-age/enter))
			// Settle from the initial 9.5% ripple to 2% of the font size.
			amplitude = size * (0.02 + 0.075*float32(math.Exp(-7*age)))
			phase = float32(age*2.8 - 0.45)
			c.After(time.Second / 30)
		}
		color := white
		if l.effect == wordDefault && playerEffects[p.effect].id == "mist" {
			color = ui.Hex("#e2e0ff")
			if mid := p.mistTones(a.media.artworkColor)[1]; mid.A != 0 {
				// Limit the tint to the original lavender and fade to white on neutral covers.
				h, s, _ := rgbToHSL(mid)
				color = white.Mix(hslToRGB(h, 1, 0.5), min(31.0/255, s*0.55))
			}
		}
		box.Children(func() {
			group := ui.Column(c.Key("focus-wave")).Width(width)
			if blur > 0 {
				group.Blur(size * 0.035 * blur).Opacity(1 - 0.66*blur*blur)
			}
			group.Children(func() {
				if l.effect == wordDefault || !p.timedLyric(c, line, l, width, size, ui.Center, weight, white) {
					label := ui.Text(c, text).Width(width).TextAlign(ui.Center).Balance().FontWeight(weight).FontSize(size).LineHeight(1.28).MaxLines(3).Ellipsis("…").TextColor(color.Alpha(0.85))
					if amplitude > 0 {
						label.Effect(focusWave().Effect(shader.Options{
							Uniforms:        map[string]any{"Phase": phase, "Amplitude": amplitude, "FontSize": size},
							MaxSampleOffset: ui.Point{Y: amplitude},
						}))
					}
				}
				a.playerTranslation(c, l.lines.TranslationAt(l.index), width, size, ui.Center, color)
			})
		})
	}
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: 0.5, Y: 0.49}
}
