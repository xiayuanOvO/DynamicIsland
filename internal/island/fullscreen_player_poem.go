package island

import (
	"hash/crc32"
	"math"
	"math/rand/v2"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dynamicisland/internal/lyrics"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var sparkShader = lyricShader("sparks")

// Keep the small, fast sparks sharp even when the smoke is rendered at low resolution.
func paintEmbers(g *ui.Painter, r ui.Rect, clock float32) {
	const count = 128
	// One quad per spark carries its center and size in device pixels, plus brightness.
	var rects [count]ui.Rect
	var data [count * 4]float32
	gpu := g.Accelerated()
	scale := g.Scale()
	for i := range count {
		seed := float64(i) * 37.49
		depth := float32(i*43%127) / 127
		age := math.Mod(math.Abs(math.Sin(seed*1.7)*8192)+float64(clock)*(0.048+0.082*float64(depth)), 1)
		x := r.X + r.W*float32(math.Mod(math.Abs(math.Sin(seed*0.93)*17391)+1-0.26*age+0.024*math.Sin(seed+age*7), 1))
		y := r.Y + r.H*(1.04-1.1*float32(age))
		light := float32(math.Sin(math.Pi*age) * (0.58 + 0.36*math.Sin(seed+float64(clock)*3)))
		size := max(0.8, r.H*0.005*depth*depth)
		if gpu {
			reach := size*(1+2.25) + 1/scale
			rects[i] = ui.Rect{X: x - reach, Y: y - reach, W: 2 * reach, H: 2 * reach}
			data[i*4], data[i*4+1], data[i*4+2], data[i*4+3] = x*scale, y*scale, size*scale, light
			continue
		}
		trail := [][2]float32{{x - size*0.7, y - size}, {x + size*0.7, y + size}}
		g.StrokePolyline(trail, size*4.5, ui.Hex("#ff4818").Alpha(light*0.12))
		g.StrokePolyline(trail, size*1.7, ui.Hex("#ff632f").Alpha(light*0.42))
		g.StrokePolyline(trail, size, ui.Hex("#ffc098").Alpha(light))
	}
	if gpu {
		sparkShader().DrawInstances(g, shader.Instances{Rects: rects[:], Data: data[:], Stride: 4}, shader.Options{})
	}
}

const poemFont = "Songti SC, SimSun, Noto Serif CJK SC, serif"

type poemComposition int

const (
	poemStagger poemComposition = iota
	poemColumn
	poemSeal
	poemTwin
	poemScroll
	poemInitial
	poemSlope
	poemCouplet
)

type poemTransition int

const (
	poemFocus poemTransition = iota
	poemUnroll
	poemGather
	poemFall
	poemFan
	poemInk
	poemGold
	poemEcho
	poemFold
)

var poemImpression = lyricProgram("poem", "Progress", "Mode", "Leaving")

// Process only the text currently entering or leaving, never the full window.
func (motion poemTransition) impression(el ui.Element, t float32, leaving bool) {
	if t >= 1 || t <= 0 {
		return
	}
	if motion == poemFold {
		el.TransformOrigin(0.5, 0.5).Scale(1, 0.08+0.92*t).Rotate((1 - t) * -6)
		return
	}
	direction := float32(0)
	if leaving {
		direction = 1
	}
	s := poemImpression()
	v := s.values(el).Float(s.uniforms["Progress"], t).Float(s.uniforms["Mode"], float32(motion-poemInk)).Float(s.uniforms["Leaving"], direction)
	el.Effect(s.Effect(shader.Options{Values: v}))
}

// Shuffle disjoint sets of four. Even across a boundary, a composition has
// at least four other lines before it can recur. Seeking needs no history.
func poemStyle(song string, index int) (poemComposition, poemTransition) {
	seed := uint64(crc32.ChecksumIEEE([]byte(song)))
	group := index / 4
	order := [4]poemComposition{poemStagger, poemColumn, poemScroll, poemInitial}
	if group%2 != 0 {
		order = [4]poemComposition{poemTwin, poemSlope, poemSeal, poemCouplet}
	}
	rng := rand.New(rand.NewPCG(seed, uint64(group)))
	first := 0
	if group == 0 {
		first = 1 // Open with the original staggered verse.
	}
	rng.Shuffle(len(order)-first, func(i, j int) { order[first+i], order[first+j] = order[first+j], order[first+i] })
	// Use a separate sequence for movement so a layout can enter differently each time.
	moves := [...]poemTransition{poemFocus, poemUnroll, poemGather, poemFall, poemFan, poemInk, poemGold, poemEcho, poemFold}
	rng = rand.New(rand.NewPCG(seed^0x706f656d, uint64(index/len(moves))))
	rng.Shuffle(len(moves), func(i, j int) { moves[i], moves[j] = moves[j], moves[i] })
	return order[index%len(order)], moves[index%len(moves)]
}

// Keep the full composition in place while the singer advances through it.
// Split a multi-character word only within its own interval, never into a rest.
type poemCue struct{ at, fade float64 }

func poemCues(line lyrics.Line, text []rune, cut int, end float64) []poemCue {
	cues := make([]poemCue, 0, len(text))
	for _, word := range line.Words {
		n := utf8.RuneCountInString(word.Text)
		step := (word.End - word.Start) / float64(n)
		at := word.Start
		for i, ch := range []rune(word.Text) {
			if unicode.Is(unicode.Han, ch) {
				at = word.Start + float64(i)*step
			}
			cues = append(cues, poemCue{at, min(0.24, step*0.8)})
		}
	}
	if len(cues) == len(text) {
		return cues
	}
	cues = cues[:0]
	// Without word timings, stagger each phrase around its share of the line.
	duration := end - line.At
	for i := range text {
		start, stop := 0, len(text)
		if cut > 0 {
			if i < cut {
				stop = cut
			} else {
				start = cut
			}
		}
		from := line.At + duration*float64(start)/float64(len(text))
		span := duration * float64(stop-start) / float64(len(text))
		spread := span * 0.8
		if cut > 0 {
			spread = min(0.42, span*0.42)
		}
		cues = append(cues, poemCue{from + spread*float64(i-start)/float64(stop-start), min(0.35, span*0.19)})
	}
	return cues
}

func (p *fullscreenPlayer) poemLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	line, ok := l.lines.LineAt(l.index)
	stage := max(1, h-110*p.opacity)
	cx, cy := w/2, stage*0.5
	focus := ui.Point{X: 0.5, Y: cy / h}
	p.transport(c, a, min(w-40, 560), false)
	if !ok || strings.TrimSpace(line.Text) == "" {
		ui.Column(c.Key("poem-title")).Absolute().Left(w * 0.1).Top(cy - h*0.05).Width(w * 0.8).Font(poemFont).Children(func() { a.media.playerTitle(c, h) })
		return focus
	}
	text := []rune(strings.TrimSpace(line.Text))
	n := len(text)
	han := 0
	for _, ch := range text {
		if unicode.Is(unicode.Han, ch) {
			han++
		}
	}
	reduce := c.Preferences().ReduceMotion
	anim := !reduce && l.playing && a.media.track.Rate > 0
	end := line.End
	out := float32(1)
	if next, found := l.lines.LineAt(l.index + 1); found && next.At > line.At {
		if end <= line.At || end > next.At {
			end = next.At
		}
		if anim {
			exit := min(0.34, (next.At-line.At)*0.16)
			if n := len(line.Words); n > 0 {
				exit = min(exit, (next.At-line.Words[n-1].Start)*0.3)
			}
			remaining := next.At - l.pos
			if remaining > exit {
				c.After(time.Duration((remaining - exit) / a.media.track.Rate * float64(time.Second)))
			} else if exit > 0 {
				out = clamp32(float32(remaining/exit), 0, 1)
				c.AnimationFrame()
			}
		}
	}
	if end <= line.At {
		// A final LRC line has no next cue. Do not stretch it across a long outro.
		end = line.At + min(6, max(1.5, float64(n)*0.35))
		if a.media.track.Duration > line.At {
			end = min(end, a.media.track.Duration)
		}
	}
	verse := l.index
	for _, prev := range l.lines[:l.index] {
		if prev.Text == "" {
			verse--
		}
	}
	mode, motion := poemStyle(lyricOffsetKey(songForTrack(a.media.track)), verse)
	vertical := mode == poemColumn || mode == poemSeal
	if vertical && (n > 12 || min(w, stage) <= 180) {
		mode, vertical = poemCouplet, false
	}
	custom := l.effect != wordDefault && len(line.Words) > 0 && !reduce
	plainText := custom || n > 14 || han*2 < n || n < 4
	split := !plainText && mode == poemStagger && n >= 6
	paired := split || !plainText && (mode == poemTwin || mode == poemCouplet)
	count := n
	cut := 0
	if paired {
		cut = n / 2
		if mode == poemTwin {
			cut = (n + 1) / 2
		}
		// Prefer a natural phrase boundary near the middle of the line.
		for i, ch := range text {
			if (unicode.IsPunct(ch) || unicode.IsSpace(ch)) && i+1 >= n/3 && i+1 <= n-n/3 {
				cut = i + 1
				break
			}
		}
		count = max(cut, n-cut)
	}
	cues := poemCues(line, text, cut, end)
	// Schedule only the next onset while resting. A pause or seek evaluates
	// exactly the same cue positions without advancing an animation clock.
	nextAt := math.Inf(1)
	progress := make([]float32, n)
	for i, cue := range cues {
		switch {
		case reduce || l.pos >= cue.at+cue.fade:
			progress[i] = 1
		case l.pos < cue.at:
			nextAt = min(nextAt, cue.at)
		default:
			t := float32((l.pos - cue.at) / cue.fade)
			progress[i] = t * t * (3 - 2*t)
			if anim {
				c.AnimationFrame()
			}
		}
	}
	if anim && !math.IsInf(nextAt, 1) {
		c.After(time.Duration((nextAt - l.pos) / a.media.track.Rate * float64(time.Second)))
	}
	width := min(w*0.86, stage*1.6)
	translation := ""
	if a.settings.ShowLyricTranslation {
		translation = l.lines.TranslationAt(l.index)
	}
	root := ui.Box(c.Key("poem")).Absolute().Left(0).Top(0).Size(w, stage).Opacity(out).Font(poemFont)
	// Move the whole verse on exit, including translations and decorative type.
	exit := 1 - out
	if exit > 0 && motion < poemInk {
		switch motion {
		case poemUnroll:
			root.Translate(width*0.08*exit, 0)
		case poemGather:
			root.Scale(1+0.14*exit, 1+0.14*exit)
		case poemFall:
			root.Translate(0, stage*0.09*exit)
		case poemFan:
			root.TransformOrigin(0.5, 1).Rotate(-5 * exit)
		default:
			root.Translate(0, -stage*0.045*exit)
		}
	}
	root.Children(func() {
		if han >= 2 && (mode == poemStagger || mode == poemSeal) {
			indices := [2]int{0, 1}
			if !vertical {
				indices = [2]int{max(0, n/2-2), max(1, n/2-1)}
			}
			for i, k := range indices {
				if !unicode.Is(unicode.Han, text[k]) {
					continue
				}
				dir := float32(i*2 - 1)
				size := min(stage*0.33, w*0.25)
				x, y := cx+dir*width*0.115, cy+dir*stage*0.105
				if vertical {
					size *= 1.24
					x = cx + dir*size*0.59
					if i == 0 {
						size *= 1.09
					}
				}
				t := progress[k]
				if t == 0 {
					continue
				}
				ui.Box(c.Key(i)).Absolute().Left(x-size*0.7).Top(y-size*0.7).Size(size*1.4, size*1.4).Center().AccessHidden(true).Scale(1.14-0.14*t, 1.14-0.14*t).Opacity(t * 0.29).Children(func() {
					ui.Text(c, string(text[k])).FontSize(size).FontWeight(600).TextColor(ui.Hex("#f4e6dc"))
				})
			}
		}
		if plainText {
			size := min(width*0.084, stage*0.091)
			align := ui.Center
			if mode == poemInitial || mode == poemSlope {
				align = ui.Start
			}
			if mode == poemTwin || mode == poemCouplet {
				align = ui.End
			}
			t := progress[0]
			plain := ui.Column(c.Key("plain")).Absolute().Left(cx-width/2).Top(cy-size*2).Size(width, size*4).Justify(ui.Center).Opacity(t)
			if motion >= poemInk {
				motion.impression(plain, min(t, out), exit > 0)
			} else if t < 1 {
				switch motion {
				case poemUnroll:
					plain.Translate(-size*(1-t), 0)
				case poemGather:
					plain.Scale(0.8+0.2*t, 0.8+0.2*t)
				case poemFall:
					plain.Translate(0, -size*(1-t))
				case poemFan:
					plain.Rotate(5 * (1 - t))
				default:
					plain.Blur(size * 0.12 * (1 - t))
				}
			}
			plain.Children(func() {
				l.hideUpcoming = true
				if !custom || !p.timedLyric(c, line, l, width, size, align, 600, white) {
					// Transparent suffix preserves wrapping and alignment as text appears.
					visible := 0
					for visible < n && progress[visible] > 0 {
						visible++
					}
					ui.RichText(c, ui.Span{Text: string(text[:visible]), Color: white}, ui.Span{Text: string(text[visible:])}).Width(width).MaxLines(2).Ellipsis("…").TextAlign(align).FontSize(size).FontWeight(600).TextColor(ui.Transparent).Label(line.Text)
				}
				a.playerTranslation(c, translation, width, size, align, white)
			})
			return
		}
		// Two larger characters carry the visual accent, as in a printed verse.
		accent := max(0, n/2-1)
		if !vertical {
			accent = max(0, n/2-2)
		} else if mode == poemSeal {
			accent = 0
		}
		sizeAt := func(height float32) float32 {
			span := min(w*0.86, height*1.6)
			switch mode {
			case poemColumn, poemSeal:
				size := min(w*0.105, height*0.70/(float32(n)*1.26+0.9))
				if mode == poemSeal {
					size *= 0.86
				}
				return size
			case poemTwin:
				return min(span*0.14, height*0.52/(float32(count)*1.34))
			case poemScroll:
				return min(span/(float32(n)*1.42), height*0.102)
			case poemInitial:
				return min(span/(float32(n)*1.28+1.65), height*0.105)
			case poemSlope:
				return min(span/(float32(n)*1.29), height*0.085)
			case poemCouplet:
				return min(span/(float32(count)*1.38+1), height*0.112)
			default:
				size := min(height*0.074, span/(float32(count)+1)*0.96)
				if split {
					size = min(size, span*0.45/(float32(count)+0.6))
				}
				return size
			}
		}
		size := sizeAt(stage)
		fontSize := size
		var resize ui.Effect
		if !reduce {
			// Start compilation before the controls first fade. Scaling live text
			// rerasterizes its shadow, so sample the full-height glyph instead.
			sustainShader()
			if p.scene.accelerated && p.opacity > 0 && p.opacity < 1 {
				fontSize = sizeAt(h)
				if size != fontSize {
					resize = lyricScaleEffect(root, size/fontSize, 0.5)
				}
			}
		}
		switch mode {
		case poemSeal:
			seal := size * 0.8
			red := ui.Hex("#bd4431")
			ui.Box(c.Key("seal")).Absolute().Left(cx-size*1.85).Top(cy+stage*0.14).Size(seal, seal).Center().Radius(seal*0.1).Border(max(1, seal*0.05), red).Opacity(0.78 * progress[0]).AccessHidden(true).Children(func() {
				ui.Text(c, string(text[0])).FontSize(seal * 0.8).FontWeight(600).TextColor(red)
			})
		case poemTwin:
			ui.Box(c.Key("spine")).Absolute().Left(cx-0.5).Top(cy-stage*0.31).Size(1, stage*0.55).Background(ui.Hex("#ebbd85").Alpha(0.56)).TransformOrigin(0.5, 0).Scale(1, progress[0])
		case poemScroll:
			// Advance the underline only as each sung character settles.
			var shown float32
			for _, v := range progress {
				shown += v
			}
			if shown > 0 {
				pitch := size * 1.42
				left := cx - float32(n)*pitch/2
				y := cy + size*0.81
				gold := ui.Hex("#eec58c")
				ui.Box(c.Key("rule")).Absolute().Left(left).Top(y).Size(pitch*shown, max(1, size*0.022)).Gradient(gold.Alpha(0.12), gold.Alpha(0.86), 90)
				mark := size * 0.13
				ui.Box(c.Key("point")).Absolute().Left(left+pitch*shown-mark/2).Top(y-mark/2).Size(mark, mark).Rotate(45).Background(gold).Opacity(progress[0])
			}
		case poemStagger, poemColumn, poemInitial, poemSlope, poemCouplet:
			// These layouts use the glyphs alone.
		}
		// Keep the accessible lyric whole while laying out individual glyphs.
		ui.Box(c.Key("glyphs")).Absolute().Size(w, stage).Role(ui.RoleText).Label(line.Text).Children(func() {
			for i, ch := range text {
				group, start, end := 0, 0, n
				if paired {
					end = cut
					if i >= end {
						group, start, end = 1, end, n
					}
				}
				factor := float32(1)
				if i == accent || i == accent+1 {
					factor = 1.34
				}
				x, y := cx, cy
				offset := float32(i-start) - float32(end-start-1)/2
				dir := float32(2*group - 1)
				u := float32(i)/float32(n-1) - 0.5
				switch mode {
				case poemTwin:
					x -= dir * size * 1.02
					y += offset*size*1.34 + dir*stage*0.062 - stage*0.04
					factor = 1
					if i == start {
						factor = 1.38
					}
				case poemScroll:
					x += offset * size * 1.42
					factor = 1
				case poemInitial:
					x += offset * size * 1.24
					if i == 0 {
						factor = 2.53
						x -= size * 0.72
					} else {
						factor = 1
						x += size * 0.53
					}
				case poemSlope:
					x += offset * size * 1.28
					y -= u * stage * 0.32
					factor = 1 + 0.34*(u+0.5)
				case poemCouplet:
					x += offset * size * 1.32
					y += dir*size*0.85 - stage*0.045
					if group == 1 {
						factor = 0.83
					}
				case poemColumn, poemSeal:
					// Reserve extra space on either side of the enlarged pair.
					y += offset*size*1.23 + clamp32(float32(i-accent)-0.5, -1, 1)*size*0.31
					if mode == poemSeal {
						y -= stage * 0.066
					}
				default:
					if split {
						x += dir * width * 0.164
						y += dir * stage * 0.082
					}
					x += offset * size * 1.24
				}
				t := progress[i]
				if t == 0 {
					continue
				}
				d := 1 - t
				halfHeight := size * max(1, factor)
				halfWidth := halfHeight
				var blur float32
				maxBlur := size * 0.16
				if sigma := d * maxBlur; motion == poemFocus && sigma >= 0.5 {
					blur = sigma
					// Blur expands the layer by three sigmas. Keep the full line height
					// for font metrics, but only a single glyph and side bearings across.
					halfWidth = size * factor * 0.55
					if p.scene.accelerated {
						// MyGo adds 3σ on each side. Keep the padded texture fixed
						// as the blur recedes so Metal can reuse the glyph layer.
						padding := 3 * (maxBlur - blur)
						halfWidth += padding
						halfHeight += padding
					}
				}
				glyph := ui.Box(c.Key(i)).Absolute().Left(x-halfWidth).Top(y-halfHeight).Size(2*halfWidth, 2*halfHeight).Center().AccessHidden(true).Opacity(t)
				if motion >= poemInk {
					motion.impression(glyph, min(t, out), exit > 0)
				} else if d > 0 {
					switch motion {
					case poemUnroll:
						glyph.Translate(-size*1.4*d, 0).Scale(1-0.55*d, 1)
					case poemGather:
						glyph.Translate((x-cx)*d*0.24, (y-cy)*d*0.24).Scale(1+0.52*d, 1+0.52*d)
					case poemFall:
						glyph.Translate(size*0.35*d, -size*1.7*d).Rotate(12 * d)
					case poemFan:
						glyph.Translate((cx-x)*d*0.62, size*d*0.64).Rotate(-u * 60 * d)
					default:
						glyph.Translate(0, d*size*0.48).Blur(blur)
						if blur > 0 && p.scene.accelerated {
							glyph.Cache()
						}
					}
				}
				glyph.Children(func() {
					letter := ui.Text(c, string(ch)).FontSize(fontSize*factor).FontWeight(500).TextColor(white).TextShadow(0, 1, 6, ink)
					if resize != nil {
						letter.NoWrap().Shrink(0).Effect(resize)
					}
				})
			}
		})
		if translation != "" {
			if sep := strings.IndexAny(translation, ",，;；"); split && sep > 0 {
				parts := []string{translation[:sep], strings.TrimSpace(strings.TrimLeft(translation[sep:], ",，;；"))}
				if parts[1] != "" {
					for i, part := range parts {
						dir := float32(2*i - 1)
						span := width * 0.43
						ui.Text(c.Key(2+i), part).Absolute().Left(cx + dir*width*0.164 - span/2).Top(cy + dir*stage*0.082 + size*0.96).Width(span).SingleLine().Ellipsis("…").TextAlign(ui.Center).FontSize(clamp32(size*0.32, 12, 24)).TextColor(white.Alpha(0.8)).Opacity(progress[i*cut])
					}
					return
				}
			}
			length := width * 0.78
			x, y := cx, cy+stage*0.225
			if vertical || mode == poemTwin || mode == poemSlope || mode == poemCouplet {
				y = cy + stage*0.32
				if mode == poemSeal {
					y = cy + stage*0.35
				}
			}
			side := vertical && mode == poemColumn
			if side {
				length = stage * 0.64
				x += size * 1.48
				y = cy + stage*0.04
			}
			font := clamp32(size*0.32, 12, 24)
			tr := ui.Text(c.Key("translation"), translation).Absolute().Left(x - length/2).Top(y - font*0.7).Width(length).TextAlign(ui.Center).FontSize(font).MaxLines(2).Ellipsis("…").TextColor(white.Alpha(0.8)).Opacity(progress[0])
			if side {
				tr.Rotate(90)
			}
		}
	})
	return focus
}
