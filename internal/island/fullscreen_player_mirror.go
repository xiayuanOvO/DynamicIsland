package island

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var waterMirror = lyricProgram("mirror", "Phase", "FontSize")

func (p *fullscreenPlayer) mirrorLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	line, ok := l.lines.LineAt(l.index)
	width := min(w*0.84, h*1.65)
	size := min(width*0.078, h*0.083, 100)
	horizon := min(h*0.50, max(h*0.38, (h-98)*0.59))
	depth := min(horizon*0.85, size*4.2)
	track, reduce := a.media.track, c.Preferences().ReduceMotion
	// Mirror the composed layer so wrapping, translations and word highlights stay in sync.
	lake := ui.Box(c.Key("lake")).Absolute().Left((w-width)/2).Top(horizon-depth).Size(width, depth*2)
	s := waterMirror()
	v := s.values(lake).Float(s.uniforms["FontSize"], size)
	lake.Effect(&animatedPlayerEffect{paint: func(p *ui.Painter) shader.Effect {
		phase := float32(playerPaintPhase(p, track, reduce))
		return s.Effect(shader.Options{Values: v.Float(s.uniforms["Phase"], phase)})
	}})
	lake.Children(func() {
		ui.Column(c.Key("shore")).Absolute().Bottom(depth + size*0.14).Width(width).AlignItems(ui.Center).Children(func() {
			if !ok || line.Text == "" {
				a.media.playerTitle(c, h)
				return
			}
			p.currentLyric(c, line, l, width, size, ui.Center)
			a.playerTranslation(c, l.lines.TranslationAt(l.index), width, size, ui.Center, white)
		})
	})
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: 0.5, Y: horizon / h}
}
