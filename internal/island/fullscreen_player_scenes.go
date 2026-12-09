package island

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

// Each scene places the same timed text and translation in its own coordinate space.
func (p *fullscreenPlayer) sceneText(c *ui.Context, a *island, l playerLyricState, width, size float32, align ui.Align) {
	line, ok := l.lines.LineAt(l.index)
	if !ok || line.Text == "" {
		a.media.playerTitle(c, size*12)
		return
	}
	p.currentLyric(c, line, l, width, size, align)
	a.playerTranslation(c, l.lines.TranslationAt(l.index), width, size, align, white)
}

func (p *fullscreenPlayer) atlasLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	phase := stagePhase(c, a)
	stage := max(1, h-110)
	width := min(w*0.94, stage*2.1)
	left := (w - width) / 2
	nodes := [5]ui.Point{{X: 0.08, Y: 0.40}, {X: 0.28, Y: 0.26}, {X: 0.5, Y: 0.45}, {X: 0.73, Y: 0.19}, {X: 0.93, Y: 0.4}}
	fraction := float32(0)
	line, ok := l.lines.LineAt(l.index)
	if next, found := l.lines.LineAt(l.index + 1); ok && found && next.At > line.At && !c.Preferences().ReduceMotion {
		fraction = clamp32(float32((l.pos-line.At)/(next.At-line.At)), 0, 1)
	}
	ui.Box(c.Key("sky")).Absolute().Left(left).Top(0).Size(width, stage).Draw(func(g *ui.Painter, r ui.Rect) {
		star := func(x, y, radius float32, color ui.Color) {
			g.Fill(ui.Rect{X: x - radius, Y: y - radius, W: radius * 2, H: radius * 2}, color, radius)
		}
		for i := range 76 {
			x := r.X + r.W*float32((i*73)%101)/101
			y := r.Y + r.H*float32((i*i*13+7*i)%103)/103
			star(x, y, 0.65+float32(i%3)*0.32, white.Alpha(0.26+0.19*float32(math.Sin(phase*1.4+float64(i)))))
		}
		for i, n := range nodes {
			x, y := r.X+r.W*n.X, r.Y+r.H*n.Y
			if i > 0 {
				prev := nodes[i-1]
				px, py := r.X+r.W*prev.X, r.Y+r.H*prev.Y
				g.StrokePolyline([][2]float32{{px, py}, {x, y}}, 1, white.Alpha(0.36))
				if i == 3 {
					tx, ty := px+(x-px)*fraction, py+(y-py)*fraction
					g.StrokePolyline([][2]float32{{px, py}, {tx, ty}}, 2, ui.Hex("#9afaff"))
					star(tx, ty, 7, ui.Hex("#8feeff").Alpha(0.3))
					star(tx, ty, 3, white)
				}
			}
			rad := max(2, min(r.W, r.H)*0.008)
			if i == 2 {
				rad *= 2
				star(x, y, rad*3.3, ui.Hex("#72dcff").Alpha(0.16))
				g.Line(x-rad*3, y, x+rad*3, y, 1, white)
				g.Line(x, y-rad*3, x, y+rad*3, 1, white)
			}
			star(x, y, rad, white)
		}
	})
	if ok && line.Text != "" {
		for i, n := range nodes {
			row, found := l.lines.LineAt(l.index + i - 2)
			if !found || i == 2 || row.Text == "" || (w < 640 && (i == 0 || i == 4)) {
				continue
			}
			size := clamp32(min(stage*0.038, width*0.021), 12, 28)
			span := width * 0.2
			y := stage*n.Y - size*1.95
			if i == 0 || i == 4 {
				y = stage*n.Y + size*0.65
				span = width * 0.14
			}
			ui.Text(c.Key(i), row.Text).Absolute().Left(left + width*n.X - span/2).Top(y).Width(span).SingleLine().Ellipsis("…").FontSize(size).TextAlign(ui.Center).TextColor(white.Alpha(0.68))
		}
	}
	span := width * 0.8
	ui.Column(c.Key("verse")).Absolute().Left((w - span) / 2).Top(stage * 0.60).Width(span).Children(func() {
		p.sceneText(c, a, l, span, min(span*0.086, stage*0.094), ui.Center)
	})
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: 0.5, Y: stage * 0.45 / h}
}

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
	if row, ok := l.lines.LineAt(l.index); ok && row.Text != "" {
		ui.Text(c.Key("number"), fmt.Sprintf("%02d", l.index+1)).Absolute().Left(x).Top(cy - size*0.64).FontSize(size * 0.46).FontWeight(900).TextColor(white.Alpha(0.29)).Rotate(-7)
	}
	span := width * 0.81
	font := min(width*0.072, stage*0.094)
	ui.Column(c.Key("print-type")).Absolute().Left(x-width*0.025).Top(cy-font*1.6).Size(span+width*0.05, font*4).Padding(0, width*0.025).Justify(ui.Center).Rotate(-7).
		Gradient(ink.Alpha(0.84), tones[0].Mix(ink, 0.65).Alpha(0.89), 100).Children(func() {
		p.sceneText(c, a, l, span, font, ui.Start)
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
