package island

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

func paintPeakSpectrum(p *ui.Painter, r ui.Rect, levels, peaks []float32, fraction float32, color ui.Color) {
	defer measurePerformance().finish("绘制/峰值频谱")
	n := len(levels)
	if n == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	step := r.W / float32(n)
	barW := max(1.5, step-2)
	remaining := p.Theme().Text.Alpha(0.16)
	baseY := r.Y + r.H - 2
	maxBarH := r.H - 6

	for i := range n {
		x := r.X + float32(i)*step + (step-barW)/2
		played := (float32(i)+0.5)/float32(n) <= fraction
		h := 3 + maxBarH*min(1, max(0, levels[i]))
		rect := ui.Rect{X: x, Y: baseY - h, W: barW, H: h}
		if played {
			p.FillGradient(rect, ui.LinearGradient{
				Angle: 0,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(0.45), At: 0},
					{Color: color.Alpha(0.95), At: 0.72},
					{Color: white.Alpha(0.92), At: 1},
				},
			}, barW/2)
		} else {
			p.Fill(rect, remaining, barW/2)
		}
		if i < len(peaks) && peaks[i] > 0.04 {
			peakH := 3 + maxBarH*min(1, max(0, peaks[i]))
			dotY := max(r.Y, baseY-peakH-3)
			dotColor := p.Theme().Text.Alpha(0.32)
			if played {
				dotColor = color.Alpha(0.95)
			}
			p.Fill(ui.Rect{X: x, Y: dotY, W: barW, H: 2}, dotColor, 1)
		}
	}

	if fraction > 0 && fraction < 1 {
		px := r.X + r.W*fraction
		p.Fill(ui.Rect{X: px - 3, Y: r.Y + 2, W: 6, H: r.H - 4}, color.Alpha(0.28), 3)
		p.Fill(ui.Rect{X: px - 1, Y: r.Y + 1, W: 2, H: r.H - 2}, white.Alpha(0.92), 1)
	}
}

func (m *islandMedia) updateWavePeaks(c *ui.Context, interval time.Duration) {
	now := c.Now()
	elapsed := now.Sub(m.peakFrameAt)
	if !m.peakFrameAt.IsZero() && elapsed < interval {
		if m.wavePeaks != m.wave {
			c.After(interval - elapsed)
		}
		return
	}
	if m.peakFrameAt.IsZero() || elapsed > 100*time.Millisecond {
		elapsed = time.Second / 60
	}
	dt := float32(elapsed.Seconds())
	m.peakFrameAt = now
	for i := range m.wave {
		if m.wave[i] >= m.wavePeaks[i] {
			m.wavePeaks[i] = m.wave[i]
		} else {
			m.wavePeaks[i] = max(m.wave[i], m.wavePeaks[i]-0.58*dt)
		}
	}
	if m.wavePeaks != m.wave {
		scheduleWaveFrame(c, interval)
	}
}

