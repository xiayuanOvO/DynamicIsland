package island

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// A layout places its own transport and returns the normalized background focus.
type playerLayout struct {
	id, name string
	render   func(*fullscreenPlayer, *ui.Context, *island, float32, float32) ui.Point
}

var playerLayouts []playerLayout

// Layouts render the transport, whose style menu reads this same registry.
func init() {
	playerLayouts = []playerLayout{
		{"split", "分栏歌词", (*fullscreenPlayer).splitLayout},
		{"lyrics", "纯歌词", (*fullscreenPlayer).lyricsLayout},
		{"center", "居中经典", (*fullscreenPlayer).centerLayout},
		{"focus", "聚焦歌词", (*fullscreenPlayer).focusLayout},
		{"vinyl", "黑胶轮播", (*fullscreenPlayer).vinylLayout},
		{"mirror", "水镜歌词", (*fullscreenPlayer).mirrorLayout},
		{"orbit", "星环律动", (*fullscreenPlayer).orbitLayout},
		{"panorama", "三联银幕", (*fullscreenPlayer).panoramaLayout},
		{"vanish", "歌词隧道", (*fullscreenPlayer).vanishLayout},
		{"atlas", "星图连线", (*fullscreenPlayer).atlasLayout},
		{"poster", "斜切海报", (*fullscreenPlayer).posterLayout},
		{"poem", "诗词映像", (*fullscreenPlayer).poemLayout},
	}
}

func playerLayoutIndex(id string) int {
	for i, l := range playerLayouts {
		if l.id == id {
			return i
		}
	}
	return 0
}

func (p *fullscreenPlayer) selectLayout(a *island, index int, now time.Time) {
	if p.layout == index {
		return
	}
	p.layout = index
	p.lastInput = now
	a.settings.PlayerLayout = playerLayouts[p.layout].id
	a.settingsSaveAt = now
	a.saveSettings()
}

func (m *islandMedia) playerTitle(c *ui.Context, h float32) {
	ui.Text(c, m.track.Title).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Center).FontSize(clamp32(h*0.036, 20, 40)).FontWeight(700).TextColor(white).TextShadow(0, 2, 10, ink)
	if m.track.Artist != "" {
		ui.Text(c, m.track.Artist).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Center).FontSize(clamp32(h*0.021, 14, 23)).TextColor(white.Alpha(0.8)).TextShadow(0, 1, 6, ink)
	}
}

func (p *fullscreenPlayer) centerLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	width := min(w-40, 880)
	size := min(h*0.29, w*0.42, 360)
	center := max(size/2, min(h*0.39, (h-166)*0.48))
	l := a.playerLyrics(c)
	ui.Column(c.Key("info")).Absolute().Top(center - size/2).Left((w - width) / 2).Width(width).AlignItems(ui.Center).Gap(6).Children(func() {
		p.cover(c.Key("art"), &a.media, size).Margin(0, 0, 10)
		a.media.playerTitle(c, h)
		if line, ok := l.lines.LineAt(l.index); ok && line.Text != "" {
			ui.Column(c.Key("current")).Margin(12, 0, 0).Width(width).Children(func() {
				fontSize := clamp32(h*0.032, 18, 34)
				p.currentLyric(c, line, l, width, fontSize, ui.Center)
				a.playerTranslation(c, l.lines.TranslationAt(l.index), width, fontSize, ui.Center, white)
			})
		}
	})
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: 0.5, Y: center / max(1, h)}
}

func (p *fullscreenPlayer) splitLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	if w < 760 && len(l.lines) > 0 {
		return p.stackedLyrics(c, a, w, h, l, true)
	}
	span := min(w*0.80, 1500)
	leftW := span * 0.42
	rightW := span * 0.50
	if w < 760 {
		leftW = min(w-40, 440)
	}
	size := min(leftW*0.93, h*0.50, 540)
	spaceBelow := float32(184)
	if len(l.lines) == 0 {
		spaceBelow = 232
	}
	centerY := min(h*0.50, h-size/2-spaceBelow)
	top := max(44, centerY-size/2)
	left := ui.Column(c.Key("split-info")).Absolute().Width(leftW).Top(top).Gap(6).AlignItems(ui.Center)
	target := float32(0)
	if len(l.lines) > 0 {
		target = 1
	}
	split := left.Animate("split", target, 350*time.Millisecond)
	x := (w-leftW)/2 - split*span*0.28
	left.Left(x).Children(func() {
		p.cover(c.Key("art"), &a.media, size).Margin(0, 0, 8)
		if len(l.lines) == 0 {
			a.media.playerTitle(c, min(640, h))
		} else {
			title := a.media.track.Title
			if a.media.track.Artist != "" {
				title += " · " + a.media.track.Artist
			}
			ui.Text(c, title).Width(size).SingleLine().Ellipsis("…").TextAlign(ui.Center).FontSize(clamp32(h*0.018, 14, 19)).FontWeight(550).TextColor(white.Alpha(0.84)).TextShadow(0, 1, 4, ink.Alpha(0.4))
		}
		// Leave room for the style button beside the centered transport on short displays.
		p.transport(c, a, max(216, size*0.91), true)
	})
	if len(l.lines) > 0 {
		// Both columns share one visual baseline, independent of control opacity.
		boxH := min(h*0.80, (top+size/2-40)/0.43)
		box := ui.Rect{X: w/2 + span*0.018, Y: top + size/2 - boxH*0.43, W: rightW, H: boxH}
		p.scrollingLyrics(c, a, l, box, ui.Start, clamp32(min(h*0.041, rightW*0.066), 22, 52), split)
	}
	return ui.Point{X: (x + leftW/2) / w, Y: (top + size/2) / h}
}

func (p *fullscreenPlayer) lyricsLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	if len(l.lines) > 0 {
		return p.stackedLyrics(c, a, w, h, l, false)
	}
	width := min(w-40, 940)
	ui.Column(c.Key("title-only")).Absolute().Left((w - width) / 2).Top(h * 0.4).Width(width).Gap(8).Children(func() { a.media.playerTitle(c, h) })
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: 0.5, Y: 0.43}
}

func (p *fullscreenPlayer) stackedLyrics(c *ui.Context, a *island, w, h float32, l playerLyricState, withCover bool) ui.Point {
	title := a.media.track.Title
	if a.media.track.Artist != "" {
		title += " · " + a.media.track.Artist
	}
	headerW := min(860, w-240)
	x := (w - headerW) / 2
	if w < 620 {
		x = 18
		headerW = w - 100
	}
	ui.Row(c.Key("track-header")).Absolute().Left(x).Top(18).Width(headerW).Height(44).Gap(10).Center().Children(func() {
		if withCover {
			p.cover(c.Key("thumb"), &a.media, 40)
		}
		ui.Text(c, title).MinWidth(0).SingleLine().Ellipsis("…").FontSize(clamp32(h*0.018, 14, 20)).FontWeight(550).TextColor(white.Alpha(0.85)).TextShadow(0, 1, 5, ink)
	})
	width := min(w-40, 1120)
	box := ui.Rect{X: (w - width) / 2, Y: 72, W: width, H: max(1, h-196)}
	align := ui.Center
	if withCover {
		align = ui.Start
	}
	p.scrollingLyrics(c, a, l, box, align, clamp32(min(h*0.058, width*0.066), 20, 66), 1)
	p.transport(c, a, min(w-40, 560), false)
	return ui.Point{X: 0.5, Y: (box.Y + box.H*0.43) / h}
}
