package island

import (
	"math"
	"time"

	"dynamicisland/internal/audiolevel"
	"github.com/egoist/mygo/ui"
)

const (
	rimGlowBaseSpeedDeg     = 42.0
	rimGlowReactiveSpeedDeg = 78.0
	rimGlowStaticAngleDeg   = 135.0
)

type playbackRimGlowState struct {
	intensity float32
	angle     float32
	energy    float32
	pulse     float32
	palette   [3]ui.Color
	hasColors bool
	frameAt   time.Time
}

func (s *playbackRimGlowState) update(now time.Time, active, reactive, reduceMotion bool, target [3]ui.Color, wave audiolevel.Bars) (visible, animate bool) {
	if !active && s.intensity <= 0.005 {
		s.intensity = 0
		s.energy = 0
		s.pulse = 0
		s.frameAt = time.Time{}
		return false, false
	}

	elapsed := now.Sub(s.frameAt)
	if s.frameAt.IsZero() || elapsed <= 0 || elapsed > 200*time.Millisecond {
		elapsed = time.Second / 60
	}
	s.frameAt = now
	dt := float32(elapsed.Seconds())

	if !s.hasColors {
		s.palette = target
		s.hasColors = true
	} else {
		blend := expSmoothing(elapsed, 420*time.Millisecond)
		for i := range s.palette {
			s.palette[i] = s.palette[i].Mix(target[i], blend)
		}
	}

	targetIntensity := float32(0)
	if active {
		targetIntensity = 1
	}
	if reduceMotion {
		s.intensity = targetIntensity
		s.energy = 0
		s.pulse = 0
		s.angle = rimGlowStaticAngleDeg
		if s.intensity <= 0.005 {
			s.intensity = 0
			s.frameAt = time.Time{}
			return false, false
		}
		return true, false
	}

	fadeTau := 420 * time.Millisecond
	if targetIntensity > s.intensity {
		fadeTau = 260 * time.Millisecond
	}
	s.intensity += (targetIntensity - s.intensity) * expSmoothing(elapsed, fadeTau)
	if !active && s.intensity <= 0.005 {
		s.intensity = 0
		s.energy = 0
		s.pulse = 0
		s.frameAt = time.Time{}
		return false, false
	}

	if active && reactive {
		bass, overall := rimGlowWaveEnergy(wave)
		s.energy += (overall - s.energy) * expSmoothing(elapsed, 110*time.Millisecond)
		pulseTau := 180 * time.Millisecond
		if bass > s.pulse {
			pulseTau = 42 * time.Millisecond
		}
		s.pulse += (bass - s.pulse) * expSmoothing(elapsed, pulseTau)
	} else {
		decay := expSmoothing(elapsed, 180*time.Millisecond)
		s.energy *= 1 - decay
		s.pulse *= 1 - decay
	}

	speed := float32(rimGlowBaseSpeedDeg)
	if reactive {
		speed += float32(rimGlowReactiveSpeedDeg) * s.energy
	}
	s.angle = float32(math.Mod(float64(s.angle+speed*dt), 360))
	return s.intensity > 0.005, true
}

func expSmoothing(elapsed, tau time.Duration) float32 {
	if elapsed <= 0 || tau <= 0 {
		return 1
	}
	return float32(-math.Expm1(-float64(elapsed) / float64(tau)))
}

func rimGlowWaveEnergy(wave audiolevel.Bars) (bass, overall float32) {
	const bassCount = 14
	var bassSum, bassPeak, allSum float32
	for i, level := range wave {
		allSum += level
		if i < bassCount {
			bassSum += level
			if level > bassPeak {
				bassPeak = level
			}
		}
	}
	bassAvg := bassSum / bassCount
	bass = min(1, bassAvg*0.6+bassPeak*0.4)
	overall = min(1, allSum/float32(len(wave)))
	return bass, overall
}

func rimGlowPalette(base ui.Color, dark bool) [3]ui.Color {
	if base.A == 0 {
		if dark {
			base = ui.Hex("#ff6b4a")
		} else {
			base = ui.Hex("#e05234")
		}
	}
	h, s, l := rgbToHSL(base)
	if s < 0.32 {
		s = 0.42
	} else if dark {
		s = min(0.95, s*1.12)
	} else {
		s = min(0.82, s*0.95)
	}
	if dark {
		l = clamp32(l, 0.56, 0.72)
	} else {
		l = clamp32(l, 0.44, 0.58)
	}

	primary := hslToRGB(h, s, l)
	secondary := hslToRGB(wrapHue(h+42), min(0.96, s*1.04), clamp32(l+0.04, 0.42, 0.76))
	tertiary := hslToRGB(wrapHue(h-38), min(0.94, s*0.96), clamp32(l+0.06, 0.44, 0.78))
	return [3]ui.Color{primary, secondary, tertiary}
}

func (a *island) paintPlaybackRimGlow(c *ui.Context, root ui.Element, notch float32) {
	visible := a.win != nil && a.win.IsVisible()
	active := a.mode() == islandModePlayback && (a.settings.RimGlow == rimGlowReactive || a.settings.RimGlow == rimGlowFlow)
	reactive := a.settings.RimGlow == rimGlowReactive
	reduceMotion := c.Preferences().ReduceMotion
	dark := c.Theme().Dark

	base := a.media.artworkColor
	if base.A == 0 || a.settings.Mode == waveCustom {
		base = a.settings.waveColor(a.media.artworkColor, dark)
	}
	target := rimGlowPalette(base, dark)

	show, animate := a.media.rimGlow.update(c.Now(), active && visible, reactive, reduceMotion, target, a.media.wave)
	if animate && visible {
		c.AnimationFrame()
	}
	if !show || a.canvas.restore != nil {
		return
	}

	intensity := a.media.rimGlow.intensity
	angle := a.media.rimGlow.angle
	pulse := a.media.rimGlow.pulse
	palette := a.media.rimGlow.palette
	topNotch := notch > 0.001

	root.DrawOver(func(p *ui.Painter, r ui.Rect) {
		paintRimGlowLayers(p, r, notch, topNotch, dark, intensity, angle, pulse, palette)
	})
}

