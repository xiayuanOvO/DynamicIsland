package island

import (
	"math"
	"strconv"
	"strings"
	"time"

	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

type playerLyricState struct {
	lines       lyrics.Lines
	index       int
	pos, offset float64
}

func (a *island) playerLyrics(c *ui.Context) playerLyricState {
	track := a.media.track
	if track.Title == "" || !track.HasPosition() {
		return playerLyricState{}
	}
	song := songForTrack(track)
	lines := a.playbackLines(c, song)
	for len(lines) > 0 && strings.TrimSpace(lines[0].Text) == "" {
		lines = lines[1:]
	}
	offset := a.lyricOffset(song)
	pos := track.Elapsed(c.Now()) + offset
	_, index, next := lines.Surrounding(pos)
	if track.Playing && track.Rate > 0 && next > pos {
		c.After(time.Duration((next - pos) / track.Rate * float64(time.Second)))
	}
	return playerLyricState{lines: lines, index: index, pos: pos, offset: offset}
}

func (p *fullscreenPlayer) currentLyric(c *ui.Context, line lyrics.Line, pos float64, width, size float32, align ui.Align, playing bool) {
	var rows []cachedWordRow
	if len(line.Words) > 0 && !c.Preferences().ReduceMotion {
		rows = p.words.ensure(c, line.Text, line.Words, width, size, 600, true, c.Direction())
		// Word layout supports two rows. Longer text uses the native line clamp.
		for _, row := range rows {
			if n := len(row.spans); n == 0 || row.spans[n-1].endX > width+1 {
				rows = nil
				break
			}
		}
	}
	if len(rows) == 0 {
		ui.Text(c, line.Text).Width(width).MaxLines(2).Ellipsis("…").TextAlign(align).FontSize(size).FontWeight(600).TextColor(white).TextShadow(0, 1, 5, ink.Alpha(0.34))
		return
	}
	rowH := size * 1.32
	ui.Box(c.Key("words")).Width(width).Height(rowH * float32(len(rows))).FontSize(size).FontWeight(600).Role(ui.RoleText).Label(line.Text).Children(func() {
		for i, row := range rows {
			renderCachedWordRow(c, strconv.Itoa(i), row, pos, float32(i)*rowH, rowH, width, align, white.Alpha(0.54), white, white)
		}
	})
	if playing && pos < line.Words[len(line.Words)-1].End {
		c.After(time.Second / 24)
	}
}

func (p *fullscreenPlayer) scrollingLyrics(c *ui.Context, a *island, l playerLyricState, box ui.Rect, align ui.Align, size, opacity float32) {
	defer measurePerformance().finish("构建/全屏滚动歌词")
	p.lyricArea = box
	viewport := ui.Box(c.Key("lyric-viewport")).Absolute().Left(box.X).Top(box.Y).Size(box.W, box.H).Clip().Opacity(opacity).
		MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{At: 0, Color: ui.Transparent}, {At: 0.15, Color: white}, {At: 0.83, Color: white}, {At: 1, Color: ui.Transparent},
		}})
	target := float32(max(l.index, 0))
	focus := viewport.Animate("line", target, 400*time.Millisecond)
	// A seek should not fly through an entire verse.
	if math.Abs(float64(focus-target)) > 2 {
		focus = viewport.Jump("line", target)
	}
	pitch := size * 2.30
	anchor := box.H * 0.43
	first := max(0, int(focus-anchor/pitch)-1)
	last := min(len(l.lines), int(focus+(box.H-anchor)/pitch)+2)
	track := a.media.track
	origin := float32(0)
	if align == ui.Center {
		origin = 0.5
	}
	viewport.Children(func() {
		for i := first; i < last; i++ {
			line := l.lines[i]
			if strings.TrimSpace(line.Text) == "" {
				continue
			}
			y := anchor + (float32(i)-focus)*pitch
			if y < -pitch/2 || y > box.H+pitch/2 {
				continue
			}
			ctx := c.Key(i)
			var row ui.Element
			if track.CanSeek() {
				row = ui.ButtonBase(ctx).Label(line.Text).Cursor(ui.CursorPointer)
				if row.Clicked() {
					position := max(0, min(track.Duration, line.At-l.offset))
					a.media.scrub = position
					a.requestMedia(nowplaying.Command{Action: nowplaying.Seek, Source: track.Source, Position: position})
				}
			} else {
				row = ui.Box(ctx)
			}
			distance := float32(math.Abs(float64(float32(i) - focus)))
			emphasis := max(0, 1-distance)
			alpha := max(0.20, 1/(1+distance*1.45))
			if l.index < 0 {
				alpha *= 0.65
			}
			if track.CanSeek() && row.Hovered() {
				alpha = max(alpha, 0.86)
			}
			row.Absolute().Left(0).Top(y-pitch/2).Size(box.W, pitch).Center().Opacity(alpha).Children(func() {
				scale := 0.94 + 0.06*emphasis
				ui.Box(c.Key("line")).Width(box.W).Height(pitch).Center().Scale(scale, scale).TransformOrigin(origin, 0.5).Children(func() {
					if i == l.index {
						p.currentLyric(c, line, l.pos, box.W, size, align, track.Playing)
					} else {
						ui.Text(c, line.Text).Width(box.W).MaxLines(2).Ellipsis("…").TextAlign(align).FontSize(size).FontWeight(600).TextColor(white).TextShadow(0, 1, 4, ink.Alpha(0.22))
					}
				})
			})
		}
	})
}
