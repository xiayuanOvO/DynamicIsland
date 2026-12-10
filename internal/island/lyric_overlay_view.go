package island

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
)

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