func paintCompactBlurredPeakSpectrum(p *ui.Painter, r ui.Rect, levels, peaks []float32, fraction float32, color ui.Color) {
	defer measurePerformance().finish("绘制/歌词律动")
	const bandsPerBar = 2
	n := len(levels) / bandsPerBar
	if n == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	dark := p.Theme().Dark
	step := r.W / float32(n)
	barW := max(2.0, step-2.2)
	baseY := r.Y + r.H - 1
	maxBarH := r.H - 5

	playedAlphaScale := float32(0.30)
	unplayedAlphaScale := float32(0.14)
	glowAlphaScale := float32(0.24)
	if dark {
		playedAlphaScale = 0.36
		unplayedAlphaScale = 0.16
		glowAlphaScale = 0.30
	}

	for i := range n {
		var level, peak float32
		baseIdx := i * bandsPerBar
		for j := range bandsPerBar {
			if baseIdx+j < len(levels) && levels[baseIdx+j] > level {
				level = levels[baseIdx+j]
			}
			if baseIdx+j < len(peaks) && peaks[baseIdx+j] > peak {
				peak = peaks[baseIdx+j]
			}
		}

		// Fade smoothly in from the left so the spectrum settles naturally in the bottom-right corner.
		pos := (float32(i) + 0.5) / float32(n)
		edgeFade := float32(1)
		if pos < 0.38 {
			t := pos / 0.38
			edgeFade = 0.14 + 0.86*t*t
		} else if pos > 0.90 {
			t := (1 - pos) / 0.10
			edgeFade = 0.65 + 0.35*t
		}

		x := r.X + float32(i)*step + (step-barW)/2
		played := fraction <= 0 || pos <= fraction
		h := 2.5 + maxBarH*min(1, max(0, level))
		rect := ui.Rect{X: x, Y: baseY - h, W: barW, H: h}

		if played {
			p.Shadow(rect, barW/2, 0, 0, 6.5, 0.8, color.Alpha(glowAlphaScale*edgeFade))
			p.FillGradient(rect, ui.LinearGradient{
				Angle: 0,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(playedAlphaScale * 0.45 * edgeFade), At: 0},
					{Color: color.Alpha(playedAlphaScale * edgeFade), At: 0.72},
					{Color: white.Alpha(playedAlphaScale * 0.95 * edgeFade), At: 1},
				},
			}, barW/2)
		} else {
			muted := p.Theme().Text.Alpha(unplayedAlphaScale * edgeFade)
			p.Shadow(rect, barW/2, 0, 0, 5.0, 0.4, p.Theme().Text.Alpha(unplayedAlphaScale*0.75*edgeFade))
			p.Fill(rect, muted, barW/2)
		}

		if peak > 0.04 {
			peakH := 2.5 + maxBarH*min(1, max(0, peak))
			dotY := max(r.Y+1, baseY-peakH-2.5)
			dotRect := ui.Rect{X: x, Y: dotY, W: barW, H: 1.8}
			dotColor := p.Theme().Text.Alpha(unplayedAlphaScale * 1.45 * edgeFade)
			if played {
				dotColor = color.Alpha(playedAlphaScale * 1.15 * edgeFade)
			}
			p.Shadow(dotRect, 0.9, 0, 0, 4.0, 0.4, dotColor.Alpha(0.75*float32(dotColor.A)/255))
			p.Fill(dotRect, dotColor, 0.9)
		}
	}

	if fraction > 0.06 && fraction < 0.96 {
		px := r.X + r.W*fraction
		edgeFade := float32(1)
		if fraction < 0.38 {
			t := fraction / 0.38
			edgeFade = 0.25 + 0.75*t*t
		}
		cursor := ui.Rect{X: px - 0.75, Y: r.Y + 2, W: 1.5, H: r.H - 3}
		p.Shadow(cursor, 0.75, 0, 0, 5.5, 0.8, color.Alpha(glowAlphaScale*1.1*edgeFade))
		p.Fill(cursor, white.Alpha(0.45*edgeFade), 0.75)
	}
}

