package island

import (
	"math"

	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

// Reserve the lower part of the stage for two lyric rows and a translation.
func (p *fullscreenPlayer) stageCaption(c *ui.Context, a *island, l playerLyricState, w, h, top float32) {
	width := min(w*0.88, h*1.6)
	size := clamp32(min(width*0.066, (h-110-top)*0.25), 14, 76)
	ui.Column(c.Key("caption")).Absolute().Left((w - width) / 2).Top(top).Width(width).Gap(4).Children(func() {
		if line, ok := l.lines.LineAt(l.index); ok && line.Text != "" {
			p.currentLyric(c, line, l, width, size, ui.Center)
			a.playerTranslation(c, l.lines.TranslationAt(l.index), width, size, ui.Center, white)
		} else {
			a.media.playerTitle(c, h)
		}
	})
	p.transport(c, a, min(w-40, 560), false)
}

func playerPaintPhase(p *ui.Painter, track nowplaying.Track, reduce bool) float64 {
	if reduce {
		return 0
	}
	pos := track.Elapsed(p.Now())
	if track.Playing && track.Rate > 0 && (track.Duration <= 0 || pos < track.Duration) {
		p.AnimationFrameRate(30)
	}
	return pos
}

func (p *fullscreenPlayer) orbitLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	track, reduce := a.media.track, c.Preferences().ReduceMotion
	stage := max(1, h-110)
	d := min(stage*0.64, w*0.84)
	cy := stage * 0.37
	tones := rimGlowPalette(a.media.artworkColor, true)
	ui.Box(c.Key("halo")).Absolute().Left((w-d)/2).Top(cy-d/2).Size(d, d).Draw(func(g *ui.Painter, r ui.Rect) {
		phase := playerPaintPhase(g, track, reduce)
		x, y := r.X+r.W/2, r.Y+r.H/2
		const ticks = 160
		// Mirror the bands across the vertical axis so both ends meet without a seam.
		bands := smoothWaveSamples(p.orbitBars, ticks/2+1)
		var rim ui.Path
		rim.Circle(x, y, d*0.323)
		g.StrokePath(&rim, max(1, d*0.0016), tones[1].Mix(white, 0.55).Alpha(0.52))
		for i := range ticks {
			angle := 2 * math.Pi * float64(i) / ticks
			s, co := math.Sincos(angle)
			dx, dy := float32(s), -float32(co)
			wave := float32(0.5 + 0.3*math.Sin(5*angle-2*phase) + 0.2*math.Sin(9*angle+3*phase))
			level := bands[min(i, ticks-i)]
			inner := d * 0.338
			outer := inner + d*(0.014+wave*0.036+0.098*level)
			tint := tones[0].Mix(tones[2], (1+dx)/2).Mix(white, 0.24+wave*0.41)
			ray := [][2]float32{{x + dx*inner, y + dy*inner}, {x + dx*outer, y + dy*outer}}
			// Painter.Line only supports axis-aligned strokes.
			g.StrokePolyline(ray, max(2, d*0.011), tint.Alpha(0.08+level*0.12))
			g.StrokePolyline(ray, max(1, d*0.0046), tint.Alpha(0.68+wave*0.32))
		}
	})
	side := d * 0.62
	p.cover(c.Key("core"), &a.media, side).Absolute().Left((w - side) / 2).Top(cy - side/2).Radius(side / 2)
	p.stageCaption(c, a, a.playerLyrics(c), w, h, cy+d*0.54)
	return ui.Point{X: 0.5, Y: cy / h}
}

