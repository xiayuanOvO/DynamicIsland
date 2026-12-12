package island

import (
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"

	"dynamicisland/internal/lyrics"
	"github.com/egoist/mygo/ui"
)

type wordEffect string

const (
	wordDefault wordEffect = ""
	wordSustain wordEffect = "sustain"
	wordSilk    wordEffect = "silk"
	wordLens    wordEffect = "lens"
	wordPrism   wordEffect = "prism"
)

type playerWordOption struct {
	id   wordEffect
	name string
}

var playerWordEffects = []playerWordOption{
	{wordDefault, "布局默认"},
	{wordSustain, "长音辉光"},
	{wordSilk, "流绸"},
	{wordLens, "追焦"},
	{wordPrism, "棱镜"},
}

type playerLyricState struct {
	lines        lyrics.Lines
	index        int
	pos, offset  float64
	rate         float64
	playing      bool
	hideUpcoming bool
	effect       wordEffect
}

func (a *island) playerLyrics(c *ui.Context) playerLyricState {
	return a.playerLyricsForDisplay(c, true)
}

func (a *island) playerLyricsForDisplay(c *ui.Context, active bool) playerLyricState {
	track := a.media.track
	if track.Title == "" || !track.HasPosition() {
		return playerLyricState{}
	}
	song := songForTrack(track)
	var lines lyrics.Lines
	if active {
		lines = a.playbackLines(c, song)
	} else {
		lines = a.lyrics.cache[song].lines
	}
	for len(lines) > 0 && strings.TrimSpace(lines[0].Text) == "" {
		lines = lines[1:]
	}
	offset := a.lyricOffset(song)
	pos := track.Elapsed(c.Now()) + offset
	_, index, next := lines.Surrounding(pos)
	if active && track.Playing && track.Rate > 0 && next > pos {
		c.After(time.Duration((next - pos) / track.Rate * float64(time.Second)))
	}
	return playerLyricState{lines: lines, index: index, pos: pos, offset: offset, rate: track.Rate, playing: track.Playing, effect: a.settings.PlayerWordEffect}
}

func (a *island) playerTranslation(c *ui.Context, translation string, width, size float32, align ui.Align, color ui.Color) {
	a.playerTranslationText(c, translation, width, size, align, color).TextShadow(0, 1, 4, ink.Alpha(0.22))
}

func playerTranslationSize(size float32) float32 {
	return max(14, size*0.62)
}

func (a *island) playerTranslationText(c *ui.Context, translation string, width, size float32, align ui.Align, color ui.Color) ui.Element {
	if !a.settings.ShowLyricTranslation || translation == "" {
		return ui.Element{}
	}
	return ui.Text(c.Key("translation"), translation).Width(width).SingleLine().Ellipsis("…").TextAlign(align).
		FontSize(playerTranslationSize(size)).FontWeight(500).TextColor(color.Alpha(0.76))
}

func (p *fullscreenPlayer) currentLyric(c *ui.Context, line lyrics.Line, l playerLyricState, width, size float32, align ui.Align) {
	if !p.timedLyric(c, line, l, width, size, align, 600, white) {
		ui.Text(c, line.Text).Width(width).MaxLines(2).Ellipsis("…").TextAlign(align).FontSize(size).FontWeight(600).TextColor(white).TextShadow(0, 1, 5, ink.Alpha(0.34))
	}
}

// Leave the native line clamp to each layout when the timed text does not fit.
func (p *fullscreenPlayer) timedLyric(c *ui.Context, line lyrics.Line, l playerLyricState, width, size float32, align ui.Align, weight int, color ui.Color) bool {
	var rows []cachedWordRow
	if len(line.Words) > 0 && !c.Preferences().ReduceMotion {
		rows = p.words.ensure(c, line.Text, line.Words, width, size, weight, true, c.Direction())
		// Word layout supports two rows. Longer text uses the native line clamp.
		for _, row := range rows {
			if n := len(row.spans); n == 0 || row.spans[n-1].endX > width+1 {
				rows = nil
				break
			}
		}
	}
	if len(rows) == 0 {
		return false
	}
	// Avoid rasterizing a whole line of large shadows on the handoff frame.
	// Restore native shadows at one span per background tick, using playback
	// time so this never schedules extra frames or runs while paused.
	nativeSpans := len(line.Words)
	if p.scene.accelerated && l.effect == wordDefault {
		switch playerLayouts[p.layout].id {
		case "vinyl", "vanish":
			nativeSpans = int(max(0, l.pos-line.At) * 30)
		}
	}
	rowH := size * 1.32
	ui.Box(c.Key("words")).Width(width).Height(rowH * float32(len(rows))).FontSize(size).FontWeight(weight).Role(ui.RoleText).Label(line.Text).Children(func() {
		for i, row := range rows {
			if l.effect == wordSustain {
				el := ui.Box(c.Key(i)).Absolute().Left(0).Top(float32(i)*rowH).Size(width, rowH)
				style := ui.Span{Size: size, Weight: weight, Color: color}
				if playerLayouts[p.layout].id == "poem" {
					style.Font = poemFont
				}
				renderSustainedWords(c, el, row, l, align, style)
				continue
			}
			if l.hideUpcoming {
				// Keep the measured row width so revealing words never recenters it.
				visible, bytes := 0, 0
				for _, span := range row.spans {
					if span.start > l.pos {
						break
					}
					visible++
					bytes += len(span.text)
				}
				if visible == 0 {
					continue
				}
				row.spans = row.spans[:visible]
				row.text = row.text[:bytes]
			}
			if l.effect == wordDefault {
				// On Windows, blurring a DirectWrite text layer changes the
				// halo intensity. Keep the native glyph shadow for the active word.
				shadows := wordShadows{
					gpuGlow:     p.scene.accelerated && runtime.GOOS != "windows",
					groupedTail: max(0, len(row.spans)-nativeSpans),
				}
				nativeSpans = max(0, nativeSpans-len(row.spans))
				renderCachedWordRow(c, strconv.Itoa(i), row, l.pos, float32(i)*rowH, rowH, width, align, color.Alpha(0.54), color, color, shadows)
			} else {
				// Effect elements reuse keys such as "ink" within their own row.
				ui.Box(c.Key(i)).Absolute().Left(0).Top(float32(i)*rowH).Size(width, rowH).Children(func() {
					renderPlayerWordEffect(c, row, l, 0, rowH, width, align, color)
				})
			}
		}
	})
	if !l.playing || l.effect == wordSustain {
		return true
	}
	end := line.Words[len(line.Words)-1].End
	if l.effect == wordDefault {
		if l.pos < end {
			c.After(time.Second / 24)
		}
	} else if l.pos < end+wordRelease {
		c.After(time.Second / 30)
	}
	return true
}

