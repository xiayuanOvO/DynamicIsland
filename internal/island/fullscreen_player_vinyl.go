package island

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

func (p *fullscreenPlayer) vinylLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	track := a.media.track
	reduce := c.Preferences().ReduceMotion
	motion := track.Playing && track.Rate > 0 && !reduce
	cy := max(h*0.32, min(h*0.46, (h-100)*0.5))
	diameter := min(w*0.55, cy*1.86)
	cx := w * 0.17
	radial := diameter/2 + w*0.06
	width := w*0.94 - cx - radial
	size := min(width*0.092, cy*0.126, 70)
	cover := a.media.artwork
	if p.art.cover != nil {
		cover = p.art.cover
	}
	disc := ui.Box(c.Key("record")).Absolute().Left(cx-diameter/2).Top(cy-diameter/2).Size(diameter, diameter).Center().Label("专辑封面")

	disc.Children(func() {
		ui.Box(c.Key("grooves")).Absolute().Size(diameter, diameter).Cache().Draw(func(g *ui.Painter, r ui.Rect) {
			drawVinylSurface(g, r, g.Accelerated())
		})
		d := diameter * 0.59
		art := ui.Box(c.Key("label")).Absolute().Left((diameter-d)/2).Top((diameter-d)/2).Size(d, d).Center()
		if cover == nil {
			a.media.populateCover(c, art.Radius(d/2).Clip(), d)
		} else {
			// Crop once per cover. Rotating a clipped element would rasterize the mask every frame.
			type recordLabel struct {
				source    ui.ImageSource
				canvas    *ui.Canvas
				angle     float64
				lastPaint time.Time
			}
			label := ui.Local(art, "label", func() recordLabel { return recordLabel{} })
			art.Draw(func(painter *ui.Painter, r ui.Rect) {
				if label.source != cover {
					w, h := ui.ImageSize(cover)
					side := min(w, h)
					label.source = cover
					label.canvas = ui.NewCanvas(int(side), int(side))
					label.canvas.Draw(painter, func(cp *ui.Painter) {
						box := ui.Rect{W: side, H: side}
						cp.Clip(box, side/2, func() { cp.Image(cover, box, ui.Cover) })
					})
				}
				// Media position can jump on resync or seek. Only elapsed paint time turns the record.
				if motion {
					now := painter.Now()
					interval := a.settings.waveFrameInterval()
					if label.lastPaint.IsZero() {
						label.lastPaint = now
					}
					// Background and lyric repaints must not advance a capped record early.
					if elapsed := now.Sub(label.lastPaint); elapsed >= interval {
						label.angle = math.Mod(label.angle+elapsed.Seconds()*12*track.Rate, 360)
						label.lastPaint = now
					}
					if interval == 0 {
						painter.AnimationFrame()
					} else {
						painter.After(interval - now.Sub(label.lastPaint))
					}
				} else {
					label.lastPaint = time.Time{}
				}
				painter.Transform(ui.Rotation(float32(label.angle)), r.X+r.W/2, r.Y+r.H/2, func() {
					painter.Image(label.canvas.Bitmap(), r, ui.Cover)
				})
			})
		}
		hole := diameter * 0.043
		ui.Box(c.Key("spindle")).Absolute().Left((diameter-hole)/2).Top((diameter-hole)/2).Size(hole, hole).Radius(hole/2).Background(ui.Hex("#101015")).Border(1.5, white.Alpha(0.56))
	})
	line, ok := l.lines.LineAt(l.index)
	if !ok || line.Text == "" {
		ui.Column(c.Key("record-title")).Absolute().Left(cx + radial).Top(cy - h*0.045).Width(width).Gap(8).Children(func() { a.media.playerTitle(c, h) })
	} else {
		// Keep the type horizontal. Only the line starts follow the edge of the record.
		pitch := size * 1.48
		gap := size * 0.57
		rowHeight := size * 4
		if a.settings.ShowLyricTranslation && l.lines.HasTranslation() {
			// The translation stops shrinking on small screens. Reserve its
			// full line below two lyric lines and center the group as a unit.
			translationSize := playerTranslationSize(size)
			rowHeight = max(rowHeight, size*3+translationSize*1.5)
			gap += translationSize * 0.8
		}
		offset := float32(0)
		if motion && l.index > 0 {
			offset = float32(math.Pow(max(0, 1-(l.pos-line.At)/0.36), 3))
			if offset > 0 {
				c.AnimationFrame()
			}
		}
		for i := -3; i <= 2; i++ {
			row, ok := l.lines.LineAt(l.index + i)
			if !ok || row.Text == "" {
				continue
			}
			slot := float32(i) + offset
			distance := max(slot, -slot)
			if distance >= 3 {
				continue
			}
			x := cx + radial - size*0.135*slot*slot
			y := cy + pitch*slot + gap*clamp32(slot, -1, 1)
			box := ui.Column(c.Key(l.index+i)).Absolute().Left(x).Top(y-rowHeight/2).Size(width, rowHeight).Justify(ui.Center).Gap(size * 0.10)
			// Scale around the left edge during the handoff without remeasuring each frame.
			emphasis := max(0, 1-distance)
			const neighborScale = 0.72
			scale := neighborScale + (1-neighborScale)*emphasis
			if i != 0 {
				scale /= neighborScale
				box.Opacity(0.24*min(2, 3-distance) + 0.52*emphasis)
			}
			// Nested blurs retain last frame's bounds. Separate layer-local
			// coordinates from window coordinates when the handoff ends.
			if i == 0 && p.scene.accelerated && scale != 1 {
				box.Key("incoming")
			}
			p.scaleLyricRow(c, box, scale, 0, offset > 0)
			box.Children(func() {
				if i == 0 {
					p.currentLyric(c, row, l, width, size, ui.Start)
					a.playerTranslation(c, l.lines.TranslationAt(l.index), width, size, ui.Start, white)
				} else {
					// Reserve room for the departing line at its largest scale.
					ui.Text(c, row.Text).Width(width * neighborScale).SingleLine().Ellipsis("…").FontSize(size * neighborScale).FontWeight(500).TextColor(white)
				}
			})
		}
	}
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: cx / w, Y: cy / h}
}
