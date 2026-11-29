package island

import (
	"context"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"dynamicisland/internal/lyrics"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	lyricTransitionSlide = iota
	lyricTransitionFade
	lyricTransitionZoom
	lyricTransitionNone
)

const (
	lyricTransitionDuration     = 240 * time.Millisecond
	lyricOverlayHeight          = 120
	lyricOverlayBilingualHeight = 144
	lyricEmptyRetryTTL          = 2 * time.Minute
	lyricDefaultFontSize        = 21
	lyricMinFontSize            = 16
	lyricMaxFontSize            = 28
	lyricScrollDelay            = 500 * time.Millisecond
	lyricScrollHold             = 250 * time.Millisecond
	lyricScrollMaxRate          = 280 // DIPs per second
)

type lyricStyle struct {
	FontSize int       `json:"fontSize,omitempty"`
	Color    *ui.Color `json:"color,omitempty"`
}

func (s lyricStyle) fontSize() int {
	if s.FontSize == 0 {
		return lyricDefaultFontSize
	}
	return s.FontSize
}

func (s lyricStyle) highlightColor() ui.Color {
	if s.Color == nil {
		return white
	}
	return *s.Color
}

type lyricCacheEntry struct {
	lines      lyrics.Lines
	retryAfter time.Time
}

type lyricOverlay struct {
	win             *mygo.Window
	cache           map[lyrics.Song]lyricCacheEntry
	offsets         map[string]float64
	diskCache       lyrics.Cache
	loadLyrics      func(context.Context, string, lyrics.Song) (lyrics.Lines, bool)
	dispatch        func(func())
	cacheVersion    uint64
	cacheBytes      int64
	cacheSizeErr    error
	cacheClearErr   error
	loading         bool
	song            lyrics.Song
	index           int
	rows            [3]string
	words           []lyrics.Word
	translation     string
	prevTranslation string
	showTranslation bool
	outgoing        string
	currentSince    time.Time
	lineEndsAt      time.Time
	sampledAt       time.Time
	sampledPos      float64
	playRate        float64
	lyricOffset     float64
	scroll          lyricScroll
	previousOffset  float32
	transitionAt    time.Time
	transition      int
	style           lyricStyle
	anchor          mygo.Rectangle
	side            dockSide
}

