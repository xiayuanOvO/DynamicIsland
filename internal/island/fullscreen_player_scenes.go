package island

import (
	"fmt"
	"math"

	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

type posterCoverRotation struct {
	track  nowplaying.Track
	margin ui.Point
}

func (e *posterCoverRotation) EffectMargin() ui.Point { return e.margin }

func (e *posterCoverRotation) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, inset ui.Point) {
	phase := playerPaintPhase(p, e.track, false)
	w, h := content.Size()
	scale := p.Scale()
	r := ui.Rect{X: box.X - inset.X/scale, Y: box.Y - inset.Y/scale, W: float32(w) / scale, H: float32(h) / scale}
	angle := 10 + 2*float32(math.Sin(phase*0.75))
	p.Transform(ui.Rotation(angle), box.X+box.W/2, box.Y+box.H/2, func() {
		p.ImageRegion(content, ui.Rect{}, r, ui.ImageOptions{})
	})
}

func (p *fullscreenPlayer) posterLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	track, reduce := a.media.track, c.Preferences().ReduceMotion
	stage := max(1, h-110)
	width := min(w*0.83, stage*1.68)
	size := min(width*0.47, stage*0.73)
	x := (w - width) / 2
	cy := stage * 0.51
	tones := rimGlowPalette(a.media.artworkColor, true)
	cover := p.cover(c.Key("print"), &a.media, size).Absolute().Left(x + width - size).Top(cy - size*0.53)
	switch {
	case reduce:
		cover.Rotate(10)
	case track.Playing && track.Rate > 0:
		cover.Cache().Effect(&posterCoverRotation{track: track, margin: ui.Point{X: size * 0.12, Y: size * 0.12}})
	default:
		cover.Rotate(10 + 2*float32(math.Sin(track.Elapsed(c.Now())*0.75)))
	}
	row, ok := l.lines.LineAt(l.index)
	hasLyric := ok && row.Text != ""
	if hasLyric {
		ui.Text(c.Key("number"), fmt.Sprintf("%02d", l.index+1)).Absolute().Left(x).Top(cy - size*0.64).FontSize(size * 0.46).FontWeight(900).TextColor(white.Alpha(0.29)).Rotate(-7)
	}
	span := width * 0.81
	font := min(width*0.072, stage*0.094)
	ui.Column(c.Key("print-type")).Absolute().Left(x-width*0.025).Top(cy-font*1.6).Size(span+width*0.05, font*4).Padding(0, width*0.025).Justify(ui.Center).Rotate(-7).
		Gradient(ink.Alpha(0.84), tones[0].Mix(ink, 0.65).Alpha(0.89), 100).Children(func() {
		if !hasLyric {
			a.media.playerTitle(c, font*12)
			return
		}
		p.currentLyric(c, row, l, span, font, ui.Start)
		a.playerTranslation(c, l.lines.TranslationAt(l.index), span, font, ui.Start, white)
	})
	ui.Box(c.Key("bars")).Absolute().Left(x+width*0.04).Top(cy+size*0.47).Size(width*0.29, size*0.093).Rotate(-7).Draw(func(g *ui.Painter, r ui.Rect) {
		phase := playerPaintPhase(g, track, reduce)
		for i := range 47 {
			x := r.X + r.W*float32(i)/47
			v := float32(0.56 + 0.26*math.Sin(float64(i)*0.65+phase*3) + 0.18*math.Cos(float64(i)*2-phase))
			g.Line(x, r.Y+r.H*(1-v), x, r.Y+r.H, r.W/80, white.Alpha(0.8))
		}
	})
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: (x + width - size/2) / w, Y: cy / h}
}
