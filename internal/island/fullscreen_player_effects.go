package island

import (
	"embed"
	"sync"
	"time"

	"dynamicisland/internal/audiolevel"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

//go:embed shaders/*.kage
var playerSources embed.FS

// Each effect supplies scene(position, time, energy, primary, secondary, tertiary).
type playerEffect struct {
	id, name string
	program  func() *shader.Shader
}

func newPlayerEffect(id, name string) playerEffect {
	return playerEffect{id, name, sync.OnceValue(func() *shader.Shader {
		common, err := playerSources.ReadFile("shaders/player.kage")
		if err != nil {
			panic(err)
		}
		scene, err := playerSources.ReadFile("shaders/" + id + ".kage")
		if err != nil {
			panic(err)
		}
		return shader.MustCompile(string(common) + "\n" + string(scene))
	})}
}

var playerEffects = []playerEffect{
	newPlayerEffect("artwork", "封面氛围"),
	newPlayerEffect("metal", "液态金属"),
	newPlayerEffect("aurora", "极光流光"),
	newPlayerEffect("nebula", "星云脉冲"),
	newPlayerEffect("mist", "暮色云雾"),
	newPlayerEffect("sunset", "霓虹落日"),
	newPlayerEffect("caustics", "深海波光"),
	newPlayerEffect("embers", "余烬飞火"),
}

func playerEffectIndex(id string) int {
	for i, effect := range playerEffects {
		if effect.id == id {
			return i
		}
	}
	return 0
}

type playerEnergy struct {
	low, mid, high, pulse float32
	swell                 float32
}

func (e *playerEnergy) update(bars audiolevel.Bars, dt time.Duration) {
	if dt <= 0 {
		return
	}
	// The 52 logarithmic bands run from 55 Hz to 16 kHz.
	smooth := func(v float32, band []float32) float32 {
		var sum float32
		for _, x := range band {
			sum += x
		}
		target := sum / float32(len(band))
		tau := 220 * time.Millisecond
		if target > v {
			tau = 55 * time.Millisecond
		}
		return v + (target-v)*expSmoothing(dt, tau)
	}
	old := e.low
	e.low = smooth(e.low, bars[:14])
	// Large shapes follow a slower envelope than highlights and beat detection.
	e.swell += (e.low - e.swell) * expSmoothing(dt, 240*time.Millisecond)
	e.mid = smooth(e.mid, bars[14:34])
	e.high = smooth(e.high, bars[34:])
	e.pulse *= 1 - expSmoothing(dt, 340*time.Millisecond)
	rise := (e.low - old) / expSmoothing(dt, 55*time.Millisecond)
	if rise > 0.16 {
		e.pulse = max(e.pulse, min(1, (rise-0.16)*2))
	}
}

type playerFrame struct {
	effect  int
	clock   float32
	center  ui.Point
	energy  playerEnergy
	palette [3]ui.Color
}

type playerScene struct {
	frame              playerFrame
	canvas, previous   *ui.Canvas
	accelerated        bool
	switched, rendered time.Time
	fade               float32
}

// A fast second switch starts at the visible blend, even before the first fade ends.
func (s *playerScene) composite(p *ui.Painter, r ui.Rect) {
	p.Image(s.canvas.Bitmap(), r, ui.Cover)
	if s.previous != nil {
		p.ImageRegion(s.previous.Bitmap(), ui.Rect{}, r, ui.ImageOptions{Tint: white.Alpha(1 - s.fade)})
	}
}

func (p *fullscreenPlayer) advanceBackground(bars audiolevel.Bars, dt time.Duration) {
	if dt <= 0 {
		return
	}
	p.energy.update(bars, dt)
	// Integrate forward motion so a falling beat never reverses the phase.
	p.clock += float32(dt.Seconds()) * (0.24 + 0.55*p.energy.swell + 0.18*p.energy.mid)
}

// Keep the shader on the display clock. Progress and lyric updates rebuild
// the view independently and must not restart the background timer.
func (p *fullscreenPlayer) drawBackground(painter *ui.Painter, r ui.Rect, frame playerFrame, playing bool) {
	now := painter.Now()
	dt := min(now.Sub(p.lastPaint), 200*time.Millisecond)
	if p.lastPaint.IsZero() {
		dt = time.Second / 30
	}
	p.lastPaint = now
	var bars audiolevel.Bars
	if p.capture != nil {
		bars, _ = p.capture.Levels(audiolevel.Bars{})
	}
	if playerLayouts[p.layout].id == "orbit" && playing {
		p.orbitBars.Update(bars, dt)
	}
	p.advanceBackground(bars, dt)
	e := p.energy
	frame.clock, frame.energy = p.clock, e
	mist := playerEffects[frame.effect].id == "mist"
	embers := playerEffects[frame.effect].id == "embers"
	if embers {
		if playing {
			p.emberClock += float32(dt.Seconds())
		}
		frame.clock = p.emberClock
	}
	if mist {
		// Clouds keep moving during quiet passages and without audio capture.
		speed := float32(0.14)
		if playing {
			speed = 1 + 0.24*e.swell
		}
		p.mistClock += float32(dt.Seconds()) * speed
		frame.clock = p.mistClock
	}
	// The cached original can arrive a few frames after the thumbnail.
	if p.scene.canvas != nil && p.scene.frame.palette != frame.palette && p.scene.frame.effect == frame.effect {
		p.scene.switched = now
	}
	fade := clamp32(float32(now.Sub(p.scene.switched).Seconds()/0.42), 0, 1)
	interval := time.Second / 6
	const quiet = 0.006
	animated := painter.Accelerated() && playing && (mist || embers || max(e.swell, e.low, e.mid, e.high, e.pulse) > quiet)
	if animated {
		// MyGo paces these repaints to the display, including 59.94 Hz panels.
		painter.AnimationFrameRate(30)
		// Scrolling, controls and word effects can all request extra frames.
		// Allow a little jitter around the background deadline.
		interval = time.Second/30 - 2*time.Millisecond
	}
	p.scene.draw(painter, r, frame, fade, interval)
	if embers {
		paintEmbers(painter, r, frame.clock)
		// Low feeds swell, which lights the smoke. Let the cached frame settle too.
		if !playing && fade >= 1 && max(e.low, e.swell, p.scene.frame.energy.swell) <= quiet {
			return
		}
	}
	if !animated {
		wait := interval - now.Sub(p.scene.rendered)
		if fade < 1 {
			wait = min(wait, time.Second/30)
		}
		painter.After(wait)
	}
}

func (s *playerScene) draw(p *ui.Painter, r ui.Rect, frame playerFrame, fade float32, interval time.Duration) {
	defer measurePerformance().finish("绘制/全屏音乐/" + playerEffects[frame.effect].name)
	limit := float32(1280)
	// The diffuse mist has no sharp detail and is upscaled under the full-resolution artwork.
	if id := playerEffects[frame.effect].id; id == "mist" || id == "embers" {
		limit = 720
	}
	s.accelerated = p.Accelerated()
	if !s.accelerated {
		// Software Kage evaluates every fragment on the CPU.
		limit = 224
	}
	scale := min(1, limit/max(r.W, r.H, 1))
	w, h := max(1, int(r.W*scale)), max(1, int(r.H*scale))
	if s.canvas != nil && (s.frame.effect != frame.effect || s.frame.palette != frame.palette) {
		outgoing := s.canvas
		if s.previous != nil {
			outgoing = ui.NewCanvas(w, h)
			outgoing.Draw(p, func(cp *ui.Painter) { s.composite(cp, ui.Rect{W: float32(w), H: float32(h)}) })
		}
		s.previous, s.canvas = outgoing, nil
	}
	if s.canvas != nil {
		if cw, ch := s.canvas.Size(); cw != w || ch != h {
			s.canvas = nil
		}
	}
	// Reuse the idle frame while controls fade or the lyrics advance.
	if s.canvas == nil || s.frame.center != frame.center || p.Now().Sub(s.rendered) >= interval {
		s.rendered = p.Now()
		if s.canvas == nil {
			s.canvas = ui.NewCanvas(w, h)
		}
		s.frame = frame
		s.canvas.Draw(p, func(cp *ui.Painter) {
			e := frame.energy
			effect := playerEffects[frame.effect]
			shade := float32(1)
			if effect.id == "artwork" || effect.id == "mist" || effect.id == "embers" {
				shade = 0
			}
			effect.program().Draw(cp, ui.Rect{W: float32(w), H: float32(h)}, shader.Options{Uniforms: map[string]any{
				"Shade": shade, "Clock": frame.clock, "Focus": [2]float32{frame.center.X, frame.center.Y}, "Energy": [4]float32{e.swell, e.mid, e.high, e.pulse},
				"Primary": frame.palette[0], "Secondary": frame.palette[1], "Tertiary": frame.palette[2],
			}})
		})
	}
	s.fade = fade
	if fade >= 1 {
		s.previous = nil
	}
	s.composite(p, r)
}
