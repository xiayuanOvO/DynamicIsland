package island

import (
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var (
	playerWordShader = lyricProgram("words", "Front", "Strength", "Mode")
	sustainShader    = lyricProgram("sustain", "Growth", "Lift", "OriginX")
)

func lyricShader(name string) func() *shader.Shader {
	return sync.OnceValue(func() *shader.Shader {
		src, err := playerSources.ReadFile("shaders/" + name + ".kage")
		if err != nil {
			panic(err)
		}
		return shader.MustCompile(string(src))
	})
}

func lyricProgram(name string, uniforms ...string) func() *playerProgram {
	load := lyricShader(name)
	return sync.OnceValue(func() *playerProgram { return bindPlayerProgram(load(), uniforms...) })
}

// MyGo rasterizes transformed text and shadows at the displayed size. During
// a handoff, resample a fixed glyph layer instead. Keep native text at rest.
func lyricScaleEffect(el ui.Element, scale, origin float32) ui.Effect {
	growth := scale - 1
	s := sustainShader()
	v := s.values(el).Vec2(s.uniforms["Growth"], growth, growth).Float(s.uniforms["OriginX"], origin).Float(s.uniforms["Lift"], 0)
	return s.Effect(shader.Options{
		Values:          v,
		MaxSampleOffset: ui.Point{X: 10, Y: 10}, // Include the text shadow.
	})
}

func (p *fullscreenPlayer) scaleLyricRow(c *ui.Context, row ui.Element, scale, origin float32, moving bool) {
	if p.scene.accelerated && !c.Preferences().ReduceMotion {
		sustainShader() // Compile before the first handoff.
		if moving && scale != 1 {
			row.Effect(lyricScaleEffect(row, scale, origin))
			return
		}
	}
	if scale != 1 {
		row.TransformOrigin(origin, 0.5).Scale(scale, scale)
	}
}

const wordRelease = 0.18

// Smooth the speed change between syllables without running a separate clock.
func (row cachedWordRow) wordFront(pos float64, h float32) (front, strength float32) {
	at := func(t float64) float32 {
		for _, s := range row.spans {
			if t < s.start {
				return s.startX
			}
			if t < s.end {
				return s.startX + (s.endX-s.startX)*float32((t-s.start)/(s.end-s.start))
			}
		}
		return row.lineW
	}
	front = (at(pos-0.065) + 2*at(pos) + at(pos+0.065)) * 0.25
	// Carry the fold across adjacent words, but let it settle during rests.
	for _, s := range row.spans {
		distance := max(s.start-pos, pos-s.end, 0)
		if distance >= wordRelease {
			continue
		}
		w := 1 - distance/wordRelease
		sustain := min(1, max(0, (s.end-s.start-0.28)/0.85))
		phase := min(1, max(0, (pos-s.start)/max(0.001, s.end-s.start)))
		strength = max(strength, float32(w*w*(3-2*w)*(0.64+0.36*sustain*math.Sin(math.Pi*phase))))
	}
	// Move the feathered edge fully off the row before and after the phrase.
	front += h * 0.55 * float32(min(1, max(0, (pos-row.spans[len(row.spans)-1].end)/wordRelease))-
		min(1, max(0, (row.spans[0].start-pos)/wordRelease)))
	return front, strength
}

func renderPlayerWordEffect(c *ui.Context, row cachedWordRow, l playerLyricState, y, h, width float32, align ui.Align, color ui.Color) {
	left := float32(0)
	if align == ui.Center {
		left = (width - row.lineW) / 2
	} else if align == ui.End {
		left = max(0, width-row.lineW)
	}
	if l.effect == wordSustain {
		renderSustainedWords(c, row, l.pos, left, y, h, width, color)
		return
	}
	front, strength := row.wordFront(l.pos, h)
	mode := float32(0)
	switch l.effect {
	case wordLens:
		mode = 1
		if front < row.lineW {
			ui.Box(c.Key("haze")).Absolute().Left(left).Top(y).Size(row.lineW+1, h).
				MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
					{At: clamp32(front/row.lineW, 0, 1), Color: ui.Transparent},
					{At: clamp32((front+h*0.9)/row.lineW, 0, 1), Color: white},
				}}).Children(func() {
				ui.Text(c, row.text).Fill().SingleLine().NoWrap().TextColor(color.Alpha(0.43)).Blur(h * 0.03).AccessHidden(true)
			})
		}
	case wordPrism:
		mode = 2
	}
	ink := ui.Text(c.Key("ink"), row.text).Absolute().Left(left).Top(y).Width(row.lineW + 1).Height(h).
		SingleLine().NoWrap().TextColor(color).AccessHidden(true)
	s := playerWordShader()
	v := s.values(ink).Float(s.uniforms["Front"], front).Float(s.uniforms["Strength"], strength).Float(s.uniforms["Mode"], mode)
	ink.Effect(s.Effect(shader.Options{Values: v, MaxSampleOffset: ui.Point{X: h * 0.13, Y: h * 0.21}}))
}

