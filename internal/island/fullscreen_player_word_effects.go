package island

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var (
	playerWordShader  = lyricProgram("words", "Front", "Strength", "Mode")
	sustainWordShader = lyricProgram("sustain_word", "Size", "Growth", "Lift", "Progress", "Glow", "Inset")
	sustainShader     = lyricProgram("sustain", "Growth", "Lift", "OriginX")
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
	front, strength := row.wordFront(l.pos, h)
	var mode float32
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
	default:
		mode = 0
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

type sustainGlyph struct {
	canvas  *ui.Canvas
	created time.Time
	src     ui.Rect
	inset   float32
}

// Rasterize at the display scale once. For a held note, offset the shadow
// into the lower half so the shader can fade it independently of the text.
func (g *sustainGlyph) bitmap(p *ui.Painter, span ui.Span, width, height float32, held bool) *ui.Bitmap {
	scale := p.Scale()
	if g.canvas == nil {
		padding := float32(2)
		if held {
			padding = height * 0.42
		}
		pad := int(math.Ceil(float64(padding * scale)))
		w := int(math.Ceil(float64((width+1)*scale))) + 2*pad
		h := int(math.Ceil(float64(height*scale))) + 2*pad
		g.src, g.inset = ui.Rect{W: float32(w), H: float32(h)}, float32(pad)/scale
		if held {
			h *= 2
		}
		g.canvas, g.created = ui.NewCanvas(w, h), p.Now()
	}
	// MyGo may retry the same frame after growing its glyph atlas. Keep
	// the final paint, including any glyph missing on the first pass.
	if g.created.Equal(p.Now()) {
		if held {
			span.Shadow = ui.NewTextShadow(0, g.src.H/scale, height*0.275, span.Color)
		}
		g.canvas.Draw(p, func(cp *ui.Painter) {
			cp.Transform(ui.Scaling(scale, scale), 0, 0, func() {
				cp.RichText(g.inset, g.inset, 0, span)
			})
		})
	}
	return g.canvas.Bitmap()
}

// Keep the display clock in the row's draw callback. MyGo can replay just
// this row and the background until the next line, input or media update.
func renderSustainedWords(c *ui.Context, el ui.Element, row cachedWordRow, l playerLyricState, align ui.Align, style ui.Span) {
	start := c.Now()
	rate := l.rate
	if !l.playing || c.WindowHidden() {
		rate = 0
	}
	type masks struct {
		first *wordSpanLayout
		scale float32
		words []sustainGlyph
	}
	cache := ui.Local(el, "sustain", func() masks { return masks{} })
	program := sustainWordShader()
	v := program.values(el)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		pos := l.pos + p.Now().Sub(start).Seconds()*rate
		scale := p.Scale()
		if cache.first != &row.spans[0] || cache.scale != scale {
			*cache = masks{&row.spans[0], scale, make([]sustainGlyph, len(row.spans))}
		}
		// Share the extra width with the surrounding text without overflowing.
		var extra float32
		for _, s := range row.spans {
			if pos < s.start {
				if rate > 0 {
					p.After(time.Duration((s.start - pos) / rate * float64(time.Second)))
				}
				break
			}
			duration := s.end - s.start
			if duration > sustainThreshold && pos < s.end+wordRelease {
				if rate > 0 {
					p.AnimationFrame()
				}
				swell, _ := sustainMotion(pos-s.start, duration)
				extra += min((s.endX-s.startX)*sustainScale, r.H*0.16) * swell
			} else if rate > 0 && pos < s.end {
				p.AnimationFrameRate(30)
			}
		}
		fit := float32(1)
		if extra > 0 {
			fit = clamp32((r.W-row.lineW)/extra, 0, 1)
		}
		x, shift := r.X, float32(0)
		if align == ui.Center {
			x += (r.W - row.lineW) / 2
			shift = -extra * fit / 2
		} else if align == ui.End {
			x += r.W - row.lineW
			shift = -extra * fit
		}
		// Keep the exact same bitmap and pixel origin before, during and
		// after the sweep. Only the animated shift is fractional.
		y := float32(math.Round(float64(r.Y*scale))) / scale
		for i, s := range row.spans {
			if s.text == "" || (l.hideUpcoming && pos < s.start) {
				continue
			}
			elapsed, duration := pos-s.start, s.end-s.start
			swell, glow := sustainMotion(elapsed, duration)
			left := float32(math.Round(float64((x+s.startX)*scale))) / scale
			span := style
			span.Text = s.text
			w := max(1, s.endX-s.startX)
			g := &cache.words[i]
			mask := g.bitmap(p, span, w, r.H, duration > sustainThreshold)
			box := ui.Rect{X: left - g.inset, Y: y - g.inset, W: g.src.W / scale, H: g.src.H / scale}
			if elapsed <= 0 || (pos >= s.end && glow == 0) {
				var opts ui.ImageOptions
				if elapsed <= 0 {
					opts.Tint = white.Alpha(0.43)
				}
				p.Transform(ui.Translation(shift, 0), 0, 0, func() {
					p.ImageRegion(mask, g.src, box, opts)
				})
				continue
			}
			growth := min(w*sustainScale, r.H*0.16) * swell * fit
			progress := clamp32(float32(elapsed/max(0.001, duration)), 0, 1)
			u := program.uniforms
			v.Vec2(u["Size"], w, r.H).Vec2(u["Growth"], growth/w, sustainScale*swell).
				Float(u["Lift"], r.H*0.065*swell).Float(u["Progress"], progress).Float(u["Glow"], glow).Float(u["Inset"], g.inset)
			p.Transform(ui.Translation(shift, 0), 0, 0, func() {
				program.Draw(p, box, shader.Options{Values: v, Images: [4]*ui.Bitmap{mask}})
			})
			shift += growth
		}
	})
}