func paintRimGlowLayers(p *ui.Painter, r ui.Rect, notch float32, topNotch, dark bool, intensity, angle, pulse float32, palette [3]ui.Color) {
	if r.W <= 2 || r.H <= 2 || intensity <= 0.005 {
		return
	}
	c0, c1, c2 := palette[0], palette[1], palette[2]
	highlight := c0.Mix(white, 0.42)
	if !dark {
		highlight = c0.Mix(white, 0.25)
	}

	bloomAlpha := (0.24 + 0.16*pulse) * intensity
	coreAlpha := (0.68 + 0.26*pulse) * intensity
	subAlpha := (0.34 + 0.14*pulse) * intensity
	tailAlpha := (0.07 + 0.05*pulse) * intensity
	if !dark {
		bloomAlpha = (0.16 + 0.11*pulse) * intensity
		coreAlpha = (0.58 + 0.22*pulse) * intensity
		subAlpha = (0.28 + 0.12*pulse) * intensity
		tailAlpha = (0.04 + 0.03*pulse) * intensity
	}

	bloomGradient := ui.ConicGradient{
		Angle: angle,
		Oklab: true,
		Stops: []ui.GradientStop{
			{Color: c2.Alpha(tailAlpha), At: 0.00},
			{Color: c0.Alpha(bloomAlpha), At: 0.16},
			{Color: c1.Alpha(bloomAlpha * 0.92), At: 0.30},
			{Color: c2.Alpha(tailAlpha), At: 0.48},
			{Color: c1.Alpha(bloomAlpha * 0.55), At: 0.68},
			{Color: c2.Alpha(bloomAlpha * 0.60), At: 0.82},
			{Color: c2.Alpha(tailAlpha), At: 1.00},
		},
	}
	coreGradient := ui.ConicGradient{
		Angle: angle,
		Oklab: true,
		Stops: []ui.GradientStop{
			{Color: c2.Alpha(tailAlpha), At: 0.00},
			{Color: c0.Alpha(coreAlpha * 0.85), At: 0.12},
			{Color: highlight.Alpha(min(1, coreAlpha)), At: 0.20},
			{Color: c1.Alpha(coreAlpha * 0.88), At: 0.29},
			{Color: c2.Alpha(tailAlpha), At: 0.46},
			{Color: c1.Alpha(subAlpha), At: 0.66},
			{Color: c2.Alpha(subAlpha * 1.15), At: 0.78},
			{Color: c2.Alpha(tailAlpha), At: 1.00},
		},
	}

	bloomWidth := 4.4 + 2.6*pulse
	coreWidth := 1.35 + 0.45*pulse

	if topNotch {
		clipPath := notchOutlinePath(r, 0, notch, true)
		bloomPath := notchOutlinePath(r, 0.8, notch, false)
		corePath := notchOutlinePath(r, 0.65, notch, false)
		p.ClipPath(clipPath, func() {
			p.StrokePathConicGradient(bloomPath, bloomWidth, bloomGradient)
			p.StrokePathConicGradient(corePath, coreWidth, coreGradient)
		})
		return
	}

	rad := islandCornerRadius(r.H)
	bloomPath := notchOutlinePath(r, 0.8, 0, true)
	corePath := notchOutlinePath(r, 0.65, 0, true)
	p.Clip(r, rad, func() {
		p.StrokePathConicGradient(bloomPath, bloomWidth, bloomGradient)
		p.StrokePathConicGradient(corePath, coreWidth, coreGradient)
	})
}

func rgbToHSL(c ui.Color) (h, s, l float32) {
	r := float32(c.R) / 255
	g := float32(c.G) / 255
	b := float32(c.B) / 255
	maxV := max(r, g, b)
	minV := min(r, g, b)
	l = (maxV + minV) / 2
	d := maxV - minV
	if d == 0 {
		return 0, 0, l
	}
	if l < 0.5 {
		s = d / (maxV + minV)
	} else {
		s = d / (2 - maxV - minV)
	}
	switch maxV {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	return h, s, l
}

func hslToRGB(h, s, l float32) ui.Color {
	if s <= 0 {
		v := uint8(math.Round(float64(clamp32(l, 0, 1) * 255)))
		return ui.RGB(v, v, v)
	}
	var q float32
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hk := wrapHue(h) / 360
	r := hueToChannel(p, q, hk+1.0/3.0)
	g := hueToChannel(p, q, hk)
	b := hueToChannel(p, q, hk-1.0/3.0)
	return ui.RGB(
		uint8(math.Round(float64(clamp32(r, 0, 1)*255))),
		uint8(math.Round(float64(clamp32(g, 0, 1)*255))),
		uint8(math.Round(float64(clamp32(b, 0, 1)*255))),
	)
}

func hueToChannel(p, q, t float32) float32 {
	if t < 0 {
		t += 1
	}
	if t > 1 {
		t -= 1
	}
	switch {
	case t < 1.0/6.0:
		return p + (q-p)*6*t
	case t < 0.5:
		return q
	case t < 2.0/3.0:
		return p + (q-p)*(2.0/3.0-t)*6
	default:
		return p
	}
}

func wrapHue(h float32) float32 {
	h = float32(math.Mod(float64(h), 360))
	if h < 0 {
		h += 360
	}
	return h
}

func clamp32(v, lo, hi float32) float32 {
	return min(hi, max(lo, v))
}
