package island

import (
	"dynamicisland/internal/lyrics"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
)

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
					Absolute().Left(x).Top(topY).Width(wordW + 1).Height(rowH).
					SingleLine().NoWrap().TextAlign(ui.Start).
					TextColor(baseColor).AccessHidden(true)
			case pos >= s.end:
				ui.Text(c.Key(fmt.Sprintf("cl-w%d", idx)), s.text).
					Absolute().Left(x).Top(topY + liftPx).Width(wordW + 1).Height(rowH).
					SingleLine().NoWrap().TextAlign(ui.Start).
					TextColor(activeColor).AccessHidden(true)
			default:
				ratio := float32(min(1, max(0, (pos-s.start)/max(0.001, s.end-s.start))))
				fillW := wordW * ratio
				ui.Text(c.Key(fmt.Sprintf("cl-wb%d", idx)), s.text).
					Absolute().Left(x).Top(topY + liftPx).Width(wordW + 1).Height(rowH).
					SingleLine().NoWrap().TextAlign(ui.Start).
					TextColor(baseColor).AccessHidden(true)
				if fillW > 0 {
					ui.Box(c.Key(fmt.Sprintf("cl-wf%d", idx))).
						Absolute().Left(x).Top(topY + liftPx).Width(min(wordW+1, fillW)).Height(rowH).
						ClipX().Children(func() {
						ui.Text(c, s.text).
							Absolute().Left(0).Top(0).Width(wordW + 1).Height(rowH).
							SingleLine().NoWrap().TextAlign(ui.Start).
							TextColor(activeColor).AccessHidden(true)
					})
				}
			}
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