const (
	sustainThreshold = 0.45
	sustainScale     = 0.145
)

// Ease into the hold without a hard stop. The quintic release reaches zero
// velocity and acceleration at both ends, with the halo trailing the glyph.
func sustainMotion(elapsed, duration float64) (swell, glow float32) {
	if duration <= sustainThreshold || elapsed <= 0 || elapsed >= duration+wordRelease {
		return 0, 0
	}
	ease := func(t float64) float64 {
		t = min(1, max(0, t))
		return t * t * t * (10 + t*(6*t-15))
	}
	amount := ease((duration - sustainThreshold) / 0.9)
	attack := elapsed / min(0.46, duration*0.30)
	release := min(0.58, duration*0.36)
	remaining := duration - elapsed
	swell = float32(amount * (1 - math.Exp(-attack*attack)) * ease((remaining+0.10)/(release+0.10)))
	glow = float32(amount * (1 - math.Exp(-0.54*attack*attack)) * ease((remaining+wordRelease)/(release+wordRelease)))
	return swell, glow
}

func renderSustainedWords(c *ui.Context, row cachedWordRow, pos float64, left, y, h, width float32, color ui.Color) {
	// Share the extra width with the surrounding text. Constrain the expansion
	// for long English words and for rows already touching the viewport edges.
	extra := float32(0)
	for _, s := range row.spans {
		swell, _ := sustainMotion(pos-s.start, s.end-s.start)
		extra += min((s.endX-s.startX)*sustainScale, h*0.16) * swell
	}
	fit := float32(1)
	if extra > 0 {
		fit = clamp32((width-row.lineW)/extra, 0, 1)
	}
	shift := float32(0)
	if left > 0 {
		shift = -extra * fit / 2
	}
	for i, s := range row.spans {
		if s.text == "" {
			continue
		}
		elapsed, duration := pos-s.start, s.end-s.start
		swell, glow := sustainMotion(elapsed, duration)
		w := max(1, s.endX-s.startX)
		growth := min(w*sustainScale, h*0.16) * swell * fit
		progress := clamp32(float32(elapsed/max(0.001, duration)), 0, 1)
		word := ui.Box(c.Key(i)).Absolute().Left(left+s.startX).Top(y).Size(w+1, h).
			Translate(shift, 0)
		// Scaling live text changes the rasterized font size in discrete steps.
		// Resample the fixed-size glyph only while it is growing or settling.
		if swell > 0 {
			s := sustainShader()
			v := s.values(word).Vec2(s.uniforms["Growth"], growth/w, sustainScale*swell).
				Float(s.uniforms["Lift"], h*0.065*swell).Float(s.uniforms["OriginX"], 0)
			word.Effect(s.Effect(shader.Options{Values: v, MaxSampleOffset: ui.Point{X: h * 0.42, Y: h * 0.42}}))
		}
		word.Children(func() {
			alpha := float32(0.43) + 0.26*glow
			if progress >= 1 {
				alpha = 1
			}
			base := ui.Text(c.Key("base"), s.text).Absolute().Left(0).Top(0).Fill().SingleLine().NoWrap().TextColor(color.Alpha(alpha)).AccessHidden(true)
			if glow > 0 {
				base.TextShadow(0, 0, h*0.275, color.Alpha(0.54*glow))
			}
			if progress > 0 && progress < 1 {
				// Keep a soft leading edge even on a single Chinese glyph.
				feather := min(0.88, h*0.50/w)
				edge := progress * (1 + feather)
				ui.Text(c.Key("fill"), s.text).Absolute().Left(0).Top(0).Fill().SingleLine().NoWrap().TextColor(color).AccessHidden(true).
					MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
						{At: max(0, edge-feather), Color: white.Alpha(min(1, edge/feather))},
						{At: min(1, edge), Color: white.Alpha(max(0, (edge-1)/feather))},
					}})
			}
		})
		shift += growth
	}
}
