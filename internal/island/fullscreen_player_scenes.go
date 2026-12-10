package island

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

func (p *fullscreenPlayer) posterLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	phase := stagePhase(c, a)
	stage := max(1, h-110)
	width := min(w*0.83, stage*1.68)
	size := min(width*0.47, stage*0.73)
	x := (w - width) / 2
	cy := stage * 0.51
	tilt := float32(math.Sin(phase * 0.75))
	tones := rimGlowPalette(a.media.artworkColor, true)
	p.cover(c.Key("print"), &a.media, size).Absolute().Left(x + width - size).Top(cy - size*0.53).Rotate(10 + tilt*2)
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
		for i := range 47 {
			x := r.X + r.W*float32(i)/47
			v := float32(0.56 + 0.26*math.Sin(float64(i)*0.65+phase*3) + 0.18*math.Cos(float64(i)*2-phase))
			g.Line(x, r.Y+r.H*(1-v), x, r.Y+r.H, r.W/80, white.Alpha(0.8))
		}
	})
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: (x + width - size/2) / w, Y: cy / h}
}
