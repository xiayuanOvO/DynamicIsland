package island

import (
	"context"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"strings"
	"time"
	"unicode"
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
	wordLiftMinSeconds          = 0.32
	lyricTransitionDuration     = 520 * time.Millisecond
	lyricOverlayHeight          = 120
	lyricOverlayBilingualHeight = 144
	lyricEmptyRetryTTL          = 2 * time.Minute
	lyricDefaultFontSize        = 21
	lyricMinFontSize            = 16
	lyricMaxFontSize            = 28
	lyricMinLines               = 1
	lyricDefaultLines           = 3
	lyricMaxLines               = 5
	lyricMinGap                 = -28
	lyricDefaultGap             = 10
	lyricMaxGap                 = 60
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
	autoOffset float64
	lines      lyrics.Lines
	retryAfter time.Time
}

type lyricOverlay struct {
	alignment       lyricAlignment
	needsAudio      bool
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
	extraNext       [2]string
	words           []lyrics.Word
	translation     string
	prevTranslation string
	showTranslation bool
	lineCount       int
	gap             int
	hasGap          bool
	outgoing        string
	currentSince    time.Time
	lineEndsAt      time.Time
	sampledAt       time.Time
	sampledPos      float64
	playRate        float64
	lyricOffset     float64
	scroll            lyricScroll
	wordLayout        cachedWordLayout
	compactWordLayout cachedWordLayout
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
	overlay.extraNext = [2]string{}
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

func (a *island) usesCompactLyrics() bool {
	return a.settings.CompactMediaStyle == compactMediaLyric && !a.dock.side.isSide()
}

func (a *island) usesCompactLyricWave() bool {
	return a.usesCompactLyrics() && a.settings.RimGlow == rimGlowLyricWave
}

func (a *island) usesPlaybackLyrics() bool {
	return !a.settings.HideLyricOverlay || a.usesCompactLyrics()
}

func (a *island) playbackLines(c *ui.Context, song lyrics.Song) lyrics.Lines {
	overlay := &a.lyrics
	now := c.Now()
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
			timer := measurePerformance()
			lines, downloaded := loader(context.Background(), folder, song)
			autoOffset := overlay.diskCache.LoadAlignment(song, lines)
			timer.finish("后台/歌词加载")
			apply := func() {
				overlay.loading = false
				a.invalidatePlayer()
				if version != overlay.cacheVersion {
					// An in-flight lookup can finish for playback without overwriting manual previews or cleared cache.
					if overlay.song != song || (overlay.cache != nil && len(overlay.cache[song].lines) > 0) {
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
				if len(lines) == 0 {
					retryAfter = requestedAt.Add(lyricEmptyRetryTTL)
				}
				overlay.cache[song] = lyricCacheEntry{lines: lines, autoOffset: autoOffset, retryAfter: retryAfter}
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
	a.alignLyrics(c, song, entry)
	return lines
}

func (a *island) updateLyrics(c *ui.Context, frame islandFrame, width, height int) {
	overlay := &a.lyrics
	overlay.needsAudio = false
	track := a.media.track
	now := c.Now()
	var song lyrics.Song
	index := -1
	var rows [3]string
	var extraNext [2]string
	var words []lyrics.Word
	var translation string
	var anchor mygo.Rectangle
	var side dockSide
	var lineEndsAt time.Time
	var sampledAt time.Time
	var sampledPos, playRate, lyricOffset float64
	previewing := a.lyricMgr.hasPreview && track.Title != "" && songForTrack(track) == a.lyricMgr.song
	if (a.mode() == islandModePlayback || previewing) && a.usesPlaybackLyrics() && track.HasPosition() && (a.win == nil || a.win.IsVisible()) {
		song = songForTrack(track)
		lines := a.playbackLines(c, song)
		showOverlay := !a.expanded && frame.open == 0
		keepCompact := a.usesCompactLyrics() && (!a.expanded || frame.open < 0.6)
		if (showOverlay || keepCompact) && (track.Rate > 0 || previewing) {
			offset := a.lyricOffset(song)
			position := track.Elapsed(now) + offset
			var next float64
			rows, index, next = lines.Surrounding(position)
			if upcoming := lines.Upcoming(index, 3); len(upcoming) > 1 {
				extraNext[0] = upcoming[1]
				if len(upcoming) > 2 {
					extraNext[1] = upcoming[2]
				}
			}
			if line, ok := lines.LineAt(index); ok {
				words = line.Words
			}
			sampledAt, sampledPos, playRate, lyricOffset = track.Sampled, track.Position, track.Rate, offset
			if a.settings.ShowLyricTranslation {
				translation = lines.TranslationAt(index)
			}
			if track.Rate > 0 && next > position && (track.Duration <= 0 || next <= track.Duration+max(0, offset)) {
				delay := (next - position) / track.Rate
				c.After(max(time.Millisecond, time.Duration(delay*float64(time.Second))))
			}
			if rows[1] != "" {
				end := track.Duration
				if next > position && (end <= 0 || next < end) {
					end = next
				}
				if track.Rate > 0 && end > 0 {
					// Anchor to the player sample so repainting alone does not change the deadline.
					lineEndsAt = track.Sampled.Add(time.Duration((end - (track.Position + offset)) / track.Rate * float64(time.Second)))
				}
				if showOverlay && !a.settings.HideLyricOverlay {
					anchor = a.windowBounds(width, height)
					if a.dock.side.isSide() {
						side = a.dock.side
					}
				}
			}
		}
	}
	transition := a.settings.LyricTransition
	transitionChanged := transition != overlay.transition
	styleChanged := overlay.style != a.settings.LyricStyle
	showTranslationChanged := overlay.showTranslation != a.settings.ShowLyricTranslation
	lineCount := a.settings.lyricLines()
	lineCountChanged := overlay.effectiveLineCount() != lineCount
	gap := a.settings.lyricGap()
	gapChanged := !overlay.hasGap || overlay.gap != gap
	overlay.style = a.settings.LyricStyle
	overlay.showTranslation = a.settings.ShowLyricTranslation
	overlay.lineCount = lineCount
	overlay.gap, overlay.hasGap = gap, true
	if transitionChanged {
		overlay.transition, overlay.transitionAt = transition, time.Time{}
	}
	overlay.sampledAt, overlay.sampledPos, overlay.playRate, overlay.lyricOffset = sampledAt, sampledPos, playRate, lyricOffset
	wordsChanged := len(words) != len(overlay.words) || (len(words) > 0 && (words[0] != overlay.words[0] || words[len(words)-1] != overlay.words[len(overlay.words)-1]))
	if song != overlay.song || index != overlay.index || rows != overlay.rows || extraNext != overlay.extraNext || translation != overlay.translation || wordsChanged {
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
		overlay.song, overlay.index, overlay.rows, overlay.extraNext, overlay.words, overlay.translation = song, index, rows, extraNext, words, translation
	} else if !transitionChanged && !styleChanged && !showTranslationChanged && !lineCountChanged && !gapChanged && anchor == overlay.anchor && side == overlay.side && lineEndsAt.Equal(overlay.lineEndsAt) {
		return
	}
	overlay.anchor, overlay.side, overlay.lineEndsAt = anchor, side, lineEndsAt

	// Window creation and movement happen after the island's frame is built.
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		var bounds mygo.Rectangle
		if overlay.anchor.Width > 0 && !a.settings.HideLyricOverlay && a.win.IsVisible() && !a.expanded {
			display := a.dock.display
			if overlay.side == dockNone {
				display = mygo.Screen.DisplayMatching(overlay.anchor)
			}
			bilingual := overlay.showTranslation && (overlay.translation != "" || overlay.prevTranslation != "")
			bounds = lyricBoundsWithGap(overlay.anchor, display.WorkArea, overlay.side, overlay.style.fontSize(), bilingual, overlay.effectiveLineCount(), overlay.gap)
		}
		a.placeOverlay(&overlay.win, bounds, "歌词", overlay.view)
	})
}

func (o *lyricOverlay) effectiveLineCount() int {
	if o.lineCount < lyricMinLines || o.lineCount > lyricMaxLines {
		return lyricDefaultLines
	}
	return o.lineCount
}

func lyricBounds(island, area mygo.Rectangle, side dockSide, fontSize int) mygo.Rectangle {
	return lyricBoundsForLines(island, area, side, fontSize, false, lyricDefaultLines)
}

func lyricBoundsWithTranslation(island, area mygo.Rectangle, side dockSide, fontSize int, bilingual bool) mygo.Rectangle {
	return lyricBoundsForLines(island, area, side, fontSize, bilingual, lyricDefaultLines)
}

func lyricBoundsForLines(island, area mygo.Rectangle, side dockSide, fontSize int, bilingual bool, lineCount int) mygo.Rectangle {
	return lyricBoundsWithGap(island, area, side, fontSize, bilingual, lineCount, lyricDefaultGap)
}

func lyricBoundsWithGap(island, area mygo.Rectangle, side dockSide, fontSize int, bilingual bool, lineCount int, gap int) mygo.Rectangle {
	const sideGap = 10
	gap = min(lyricMaxGap, max(lyricMinGap, gap))
	if lineCount < lyricMinLines || lineCount > lyricMaxLines {
		lineCount = lyricDefaultLines
	}
	width := min(436, area.Width)
	baseHeight := lyricOverlayHeight + (lineCount-lyricDefaultLines)*28
	if bilingual {
		baseHeight += lyricOverlayBilingualHeight - lyricOverlayHeight
	}
	height := min(int(math.Ceil(float64(baseHeight*fontSize)/lyricDefaultFontSize)), area.Height)
	x, y := island.X+(island.Width-width)/2, island.Y+island.Height+gap
	switch side {
	case dockLeft:
		x = max(area.X, island.X+island.Width+sideGap)
		width = min(width, area.X+area.Width-x)
	case dockRight:
		right := min(area.X+area.Width, island.X-sideGap)
		width = min(width, right-area.X)
		x = right - width
	default:
		x = min(max(x, area.X), area.X+area.Width-width)
		if y+height > area.Y+area.Height {
			y = island.Y - max(sideGap, gap) - height
		}
	}
	if side != dockNone {
		y = island.Y + (island.Height-height)/2
	}
	y = min(max(y, area.Y), area.Y+area.Height-height)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

// appleWordMotion computes the upward float (negative px) and soft glow
// intensity for a word currently being sung, matching Apple Music's lyric feel:
// each word eases upward at onset and stays lifted until the line changes.
func appleWordMotion(elapsed, duration float64) (liftPx, glow float32) {
	if elapsed <= 0 {
		return 0, 0
	}
	sustain := min(1, max(0, (duration-0.25)/0.85))
	peakLift := 2.2 + 0.8*sustain
	liftDenom := max(wordLiftMinSeconds, min(0.75, duration))
	liftT := min(1, elapsed/liftDenom)
	easedLift := liftT * liftT * (3 - 2*liftT)
	liftPx = float32(-easedLift * peakLift)
	if elapsed < duration {
		glowT := min(1, elapsed/max(0.05, duration))
		glow = float32(math.Sin(glowT*math.Pi) * (0.45 + 0.4*sustain))
	}
	return liftPx, glow
}

// appleLineOpacity returns the depth-of-field opacity multiplier for a lyric
// line at a given signed distance from the active line.
func appleLineOpacity(distance int) float32 {
	switch distance {
	case 0:
		return 1
	case -1:
		return 0.48
	case 1:
		return 0.56
	case 2:
		return 0.36
	default:
		return 0.24
	}
}

type wordRowSegment struct {
	text  string
	words []lyrics.Word
}

// splitWordLines splits a wrapped lyric line and its word timings into 2 visual
// lines using MyGo's text shaping so both rows animate word-by-word smoothly.
func splitWordLines(line string, words []lyrics.Word, width float32, font ui.Font, direction ui.Direction) []wordRowSegment {
	layout := ui.ShapeRichTextWith([]ui.Span{{Text: line}}, font, ui.TextShape{Width: width, Direction: direction})
	shaped := layout.Lines()
	if len(shaped) != 2 {
		return nil
	}
	splitUTF16 := shaped[1].Start
	splitByte := len(line)
	u16 := 0
	for i, r := range line {
		if u16 >= splitUTF16 {
			splitByte = i
			break
		}
		u16 += utf16.RuneLen(r)
	}
	if splitByte <= 0 || splitByte >= len(line) {
		return nil
	}
	var firstWords, secondWords []lyrics.Word
	cursor := 0
	for _, w := range words {
		end := cursor + len(w.Text)
		if end <= splitByte {
			firstWords = append(firstWords, w)
		} else if cursor >= splitByte {
			secondWords = append(secondWords, w)
		} else {
			// Split a multi-character word crossing the line boundary proportionally.
			cut := splitByte - cursor
			ratio := float64(cut) / float64(len(w.Text))
			mid := w.Start + (w.End-w.Start)*ratio
			firstWords = append(firstWords, lyrics.Word{Text: w.Text[:cut], Start: w.Start, End: mid})
			secondWords = append(secondWords, lyrics.Word{Text: w.Text[cut:], Start: mid, End: w.End})
		}
		cursor = end
	}
	return []wordRowSegment{
		{text: line[:splitByte], words: firstWords},
		{text: line[splitByte:], words: secondWords},
	}
}

// appleSpring is a lightly underdamped spring normalized to [0, 1] over t in [0, 1],
// reproducing Apple Music's brisk rise, subtle ~3% overshoot, and silky settle.
func appleSpring(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	// Underdamped harmonic response: 1 - e^(-zeta*w*t) * (cos(wd*t) + (zeta/sqrt(1-zeta^2))*sin(wd*t))
	const (
		zeta = 0.78
		w    = 10.5
	)
	tf := float64(t)
	wd := w * math.Sqrt(1-zeta*zeta)
	decay := math.Exp(-zeta * w * tf)
	v := 1 - decay*(math.Cos(wd*tf)+(zeta/math.Sqrt(1-zeta*zeta))*math.Sin(wd*tf))
	// Smoothly blend the last 12% to exact 1.0 so the settle is seamless.
	if tf > 0.88 {
		blend := (tf - 0.88) / 0.12
		blend = blend * blend * (3 - 2*blend)
		v = v*(1-blend) + blend
	}
	return float32(v)
}

// appleCascadeProgress returns the staggered spring progress for a lyric slot
// so each lower line launches slightly after the line above it, creating the
// signature Apple Music wave scroll while still settling within lyricTransitionDuration.
func appleCascadeProgress(elapsed time.Duration, slot int) float32 {
	if elapsed <= 0 {
		return 0
	}
	if elapsed >= lyricTransitionDuration {
		return 1
	}
	// Slot 0 & 1 (exiting/previous) lead immediately; current & upcoming rows follow in a wave.
	delay := time.Duration(0)
	if slot >= 2 {
		delay = time.Duration(slot-1) * 34 * time.Millisecond
	}
	if elapsed <= delay {
		return 0
	}
	activeDur := max(180*time.Millisecond, lyricTransitionDuration-delay)
	t := min(1, float32(elapsed-delay)/float32(activeDur))
	return appleSpring(t)
}

type wordSpanLayout struct {
	text   string
	startX float32
	endX   float32
	start  float64
	end    float64
}

type cachedWordRow struct {
	text  string
	lineW float32
	spans []wordSpanLayout
}

type cachedWordLayout struct {
	line      string
	wordCount int
	firstWord lyrics.Word
	lastWord  lyrics.Word
	textWidth float32
	size      float32
	weight    int
	wrapped   bool
	direction ui.Direction
	rows      []cachedWordRow
}

func (l *cachedWordLayout) ensure(
	c *ui.Context,
	line string,
	words []lyrics.Word,
	textWidth, size float32,
	weight int,
	wrapped bool,
	direction ui.Direction,
) []cachedWordRow {
	if len(words) == 0 {
		return nil
	}
	if l.line == line && l.wordCount == len(words) &&
		l.firstWord == words[0] && l.lastWord == words[len(words)-1] &&
		l.textWidth == textWidth && l.size == size && l.weight == weight &&
		l.wrapped == wrapped && l.direction == direction {
		return l.rows
	}
	measure := func(s string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
		return w
	}
	font := ui.Font{Family: c.Theme().Font, Size: size, Weight: weight, Lang: c.Locale()}
	var segs []wordRowSegment
	if wrapped {
		segs = splitWordLines(line, words, textWidth, font, direction)
	}
	if len(segs) == 0 {
		segs = []wordRowSegment{{text: line, words: words}}
	}
	rows := make([]cachedWordRow, 0, len(segs))
	for _, seg := range segs {
		lineW := min(textWidth, max(1, measure(seg.text)))
		spans := make([]wordSpanLayout, 0, len(seg.words))
		bytePos := 0
		prevX := float32(0)
		for _, w := range seg.words {
			nextPos := min(len(seg.text), bytePos+len(w.Text))
			wordText := seg.text[bytePos:nextPos]
			// MeasureText trims trailing spaces. Keep them between timed words,
			// but leave the wrap separator out of the visual row width.
			var endX float32
			if nextPos < len(seg.text) && strings.TrimRightFunc(wordText, unicode.IsSpace) != wordText {
				endX, _ = ui.ShapeText(seg.text[:nextPos], font, 0).Size()
			} else {
				endX = measure(seg.text[:nextPos])
			}
			spans = append(spans, wordSpanLayout{
				text:   wordText,
				startX: prevX,
				endX:   endX,
				start:  w.Start,
				end:    w.End,
			})
			prevX = endX
			bytePos = nextPos
		}
		rows = append(rows, cachedWordRow{text: seg.text, lineW: lineW, spans: spans})
	}
	*l = cachedWordLayout{
		line:      line,
		wordCount: len(words),
		firstWord: words[0],
		lastWord:  words[len(words)-1],
		textWidth: textWidth,
		size:      size,
		weight:    weight,
		wrapped:   wrapped,
		direction: direction,
		rows:      rows,
	}
	return rows
}

type wordShadows struct {
	gpuGlow     bool
	groupedTail int
}

func isLyricSymbol(r rune) bool {
	return unicode.Is(unicode.So, r) || r == '\ufe0f'
}

func renderCachedWordRow(
	c *ui.Context,
	rowKey string,
	row cachedWordRow,
	pos float64,
	topY, rowH, textWidth float32,
	align ui.Align,
	baseColor, activeColor, glowColor ui.Color,
	shadows wordShadows,
) {
	startX := float32(0)
	if align == ui.Center {
		startX = max(0, (textWidth-row.lineW)/2)
	} else if align == ui.End {
		startX = max(0, textWidth-row.lineW)
	}
	// Use one temporary layer for upcoming words until their individual
	// shadow masks are ready. Keep the layer bounds fixed as the tail shrinks.
	var pending ui.Element
	for idx, s := range row.spans {
		if s.text == "" {
			continue
		}
		wordW := max(1, s.endX-s.startX)
		x := startX + s.startX
		liftPx, glow := appleWordMotion(pos-s.start, s.end-s.start)
		color, blur, alpha := baseColor, float32(2), float32(0.35)
		done := pos > s.start && pos >= s.end
		if done {
			color, blur, alpha = activeColor, 5, 0.85
		}
		group := !done && idx >= len(row.spans)-shadows.groupedTail && !strings.ContainsFunc(s.text, isLyricSymbol)
		if group {
			if !pending.Valid() {
				pending = ui.Box(c.Key(rowKey+"-pending")).Absolute().Left(startX).Top(topY+1).
					Size(row.lineW+1, rowH).Blur(blur / 2).AccessHidden(true)
			}
			pending.Children(func() {
				ui.Text(c, s.text).Absolute().Left(s.startX).Top(liftPx).Width(wordW + 1).Height(rowH).
					SingleLine().NoWrap().TextAlign(ui.Start).TextColor(ink.Alpha(alpha)).AccessHidden(true)
			})
		}
		word := ui.Text(c.Key(fmt.Sprintf("%s-w%d", rowKey, idx)), s.text).
			Absolute().Left(x).Top(topY + liftPx).Width(wordW + 1).Height(rowH).
			SingleLine().NoWrap().TextAlign(ui.Start).TextColor(color).AccessHidden(true)
		if !group {
			word.TextShadow(0, 1, blur, ink.Alpha(alpha))
		}
		if pos > s.start && pos < s.end {
			ratio := float32(min(1, max(0, (pos-s.start)/max(0.001, s.end-s.start))))
			fillW := wordW * ratio
			if fillW > 0 {
				ui.Box(c.Key(fmt.Sprintf("%s-wf%d", rowKey, idx))).
					Absolute().Left(x).Top(topY + liftPx).Width(min(wordW+1, fillW)).Height(rowH).
					ClipX().Children(func() {
					text := func(key string, color ui.Color) ui.Element {
						return ui.Text(c.Key(key), s.text).
							Absolute().Left(0).Top(0).Width(wordW + 1).Height(rowH).
							SingleLine().NoWrap().TextAlign(ui.Start).
							TextColor(color).AccessHidden(true)
					}
					if glow <= 0.01 {
						text("fill", activeColor)
						return
					}
					blur := 8 + 10*glow
					tint := glowColor.Alpha(0.7 * glow)
					// A blurred copy would retain an emoji's own colors. Keep
					// the native alpha-mask shadow for symbol and emoji spans.
					if !shadows.gpuGlow || strings.ContainsFunc(s.text, isLyricSymbol) {
						text("fill", activeColor).TextShadow(0, 0, blur, tint)
						return
					}
					// TextShadow rasterizes a new mask per radius. Blur the fixed
					// glyph inside the sweep clip instead, at MyGo's sigma.
					text("glow", tint).Blur(blur / 2)
					text("fill", activeColor)
				})
			}
		}
	}
}

func (a *island) compactLyricContent(c *ui.Context, line string, width, height float32) {
	defer measurePerformance().finish("构建/胶囊歌词")
	overlay := &a.lyrics
	const fontSize = float32(12.5)
	const fontWeight = 600
	hasWords := line != "" && line == strings.TrimSpace(overlay.rows[1]) && len(overlay.words) > 0 && !c.Preferences().ReduceMotion
	if !hasWords {
		ui.Text(c.Key("compact-lyric"), line).Grow(1).MinWidth(0).
			SingleLine().Ellipsis("…").FontSize(fontSize).FontWeight(fontWeight).
			TextColor(c.Theme().Text)
		return
	}

	pos := overlay.positionAt(c.Now())
	overlay.scheduleWordAnimation(c, pos)

	rows := overlay.compactWordLayout.ensure(c, overlay.rows[1], overlay.words, 10000, fontSize, fontWeight, false, c.Direction())
	if len(rows) == 0 || len(rows[0].spans) == 0 {
		ui.Text(c.Key("compact-lyric"), line).Grow(1).MinWidth(0).
			SingleLine().Ellipsis("…").FontSize(fontSize).FontWeight(fontWeight).
			TextColor(c.Theme().Text)
		return
	}
	row := rows[0]
	fullW := row.spans[len(row.spans)-1].endX
	var scrollX float32
	if fullW > width {
		var activeX float32
		for _, s := range row.spans {
			if pos >= s.end {
				activeX = s.endX
				continue
			}
			if pos > s.start {
				ratio := float32(min(1, max(0, (pos-s.start)/max(0.001, s.end-s.start))))
				activeX = s.startX + (s.endX-s.startX)*ratio
			}
			break
		}
		scrollX = min(fullW-width, max(0, activeX-width*0.45))
	}

	activeColor := c.Theme().Text
	baseColor := activeColor.Alpha(0.36)
	rowH := float32(18)
	topY := (height - rowH) / 2

	ui.Box(c.Key("compact-lyric-words")).Grow(1).MinWidth(0).Height(height).Clip().
		FontSize(fontSize).FontWeight(fontWeight).Label(line).Children(func() {
		for idx, s := range row.spans {
			if s.text == "" {
				continue
			}
			wordW := max(1, s.endX-s.startX)
			x := s.startX - scrollX
			if x+wordW < -4 || x > width+4 {
				continue
			}
			liftPx, _ := appleWordMotion(pos-s.start, s.end-s.start)
			liftPx *= 0.45
			switch {
			case pos <= s.start:
				ui.Text(c.Key(fmt.Sprintf("cl-w%d", idx)), s.text).
					Absolute().Left(x).Top(topY).Width(wordW+1).Height(rowH).
					SingleLine().NoWrap().TextAlign(ui.Start).
					TextColor(baseColor).AccessHidden(true)
			case pos >= s.end:
				ui.Text(c.Key(fmt.Sprintf("cl-w%d", idx)), s.text).
					Absolute().Left(x).Top(topY+liftPx).Width(wordW+1).Height(rowH).
					SingleLine().NoWrap().TextAlign(ui.Start).
					TextColor(activeColor).AccessHidden(true)
			default:
				ratio := float32(min(1, max(0, (pos-s.start)/max(0.001, s.end-s.start))))
				fillW := wordW * ratio
				ui.Text(c.Key(fmt.Sprintf("cl-wb%d", idx)), s.text).
					Absolute().Left(x).Top(topY+liftPx).Width(wordW+1).Height(rowH).
					SingleLine().NoWrap().TextAlign(ui.Start).
					TextColor(baseColor).AccessHidden(true)
				if fillW > 0 {
					ui.Box(c.Key(fmt.Sprintf("cl-wf%d", idx))).
						Absolute().Left(x).Top(topY+liftPx).Width(min(wordW+1, fillW)).Height(rowH).
						ClipX().Children(func() {
						ui.Text(c, s.text).
							Absolute().Left(0).Top(0).Width(wordW+1).Height(rowH).
							SingleLine().NoWrap().TextAlign(ui.Start).
							TextColor(activeColor).AccessHidden(true)
					})
				}
			}
		}
	})
}

func (o *lyricOverlay) view(c *ui.Context) {
	defer measurePerformance().finish("构建/桌面歌词")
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
	lineCount := o.effectiveLineCount()
	showPrev := lineCount >= 3
	nextSlots := max(0, lineCount-1)
	if showPrev {
		nextSlots = lineCount - 2
	}

	slide, fade, scale := float32(1), float32(1), float32(1)
	transitionElapsed := lyricTransitionDuration
	now := c.Now()
	reduceMotion := c.Preferences().ReduceMotion
	if !o.transitionAt.IsZero() && !reduceMotion && o.transition != lyricTransitionNone {
		elapsed := now.Sub(o.transitionAt)
		transitionElapsed = elapsed
		if elapsed < lyricTransitionDuration {
			rawT := min(1, max(0, float32(elapsed)/float32(lyricTransitionDuration)))
			switch o.transition {
			case lyricTransitionSlide:
				slide = min(1, max(0, appleSpring(rawT)))
			case lyricTransitionFade:
				fade = 0.6 + 0.4*ui.EaseOut(rawT)
			case lyricTransitionZoom:
				scale = 0.84 + 0.16*min(1, max(0, appleSpring(rawT)))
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

	// Slots: 0=outgoing(prev-1), 1=prev, 2=current, 3=next1, 4=next2, 5=next3.
	lines := [6]string{o.outgoing, o.rows[0], o.rows[1], o.rows[2], o.extraNext[0], o.extraNext[1]}
	if !showPrev {
		lines[0] = ""
	}
	if nextSlots < 1 {
		lines[3] = ""
	}
	if nextSlots < 2 {
		lines[4] = ""
	}
	if nextSlots < 3 {
		lines[5] = ""
	}

	var translations [6]string
	if o.showTranslation {
		translations[1] = o.prevTranslation
		translations[2] = o.translation
	}

	var opacity [6]float32
	if showPrev {
		opacity[0] = 1 - slide
		opacity[1] = 1
	} else {
		opacity[1] = 1 - slide
	}
	opacity[2] = fade
	if nextSlots >= 1 {
		opacity[3] = slide
	}
	if nextSlots >= 2 {
		opacity[4] = slide
	}
	if nextSlots >= 3 {
		opacity[5] = slide
	}

	highlight := [6]float32{0, 1 - slide, slide, 0, 0, 0}
	activeHeight := [6]float32{adjacentHeight, currentHeight, currentHeight, adjacentHeight, adjacentHeight, adjacentHeight}
	var wraps [6]bool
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
	// Anchor the active line optically according to the configured line count:
	// 1 line -> centered, 2 lines -> upper half, 3 lines -> centered, 4-5 lines -> Apple Music upper-third anchor.
	anchorY := height / 2
	switch lineCount {
	case 2:
		anchorY = height/2 - rowSpacing/2
	case 4:
		anchorY = height/2 - rowSpacing/2
	case 5:
		anchorY = height/2 - rowSpacing
	}
	before := [6]float32{
		-beforeSpacing,
		0,
		beforeSpacing,
		beforeSpacing + rowSpacing,
		beforeSpacing + 2*rowSpacing,
		beforeSpacing + 3*rowSpacing,
	}
	after := [6]float32{
		-afterSpacing - rowSpacing,
		-afterSpacing,
		0,
		afterSpacing,
		afterSpacing + rowSpacing,
		afterSpacing + 2*rowSpacing,
	}

	root := ui.Box(c.Key("lyrics")).Fill().Clip()
	marquee := ui.Local(root, "marquee", func() lyricMarquee { return lyricMarquee{} })
	root.Children(func() {
		for i, line := range lines {
			if line == "" || opacity[i] == 0 {
				continue
			}
			// Staggered spring wave: each lower line launches slightly after the one above it.
			rowSlide := slide
			if o.transition == lyricTransitionSlide && !reduceMotion && transitionElapsed < lyricTransitionDuration {
				rowSlide = appleCascadeProgress(transitionElapsed, i)
			}
			clampedSlide := min(1, max(0, rowSlide))
			emphasis := highlight[i]
			if o.transition == lyricTransitionSlide && !reduceMotion && transitionElapsed < lyricTransitionDuration {
				if i == 1 {
					emphasis = 1 - clampedSlide
				} else if i == 2 {
					emphasis = clampedSlide
				}
			}
			rowHeight := adjacentHeight + (activeHeight[i]-adjacentHeight)*emphasis
			center := anchorY + before[i]*(1-rowSlide) + after[i]*rowSlide
			// Newly entering bottom row rises gently into view instead of popping in.
			if o.transition == lyricTransitionSlide && !reduceMotion && i == 2+nextSlots && transitionElapsed < lyricTransitionDuration {
				center += 8 * (1 - clampedSlide)
			}
			wrapped := wraps[i] && emphasis >= 0.6
			hasTrans := translations[i] != "" && emphasis > 0.01
			transExtra := float32(0)
			if translations[i] != "" {
				transExtra = translationBlock * emphasis
			}
			origRowHeight := max(adjacentHeight, rowHeight-transExtra)
			size, weight := adjacentSize+(currentSize-adjacentSize)*emphasis, 500+int((currentWeight-500)*emphasis)
			top, lineHeight := center-rowHeight/2, min(extraLineHeight, origRowHeight/2)
			rowOpacity := opacity[i]
			if o.transition == lyricTransitionSlide && !reduceMotion && transitionElapsed < lyricTransitionDuration {
				switch {
				case i == 0:
					rowOpacity = (1 - clampedSlide) * (1 - clampedSlide)
				case i == 2+nextSlots && nextSlots > 0:
					rowOpacity = clampedSlide
				}
			}
			depthDist := i - 2
			if i == 0 {
				depthDist = -1
			} else if i == 2 && emphasis == 0 {
				depthDist = 1
			}
			depthAlpha := appleLineOpacity(depthDist)
			if i == 1 || i == 2 {
				// Blend smoothly between prev/next depth and active highlight so transition frame 0 matches settled frame.
				fromAlpha := appleLineOpacity(i - 1)
				if i == 1 {
					fromAlpha = 1
				}
				toAlpha := appleLineOpacity(i - 2)
				if i == 2 {
					toAlpha = 1
				}
				depthAlpha = fromAlpha*(1-clampedSlide) + toAlpha*clampedSlide
			}
			textAlpha := depthAlpha
			style := func(e ui.Element) ui.Element {
				if i == 2 && scale != 1 {
					e = e.Scale(scale, scale).TransformOrigin(originX, 0.5)
				}
				return e.Absolute().Left(inset).Right(inset).Top(top).
					TextAlign(align).Opacity(rowOpacity).FontSize(size).FontWeight(weight).
					TextColor(white.Mix(highlightColor, emphasis).Alpha(textAlpha)).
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
			if i == 2 && !reduceMotion && len(o.words) > 0 {
				pos := o.positionAt(now)
				o.scheduleWordAnimation(c, pos)
				baseColor := white.Alpha(0.30 * rowOpacity)
				activeColor := white.Mix(highlightColor, emphasis).Alpha(0.65 + 0.35*emphasis)
				// Layout at the settled currentSize/currentWeight so wordLayout stays
				// 100% cached during the upward slide, and smoothly scale via GPU transform.
				cachedRows := o.wordLayout.ensure(c, line, o.words, textWidth, currentSize, currentWeight, wrapped, c.Direction())
				wordScale := scale * (adjacentSize/currentSize + (1-adjacentSize/currentSize)*emphasis)
				wordBoxStyle := func(e ui.Element) ui.Element {
					if wordScale != 1 {
						e = e.Scale(wordScale, wordScale).TransformOrigin(originX, 0.5)
					}
					return e.Absolute().Left(inset).Right(inset).Top(top).
						TextAlign(align).Opacity(rowOpacity).FontSize(currentSize).FontWeight(currentWeight)
				}
				if wrapped && len(cachedRows) == 2 {
					wordBoxStyle(ui.Box(c.Key(i))).Height(2 * lineHeight).Role(ui.RoleText).Label(line).Children(func() {
						renderCachedWordRow(c, "r0", cachedRows[0], pos, 0, lineHeight, textWidth, align, baseColor, activeColor, highlightColor, wordShadows{})
						renderCachedWordRow(c, "r1", cachedRows[1], pos, lineHeight, lineHeight, textWidth, align, baseColor, activeColor, highlightColor, wordShadows{})
					})
					renderTranslation(top + 2*lineHeight)
					continue
				}
				if !wrapped && len(cachedRows) >= 1 {
					wordBoxStyle(ui.Box(c.Key(i))).Height(origRowHeight).Role(ui.RoleText).Label(line).Children(func() {
						renderCachedWordRow(c, "r0", cachedRows[0], pos, 0, origRowHeight, textWidth, align, baseColor, activeColor, highlightColor, wordShadows{})
					})
					renderTranslation(top + origRowHeight)
					continue
				}
			}
			text := style(ui.Text(c.Key(i), line))
			if wrapped {
				// Keep the wrapped text and translation aligned to the same
				// reserved row even when font metrics vary by platform.
				text.Height(origRowHeight).MaxLines(2).FixedLineHeight(lineHeight)
			} else {
				text.SingleLine()
			}
			renderTranslation(top + origRowHeight)
		}
	})
}

func (o *lyricOverlay) scheduleWordAnimation(c *ui.Context, pos float64) {
	if o.playRate <= 0 {
		return
	}
	for _, word := range o.words {
		if pos < word.Start {
			c.After(max(time.Millisecond, time.Duration((word.Start-pos)/o.playRate*float64(time.Second))))
			return
		}
		// Short words finish lifting after their highlight has filled.
		if pos < max(word.End, word.Start+wordLiftMinSeconds) {
			c.AnimationFrame()
			return
		}
	}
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
