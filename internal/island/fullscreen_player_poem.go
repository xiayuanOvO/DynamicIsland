package island

import (
	"hash/crc32"
	"math"
	"math/rand/v2"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// Keep the small, fast sparks sharp even when the smoke is rendered at low resolution.
func paintEmbers(g *ui.Painter, r ui.Rect, clock float32) {
	for i := range 128 {
		seed := float64(i) * 37.49
		depth := float32(i*43%127) / 127
		age := math.Mod(math.Abs(math.Sin(seed*1.7)*8192)+float64(clock)*(0.048+0.082*float64(depth)), 1)
		x := r.X + r.W*float32(math.Mod(math.Abs(math.Sin(seed*0.93)*17391)+1-0.26*age+0.024*math.Sin(seed+age*7), 1))
		y := r.Y + r.H*(1.04-1.1*float32(age))
		light := float32(math.Sin(math.Pi*age) * (0.58 + 0.36*math.Sin(seed+float64(clock)*3)))
		size := max(0.8, r.H*0.005*depth*depth)
		trail := [][2]float32{{x - size*0.7, y - size}, {x + size*0.7, y + size}}
		g.StrokePolyline(trail, size*4.5, ui.Hex("#ff4818").Alpha(light*0.12))
		g.StrokePolyline(trail, size*1.7, ui.Hex("#ff632f").Alpha(light*0.42))
		g.StrokePolyline(trail, size, ui.Hex("#ffc098").Alpha(light))
	}
}

const poemFont = "Songti SC, SimSun, Noto Serif CJK SC, serif"

type poemComposition int

const (
	poemStagger poemComposition = iota
	poemColumn
	poemSeal
	poemTwin
	poemMoon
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
)

// Shuffle disjoint sets of four. Even across a boundary, a composition has
// at least four other lines before it can recur. Seeking needs no history.
func poemStyle(song string, index int) (poemComposition, poemTransition) {
	seed := uint64(crc32.ChecksumIEEE([]byte(song)))
	group := index / 4
	order := [4]poemComposition{poemStagger, poemColumn, poemMoon, poemInitial}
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
	moves := [5]poemTransition{poemFocus, poemUnroll, poemGather, poemFall, poemFan}
	rng = rand.New(rand.NewPCG(seed^0x706f656d, uint64(index/len(moves))))
	rng.Shuffle(len(moves), func(i, j int) { moves[i], moves[j] = moves[j], moves[i] })
	return order[index%len(order)], moves[index%len(moves)]
}

func (p *fullscreenPlayer) poemLayout(c *ui.Context, a *island, w, h float32) ui.Point {
	l := a.playerLyrics(c)
	line, ok := l.lines.LineAt(l.index)
	stage := max(1, h-110*p.opacity)
	cx, cy := w/2, stage*0.5
	focus := ui.Point{X: 0.5, Y: cy / h}
	p.transport(c, a, min(w-40, 560), false)
	if !ok || line.Text == "" {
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
	age := l.pos - line.At
	enter := 0.62
	out := float32(1)
	if next, found := l.lines.LineAt(l.index + 1); found && next.At > line.At {
		duration := next.At - line.At
		enter = min(enter, duration*0.24)
		if anim {
			exit := min(0.34, duration*0.16)
			remaining := next.At - l.pos
			out = clamp32(float32(remaining/exit), 0, 1)
			if remaining > exit {
				c.After(time.Duration((remaining - exit) / a.media.track.Rate * float64(time.Second)))
			}
		}
	}
	if anim && (age < enter*2.6 || out < 1) {
		c.AnimationFrame()
	}
	// Use the media position so seeking directly to a verse gives the same composition.
	reveal := func(delay float64) float32 {
		if !anim {
			return 1
		}
		t := clamp32(float32((age-delay)/enter), 0, 1)
		return t * t * (3 - 2*t)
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
	width := min(w*0.86, stage*1.6)
	translation := ""
	if a.settings.ShowLyricTranslation {
		translation = l.lines.TranslationAt(l.index)
	}
	root := ui.Box(c.Key("poem")).Absolute().Left(0).Top(0).Size(w, stage).Opacity(out).Font(poemFont)
	// Move the whole verse on exit, including translations and decorative type.
	exit := 1 - out
	if exit > 0 {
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
				t := reveal(float64(i) * enter * 0.85)
				ui.Box(c.Key(i)).Absolute().Left(x-size*0.7).Top(y-size*0.7).Size(size*1.4, size*1.4).Center().AccessHidden(true).Scale(1.14-0.14*t, 1.14-0.14*t).Opacity(t * 0.29).Children(func() {
					ui.Text(c, string(text[k])).FontSize(size).FontWeight(600).TextColor(ui.Hex("#f4e6dc"))
				})
			}
		}
		if custom || n > 14 || han*2 < n || n < 4 {
			size := min(width*0.084, stage*0.091)
			align := ui.Center
			if mode == poemInitial || mode == poemSlope {
				align = ui.Start
			}
			if mode == poemTwin || mode == poemCouplet {
				align = ui.End
			}
			t := reveal(0)
			plain := ui.Column(c.Key("plain")).Absolute().Left(cx-width/2).Top(cy-size*2).Size(width, size*4).Justify(ui.Center).Opacity(t)
			if t < 1 {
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
				p.currentLyric(c, line, l, width, size, align)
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
		split := mode == poemStagger && n >= 6
		paired := split || mode == poemTwin || mode == poemCouplet
		count := n
		cut := n / 2
		if paired {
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
		size := min(stage*0.074, width/(float32(count)+1)*0.96)
		if split {
			size = min(size, width*0.45/(float32(count)+0.6))
		}
		if vertical {
			size = min(w*0.105, stage*0.70/(float32(n)*1.26+0.9))
			if mode == poemSeal {
				size *= 0.86
				seal := size * 0.8
				red := ui.Hex("#bd4431")
				ui.Box(c.Key("seal")).Absolute().Left(cx-size*1.85).Top(cy+stage*0.14).Size(seal, seal).Center().Radius(seal*0.1).Border(max(1, seal*0.05), red).Opacity(0.78 * reveal(enter)).AccessHidden(true).Children(func() {
					ui.Text(c, string(text[0])).FontSize(seal * 0.8).FontWeight(600).TextColor(red)
				})
			}
		}
		// Fit each composition to its longest row or column.
		switch mode {
		case poemTwin:
			size = min(width*0.14, stage*0.52/(float32(count)*1.34))
			ui.Box(c.Key("spine")).Absolute().Left(cx-0.5).Top(cy-stage*0.31).Size(1, stage*0.55).Background(ui.Hex("#ebbd85").Alpha(0.56)).TransformOrigin(0.5, 0).Scale(1, reveal(0))
		case poemMoon:
			size = min(width/(float32(n)*1.37), stage*0.095)
			radius := min(width*0.185, stage*0.237)
			ui.Box(c.Key("moon")).Absolute().Left(cx-radius).Top(cy-radius*1.2).Size(2*radius, 2*radius).Radius(radius).Gradient(ui.Hex("#f8daae").Alpha(0.26), ui.Hex("#db7541").Alpha(0.01), 174).Border(1, ui.Hex("#ffe1aa").Alpha(0.34)).Opacity(reveal(0))
		case poemInitial:
			size = min(width/(float32(n)*1.28+1.65), stage*0.105)
		case poemSlope:
			size = min(width/(float32(n)*1.29), stage*0.085)
		case poemCouplet:
			size = min(width/(float32(count)*1.38+1), stage*0.112)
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
				case poemMoon:
					x += offset * size * 1.31
					y += stage * (0.68*u*u - 0.105)
					factor = 1.2 - 0.6*max(u, -u)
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
				delay := float64(i) * enter / float64(n)
				if paired && group == 1 {
					delay += enter * 0.54
				}
				if motion == poemGather {
					delay = float64(max(u, -u)) * enter * 1.7
				}
				t := reveal(delay)
				d := 1 - t
				half := size * max(1, factor)
				glyph := ui.Box(c.Key(i)).Absolute().Left(x-half).Top(y-half).Size(2*half, 2*half).Center().AccessHidden(true).Opacity(t)
				if d > 0 {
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
						glyph.Translate(0, d*size*0.48).Blur(d * size * 0.16)
					}
				}
				glyph.Children(func() {
					ui.Text(c, string(ch)).FontSize(size*factor).FontWeight(500).TextColor(white).TextShadow(0, 1, 6, ink)
				})
			}
		})
		if translation != "" {
			if cut := strings.IndexAny(translation, ",，;；"); split && cut > 0 {
				parts := []string{translation[:cut], strings.TrimSpace(strings.TrimLeft(translation[cut:], ",，;；"))}
				if parts[1] != "" {
					for i, part := range parts {
						dir := float32(2*i - 1)
						span := width * 0.43
						ui.Text(c.Key(2+i), part).Absolute().Left(cx + dir*width*0.164 - span/2).Top(cy + dir*stage*0.082 + size*0.96).Width(span).SingleLine().Ellipsis("…").TextAlign(ui.Center).FontSize(clamp32(size*0.32, 12, 24)).TextColor(white.Alpha(0.8)).Opacity(reveal(enter * (0.45 + float64(i)*0.8)))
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
			tr := ui.Text(c.Key("translation"), translation).Absolute().Left(x - length/2).Top(y - font*0.7).Width(length).TextAlign(ui.Center).FontSize(font).MaxLines(2).Ellipsis("…").TextColor(white.Alpha(0.8)).Opacity(reveal(enter * 0.6))
			if side {
				tr.Rotate(90)
			}
		}
	})
	return focus
}