func (a *island) refetchCurrentLyrics() {
	if a.media.track.Title == "" {
		return
	}
	song := songForTrack(a.media.track)
	overlay := &a.lyrics
	if err := overlay.diskCache.Delete(song); err != nil {
		log.Printf("delete lyric cache: %v", err)
	}
	delete(overlay.cache, song)
	overlay.cacheVersion++
	overlay.loading = false
	overlay.index = -1
	overlay.rows = [3]string{}
	overlay.words = nil
	overlay.translation = ""
	overlay.prevTranslation = ""
	overlay.outgoing = ""
	overlay.transitionAt = time.Time{}
	a.refreshLyricCacheSize()
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) updateLyrics(c *ui.Context, frame islandFrame, width, height int) {
	overlay := &a.lyrics
	track := a.media.track
	now := c.Now()
	var song lyrics.Song
	index := -1
	var rows [3]string
	var words []lyrics.Word
	var translation string
	var anchor mygo.Rectangle
	var side dockSide
	var lineEndsAt time.Time
	var sampledAt time.Time
	var sampledPos, playRate, lyricOffset float64
	if !a.settings.HideLyrics && (a.win == nil || a.win.IsVisible()) && track.Playing && track.Title != "" && track.HasPosition() {
		song = lyrics.Song{
			Title: strings.TrimSpace(track.Title), Artist: strings.TrimSpace(track.Artist),
			Album: strings.TrimSpace(track.Album), Duration: math.Round(track.Duration),
		}
		entry, cached := overlay.cache[song]
		if cached && len(entry.lines) == 0 && !entry.retryAfter.IsZero() {
			if !now.Before(entry.retryAfter) {
				cached = false
			} else {
				c.After(entry.retryAfter.Sub(now))
			}
		}
		lines := entry.lines
		if !cached && !overlay.loading {
			overlay.loading = true
			folder := filepath.Join(filepath.Dir(a.statePath), "lyrics")
			version := overlay.cacheVersion
			loader := overlay.loadLyrics
			if loader == nil {
				loader = overlay.diskCache.Load
			}
			requestedAt := now
			go func() {
				lines, downloaded := loader(context.Background(), folder, song)
				displayLines := lines.Simplified()
				apply := func() {
					overlay.loading = false
					if version != overlay.cacheVersion {
						// An in-flight lookup can finish for playback without filling a cleared cache.
						if overlay.song != song {
							return
						}
					} else if downloaded {
						if err := overlay.diskCache.Save(song, lines); err != nil {
							log.Printf("cache lyrics: %v", err)
						} else if a.settingsWindow != nil {
							a.refreshLyricCacheSize()
						}
					}
					if overlay.cache == nil || len(overlay.cache) >= 32 {
						overlay.cache = make(map[lyrics.Song]lyricCacheEntry)
					}
					var retryAfter time.Time
					if len(displayLines) == 0 {
						retryAfter = requestedAt.Add(lyricEmptyRetryTTL)
					}
					overlay.cache[song] = lyricCacheEntry{lines: displayLines, retryAfter: retryAfter}
				}
				if overlay.dispatch != nil {
					overlay.dispatch(apply)
				} else if a.win != nil {
					a.win.Update(apply)
				} else {
					apply()
				}
			}()
		}
		if !a.expanded && frame.open == 0 && track.Rate > 0 {
			offset := a.lyricOffset(song)
			position := track.Elapsed(now) + offset
			var next float64
			rows, index, next = lines.Surrounding(position)
			if line, ok := lines.LineAt(index); ok {
				words = line.Words
			}
			sampledAt, sampledPos, playRate, lyricOffset = track.Sampled, track.Position, track.Rate, offset
			if a.settings.ShowLyricTranslation {
				translation = lines.TranslationAt(index)
			}
			if next > position && (track.Duration <= 0 || next <= track.Duration+max(0, offset)) {
				delay := (next - position) / track.Rate
				c.After(max(time.Millisecond, time.Duration(delay*float64(time.Second))))
			}
			if rows[1] != "" {
				end := track.Duration
				if next > position && (end <= 0 || next < end) {
					end = next
				}
				if end > 0 {
					// Anchor to the player sample so repainting alone does not change the deadline.
					lineEndsAt = track.Sampled.Add(time.Duration((end - (track.Position + offset)) / track.Rate * float64(time.Second)))
				}
				anchor = a.windowBounds(width, height)
				side = a.dock.side
			}
		}
	}
	transition := a.settings.LyricTransition
	transitionChanged := transition != overlay.transition
	styleChanged := overlay.style != a.settings.LyricStyle
	showTranslationChanged := overlay.showTranslation != a.settings.ShowLyricTranslation
	overlay.style = a.settings.LyricStyle
	overlay.showTranslation = a.settings.ShowLyricTranslation
	if transitionChanged {
		overlay.transition, overlay.transitionAt = transition, time.Time{}
	}
	overlay.sampledAt, overlay.sampledPos, overlay.playRate, overlay.lyricOffset = sampledAt, sampledPos, playRate, lyricOffset
	wordsChanged := len(words) != len(overlay.words) || (len(words) > 0 && (words[0] != overlay.words[0] || words[len(words)-1] != overlay.words[len(overlay.words)-1]))
	if song != overlay.song || index != overlay.index || rows != overlay.rows || translation != overlay.translation || wordsChanged {
		// Start from settled rows when advancing to the next visible line of the same song.
		if !transitionChanged && transition != lyricTransitionNone && !c.Preferences().ReduceMotion &&
			song == overlay.song && index == overlay.index+1 && overlay.rows[1] != "" && rows[1] != "" &&
			now.Sub(overlay.transitionAt) >= lyricTransitionDuration {
			overlay.outgoing, overlay.transitionAt = overlay.rows[0], now
			overlay.prevTranslation = overlay.translation
			overlay.previousOffset = overlay.scroll.offset(now)
		} else {
			overlay.outgoing, overlay.transitionAt = "", time.Time{}
			overlay.prevTranslation = ""
		}
		overlay.currentSince = now
		overlay.scroll = lyricScroll{}
		overlay.song, overlay.index, overlay.rows, overlay.words, overlay.translation = song, index, rows, words, translation
	} else if !transitionChanged && !styleChanged && !showTranslationChanged && anchor == overlay.anchor && side == overlay.side && lineEndsAt.Equal(overlay.lineEndsAt) {
		return
	}
	overlay.anchor, overlay.side, overlay.lineEndsAt = anchor, side, lineEndsAt

	// Window creation and movement happen after the island's frame is built.
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		var bounds mygo.Rectangle
		if overlay.rows[1] != "" && !a.settings.HideLyrics && a.win.IsVisible() && !a.expanded {
			display := a.dock.display
			if overlay.side == dockNone {
				display = mygo.Screen.DisplayMatching(overlay.anchor)
			}
			bilingual := overlay.showTranslation && (overlay.translation != "" || overlay.prevTranslation != "")
			bounds = lyricBoundsWithTranslation(overlay.anchor, display.WorkArea, overlay.side, overlay.style.fontSize(), bilingual)
		}
		a.placeOverlay(&overlay.win, bounds, "歌词", overlay.view)
	})
}