func (p *fullscreenPlayer) panoramaLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	track, reduce := a.media.track, c.Preferences().ReduceMotion
	stage := max(1, h-110)
	width := min(w*0.83, stage*1.72)
	height := width * 0.345
	cy := stage * 0.37
	art := a.media.artwork
	if p.art.cover != nil {
		art = p.art.cover
	}
	tones := rimGlowPalette(a.media.artworkColor, true)
	// The three apertures share one image plane, including the gaps between panels.
	screen := ui.Box(c.Key("screen")).Absolute().Left((w-width)/2).Top(cy-height/2).Size(width, height).Label("专辑封面")
	screen.Draw(func(g *ui.Painter, r ui.Rect) {
		phase := playerPaintPhase(g, track, reduce)
		sway := float32(math.Sin(phase * 0.9))
		offset := float32(math.Sin(phase*0.22)) * height * 0.15
		plane := ui.Rect{X: r.X, Y: r.Y - height*0.15 + offset, W: width, H: height * 1.3}
		for i := -1; i <= 1; i++ {
			side := float32(i)
			pw, ph := width*0.42, height
			if i != 0 {
				pw = width * 0.28
				ph *= 0.76 + side*0.08*sway
			}
			panel := ui.Rect{X: r.X + (width-pw)/2 + side*width*0.36, Y: r.Y + (height-ph)/2, W: pw, H: ph}
			if art == nil {
				if i != 0 {
					g.FillGradient(panel, ui.LinearGradient{From: tones[0].Alpha(0.48), To: tones[2].Alpha(0.48), Angle: 90 + side*65}, 5)
				}
				continue
			}
			g.Clip(panel, 5, func() { g.Image(art, plane, ui.Cover) })
		}
	})
	if art == nil {
		screen.Children(func() {
			panel := ui.Box(c.Key("center")).Absolute().Left(width*0.29).Top(0).Size(width*0.42, height).Radius(5).Clip()
			a.media.populateCover(c, panel, height)
		})
	}
	p.stageCaption(c, a, a.playerLyrics(c), w, h, cy+height*0.61)
	return ui.Point{X: 0.5, Y: cy / h}
}

func (p *fullscreenPlayer) vanishLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	line, ok := l.lines.LineAt(l.index)
	if !ok || line.Text == "" {
		p.stageCaption(c, a, l, w, h, h*0.4)
		return ui.Point{X: 0.5, Y: 0.43}
	}
	stage := max(1, h-110)
	width := min(w*0.88, h*1.68)
	size := min(width*0.072, stage*0.105, 96)
	cy := stage * 0.73
	shift := float32(0)
	if l.playing && a.media.track.Rate > 0 && !c.Preferences().ReduceMotion && l.index > 0 {
		shift = float32(math.Pow(max(0, 1-(l.pos-line.At)/0.48), 3))
		if shift > 0 {
			c.AnimationFrame()
		}
	}
	// Older lines converge toward the vanishing point above the current lyric.
	for i := 1; i <= 6; i++ {
		row, ok := l.lines.LineAt(l.index - i)
		if !ok || row.Text == "" {
			continue
		}
		depth := float32(i) - shift
		scale := 1 / (1 + 0.52*depth)
		y := cy - stage*0.79*(1-scale)
		box := ui.Box(c.Key(i)).Absolute().Left((w-width)/2).Top(y-size*0.7).Size(width, size*1.4).Center()
		// Inline transforms keep the paragraph raster size fixed without six
		// offscreen layers. Ellipses lie outside the span, so scale those rows
		// as a whole to keep their center aligned.
		if p.scene.accelerated && shift > 0 {
			natural, _ := c.MeasureText(0, ui.Span{Text: row.Text, Size: size, Weight: 600})
			if natural <= width {
				// Each depth starts at the previous slot's resting size.
				base := 1 / (1 + 0.52*float32(i-1))
				box.Scale(base, base)
				box.Children(func() {
					ui.Text(c, "").Width(width).SingleLine().TextAlign(ui.Center).FontSize(size).FontWeight(600).TextColor(white.Alpha(scale * scale)).Children(func() {
						ui.Text(c, row.Text).Scale(scale/base, scale/base)
					})
				})
				continue
			}
		}
		p.scaleLyricRow(c, box, scale, 0.5, shift > 0)
		box.Opacity(scale * scale).Children(func() {
			ui.Text(c, row.Text).Width(width).SingleLine().Ellipsis("…").TextAlign(ui.Center).FontSize(size).FontWeight(600).TextColor(white)
		})
	}
	// The fade renders in a local layer. Its nested blurs must not carry
	// those bounds into the first frame painted in window coordinates.
	key := "foreground"
	if 1-shift < 1 {
		key = "fading-foreground"
	}
	ui.Column(c.Key(key)).Absolute().Left((w-width)/2).Top(cy-size*2+shift*size).Size(width, size*4).Justify(ui.Center).Opacity(1 - shift).Children(func() {
		p.currentLyric(c, line, l, width, size, ui.Center)
		a.playerTranslation(c, l.lines.TranslationAt(l.index), width, size, ui.Center, white)
	})
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: 0.5, Y: cy / h}
}