// A seek acknowledgement can arrive after the first short word has ended.
// Keep the selected row ready, then let its sweep catch up on the media clock.
type wordSeek struct {
	line            *lyrics.Line
	sampled, last   time.Time
	preview, landed float64
}

func (s *wordSeek) display(l playerLyricState, index int, sampled, now time.Time, rate float64) playerLyricState {
	if s.line == nil {
		return l
	}
	if index >= len(l.lines) || s.line != &l.lines[index] {
		*s = wordSeek{}
		return l
	}
	start := s.line.Words[0].Start
	if s.landed == 0 {
		if sampled.Equal(s.sampled) || l.index != index {
			// Rapid seeks can share a sample or receive the previous
			// row's result. Advance only the latest selection meanwhile.
			if l.playing {
				s.preview += now.Sub(s.last).Seconds() * rate
			}
			s.last = now
			l.index, l.pos = index, max(start, s.preview)
			return l
		}
		s.preview = max(start, s.preview)
		if l.pos < start || math.Abs(l.pos-s.preview) > 0.5 {
			*s = wordSeek{}
			return l
		}
		s.landed = l.pos
	}
	if l.index == index && l.pos >= s.landed {
		// Ease back to the player clock from either side without rewinding.
		gap := s.preview - s.landed
		remaining := math.Abs(gap) - (l.pos-s.landed)*0.35
		if remaining > 0 {
			l.pos += math.Copysign(remaining, gap)
			return l
		}
	}
	*s = wordSeek{}
	return l
}

func (p *fullscreenPlayer) scrollingLyrics(c *ui.Context, a *island, l playerLyricState, box ui.Rect, align ui.Align, size, opacity float32) {
	defer measurePerformance().finish("构建/全屏滚动歌词")
	p.lyricArea = box
	track := a.media.track
	viewport := ui.Box(c.Key(songForTrack(track))).Absolute().Left(box.X).Top(box.Y).Size(box.W, box.H).Clip().Opacity(opacity).
		MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{At: 0, Color: ui.Transparent}, {At: 0.15, Color: white}, {At: 0.83, Color: white}, {At: 1, Color: ui.Transparent},
		}})
	pitch := size * 2.30
	// Keep a stable stride through gaps in a partially translated song.
	if a.settings.ShowLyricTranslation && l.lines.HasTranslation() {
		pitch = size * 3.8
	}
	type lyricScroll struct {
		playerLyricScroll
		words wordSeek
	}
	scroll := ui.Local(viewport, "scroll", func() lyricScroll { return lyricScroll{} })
	if scroll.seeking && !scroll.until.After(c.Now()) {
		scroll.words = wordSeek{}
	}
	scroll.update(c, viewport, l, track)
	viewport.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || ev.DY == 0 || p.menuOpen || p.volumeOpen {
			return false
		}
		scroll.browse(ev, pitch, float32(len(l.lines)-1))
		scroll.words = wordSeek{}
		p.lastInput = ev.Time
		return true
	})
	l = scroll.words.display(l, int(scroll.focus), track.Sampled, c.Now(), track.Rate)
	if l.effect == wordSustain && l.playing && l.rate > 0 && scroll.words.line != nil {
		// The seek preview may hold the first word or ease back to the
		// media clock. Let display own that time until playback catches up.
		c.AnimationFrame()
	}
	focus := scroll.focus
	anchor := box.H * 0.43
	first := max(0, int(focus-anchor/pitch)-1)
	last := min(len(l.lines), int(focus+(box.H-anchor)/pitch)+2)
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
					position := scroll.seek(c, a, l, i)
					scroll.words = wordSeek{}
					if len(line.Words) > 0 {
						scroll.words = wordSeek{line: &l.lines[i], sampled: track.Sampled, last: c.Now(), preview: position + l.offset}
						l.index, l.pos = i, line.Words[0].Start
					}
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
				content := ui.Column(c.Key("line")).Width(box.W).Height(pitch).Center()
				p.scaleLyricRow(c, content, scale, origin, emphasis > 0 && emphasis < 1)
				content.Children(func() {
					translation := l.lines.TranslationAt(i)
					if i == l.index {
						p.currentLyric(c, line, l, box.W, size, align)
						a.playerTranslation(c, translation, box.W, size, align, white)
						return
					}
					// Keep contrast on bright covers without blurring every new glyph
					// on the CPU when a row scrolls into view or changes scale.
					content.TextShadow(0, 1, 0, ink.Alpha(0.16))
					ui.Text(c, line.Text).Width(box.W).MaxLines(2).Ellipsis("…").TextAlign(align).FontSize(size).FontWeight(600).TextColor(white)
					a.playerTranslationText(c, translation, box.W, size, align, white)
				})
			})
		}
	})
}