func paintFluidAuroraWave(p *ui.Painter, r ui.Rect, levels []float32, fraction float32, phase float64, color ui.Color) {
	defer measurePerformance().finish("绘制/流体频谱")
	if r.W <= 0 || r.H <= 0 {
		return
	}
	midY := r.Y + r.H/2
	maxAmp := r.H * 0.44
	const samples = 44

	sampleEnergy := func(u float64, offset int) float64 {
		if len(levels) == 0 {
			return 0.12
		}
		idx := int(u*float64(len(levels)-1)) + offset
		if idx < 0 {
			idx = 0
		}
		if idx >= len(levels) {
			idx = len(levels) - 1
		}
		return float64(levels[idx])
	}

	buildRibbon := func(freq, speed, phaseShift, ampScale float64, bandOffset int) (stroke, fill ui.Path) {
		pts := make([]ui.Point, samples+1)
		for i := range samples + 1 {
			u := float64(i) / float64(samples)
			env := math.Sin(math.Pi * u)
			energy := 0.14 + 0.86*sampleEnergy(u, bandOffset)
			y := float64(midY) + math.Sin(u*math.Pi*freq-phase*speed+phaseShift)*float64(maxAmp)*ampScale*env*energy
			pts[i] = ui.Point{X: r.X + float32(u)*r.W, Y: float32(y)}
		}
		stroke.MoveTo(pts[0].X, pts[0].Y)
		fill.MoveTo(pts[0].X, midY)
		fill.LineTo(pts[0].X, pts[0].Y)
		for i := 1; i < len(pts); i++ {
			mx := (pts[i-1].X + pts[i].X) / 2
			my := (pts[i-1].Y + pts[i].Y) / 2
			stroke.QuadTo(pts[i-1].X, pts[i-1].Y, mx, my)
			fill.QuadTo(pts[i-1].X, pts[i-1].Y, mx, my)
		}
		last := pts[len(pts)-1]
		stroke.LineTo(last.X, last.Y)
		fill.LineTo(last.X, last.Y)
		fill.LineTo(last.X, midY)
		fill.Close()
		return stroke, fill
	}

	p.Fill(ui.Rect{X: r.X, Y: midY - 0.5, W: r.W, H: 1}, p.Theme().Text.Alpha(0.10), 0.5)

	backStroke, backFill := buildRibbon(4.5, 2.4, 1.3, 0.82, 4)
	frontStroke, frontFill := buildRibbon(6.0, 3.6, 0.0, 1.0, 0)

	p.FillPath(&backFill, p.Theme().Text.Alpha(0.06))
	p.StrokePath(&backStroke, 1.1, p.Theme().Text.Alpha(0.18))
	p.FillPath(&frontFill, p.Theme().Text.Alpha(0.09))
	p.StrokePath(&frontStroke, 1.5, p.Theme().Text.Alpha(0.28))

	playedW := r.W * min(1, max(0, fraction))
	if playedW > 0.5 {
		p.Clip(ui.Rect{X: r.X, Y: r.Y, W: playedW, H: r.H}, 0, func() {
			p.FillPathGradient(&backFill, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(0.32), At: 0},
					{Color: color.Alpha(0.06), At: 1},
				},
			})
			p.StrokePath(&backStroke, 1.25, color.Alpha(0.55))

			p.FillPathGradient(&frontFill, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(0.48), At: 0},
					{Color: color.Alpha(0.10), At: 1},
				},
			})
			p.StrokePathGradient(&frontStroke, 1.85, ui.LinearGradient{
				Angle: 90,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(0.85), At: 0},
					{Color: white.Alpha(0.92), At: 0.78},
					{Color: color, At: 1},
				},
			})
		})
	}

	if fraction > 0 && fraction < 1 {
		px := r.X + playedW
		p.Fill(ui.Rect{X: px - 4, Y: midY - 4, W: 8, H: 8}, color.Alpha(0.35), 4)
		p.Fill(ui.Rect{X: px - 2, Y: midY - 2, W: 4, H: 4}, white.Alpha(0.95), 2)
	}
}

func paintMediaBars(p *ui.Painter, r ui.Rect, levels []float32, bandsPerBar int, fraction float32, color ui.Color) {
	defer measurePerformance().finish("绘制/频谱")
	bars := float32(len(levels) / bandsPerBar)
	step := r.W / bars
	played, remaining := color.Alpha(0.88), color.Alpha(0.30)
	if color == islandThemes[themeLight].Accent || color == islandThemes[themeDark].Accent {
		remaining = p.Theme().Text.Alpha(0.17)
	}
	for i := 0; i < len(levels); i += bandsPerBar {
		x := float32(i / bandsPerBar)
		level := levels[i]
		for _, band := range levels[i+1 : i+bandsPerBar] {
			level = max(level, band)
		}
		height := float32(5) + 17*level
		fill := remaining
		if (x+0.5)/bars <= fraction {
			fill = played
		}
		p.Fill(ui.Rect{X: r.X + x*step + 1, Y: r.Y + (r.H-height)/2, W: max(0, step-2), H: height}, fill, 2)
	}
}