func lyricBounds(island, area mygo.Rectangle, side dockSide, fontSize int) mygo.Rectangle {
	return lyricBoundsWithTranslation(island, area, side, fontSize, false)
}

func lyricBoundsWithTranslation(island, area mygo.Rectangle, side dockSide, fontSize int, bilingual bool) mygo.Rectangle {
	const gap = 10
	width := min(436, area.Width)
	baseHeight := lyricOverlayHeight
	if bilingual {
		baseHeight = lyricOverlayBilingualHeight
	}
	height := min(int(math.Ceil(float64(baseHeight*fontSize)/lyricDefaultFontSize)), area.Height)
	x, y := island.X+(island.Width-width)/2, island.Y+island.Height+gap
	switch side {
	case dockLeft:
		x = max(area.X, island.X+island.Width+gap)
		width = min(width, area.X+area.Width-x)
	case dockRight:
		right := min(area.X+area.Width, island.X-gap)
		width = min(width, right-area.X)
		x = right - width
	default:
		x = min(max(x, area.X), area.X+area.Width-width)
		if y+height > area.Y+area.Height {
			y = island.Y - gap - height
		}
	}
	if side != dockNone {
		y = island.Y + (island.Height-height)/2
	}
	y = min(max(y, area.Y), area.Y+area.Height-height)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

func (o *lyricOverlay) view(c *ui.Context) {
	c.SetTheme(islandThemes[themeLight])
	c.Root().Background(ui.Transparent)
	align, originX := ui.Center, float32(0.5)
	if o.side == dockLeft {
		align, originX = ui.Start, 0
	} else if o.side == dockRight {
		align, originX = ui.End, 1
	}
	if c.Direction() == ui.RightToLeft {
		originX = 1 - originX
	}
	slide, fade, scale := float32(1), float32(1), float32(1)
	now := c.Now()
	reduceMotion := c.Preferences().ReduceMotion
	if !o.transitionAt.IsZero() && !reduceMotion && o.transition != lyricTransitionNone {
		elapsed := now.Sub(o.transitionAt)
		if elapsed < lyricTransitionDuration {
			progress := ui.EaseOut(max(0, float32(elapsed)/float32(lyricTransitionDuration)))
			switch o.transition {
			case lyricTransitionSlide:
				slide = progress
			case lyricTransitionFade:
				fade = 0.6 + 0.4*progress
			case lyricTransitionZoom:
				scale = 0.84 + 0.16*progress
			}
			c.AnimationFrame()
		}
	}

	const (
		inset         = 10
		currentWeight = 700
	)
	currentSize := float32(o.style.fontSize())
	fontScale := currentSize / lyricDefaultFontSize
	rowSpacing, adjacentHeight, currentHeight, extraLineHeight := 28*fontScale, 22*fontScale, 30*fontScale, 26*fontScale
	translationSize, translationHeight, translationGap := 14*fontScale, 20*fontScale, 2*fontScale
	translationBlock := translationHeight + translationGap
	adjacentSize, highlightColor := 14*fontScale, o.style.highlightColor()
	width, height := c.Size()
	textWidth := max(1, width-2*inset)
	lines := [4]string{o.outgoing, o.rows[0], o.rows[1], o.rows[2]}
	var translations [4]string
	if o.showTranslation {
		translations[1] = o.prevTranslation
		translations[2] = o.translation
	}
	opacity := [4]float32{1 - slide, 1, fade, slide}
	highlight := [4]float32{0, 1 - slide, slide, 0}
	activeHeight := [4]float32{adjacentHeight, currentHeight, currentHeight, adjacentHeight}
	var wraps [4]bool
	for i := 1; i <= 2; i++ {
		if lines[i] == "" || highlight[i] == 0 {
			continue
		}
		lineWidth, _ := c.MeasureText(0, ui.Span{Text: lines[i], Size: currentSize, Weight: currentWeight})
		if lineWidth > textWidth {
			activeHeight[i] += extraLineHeight
			wraps[i] = true
		}
		if translations[i] != "" {
			activeHeight[i] += translationBlock
		}
	}
	beforeSpacing := rowSpacing + (activeHeight[1]-currentHeight)/2
	afterSpacing := rowSpacing + (activeHeight[2]-currentHeight)/2
	// Move between the two layouts while reserving space for a wrapped current line.
	before := [4]float32{-beforeSpacing, 0, beforeSpacing, beforeSpacing + rowSpacing}
	after := [4]float32{-afterSpacing - rowSpacing, -afterSpacing, 0, afterSpacing}
	root := ui.Box(c.Key("lyrics")).Fill().Clip()
	marquee := ui.Local(root, "marquee", func() lyricMarquee { return lyricMarquee{} })
	root.Children(func() {
		for i, line := range lines {
			if line == "" || opacity[i] == 0 {
				continue
			}
			emphasis := highlight[i]
			rowHeight := adjacentHeight + (activeHeight[i]-adjacentHeight)*emphasis
			center := height/2 + before[i]*(1-slide) + after[i]*slide
			wrapped := wraps[i] && emphasis >= 0.6
			hasTrans := translations[i] != "" && emphasis > 0.01
			transExtra := float32(0)
			if translations[i] != "" {
				transExtra = translationBlock * emphasis
			}
			origRowHeight := max(adjacentHeight, rowHeight-transExtra)
			size, weight := adjacentSize+(currentSize-adjacentSize)*emphasis, 500+int((currentWeight-500)*emphasis)
			top, lineHeight := center-rowHeight/2, min(extraLineHeight, origRowHeight/2)
			style := func(e ui.Element) ui.Element {
				if i == 2 && scale != 1 {
					e = e.Scale(scale, scale).TransformOrigin(originX, 0.5)
				}
				return e.Absolute().Left(inset).Right(inset).Top(top).
					TextAlign(align).Opacity(opacity[i]).FontSize(size).FontWeight(weight).
					TextColor(white.Mix(highlightColor, emphasis).Alpha(0.58+0.42*emphasis)).
					TextShadow(0, 1, 4+2*emphasis, ink.Alpha(0.9+0.05*emphasis))
			}
			renderTranslation := func(origBottom float32) {
				if !hasTrans {
					return
				}
				transElem := ui.Text(c.Key(fmt.Sprintf("trans-%d", i)), translations[i]).
					Absolute().Left(inset).Right(inset).Top(origBottom+translationGap).Height(translationHeight).
					SingleLine().Ellipsis("…").TextAlign(align).
					Opacity(opacity[i]*emphasis).FontSize(translationSize).FontWeight(500).
					TextColor(white.Mix(highlightColor, 0.35).Alpha(0.84)).
					TextShadow(0, 1, 4, ink.Alpha(0.88))
				if i == 2 && scale != 1 {
					transElem.Scale(scale, scale).TransformOrigin(originX, 0.5)
				}
			}
			if wrapped && !reduceMotion {
				font := ui.Font{Family: c.Theme().Font, Size: currentSize, Weight: currentWeight, Lang: c.Locale()}
				marquee.split(line, textWidth, font, c.Direction())
				if marquee.tail != "" {
					tailWidth, _ := c.MeasureText(0, ui.Span{Text: marquee.tail, Size: size, Weight: weight})
					overflow := max(0, tailWidth-textWidth)
					var distance float32
					if i == 1 {
						distance = min(overflow, o.previousOffset)
					} else if !o.lineEndsAt.IsZero() {
						o.scroll.retarget(now, o.currentSince, o.lineEndsAt, overflow)
						distance = o.scroll.offset(now)
						if distance < overflow {
							if delay := o.scroll.start.Sub(now); delay > 0 {
								c.After(delay)
							} else {
								c.AnimationFrame()
							}
						}
					}
					x := -distance
					if marquee.rtl {
						x = distance - overflow
					}
					style(ui.Box(c.Key(i))).Height(2 * lineHeight).ClipX().Role(ui.RoleText).Label(line).Children(func() {
						ui.Text(c, marquee.first).FillWidth().NoWrap().FixedLineHeight(lineHeight).AccessHidden(true)
						ui.Text(c, marquee.tail).Absolute().Left(x).Top(lineHeight).Width(max(textWidth, tailWidth)).
							NoWrap().FixedLineHeight(lineHeight).AccessHidden(true)
					})
					renderTranslation(top + 2*lineHeight)
					continue
				}
			}
			if i == 2 && !reduceMotion && len(o.words) > 0 && !wrapped {
				pos := o.positionAt(now)
				lineW, _ := c.MeasureText(0, ui.Span{Text: line, Size: size, Weight: weight})
				lineW = min(textWidth, max(1, lineW))
				fillW := wordFillWidth(line, o.words, pos, func(s string) float32 {
					w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
					return w
				})
				if o.playRate > 0 && pos < o.words[len(o.words)-1].End {
					c.AnimationFrame()
				}
				startX := float32(0)
				if align == ui.Center {
					startX = max(0, (textWidth-lineW)/2)
				} else if align == ui.End {
					startX = max(0, textWidth-lineW)
				}
				baseColor := white.Alpha((0.36 + 0.14*emphasis) * opacity[i])
				activeColor := white.Mix(highlightColor, emphasis).Alpha(0.58 + 0.42*emphasis)
				style(ui.Box(c.Key(i))).Height(origRowHeight).Role(ui.RoleText).Label(line).Children(func() {
					ui.Text(c, line).Absolute().Left(startX).Top(0).Width(lineW).Height(origRowHeight).
						SingleLine().NoWrap().TextAlign(ui.Start).
						TextColor(baseColor).AccessHidden(true)
					if fillW > 0 {
						ui.Box(c.Key("word-fill")).Absolute().Left(startX).Top(0).Width(min(lineW, fillW)).Height(origRowHeight).
							ClipX().Children(func() {
							ui.Text(c, line).Absolute().Left(0).Top(0).Width(lineW).Height(origRowHeight).
								SingleLine().NoWrap().TextAlign(ui.Start).
								TextColor(activeColor).AccessHidden(true)
						})
					}
				})
				renderTranslation(top + origRowHeight)
				continue
			}
			text := style(ui.Text(c.Key(i), line))
			if wrapped {
				text.MaxLines(2).FixedLineHeight(lineHeight)
				renderTranslation(top + 2*lineHeight)
			} else {
				text.SingleLine()
				renderTranslation(top + origRowHeight)
			}
		}
	})
}

func (o *lyricOverlay) positionAt(now time.Time) float64 {
	pos := o.sampledPos + o.lyricOffset
	if !o.sampledAt.IsZero() && o.playRate > 0 {
		pos += max(0, now.Sub(o.sampledAt).Seconds()) * o.playRate
	}
	return pos
}

// wordFillWidth computes the exact horizontal pixel extent sung so far for a
// word-timed lyric line, using prefix measurements to preserve kerning.
func wordFillWidth(line string, words []lyrics.Word, position float64, measure func(string) float32) float32 {
	if len(words) == 0 || line == "" {
		return 0
	}
	if position <= words[0].Start {
		return 0
	}
	if position >= words[len(words)-1].End {
		return measure(line)
	}
	bytePos := 0
	for _, w := range words {
		nextPos := min(len(line), bytePos+len(w.Text))
		if position < w.Start {
			if bytePos == 0 {
				return 0
			}
			return measure(line[:bytePos])
		}
		if position < w.End {
			prevW := float32(0)
			if bytePos > 0 {
				prevW = measure(line[:bytePos])
			}
			nextW := measure(line[:nextPos])
			dur := w.End - w.Start
			ratio := float32(0)
			if dur > 0 {
				ratio = float32((position - w.Start) / dur)
			}
			return prevW + (nextW-prevW)*min(1, max(0, ratio))
		}
		bytePos = nextPos
	}
	return measure(line)
}

type lyricScroll struct {
	start, finish, deadline time.Time
	from, overflow          float32
}

func (s lyricScroll) offset(now time.Time) float32 {
	if s.finish.IsZero() || !now.After(s.start) {
		return s.from
	}
	if !now.Before(s.finish) {
		return s.overflow
	}
	progress := float32(now.Sub(s.start)) / float32(s.finish.Sub(s.start))
	return s.from + (s.overflow-s.from)*progress
}

func (s *lyricScroll) retarget(now, shownAt, deadline time.Time, overflow float32) {
	if deadline.Equal(s.deadline) && overflow == s.overflow {
		return
	}
	from := min(overflow, s.offset(now))
	fastest := time.Duration(float64(overflow-from) / lyricScrollMaxRate * float64(time.Second))
	// Shorten both reading pauses when there is little time at the maximum speed.
	spare := max(0, deadline.Sub(now)-fastest)
	var delay time.Duration
	if from == 0 {
		delay = min(spare/2, max(0, shownAt.Add(lyricScrollDelay).Sub(now)))
	}
	hold := min(lyricScrollHold, spare-delay)
	start := now.Add(delay)
	finish := start.Add(fastest + spare - delay - hold)
	*s = lyricScroll{start: start, finish: finish, deadline: deadline, from: from, overflow: overflow}
}

type lyricMarquee struct {
	line, first, tail string
	width             float32
	font              ui.Font
	direction         ui.Direction
	rtl               bool
}

func (m *lyricMarquee) split(line string, width float32, font ui.Font, direction ui.Direction) {
	if m.line == line && m.width == width && m.font == font && m.direction == direction {
		return
	}
	*m = lyricMarquee{line: line, width: width, font: font, direction: direction}
	layout := ui.ShapeRichTextWith([]ui.Span{{Text: line}}, font, ui.TextShape{Width: width, Direction: direction})
	lines := layout.Lines()
	if len(lines) <= 2 {
		return
	}
	// MyGo's line offsets are UTF-16. Split at the start of the second shaped line.
	offset := lines[1].Start
	for i, r := range line {
		if offset == 0 {
			m.first, m.tail = strings.TrimSpace(line[:i]), strings.TrimSpace(line[i:])
			m.rtl = lines[1].RTL
			return
		}
		offset -= utf16.RuneLen(r)
	}
}
