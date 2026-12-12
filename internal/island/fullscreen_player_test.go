package island

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"dynamicisland/internal/audiolevel"
	"dynamicisland/internal/audioout"
	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func TestPlayerEffects(t *testing.T) {
	if len(playerEffects) != 8 {
		t.Fatal("missing effects")
	}
	for i, e := range playerEffects {
		t.Run(e.id, func(t *testing.T) {
			if e.name == "" || e.id == "" || playerEffectIndex(e.id) != i || e.program() == nil {
				t.Fatal("invalid effect")
			}
		})
	}
}

func testPlayer(t *testing.T) (*fullscreenPlayer, *island) {
	t.Helper()
	a := &island{statePath: filepath.Join(t.TempDir(), "state.json"), expanded: true}
	a.audioOut.listFn = func() ([]audioout.Device, error) { return nil, nil }
	a.media.track = nowplaying.Track{Title: "潮汐", Artist: "示例歌手", Duration: 240, Position: 80, Toggle: true, Previous: true, Next: true, Seek: true}
	line := lyrics.Line{At: 79, Text: "海风吹过", Words: []lyrics.Word{
		{Text: "海风", Start: 79, End: 79.5},
		{Text: "吹过", Start: 79.5, End: 81},
	}}
	a.lyrics.cache = map[lyrics.Song]lyricCacheEntry{songForTrack(a.media.track): {lines: lyrics.Lines{line}}}
	return &fullscreenPlayer{opacity: 1}, a
}

func TestPlayerEnergy(t *testing.T) {
	var e playerEnergy
	var bars audiolevel.Bars
	for i := range bars {
		if i < 14 {
			bars[i] = 1
		} else if i < 34 {
			bars[i] = 0.55
		} else {
			bars[i] = 0.2
		}
	}
	e.update(bars, 32*time.Millisecond)
	if !(e.low < 1 && e.low > e.mid && e.mid > e.high && e.high > 0 && e.pulse > 0) {
		t.Fatalf("attack: %+v", e)
	}
	first := e
	for range 30 {
		e.update(bars, 32*time.Millisecond)
	}
	if e.low <= first.low || e.pulse >= first.pulse*0.2 {
		t.Fatalf("sustain: %+v", e)
	}
	e.update(audiolevel.Bars{}, 32*time.Millisecond)
	if e.low < 0.7 {
		t.Fatal("abrupt release")
	}
	e.update(audiolevel.Bars{}, 2*time.Second)
	if max(e.low, e.mid, e.high, e.pulse) > 0.001 {
		t.Fatalf("silence: %+v", e)
	}
}

func TestPlayerInteraction(t *testing.T) {
	p, a := testPlayer(t)
	closes := 0
	p.close = func() { closes++ }
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 800, 560, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, tc := range []struct {
		key  ui.Key
		want int
	}{{ui.KeyLeft, len(playerEffects) - 1}, {ui.KeyRight, 0}, {ui.KeyTab, 1}} {
		v.Key(0, tc.key)
		if p.effect != tc.want {
			t.Fatalf("key %v: %v", tc.key, p.effect)
		}
	}
	v.Advance(time.Second)
	v.Wheel(12, 12, 0, 40)
	if p.effect != 2 {
		t.Fatalf("wheel: %d", p.effect)
	}
	if err := v.Click("更多选项"); err != nil {
		t.Fatal(err)
	}
	if err := v.ChooseMenuItem("背景效果", "星云脉冲"); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSettings(a.settingsPath())
	if err != nil || loaded.PlayerEffect != "nebula" {
		t.Fatalf("saved: %q %v", loaded.PlayerEffect, err)
	}
	if err := os.WriteFile(a.settingsPath(), []byte(`{"playerEffect":"unknown"}`), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err = loadSettings(a.settingsPath())
	if err != nil || loaded.PlayerEffect != "artwork" {
		t.Fatal("invalid effect fallback")
	}
	v.Advance(5 * time.Second)
	v.Advance(250 * time.Millisecond)
	if p.opacity != 0 {
		t.Fatalf("idle opacity: %f", p.opacity)
	}
	v.Move(50, 80)
	v.Advance(250 * time.Millisecond)
	if p.opacity != 1 {
		t.Fatalf("wake opacity: %f", p.opacity)
	}
	v.ClickAt(12, 80)
	v.ClickAt(12, 80)
	if closes != 1 {
		t.Fatalf("background double click: %d", closes)
	}
	if err := v.Click("退出全屏"); err != nil || closes != 2 {
		t.Fatalf("close: %v %d", err, closes)
	}
	v.Key(0, ui.KeyEscape)
	if closes != 3 {
		t.Fatal("escape")
	}
}

func TestPlayerAnimationLifecycle(t *testing.T) {
	p, a := testPlayer(t)
	v := ui.NewTester(func(c *ui.Context) { p.view(c, a) }, 180, 120)
	if p.scene.canvas == nil || len(p.words.rows) == 0 {
		t.Fatal("missing shader output or word layout")
	}
	initial := p.scene.canvas
	v.Key(0, ui.KeyRight)
	if p.scene.previous != initial || p.scene.canvas == initial {
		t.Fatal("transition did not retain the outgoing image")
	}
	v.Advance(120 * time.Millisecond)
	if p.scene.rendered != v.Now().Add(-120*time.Millisecond) {
		t.Fatal("idle shader redrawn at transition rate")
	}
	before := v.Image().RGBAAt(6, 6)
	v.Key(0, ui.KeyRight)
	after := v.Image().RGBAAt(6, 6)
	if d := int(before.R) - int(after.R); d < -3 || d > 3 {
		t.Fatalf("interrupted fade jumped: %v -> %v", before, after)
	}
	v.Advance(500 * time.Millisecond)
	if p.scene.previous != nil {
		t.Fatal("transition retained an unused canvas")
	}
	v.SetWindowHidden(true)
	clock := p.clock
	v.Advance(time.Second)
	if p.clock != clock || p.scene.canvas != nil || p.capture != nil {
		t.Fatal("hidden window still animates")
	}
	v.SetWindowHidden(false)
	v.SetPreferences(ui.Preferences{ReduceMotion: true})
	clock = p.clock
	v.Advance(6 * time.Second)
	if p.clock != clock || p.scene.canvas != nil || p.opacity != 0 {
		t.Fatal("reduced motion should settle")
	}
}

func TestPlayerKeepsPreviewWhenOccluded(t *testing.T) {
	p, a := testPlayer(t)
	p.layout = playerLayoutIndex("center")
	now := time.Now()
	a.media.track.Playing, a.media.track.Rate, a.media.track.Sampled = true, 1, now
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 320, 240, ui.TesterOptions{Now: now})
	background := v.Image().RGBAAt(8, 8)
	v.SetWindowHidden(true)
	if got := v.Image().RGBAAt(8, 8); got != background {
		t.Fatalf("hidden frame lost the player's background: got %v, want %v", got, background)
	}
	if !v.HasText(a.media.track.Title) {
		t.Fatal("hidden frame lost the track title")
	}
	clock := p.clock
	v.Advance(time.Second)
	if p.clock != clock || p.capture != nil {
		t.Fatal("hidden player kept animating")
	}
	v.SetWindowHidden(false)
	if p.scene.canvas == nil || !v.HasText(a.media.track.Title) {
		t.Fatal("player failed to restore the visible frame")
	}
}

func TestPlayerBackgroundFocusInvalidation(t *testing.T) {
	for _, tc := range []struct {
		effect    string
		usesFocus bool
	}{
		{"artwork", false}, {"mist", false}, {"embers", false}, {"metal", true},
	} {
		t.Run(tc.effect, func(t *testing.T) {
			var scene playerScene
			frame := playerFrame{effect: playerEffectIndex(tc.effect), center: ui.Point{X: 0.2, Y: 0.4}}
			v := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { scene.draw(p, r, frame, 1, time.Second) })
			}, 160, 90)
			firstPaint, values := scene.rendered, scene.uniforms
			v.Advance(40 * time.Millisecond)
			frame.center = ui.Point{X: 0.5, Y: 0.6}
			v.Frame()
			if redrew := scene.rendered.After(firstPaint); redrew != tc.usesFocus {
				t.Fatalf("focus change redrew background: %v, want %v", redrew, tc.usesFocus)
			}
			v.Advance(time.Second)
			v.Frame()
			if !scene.rendered.Equal(v.Now()) || scene.uniforms != values {
				t.Fatal("scheduled background update did not reuse its uniform values")
			}
		})
	}
}

func TestPlayerBackgroundUniformsDoNotAllocate(t *testing.T) {
	program := playerEffects[playerEffectIndex("artwork")].program()
	values := program.NewValues()
	frame := playerFrame{palette: [3]ui.Color{ink, ui.Hex("#cf701f"), white}}
	if allocs := testing.AllocsPerRun(100, func() {
		frame.clock += 0.01
		frame.setUniforms(program, values, 0)
	}); allocs != 0 {
		t.Fatalf("background uniforms allocated %g times per frame", allocs)
	}
}

func TestPlayerEntry(t *testing.T) {
	_, a := testPlayer(t)
	v := ui.NewTester(func(c *ui.Context) { a.stageMediaPanel(c, true) }, 420, 160)
	for _, tc := range []struct {
		playing, expanded bool
		title             string
		want              bool
	}{
		{false, true, "潮汐", false}, {true, true, "潮汐", true}, {true, false, "潮汐", false}, {true, true, " ", false},
	} {
		a.media.track.Playing, a.expanded, a.media.track.Title = tc.playing, tc.expanded, tc.title
		v.Frame()
		if _, ok := v.Find("全屏播放"); ok != tc.want {
			t.Fatalf("entry: %+v, visible=%v", tc, ok)
		}
	}
}

// This test compiles with both native mygo backends and needs no desktop.
func TestPlayerWindowOnSecondaryDisplay(t *testing.T) {
	p, a := testPlayer(t)
	bounds := mygo.Rectangle{X: -1920, Y: 120, Width: 1920, Height: 1080}
	opts := p.windowOptions(a, bounds)
	if !opts.FullScreen || !opts.Frameless || opts.Parent != nil || opts.Content == nil || opts.Position == nil || opts.Position.X != bounds.X || opts.Position.Y != bounds.Y || opts.Width != bounds.Width || opts.Height != bounds.Height {
		t.Fatal("player must open independently on the island display")
	}
}

// Alternating bass should change the light and swell without dragging the
// entire surface back and forth. Compare adjacent frames at a fixed phase.
func TestPlayerBassDisplacement(t *testing.T) {
	for i, effect := range playerEffects {
		t.Run(effect.id, func(t *testing.T) {
			frame := playerFrame{effect: i, center: ui.Point{X: 0.5, Y: 0.39}, clock: 3, palette: rimGlowPalette(ui.Hex("#339ccc"), true)}
			render := func(low float32) []byte {
				frame.energy.swell = low
				var scene playerScene
				v := ui.NewTester(func(c *ui.Context) {
					ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { scene.draw(p, r, frame, 1, time.Second/30) })
				}, 160, 90)
				return v.Image().Pix
			}
			before, after := render(0.35), render(0.6)
			changed := 0
			different := false
			for j := 0; j < len(before); j += 4 {
				for k := range 3 {
					d := int(before[j+k]) - int(after[j+k])
					different = different || d != 0
					if d > 20 || d < -20 {
						changed++
						break
					}
				}
			}
			if !different {
				t.Fatal("bass response lost")
			}
			if changed > 144 {
				t.Errorf("large bass-driven change in %d of 14400 pixels", changed)
			}
		})
	}
}

func TestPlayerBackgroundDoesNotRebuildContent(t *testing.T) {
	p, a := testPlayer(t)
	a.monitor = &performanceMonitor{}
	builds := 0
	v := ui.NewTester(func(c *ui.Context) { builds++; p.view(c, a) }, 160, 100)
	initial, clock := builds, p.clock
	v.Advance(550 * time.Millisecond)
	if p.clock <= clock {
		t.Fatal("background stopped")
	}
	if builds != initial {
		t.Fatalf("background animation rebuilt foreground %d times", builds-initial)
	}
	if a.monitor.frames <= builds {
		t.Fatal("monitor should count background paints even when the view isn't rebuilt")
	}
}

func TestPlayerAlternatingBassKeepsMovingForward(t *testing.T) {
	var player fullscreenPlayer
	var loud audiolevel.Bars
	for i := range loud[:14] {
		loud[i] = 1
	}
	for i := range 60 {
		bars := audiolevel.Bars{}
		if i%2 == 0 {
			bars = loud
		}
		clock, swell := player.clock, player.energy.swell
		player.advanceBackground(bars, time.Second/30)
		if player.clock <= clock {
			t.Fatalf("phase reversed on frame %d", i)
		}
		if delta := player.energy.swell - swell; delta > 0.08 || delta < -0.08 {
			t.Fatalf("bass envelope jumped by %f on frame %d", delta, i)
		}
	}
	if player.clock <= 0.24*2 || player.energy.swell == 0 {
		t.Fatal("bass no longer drives the background")
	}
}

func playerVerse(a *island) {
	song := songForTrack(a.media.track)
	current := a.lyrics.cache[song].lines[0]
	a.lyrics.cache[song] = lyricCacheEntry{lines: lyrics.Lines{
		{At: 64, Text: "暮色渐渐沉入远山"},
		{At: 68, Text: "窗外的灯火亮起来"},
		{At: 72, Text: "浪花在岸边写下名字"},
		{At: 76, Text: "我仍在原地等候"},
		current,
		{At: 83, Text: "远处的船慢慢离开"},
		{At: 87, Text: "和晚霞一起"},
		{At: 91, Text: "海面映着一弯月亮"},
		{At: 95, Text: "潮声沿着长街走远"},
	}}
}

func TestPlayerLayouts(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	if len(playerLayouts) != 11 || playerLayouts[playerLayoutIndex("")].id != "split" {
		t.Fatal("unexpected default layouts")
	}
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 960, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for i, l := range playerLayouts {
		if playerLayoutIndex(l.id) != i || p.layout != i || l.name == "" {
			t.Fatalf("layout %d: %s", i, l.name)
		}
		for _, label := range []string{"播放", "上一首", "下一首", "播放进度", "退出全屏", "更多选项"} {
			if _, ok := v.Find(label); !ok {
				t.Errorf("%s missing %s", l.id, label)
			}
		}
		more, _ := v.Find("更多选项")
		prev, _ := v.Find("上一首")
		play, _ := v.Find("播放")
		next, _ := v.Find("下一首")
		seek, _ := v.Find("播放进度")
		if play.W != 44 || play.H != 44 || play.X-prev.X != 48 || next.X-play.X != 48 || prev.Y != play.Y || next.Y != play.Y {
			t.Errorf("%s inconsistent playback buttons: %v %v %v", l.id, prev, play, next)
		}
		if seek.H != 26 || !v.HasText("1:20") || !v.HasText("−2:40") {
			t.Errorf("%s inconsistent timeline: %v %v", l.id, seek, v.Texts())
		}
		if more.X+more.W > prev.X || more.Y < seek.Y+seek.H || more.Y+more.H/2 != play.Y+play.H/2 {
			t.Errorf("%s: style %v previous %v play %v seek %v", l.id, more, prev, play, seek)
		}
		for _, label := range []string{"隐藏歌词", "切换布局，当前为" + l.name, "海浪"} {
			if _, ok := v.Find(label); ok {
				t.Errorf("obsolete control %s", label)
			}
		}
		if _, ok := v.Find("专辑封面"); ok != (l.id == "split" || l.id == "center" || l.id == "vinyl" || l.id == "orbit" || l.id == "panorama" || l.id == "poster") {
			t.Errorf("%s cover: %v", l.id, ok)
		}
		if v.HasText("我仍在原地等候") != (l.id == "split" || l.id == "lyrics" || l.id == "vinyl" || l.id == "vanish") {
			t.Errorf("%s adjacent line: %v", l.id, v.Texts())
		}
		if !v.HasText("海风吹过") {
			t.Errorf("%s current line: %v", l.id, v.Texts())
		}
		if l.id == "split" {
			if err := v.Click("更多选项"); err != nil {
				t.Fatal(err)
			}
			if err := v.ChooseMenuItem("播放布局", "纯歌词"); err != nil {
				t.Fatal(err)
			}
			v.Advance(10 * time.Millisecond)
		} else {
			v.Key(0, ui.KeyL)
		}
		saved, err := loadSettings(a.settingsPath())
		if err != nil || saved.PlayerLayout != playerLayouts[(i+1)%len(playerLayouts)].id || p.effect != playerEffectIndex(saved.PlayerEffect) {
			t.Fatalf("layout save %q %v", saved.PlayerLayout, err)
		}
	}
	if p.layout != 0 {
		t.Fatal("layout cycle did not wrap")
	}
	for _, id := range []string{"minimal", "tape", "atlas"} {
		data := []byte(`{"playerLayout":"` + id + `","playerEffect":"metal"}`)
		if err := os.WriteFile(a.settingsPath(), data, 0600); err != nil {
			t.Fatal(err)
		}
		saved, err := loadSettings(a.settingsPath())
		if err != nil || saved.PlayerLayout != "split" || saved.PlayerEffect != "metal" {
			t.Fatalf("removed layout %q: layout=%q effect=%q err=%v", id, saved.PlayerLayout, saved.PlayerEffect, err)
		}
	}
}

func TestPlayerRemovedEffectPreference(t *testing.T) {
	_, a := testPlayer(t)
	for _, id := range []string{"ocean", "filaments"} {
		data := []byte(`{"playerLayout":"center","playerEffect":"` + id + `"}`)
		if err := os.WriteFile(a.settingsPath(), data, 0600); err != nil {
			t.Fatal(err)
		}
		saved, err := loadSettings(a.settingsPath())
		if err != nil || saved.PlayerLayout != "center" || saved.PlayerEffect != "artwork" {
			t.Fatalf("removed effect %q: layout=%q effect=%q err=%v", id, saved.PlayerLayout, saved.PlayerEffect, err)
		}
	}
}

func TestPlayerLayoutFallback(t *testing.T) {
	for _, id := range []string{"split", "lyrics"} {
		for _, progress := range []bool{false, true} {
			p, a := testPlayer(t)
			p.layout = playerLayoutIndex(id)
			if progress {
				a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{}
			} else {
				a.media.track.Position = 0
				a.media.track.Duration = 0
			}
			v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 1200, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			title, ok := v.Find("潮汐")
			if !ok || !v.HasText("示例歌手") || p.lyricArea.W != 0 || title.X+title.W/2 != 600 {
				t.Fatalf("%s fallback %v: %v, %v", id, progress, title, v.Texts())
			}
			if _, ok := v.Find("专辑封面"); ok != (id == "split") {
				t.Fatalf("%s unexpected cover", id)
			}
		}
	}
}

func TestPlayerVinylRingCoverage(t *testing.T) {
	const side = 320
	fast := false
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(g *ui.Painter, r ui.Rect) {
			drawVinylSurface(g, r, fast)
		})
	}, side, side)
	v.SetScale(2)
	ref := bytes.Clone(v.Image().Pix)
	fast = true
	v.Frame()
	// The native border snaps to device pixels. Compare the integrated
	// brightness of each ring with the centered antialiased path.
	for _, radius := range []float64{0.76 * side, 0.85 * side, 0.94 * side, side - 1} {
		var delta, n int
		img := v.Image()
		for y := 0; y < 2*side; y++ {
			for x := 0; x < 2*side; x++ {
				if math.Abs(math.Hypot(float64(x-side)+0.5, float64(y-side)+0.5)-radius) > 3 {
					continue
				}
				i := img.PixOffset(x, y)
				delta += int(img.Pix[i]) - int(ref[i])
				n++
			}
		}
		if math.Abs(float64(delta)/float64(n)) > 2 {
			t.Fatalf("ring at %.1f changed mean intensity by %.2f", radius, float64(delta)/float64(n))
		}
	}
}

func TestPlayerGroupedWordShadows(t *testing.T) {
	p, _ := testPlayer(t)
	p.scene.accelerated = true
	line := lyrics.Line{Text: "海风", Words: []lyrics.Word{{Text: "海", End: 0.6}, {Text: "风", Start: 0.6, End: 1.2}}}
	l := playerLyricState{}
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.Hex("#89462c")).Center().Children(func() {
			p.currentLyric(c, line, l, 240, 64, ui.Center)
		})
	}, 240, 128)
	for _, tc := range []struct {
		pos     float64
		pending int
	}{{0, 2}, {0.04, 1}, {0.08, 0}, {0.61, 0}, {1.2, 0}, {0.04, 1}} {
		pos := tc.pos
		l.pos = pos
		p.layout = playerLayoutIndex("lyrics")
		v.Frame()
		ref := bytes.Clone(v.Image().Pix)
		nodes := len(v.Texts())
		for _, id := range []string{"vinyl", "vanish"} {
			p.layout = playerLayoutIndex(id)
			v.Frame()
			if len(v.Texts()) != nodes+tc.pending {
				t.Fatalf("%s at %.2f: unexpected number of temporary shadow copies, got %v", id, pos, v.Texts())
			}
			var sum, peak int
			for i, b := range v.Image().Pix {
				diff := int(b) - int(ref[i])
				sum += max(diff, -diff)
				peak = max(peak, diff, -diff)
			}
			if peak > 24 || sum > len(ref)/2 {
				t.Fatalf("%s at %.2f: shadow delta peak %d, mean %.3f", id, pos, peak, float64(sum)/float64(len(ref)))
			}
		}
	}
}

func TestPlayerVinylLyricSpacing(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	a.media.track.Position = 84
	a.settings.ShowLyricTranslation = true
	lines := a.lyrics.cache[songForTrack(a.media.track)].lines
	lines[5].Text = "远处的船慢慢离开，灯火摇曳在遥远的海面上，渐渐没入夜色"
	lines[5].Translation = "The boat sails away"
	for _, w := range []int{360, 480, 1470} {
		h := w * 5 / 8
		v := ui.NewTester(func(c *ui.Context) {
			p.vinylLayout(c, a, float32(w), float32(h))
		}, w, h)
		var bottom float32
		for _, text := range []string{lines[3].Text, lines[4].Text, lines[5].Text, lines[5].Translation, lines[6].Text, lines[7].Text} {
			r, ok := v.Find(text)
			if !ok || r.Y <= bottom || r.X+r.W > float32(w) {
				t.Fatalf("width %d: %q at %v, previous bottom %v", w, text, r, bottom)
			}
			bottom = r.Y + r.H
		}
	}
}

func TestPlayerVinylRotationDoesNotRebuildLyrics(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	p.opacity = 0
	cover := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 32 {
			cover.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	p.art.cover = ui.NewBitmap(cover)
	builds := 0
	v := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Box(c).Fill().Background(ink).Children(func() { p.vinylLayout(c, a, 480, 320) })
	}, 480, 320)
	// Between untimed lines only the record should request frames.
	track := &a.media.track
	track.Position, track.Playing, track.Rate, track.Sampled = 84, true, 1, v.Now()
	v.Frame()
	initial := builds
	before := bytes.Clone(v.Image().Pix)
	v.Advance(400 * time.Millisecond)
	if builds != initial || bytes.Equal(before, v.Image().Pix) {
		t.Fatalf("rotation rebuilt lyrics %d times or stopped", builds-initial)
	}
	// A media-session correction within the same line must not turn the disc.
	v.Frame()
	beforeCorrection := bytes.Clone(v.Image().Pix)
	track.Position, track.Sampled = 85.5, v.Now()
	v.Frame()
	if !bytes.Equal(beforeCorrection, v.Image().Pix) {
		t.Fatal("playback position correction jumped the record")
	}
	track.Playing = false
	v.Frame()
	before = bytes.Clone(v.Image().Pix)
	v.Advance(time.Second)
	track.Playing, track.Sampled = true, v.Now()
	v.Frame()
	if !bytes.Equal(before, v.Image().Pix) {
		t.Fatal("resume included the paused time in the rotation")
	}
	for _, fps := range waveFrameRates {
		a.settings.WaveFPS = fps
		v.Frame()
		if fps == 0 {
			if !v.FramePending() {
				t.Fatal("unlimited rotation should follow display refresh")
			}
			continue
		}
		before = bytes.Clone(v.Image().Pix)
		v.Advance(time.Second/time.Duration(fps) - time.Millisecond)
		v.Frame() // An unrelated repaint before the next record frame.
		if !bytes.Equal(before, v.Image().Pix) {
			t.Fatalf("record advanced early at %d FPS", fps)
		}
		v.Advance(time.Millisecond)
		if bytes.Equal(before, v.Image().Pix) {
			t.Fatalf("record skipped its deadline at %d FPS", fps)
		}
	}
	before = bytes.Clone(v.Image().Pix)
	p.art.cover = ui.NewBitmap(image.NewRGBA(cover.Bounds()))
	v.Frame()
	if bytes.Equal(before, v.Image().Pix) {
		t.Fatal("new cover did not replace the cached record label")
	}
}

func TestPlayerStageCaptionSpacing(t *testing.T) {
	for _, id := range []string{"orbit", "panorama", "vanish", "poster"} {
		p, a := testPlayer(t)
		p.layout = playerLayoutIndex(id)
		playerVerse(a)
		a.media.artwork = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 128, 128)))
		a.settings.ShowLyricTranslation = true
		lines := a.lyrics.cache[songForTrack(a.media.track)].lines
		lines[4].Text = "远处的船慢慢离开，灯火摇曳在遥远的海面上，晚霞染红了天空"
		lines[4].Translation = "The boat sails away"
		for _, size := range [][2]int{{480, 300}, {390, 844}, {1280, 720}} {
			v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, size[0], size[1], ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			tr, ok := v.Find(lines[4].Translation)
			seek, found := v.Find("播放进度")
			if !ok || !found || tr.Y+tr.H > seek.Y {
				t.Errorf("%s %v: translation %v, seek %v", id, size, tr, seek)
			}
		}
	}
}

func TestPlayerOrbitRays(t *testing.T) {
	p, a := testPlayer(t)
	p.opacity = 0
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ink).Children(func() { p.orbitLayout(c, a, 640, 910) })
	}, 640, 910)
	// Sample inside each diagonal ray, then between it and its neighbour.
	bright := func(angle, radius float64) bool {
		x := int(320 + radius*math.Sin(angle))
		y := int(296 - radius*math.Cos(angle))
		r, g, b, _ := v.Image().At(x, y).RGBA()
		return max(r, g, b) > 0x6000
	}
	for i := range 4 {
		angle := math.Pi/4 + float64(i)*math.Pi/2
		if !bright(angle, 179) || bright(angle+math.Pi/160, 179) {
			t.Errorf("misaligned orbit ray in quadrant %d", i)
		}
	}
	for i := range 8 {
		p.orbitBars[i] = 1
	}
	v.Frame()
	if !bright(0, 220) || bright(math.Pi, 220) {
		t.Fatal("bass should extend the top rays independently of the high bands")
	}
}

func TestPoemWordProgressAndSeek(t *testing.T) {
	p, a := testPlayer(t)
	p.opacity = 0
	a.settings.ShowLyricTranslation = true
	song := songForTrack(a.media.track)
	line := lyrics.Line{At: 10, Text: "春风拂面明月照山", Translation: "Spring breeze, moonlight", Words: []lyrics.Word{
		{Text: "春风", Start: 10, End: 10.8}, {Text: "拂", Start: 10.8, End: 11.1}, {Text: "面", Start: 11.1, End: 13.6},
		{Text: "明月", Start: 14, End: 15}, {Text: "照山", Start: 15, End: 16},
	}}
	a.lyrics.cache[song] = lyricCacheEntry{lines: lyrics.Lines{line, {At: 17, Text: "下一句"}}}
	a.media.track.Position = 11.6
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ink).Children(func() { p.poemLayout(c, a, 800, 520) })
	}, 800, 520)
	before := bytes.Clone(v.Image().Pix)
	a.media.track.Position = 13.9
	v.Frame()
	if !bytes.Equal(before, v.Image().Pix) {
		t.Fatal("second phrase appeared during the sustained note or rest")
	}
	a.media.track.Position = 14.35
	v.Frame()
	if bytes.Equal(before, v.Image().Pix) {
		t.Fatal("second phrase missing at its word onset")
	}
	a.lyrics.offsets = map[string]float64{lyricOffsetKey(song): -0.5}
	v.Frame()
	if !bytes.Equal(before, v.Image().Pix) {
		t.Fatal("negative lyric offset did not rewind the reveal")
	}
	a.lyrics.offsets = nil
	a.media.track.Position = 13.9
	a.media.track.Playing, a.media.track.Rate, a.media.track.Sampled = true, 2, v.Now()
	v.Frame()
	v.Advance(160 * time.Millisecond)
	if bytes.Equal(before, v.Image().Pix) {
		t.Fatal("next onset did not wake at double playback speed")
	}
	a.media.track.Playing = false
	a.media.track.Position = 11.6
	v.Frame()
	if !bytes.Equal(before, v.Image().Pix) {
		t.Fatal("paused seek showed unsung words")
	}
}

func TestPoemHidesUpcomingWords(t *testing.T) {
	for _, effect := range playerWordEffects {
		t.Run(effect.name, func(t *testing.T) {
			p, a := testPlayer(t)
			p.opacity = 0
			a.settings.PlayerWordEffect = effect.id
			lines := lyrics.Lines{{At: 10}}
			a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{lines: lines}
			render := func(pos float64, tail string) []byte {
				const start = "春风吹过远山明月照亮长街"
				lines[0].Text = start + tail
				lines[0].Words = []lyrics.Word{{Text: start, Start: 10, End: 13}, {Text: tail, Start: 16, End: 18}}
				a.media.track.Position = pos
				v := ui.NewTester(func(c *ui.Context) { p.poemLayout(c, a, 840, 540) }, 840, 540)
				return v.Image().Pix
			}
			if !bytes.Equal(render(14, "流水潺潺"), render(14, "星光点点")) {
				t.Fatal("changing unsung words affected the displayed lyric")
			}
			if bytes.Equal(render(18, "流水潺潺"), render(18, "星光点点")) {
				t.Fatal("last words never appeared")
			}
		})
	}
}

func TestPoemCueTiming(t *testing.T) {
	line := lyrics.Line{At: 20, Text: "春风拂面明月照山"}
	text := []rune(line.Text)
	for _, duration := range []float64{2, 8} {
		cues := poemCues(line, text, 4, line.At+duration)
		if cues[4].at != line.At+duration/2 || cues[7].at+cues[7].fade > line.At+duration {
			t.Fatalf("phrase timing for %vs: %v", duration, cues)
		}
	}
	line.Words = []lyrics.Word{{Text: "春风", Start: 20.4, End: 21.6}, {Text: "拂面", Start: 22, End: 23}, {Text: "明月照山", Start: 26, End: 28}}
	cues := poemCues(line, text, 4, 28)
	for i, want := range []float64{20.4, 21, 22, 22.5, 26, 26.5, 27, 27.5} {
		if math.Abs(cues[i].at-want) > 1e-6 {
			t.Fatalf("glyph %d onset %f, want %f", i, cues[i].at, want)
		}
	}
}

func testFocusedCouplet(t *testing.T) (*fullscreenPlayer, *island) {
	t.Helper()
	p, a := testPlayer(t)
	p.opacity = 0
	song := songForTrack(a.media.track)
	lines := lyrics.Lines{{Text: "甲"}, {At: 2, Text: "乙"}, {At: 4, Text: "丙"}, {At: 6, Text: "丁"},
		{At: 8, Text: "春风拂面明月照山", Words: []lyrics.Word{
			{Text: "春", Start: 8, End: 9}, {Text: "风拂面明月照山", Start: 9, End: 12},
		}}}
	a.lyrics.cache[song] = lyricCacheEntry{lines: lines}
	if mode, motion := poemStyle(lyricOffsetKey(song), 4); mode != poemCouplet || motion != poemFocus {
		t.Fatal("fixture must exercise a focused couplet")
	}
	return p, a
}

func TestPoemFocusGlyphKeepsItsBounds(t *testing.T) {
	p, a := testFocusedCouplet(t)
	// Compare the first character against a full square layer. Narrowing the
	// blur must not move the baseline or cut off its shadow.
	const w, h = 800, 500
	const size = h * 0.112
	const x, y = w/2 - 1.5*size*1.32, h/2 - size*0.85 - h*0.045
	for _, fraction := range []float32{0.5, 0.9, 1} {
		a.media.track.Position = 8 + float64(fraction)*0.24
		progress := fraction * fraction * (3 - 2*fraction)
		want := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Background(ink).Children(func() {
				box := ui.Box(c).Absolute().Left(x-size).Top(y-size).Size(2*size, 2*size).Center().
					Opacity(progress).Translate(0, (1-progress)*size*0.48)
				if fraction == 0.5 {
					box.Blur(size * 0.08)
				}
				box.Children(func() {
					ui.Text(c, "春").Font(poemFont).FontSize(size).FontWeight(500).TextColor(white).TextShadow(0, 1, 6, ink)
				})
			})
		}, w, h)
		reference := want.Image().Pix
		for _, accelerated := range []bool{false, true} {
			p.scene.accelerated = accelerated
			got := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Fill().Background(ink).Children(func() { p.poemLayout(c, a, w, h) })
			}, w, h)
			for i, v := range got.Image().Pix {
				if diff := int(v) - int(reference[i]); diff < -2 || diff > 2 {
					t.Fatalf("accelerated=%v focus at %.2f differs from the full glyph at byte %d by %d", accelerated, fraction, i, diff)
				}
			}
		}
	}
}

func TestPoemControlFadeScalesFixedGlyphs(t *testing.T) {
	p, a := testFocusedCouplet(t)
	p.scene.accelerated = true
	a.media.track.Position = 8.5
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ink).Children(func() { p.poemLayout(c, a, 800, 500) })
	}, 800, 500)
	full, ok := v.Find("春")
	if !ok {
		t.Fatal("missing first character")
	}
	var initial image.Rectangle
	for _, opacity := range []float32{0, 0.25, 0.75, 1, 0.5, 0} {
		p.opacity = opacity
		v.Frame()
		box, ok := v.Find("春")
		if !ok || opacity < 1 && box.W != full.W {
			t.Fatalf("opacity %.2f changed the rasterized glyph width from %.2f to %.2f", opacity, full.W, box.W)
		}
		// The drawn character still follows the stage while its source stays fixed.
		img := v.Image()
		bounds := image.Rectangle{}
		for y := 0; y < 300; y++ {
			for x := 0; x < 400; x++ {
				if img.RGBAAt(x, y).R > 100 {
					bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if bounds.Empty() {
			t.Fatalf("character missing at opacity %.2f", opacity)
		}
		if initial.Empty() {
			initial = bounds
		}
		ratio := 1 - 110*float64(opacity)/500
		if math.Abs(float64(bounds.Dx())-float64(initial.Dx())*ratio) > 3 ||
			math.Abs(float64(bounds.Min.Y)-float64(initial.Min.Y)*ratio) > 3 {
			t.Fatalf("opacity %.2f: glyph %v did not follow stage from %v", opacity, bounds, initial)
		}
	}
}

func TestPoemImpressionTransitions(t *testing.T) {
	var entering [][]byte
	var settled []byte
	for _, motion := range []poemTransition{poemInk, poemGold, poemEcho, poemFold} {
		progress := float32(0.55)
		leaving := false
		v := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Background(ink).Center().Children(func() {
				box := ui.Box(c).Size(96, 96).Center()
				motion.impression(box, progress, leaving)
				box.Children(func() { ui.Text(c, "风").Font(poemFont).FontSize(48).TextColor(white) })
			})
		}, 128, 128)
		frame := bytes.Clone(v.Image().Pix)
		for _, previous := range entering {
			if bytes.Equal(frame, previous) {
				t.Fatalf("transition %d duplicates another entrance", motion)
			}
		}
		entering = append(entering, frame)
		progress = 1
		v.Frame()
		if settled == nil {
			settled = bytes.Clone(v.Image().Pix)
		}
		if !bytes.Equal(settled, v.Image().Pix) || bytes.Equal(frame, settled) {
			t.Fatalf("transition %d did not settle to the original glyph (unchanged=%v)", motion, bytes.Equal(frame, settled))
		}
		leaving, progress = true, 0.4
		v.Frame()
		if bytes.Equal(settled, v.Image().Pix) {
			t.Fatalf("missing exit for %d", motion)
		}
	}
}

func TestPoemStyleSequence(t *testing.T) {
	for _, song := range []string{"潮汐", "山行", "星夜"} {
		var recent []poemComposition
		var layouts [8]bool
		var transitions [9]bool
		for i := range 120 {
			mode, move := poemStyle(song, i)
			if slices.Contains(recent, mode) {
				t.Fatalf("%s line %d repeated %d too soon", song, i, mode)
			}
			recent = append(recent, mode)
			if len(recent) > 4 {
				recent = recent[1:]
			}
			if layouts[mode] || transitions[move] {
				t.Fatalf("%s line %d repeated a style within its group", song, i)
			}
			layouts[mode], transitions[move] = true, true
			if (i+1)%len(layouts) == 0 {
				clear(layouts[:])
			}
			if (i+1)%len(transitions) == 0 {
				clear(transitions[:])
			}
			if again, motion := poemStyle(song, i); again != mode || motion != move {
				t.Fatal("seeking changed the style")
			}
		}
	}
}

func TestPoemRepeatedVerseAndSeek(t *testing.T) {
	p, a := testPlayer(t)
	p.opacity = 0
	a.settings.ShowLyricTranslation = true
	var lines lyrics.Lines
	for i := range 8 {
		at := float64(4 * i)
		lines = append(lines, lyrics.Line{At: at, Text: "风过竹林听雨声", Translation: "Listen to the rain"}, lyrics.Line{At: at + 3})
	}
	a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{lines: lines}
	v := ui.NewTesterWith(func(c *ui.Context) { p.poemLayout(c, a, 540, 360) }, 540, 360, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	var frames [][]byte
	for i := range 8 {
		a.media.track.Position = float64(i*4 + 2)
		v.Frame()
		if !v.HasText(lines[0].Text) || !v.HasText(lines[0].Translation) {
			t.Fatalf("missing verse %d", i)
		}
		frame := bytes.Clone(v.Image().Pix)
		for j, previous := range frames {
			if bytes.Equal(previous, frame) {
				t.Fatalf("same composition on verses %d and %d", j, i)
			}
		}
		frames = append(frames, frame)
	}
	a.media.track.Position = 10
	v.Frame()
	if !bytes.Equal(v.Image().Pix, frames[2]) {
		t.Fatal("seeking back changed the composition")
	}
}

func TestPlayerPoemVerses(t *testing.T) {
	p, a := testPlayer(t)
	a.settings.ShowLyricTranslation = true
	lines := lyrics.Lines{
		{At: 1, Text: "长风越过山河万里", Translation: "Over the mountains, beyond the rivers"},
		{At: 4, Text: "流云落在水中央", Translation: "Clouds on the water"},
		{At: 7, Text: "明月照亮归家路", Translation: "The moon lights the way"},
		{At: 10, Text: "A long walk beneath the stars"},
	}
	a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{lines: lines}
	a.media.track.Position = 3
	v := ui.NewTester(func(c *ui.Context) { p.poemLayout(c, a, 840, 540) }, 840, 540)
	left, ok := v.Find("Over the mountains")
	right, found := v.Find("beyond the rivers")
	if !ok || !found || left.X >= right.X || left.Y >= right.Y {
		t.Fatalf("staggered translations: %v %v", left, right)
	}
	for _, i := range []int{1, 2, 3, 0} {
		a.media.track.Position = lines[i].At + 1
		v.Frame()
		if !v.HasText(lines[i].Text) || (i == 1 || i == 2) && !v.HasText(lines[i].Translation) {
			t.Fatalf("missing verse %d after seek: %v", i, v.Texts())
		}
	}
	a.media.track.Position = 18
	a.media.track.Playing = true
	a.media.track.Rate = 1
	a.media.track.Sampled = v.Now()
	v.Frame()
	if !v.HasText(lines[3].Text) {
		t.Fatal("last line disappeared before end of track")
	}
}

func TestSparkShaderMatchesLayeredStrokes(t *testing.T) {
	const x, y, size, light = 21.25, 18.5, 4, 0.8
	render := func(batch bool) *image.RGBA {
		return ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Background(ink).Draw(func(g *ui.Painter, r ui.Rect) {
				if batch {
					sparkShader().DrawInstances(g, shader.Instances{
						Rects: []ui.Rect{{X: x - 14, Y: y - 14, W: 28, H: 28}},
						Data:  []float32{x, y, size, light}, Stride: 4,
					}, shader.Options{})
					return
				}
				trail := [][2]float32{{x - size*0.7, y - size}, {x + size*0.7, y + size}}
				g.StrokePolyline(trail, size*4.5, ui.Hex("#ff4818").Alpha(light*0.12))
				g.StrokePolyline(trail, size*1.7, ui.Hex("#ff632f").Alpha(light*0.42))
				g.StrokePolyline(trail, size, ui.Hex("#ffc098").Alpha(light))
			})
		}, 40, 40).Image()
	}
	got, want := render(true), render(false)
	// Software paths and the shader sample the stroke edges differently.
	var diff, signal float64
	for i, v := range want.Pix {
		diff += math.Abs(float64(v) - float64(got.Pix[i]))
		signal += math.Abs(float64(v) - float64(want.Pix[i%4]))
	}
	if signal == 0 || diff > 0.05*signal {
		t.Fatalf("spark differs from the three strokes by %.2f%%", 100*diff/signal)
	}
}

func TestPlayerEmberClock(t *testing.T) {
	p, a := testPlayer(t)
	p.effect = playerEffectIndex("embers")
	v := ui.NewTester(func(c *ui.Context) { p.view(c, a) }, 320, 220)
	a.media.track.Playing = true
	a.media.track.Sampled = v.Now()
	v.Advance(200 * time.Millisecond)
	v.Frame()
	if p.emberClock == 0 {
		t.Fatal("embers failed to rise without capture")
	}
	a.media.track.Playing = false
	v.Frame()
	paused := p.emberClock
	v.Advance(300 * time.Millisecond)
	v.Frame()
	if p.emberClock != paused {
		t.Fatal("embers drifted during pause")
	}
}

func TestPlayerLayoutMotion(t *testing.T) {
	for _, id := range []string{"vinyl", "mirror", "orbit", "panorama", "vanish", "poster", "poem"} {
		t.Run(id, func(t *testing.T) {
			p, a := testPlayer(t)
			p.opacity = 0
			p.layout = playerLayoutIndex(id)
			playerVerse(a)
			track := &a.media.track
			track.Position = 83.05
			v := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Fill().Background(ink).Children(func() {
					playerLayouts[p.layout].render(p, c, a, 480, 320)
				})
			}, 480, 320)
			paused := bytes.Clone(v.Image().Pix)
			v.Advance(200 * time.Millisecond)
			if !bytes.Equal(paused, v.Image().Pix) {
				t.Fatal("paused layout moved")
			}
			track.Playing, track.Rate, track.Sampled = true, 1, v.Now()
			v.Frame()
			before := bytes.Clone(v.Image().Pix)
			v.Advance(200 * time.Millisecond)
			if bytes.Equal(before, v.Image().Pix) {
				t.Fatal("playing layout did not animate")
			}
			v.SetPreferences(ui.Preferences{ReduceMotion: true})
			still := bytes.Clone(v.Image().Pix)
			v.Advance(200 * time.Millisecond)
			if !bytes.Equal(still, v.Image().Pix) {
				t.Fatal("layout moved with reduced motion")
			}
			track.Playing, track.Position = false, 0
			v.Frame()
			if !v.HasText(track.Title) || !v.HasText(track.Artist) || v.HasText("远处的船慢慢离开") {
				t.Fatalf("unexpected prelude: %v", v.Texts())
			}
		})
	}
}

func TestPlayerLayoutPaintsWithoutRebuilding(t *testing.T) {
	for _, id := range []string{"orbit", "panorama", "poster", "mirror", "focus"} {
		t.Run(id, func(t *testing.T) {
			p, a := testPlayer(t)
			p.opacity = 0
			p.layout = playerLayoutIndex(id)
			song := songForTrack(a.media.track)
			a.lyrics.cache[song] = lyricCacheEntry{lines: lyrics.Lines{
				{At: 10, Text: "海风吹过"}, {At: 15.6, Text: "潮起潮落"},
			}}
			now := time.Now()
			a.media.track.Position, a.media.track.Sampled = 15, now
			a.media.track.Playing, a.media.track.Rate = true, 1
			builds := 0
			v := ui.NewTesterWith(func(c *ui.Context) {
				builds++
				ui.Box(c).Fill().Background(ink).Children(func() {
					playerLayouts[p.layout].render(p, c, a, 360, 240)
				})
			}, 360, 240, ui.TesterOptions{Now: now})
			before, initialBuilds := bytes.Clone(v.Image().Pix), builds
			v.Advance(200 * time.Millisecond)
			if bytes.Equal(before, v.Image().Pix) || builds != initialBuilds {
				t.Fatalf("steady playback should animate with no view rebuilds, got %d builds", builds-initialBuilds)
			}
			v.Advance(450 * time.Millisecond)
			if !v.HasText("潮起潮落") {
				t.Fatal("view did not update at the lyric boundary")
			}
		})
	}
}

func TestPlayerTranslations(t *testing.T) {
	for i, layout := range playerLayouts {
		t.Run(layout.id, func(t *testing.T) {
			p, a := testPlayer(t)
			playerVerse(a)
			p.layout = i
			a.settings.HideLyricOverlay = true
			lines := a.lyrics.cache[songForTrack(a.media.track)].lines
			lines[4].Translation = "The sea breeze blows"
			lines[5].Translation = "The boat sails away"
			lines[6].Translation = "//"
			v := ui.NewTester(func(c *ui.Context) { layout.render(p, c, a, 960, 640) }, 960, 640)
			if v.HasText(lines[4].Translation) || v.HasText(lines[5].Translation) {
				t.Fatal("translation shown while disabled")
			}
			a.settings.ShowLyricTranslation = true
			for _, effect := range []wordEffect{wordDefault, wordLens} {
				a.settings.PlayerWordEffect = effect
				v.Frame()
				if !v.HasText(lines[4].Translation) {
					t.Fatalf("missing current translation with effect %q", effect)
				}
				scrolling := layout.id == "split" || layout.id == "lyrics"
				if v.HasText(lines[5].Translation) != scrolling {
					t.Fatalf("unexpected next translation visibility with effect %q", effect)
				}
			}
			a.media.track.Position = 87
			v.Frame()
			if v.HasText("//") {
				t.Fatal("placeholder rendered as a translation")
			}
			if v.HasText(lines[4].Translation) && (layout.id == "center" || layout.id == "focus") {
				t.Fatal("translation persisted on an untranslated line")
			}
		})
	}
}

func TestPlayerLyricSeekKeepsFirstWord(t *testing.T) {
	for _, tc := range []struct {
		name                string
		offset, first, want float64
		manual              bool
	}{
		{"auto delay", -0.64, 83, 83, false},
		{"manual delay", -0.68, 83, 83, true},
		{"early first word", -0.64, 82.9, 82.9, false},
		{"advance", 0.5, 83, 82.5, false},
		{"large manual correction", -4, 83, 86.2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, a := testPlayer(t)
			playerVerse(a)
			song := songForTrack(a.media.track)
			entry := a.lyrics.cache[song]
			entry.lines[5].Words = []lyrics.Word{{Text: "远处的", Start: tc.first, End: 83.64}, {Text: "船慢慢离开", Start: 83.64, End: 85}}
			if tc.manual {
				a.lyrics.offsets = map[string]float64{lyricOffsetKey(song): tc.offset}
			} else {
				entry.autoOffset = tc.offset
			}
			a.lyrics.cache[song] = entry
			a.media.action = nowplaying.Toggle
			v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 1100, 720, ui.TesterOptions{})
			if err := v.Click(entry.lines[5].Text); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			if p.words.line != entry.lines[5].Text {
				t.Fatalf("selected line not prepared while waiting for playback: %q", p.words.line)
			}
			if got := a.media.pending; got.Action != nowplaying.Seek || math.Abs(got.Position-tc.want) > 0.001 || a.lyricOffset(song) != tc.offset {
				t.Fatalf("seek = %+v, want %.3f with unchanged offset %.3f", got, tc.want, tc.offset)
			}
		})
	}
}

func TestPlayerLyricSeekingAndWheel(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	p.layout = playerLayoutIndex("split")
	a.lyrics.offsets = map[string]float64{lyricOffsetKey(songForTrack(a.media.track)): 0.5}
	// Queue the command behind an in-flight action without calling the OS.
	a.media.action = nowplaying.Toggle
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 1100, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	r := p.lyricArea
	before, _ := v.Find("远处的船慢慢离开")
	v.Wheel(r.X+20, r.Y+r.H/2, 0, 40)
	if after, ok := v.Find("远处的船慢慢离开"); !ok || after.Y >= before.Y {
		t.Fatal("wheel did not move the lyrics")
	}
	if p.effect != 0 {
		t.Fatal("lyrics scrolled the effects")
	}
	if err := v.Click("远处的船慢慢离开"); err != nil {
		t.Fatal(err)
	}
	if got := a.media.pending; got.Action != nowplaying.Seek || got.Position != 82.5 {
		t.Fatalf("lyric seek: %+v", got)
	}
	a.media.pending = nowplaying.Command{}
	a.settings.ShowLyricTranslation = true
	const translation = "The boat sails away"
	a.lyrics.cache[songForTrack(a.media.track)].lines[5].Translation = translation
	v.Frame()
	tr, ok := v.Find(translation)
	if !ok {
		t.Fatal("next translation missing with reduced motion")
	}
	v.ClickAt(tr.X+tr.W/2, tr.Y+tr.H/2)
	if got := a.media.pending; got.Action != nowplaying.Seek || got.Position != 82.5 {
		t.Fatalf("translation seek: %+v", got)
	}
	a.media.pending = nowplaying.Command{}
	a.media.track.Seek = false
	v.Frame()
	if _, ok := v.AccessByRole(ui.RoleButton, "远处的船慢慢离开"); ok {
		t.Fatal("read-only lyric is actionable")
	}
	v.Wheel(5, 5, 0, 40)
	if p.effect != 1 {
		t.Fatal("wheel outside lyrics stopped switching effects")
	}
}

func TestPlayerLyricWheelBrowsing(t *testing.T) {
	for _, layout := range []string{"split", "lyrics"} {
		t.Run(layout, func(t *testing.T) {
			p, a := testPlayer(t)
			playerVerse(a)
			p.layout = playerLayoutIndex(layout)
			a.media.action = nowplaying.Toggle
			reduce := layout == "split"
			v := ui.NewTesterWith(func(c *ui.Context) {
				playerLayouts[p.layout].render(p, c, a, 960, 640)
			}, 960, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce}})
			r := p.lyricArea
			x, y := r.X+r.W/2, r.Y+r.H*0.43
			atAnchor := func(text string) bool {
				row, ok := v.Find(text)
				return ok && math.Abs(float64(row.Y+row.H/2-y)) < 1
			}
			v.Wheel(x, y, 0, 2000)
			if !atAnchor("潮声沿着长街走远") {
				t.Fatal("wheel did not stop at last lyric")
			}
			v.Advance(3 * time.Second)
			v.Wheel(x, y, 0, -2000)
			a.media.track.Position = 87.2
			v.Frame()
			v.Advance(2 * time.Second)
			if !atAnchor("暮色渐渐沉入远山") || a.media.pending.Action != "" {
				t.Fatal("browsing should stay at the first line without seeking")
			}
			v.Advance(2 * time.Second)
			v.Advance(100 * time.Millisecond)
			if atAnchor("和晚霞一起") != reduce || atAnchor("暮色渐渐沉入远山") {
				t.Fatal("return motion did not respect reduced motion")
			}
			v.Advance(400 * time.Millisecond)
			if !atAnchor("和晚霞一起") {
				t.Fatal("did not return to the latest playback line")
			}
			v.Wheel(x, y, 0, -2000)
			v.ClickAt(x, y)
			if got := a.media.pending; got.Action != nowplaying.Seek || got.Position != 64 {
				t.Fatalf("seek from browsed row: %+v", got)
			}
			v.Frame()
			if !atAnchor("暮色渐渐沉入远山") {
				t.Fatal("viewport jumped back before seek was acknowledged")
			}
			a.media.track.Position = 64
			v.Frame()
			a.media.track.Position = 68.2
			v.Frame()
			v.Advance(500 * time.Millisecond)
			if !atAnchor("窗外的灯火亮起来") {
				t.Fatal("click did not resume tracking")
			}
		})
	}
}

func TestPlayerLyricScaleAnchor(t *testing.T) {
	p, _ := testPlayer(t)
	p.scene.accelerated = true
	for _, tc := range []struct {
		scale, origin float32
		want          image.Rectangle
	}{
		{1.25, 0, image.Rect(0, 10, 50, 30)},
		{0.5, 0.5, image.Rect(25, 16, 45, 24)},
	} {
		v := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Background(ink).Children(func() {
				row := ui.Box(c).Size(100, 40)
				p.scaleLyricRow(c, row, tc.scale, tc.origin, true)
				row.Children(func() { ui.Box(c).Absolute().Top(12).Left(0).Size(40, 16).Background(white) })
			})
		}, 100, 40)
		img := v.Image()
		var bounds image.Rectangle
		for y := range 40 {
			for x := range 100 {
				if img.RGBAAt(x, y).R > 127 {
					bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if bounds != tc.want {
			t.Fatalf("scale %v around %v: got %v, want %v", tc.scale, tc.origin, bounds, tc.want)
		}
	}
}

func TestPlayerLyricHandoffKeepsRasterSize(t *testing.T) {
	for _, id := range []string{"split", "lyrics", "vinyl", "vanish"} {
		t.Run(id, func(t *testing.T) {
			p, a := testPlayer(t)
			playerVerse(a)
			p.scene.accelerated = true
			p.layout = playerLayoutIndex(id)
			a.media.track.Playing, a.media.track.Rate, a.media.track.Seek = true, 1, false
			lines := a.lyrics.cache[songForTrack(a.media.track)].lines
			lines[4].Words = nil
			lines[3].Text = "长句需要保留省略号并且在缩小时依然保持整行居中"
			v := ui.NewTester(func(c *ui.Context) {
				a.media.track.Sampled = c.Now()
				playerLayouts[p.layout].render(p, c, a, 800, 480)
			}, 800, 480)
			a.media.track.Position = 83
			v.Frame()
			var prev ui.Rect
			for _, ms := range []int{60, 120} {
				a.media.track.Position = 83 + float64(ms)/1000
				v.Advance(60 * time.Millisecond)
				r, ok := v.Find(lines[4].Text)
				if !ok || r.W == 0 || prev.W != 0 && (prev.W != r.W || prev.Y == r.Y) {
					t.Fatalf("expected moving row with fixed source width, got %v -> %v", prev, r)
				}
				prev = r
			}
		})
	}
}

func TestPlayerScrollingLyricShadows(t *testing.T) {
	p, a := testPlayer(t)
	a.media.track.Seek = false
	a.settings.ShowLyricTranslation = true
	l := playerLyricState{lines: lyrics.Lines{
		{Text: "Current", Translation: "Playing"},
		{Text: "Next", Translation: "Upcoming"},
	}}
	// On white only the shadow is visible. On black the white glyphs
	// give its horizontal bounds without relying on a particular font.
	bg := white
	v := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(bg)
		p.scrollingLyrics(c, a, l, ui.Rect{W: 320, H: 440}, ui.Center, 32, 1)
	}, 320, 440)
	const scale = 2
	v.SetScale(scale)
	shadows := bytes.Clone(v.Image().Pix)
	bg = ui.RGB(0, 0, 0)
	v.Frame()
	img := v.Image()
	for i, line := range l.lines {
		for _, label := range []string{line.Text, line.Translation} {
			r, ok := v.Find(label)
			if !ok {
				t.Fatal("missing", label)
			}
			shadowLeft, glyphLeft := img.Rect.Max.X, img.Rect.Max.X
			for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
				for x := range img.Rect.Max.X {
					if shadows[img.PixOffset(x, y)] < 253 {
						shadowLeft = min(shadowLeft, x)
					}
					if img.RGBAAt(x, y).R > 64 {
						glyphLeft = min(glyphLeft, x)
					}
				}
			}
			// Allow one DIP for antialiasing around the unblurred glyph.
			blurred := glyphLeft-shadowLeft > scale
			if shadowLeft == img.Rect.Max.X || glyphLeft == img.Rect.Max.X || blurred != (i == l.index) {
				t.Errorf("%s: shadow starts at %d, glyph at %d", label, shadowLeft, glyphLeft)
			}
		}
	}
}

func TestPlayerLyricScrollMotion(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		p, a := testPlayer(t)
		playerVerse(a)
		p.layout = playerLayoutIndex("lyrics")
		v := ui.NewTesterWith(func(c *ui.Context) { p.lyricsLayout(c, a, 640, 540) }, 640, 540, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce}})
		lineY := func() float32 {
			row, ok := v.Find("远处的船慢慢离开")
			if !ok {
				t.Fatal("next lyric missing")
			}
			return row.Y + row.H/2
		}
		start := lineY()
		if (len(p.words.rows) > 0) == reduce {
			t.Fatalf("word layout with ReduceMotion=%v", reduce)
		}
		a.media.track.Position = 83.2
		v.Frame()
		v.Advance(100 * time.Millisecond)
		mid := lineY()
		v.Advance(400 * time.Millisecond)
		end := lineY()
		want := p.lyricArea.Y + p.lyricArea.H*0.43
		if end < want-1 || end > want+1 || reduce && mid != end || !reduce && !(end < mid && mid < start) {
			t.Fatalf("ReduceMotion=%v: %v -> %v -> %v, want %v", reduce, start, mid, end, want)
		}
	}
}

func TestPlayerSplitResponsive(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	p.layout = playerLayoutIndex("split")
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 2560, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, dims := range [][2]int{{2560, 900}, {1280, 720}, {800, 420}, {360, 740}} {
		v.SetSize(dims[0], dims[1])
		cover, ok := v.Find("专辑封面")
		play, hasPlay := v.Find("播放")
		area := p.lyricArea
		volume, hasVolume := v.Find("调节音量")
		next, _ := v.Find("下一首")
		if !hasVolume || volume.X < next.X+next.W || volume.X+volume.W > float32(dims[0]) || volume.Y != next.Y {
			t.Fatalf("volume at %v: %v next %v", dims, volume, next)
		}
		more, hasMore := v.Find("更多选项")
		prev, _ := v.Find("上一首")
		if !hasMore || more.X < 0 || more.X+more.W > prev.X || more.Y+more.H > float32(dims[1]) {
			t.Fatalf("style button at %v: %v previous %v", dims, more, prev)
		}
		if !ok || !hasPlay || area.W <= 0 || area.X < 0 || area.X+area.W > float32(dims[0]) || area.W > 900 {
			t.Fatalf("layout at %v: %v %v", dims, cover, area)
		}
		if dims[0] < 760 {
			if cover.Y+cover.H > area.Y || play.Y < area.Y+area.H {
				t.Fatal("narrow layout overlaps lyrics")
			}
		} else if cover.X+cover.W > area.X || play.X+play.W > area.X || play.Y < cover.Y+cover.H {
			t.Fatal("split controls displaced")
		}
	}
}

func TestPlayerSplitRecentersWhenLyricsDisappear(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	p.layout = playerLayoutIndex("split")
	v := ui.NewTester(func(c *ui.Context) { p.splitLayout(c, a, 880, 560) }, 880, 560)
	coverX := func() float32 {
		r, ok := v.Find("专辑封面")
		if !ok {
			t.Fatal("missing split cover")
		}
		return r.X + r.W/2
	}
	start := coverX()
	a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{}
	v.Frame()
	v.Advance(100 * time.Millisecond)
	middle := coverX()
	v.Advance(350 * time.Millisecond)
	end := coverX()
	if !(start < middle && middle < end) || end < 439 || end > 441 || v.HasText("我仍在原地等候") {
		t.Fatalf("cover did not smoothly recenter: %v -> %v -> %v", start, middle, end)
	}
}

func TestPlayerLayoutShortcuts(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	a.media.action = nowplaying.Toggle
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 860, 560, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, tc := range []struct {
		mods   ui.Modifiers
		key    ui.Key
		action nowplaying.Action
	}{
		{ui.Shift, ui.KeyLeft, nowplaying.Previous}, {ui.Shift, ui.KeyRight, nowplaying.Next}, {0, ui.KeySpace, nowplaying.Toggle},
	} {
		v.Key(tc.mods, tc.key)
		if a.media.pending.Action != tc.action || p.effect != 0 || p.layout != playerLayoutIndex("split") {
			t.Fatalf("shortcut %v: %+v", tc.key, a.media.pending)
		}
	}
	v.Key(0, ui.KeyTab)
	if p.effect != 1 || p.layout != playerLayoutIndex("split") {
		t.Fatal("layout intercepted the effect shortcut")
	}
	v.Advance(5 * time.Second)
	if _, visible := v.Find("更多选项"); visible {
		t.Fatal("layout control stayed visible while idle")
	}
	if !v.HasText("我仍在原地等候") {
		t.Fatal("idle player lost lyrics")
	}
	v.Key(0, ui.KeyL)
	if p.layout != playerLayoutIndex("lyrics") || p.opacity != 1 {
		t.Fatal("idle layout shortcut did not wake controls")
	}
}

func TestPlayerArtworkResolutionAndTones(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1440, 960))
	colors := []color.RGBA{{R: 230, G: 209, B: 180, A: 255}, {R: 36, G: 17, B: 10, A: 255}, {R: 148, G: 98, B: 72, A: 255}}
	for y := range 960 {
		for x := range 1440 {
			img.SetRGBA(x, y, colors[x/480])
		}
	}
	art := preparePlayerArtwork(img)
	if w, h := art.cover.Size(); w != 1080 || h != 720 {
		t.Fatalf("fullscreen resolution: %dx%d", w, h)
	}
	for i, j := range []int{1, 2, 0} {
		want := colors[j]
		if art.tones[i] != ui.RGB(want.R, want.G, want.B) {
			t.Fatalf("tone %d: %v", i, art.tones[i])
		}
	}
	small := preparePlayerArtwork(image.NewRGBA(image.Rect(0, 0, 80, 60)))
	if w, h := small.cover.Size(); w != 80 || h != 60 || small.tones[0].A != 0 {
		t.Fatal("small transparent art should retain its dimensions and fallback palette")
	}
	if playerEffects[playerEffectIndex("")].id != "artwork" || playerEffects[playerEffectIndex("metal")].id != "metal" {
		t.Fatal("default effect or saved preference lost")
	}
}

func TestPlayerSplitReferenceAlignment(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	p.layout = playerLayoutIndex("split")
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 1470, 912, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	cover, ok := v.Find("专辑封面")
	lyric, hasLyric := v.Find("海风吹过")
	seek, hasSeek := v.Find("播放进度")
	if !ok || !hasLyric || !hasSeek {
		t.Fatal("incomplete split layout")
	}
	if diff := cover.Y + cover.H/2 - lyric.Y - lyric.H/2; diff < -1 || diff > 1 {
		t.Fatalf("misaligned cover and lyric: %v %v", cover, lyric)
	}
	if seek.X <= cover.X || seek.X+seek.W >= cover.X+cover.W || seek.Y <= cover.Y+cover.H || cover.W < 450 {
		t.Fatalf("unexpected player geometry: cover=%v seek=%v", cover, seek)
	}
	v.Advance(5 * time.Second)
	after, _ := v.Find("专辑封面")
	if after != cover {
		t.Fatalf("idle controls shifted the cover: %v -> %v", cover, after)
	}
}

func TestPlayerArtworkPaletteFade(t *testing.T) {
	p, a := testPlayer(t)
	p.effect = playerEffectIndex("artwork")
	v := ui.NewTester(func(c *ui.Context) { p.view(c, a) }, 160, 100)
	initial := p.scene.canvas
	p.art.tones = [3]ui.Color{ink, accent, white}
	v.Frame()
	if p.scene.previous != initial || p.scene.fade != 0 {
		t.Fatal("original artwork replaced the thumbnail palette without fading")
	}
	v.Advance(500 * time.Millisecond)
	if p.scene.previous != nil || p.scene.frame.palette != p.art.tones {
		t.Fatal("artwork transition did not settle")
	}
}

func TestPlayerMoreMenu(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	p.layout = playerLayoutIndex("split")
	closed := false
	p.close = func() { closed = true }
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 960, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	more, _ := v.Find("更多选项")
	for _, dismiss := range []string{"escape", "outside", "toggle"} {
		if err := v.Click("更多选项"); err != nil {
			t.Fatal(err)
		}
		v.Advance(5 * time.Second)
		want := []string{"音频输出", "歌词提前 0.5 秒", "歌词延后 0.5 秒", "歌词管理…", "-", "播放布局", "背景效果"}
		if !p.menuOpen || p.opacity != 1 || !slices.Equal(v.Menu(), want) {
			t.Fatalf("menu lost while choosing: %v", v.Menu())
		}
		v.Wheel(10, 10, 0, 40)
		v.Key(0, ui.KeyL)
		switch dismiss {
		case "escape":
			v.Key(0, ui.KeyEscape)
		case "outside":
			v.ClickAt(12, 12)
		case "toggle":
			v.ClickAt(more.X+22, more.Y+22)
		}
		if closed || p.menuOpen || len(v.Menu()) > 0 || p.effect != 0 || p.layout != playerLayoutIndex("split") {
			t.Fatalf("%s: closed=%v menu=%v effect=%d layout=%d", dismiss, closed, v.Menu(), p.effect, p.layout)
		}
	}
}

func TestPlayerLayoutKeepsBackground(t *testing.T) {
	p, a := testPlayer(t)
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 800, 560, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, step := range []struct{ choice, layout, effect string }{
		{"极光流光", "split", "aurora"},
		{"聚焦歌词", "focus", "aurora"},
		{"星云脉冲", "focus", "nebula"},
		{"分栏歌词", "split", "nebula"},
		{"纯歌词", "lyrics", "nebula"},
		{"居中经典", "center", "nebula"},
		{"聚焦歌词", "focus", "nebula"},
		{"暮色云雾", "focus", "mist"},
		{"分栏歌词", "split", "mist"},
		{"霓虹落日", "split", "sunset"},
		{"居中经典", "center", "sunset"},
		{"深海波光", "center", "caustics"},
		{"余烬飞火", "center", "embers"},
		{"诗词映像", "poem", "embers"},
	} {
		if err := v.Click("更多选项"); err != nil {
			t.Fatal(err)
		}
		group := "背景效果"
		for _, layout := range playerLayouts {
			if layout.name == step.choice {
				group = "播放布局"
			}
		}
		if err := v.ChooseMenuItem(group, step.choice); err != nil {
			t.Fatal(err)
		}
		saved, err := loadSettings(a.settingsPath())
		if err != nil || playerLayouts[playerLayoutIndex(saved.PlayerLayout)].id != step.layout || saved.PlayerEffect != step.effect || playerEffects[p.effect].id != step.effect {
			t.Fatalf("after %s: layout=%s background=%s err=%v", step.choice, saved.PlayerLayout, playerEffects[p.effect].id, err)
		}
	}
}

func TestPlayerLegacyFocusBackground(t *testing.T) {
	_, a := testPlayer(t)
	for _, tc := range []struct{ data, want string }{
		{`{"playerLayout":"focus","playerEffect":"metal","playerFocusEffect":"nebula"}`, "nebula"},
		{`{"playerLayout":"split","playerEffect":"metal","playerFocusEffect":"nebula"}`, "metal"},
		{`{"playerLayout":"focus","playerEffect":"aurora"}`, "aurora"},
	} {
		if err := os.WriteFile(a.settingsPath(), []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		saved, err := loadSettings(a.settingsPath())
		if err != nil || saved.PlayerEffect != tc.want || saved.PlayerFocusEffect != "" {
			t.Fatalf("%s: shared=%q legacy=%q err=%v", tc.data, saved.PlayerEffect, saved.PlayerFocusEffect, err)
		}
	}
}

func TestPlayerMistFocusTextTint(t *testing.T) {
	p, a := testPlayer(t)
	p.opacity = 0
	p.effect = playerEffectIndex("mist")
	// Isolate the translucent lyrics from the background.
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(0, 0, 0)).Children(func() { p.focusLayout(c, a, 360, 240) })
	}, 360, 240)
	check := func(want ui.Color) {
		t.Helper()
		v.Frame()
		img := v.Image()
		var r, g, b uint8
		for y := 60; y < 180; y++ {
			for x := 40; x < 320; x++ {
				c := img.RGBAAt(x, y)
				r, g, b = max(r, c.R), max(g, c.G), max(b, c.B)
			}
		}
		for i, got := range []uint8{r, g, b} {
			expected := float64([]uint8{want.R, want.G, want.B}[i]) * 0.85
			if math.Abs(float64(got)-expected) > 2 {
				t.Fatalf("got rgb(%d, %d, %d), want %v at 85%% opacity", r, g, b, want)
			}
		}
	}
	check(ui.Hex("#e2e0ff"))
	a.media.artworkColor = ui.Hex("#cc3333")
	check(ui.Hex("#ffe0e0"))
	p.art.tones = [3]ui.Color{ink, ui.Hex("#33cc33"), white}
	check(ui.Hex("#e0ffe0"))
	p.art.tones[1] = ui.Hex("#808080")
	check(white)
	p.effect = playerEffectIndex("artwork")
	p.art.tones[1] = ui.Hex("#33cc33")
	check(white)
}

func TestPlayerFocusTransition(t *testing.T) {
	p, a := testPlayer(t)
	playerVerse(a)
	p.opacity = 0
	p.effect = playerEffectIndex("mist")
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(0, 0, 0)).Children(func() { p.focusLayout(c, a, 360, 240) })
	}, 360, 240)
	track := &a.media.track
	track.Position = 82.92
	v.Frame()
	sharp := bytes.Clone(v.Image().Pix)
	track.Playing, track.Rate, track.Sampled = true, 1, v.Now()
	v.Frame()
	if bytes.Equal(sharp, v.Image().Pix) {
		t.Fatal("expected defocus before next line")
	}
	v.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !bytes.Equal(sharp, v.Image().Pix) {
		t.Fatal("reduced motion should match paused text")
	}
	v.Advance(120 * time.Millisecond)
	if !v.HasText("远处的船慢慢离开") || v.HasText("海风吹过") {
		t.Fatal("expected only the current lyric")
	}
	track.Playing = false
	track.Position = 0
	v.Frame()
	if !v.HasText(track.Title) || !v.HasText(track.Artist) {
		t.Fatal("missing track before first line")
	}
}

func TestPlayerFocusTimedLyricsDoNotScheduleUnusedWave(t *testing.T) {
	p, a := testPlayer(t)
	p.opacity = 0
	a.settings.PlayerWordEffect = wordSilk
	now := time.Now()
	a.media.track.Position, a.media.track.Sampled = 83, now
	a.media.track.Playing, a.media.track.Rate = true, 1
	builds := 0
	v := ui.NewTesterWith(func(c *ui.Context) {
		builds++
		p.focusLayout(c, a, 360, 240)
	}, 360, 240, ui.TesterOptions{Now: now})
	initialBuilds := builds
	v.Advance(time.Second)
	if v.FramePending() || builds != initialBuilds {
		t.Fatalf("settled timed lyrics caused %d builds, pending=%v", builds-initialBuilds, v.FramePending())
	}
}

func TestPlayerFocusWakesForExitBlur(t *testing.T) {
	p, a := testPlayer(t)
	p.opacity = 0
	now := time.Now()
	a.media.track.Position, a.media.track.Sampled = 15, now
	a.media.track.Playing, a.media.track.Rate = true, 1
	a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{lines: lyrics.Lines{
		{At: 10, Text: "海风吹过"}, {At: 16, Text: "潮起潮落"},
	}}
	builds := 0
	v := ui.NewTesterWith(func(c *ui.Context) {
		builds++
		p.focusLayout(c, a, 360, 240)
	}, 360, 240, ui.TesterOptions{Now: now})
	initialBuilds := builds
	v.Advance(800 * time.Millisecond)
	if builds != initialBuilds {
		t.Fatal("rebuilt before the exit transition")
	}
	v.Advance(150 * time.Millisecond)
	if builds < initialBuilds+3 || !v.HasText("海风吹过") {
		t.Fatal("exit transition did not animate before the lyric changed")
	}
}

// Between line changes the two baselines keep moving in opposite directions.
func TestPlayerFocusRipple(t *testing.T) {
	p, a := testPlayer(t)
	p.opacity = 0
	a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{lines: lyrics.Lines{{At: 79, Text: "潮起潮落\n浪涌浪息"}}}
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(0, 0, 0)).Children(func() { p.focusLayout(c, a, 320, 180) })
	}, 320, 180)
	track := &a.media.track
	track.Playing, track.Rate, track.Sampled = true, 1, v.Now()
	v.Frame()
	// Measure the light distribution at the center of each row, away from the controls.
	baselines := func() [2]float64 {
		img := v.Image()
		var centers [2]float64
		for row := range centers {
			var total, sum float64
			for y := 56 + row*36; y < 92+row*36; y++ {
				for x := 132; x < 188; x++ {
					value := float64(img.RGBAAt(x, y).R)
					total += value
					sum += value * float64(y)
				}
			}
			if total == 0 {
				t.Fatal("missing lyric row")
			}
			centers[row] = sum / total
		}
		return centers
	}
	start := baselines()
	track.Position += 0.68
	v.Frame()
	end := baselines()
	if (start[0]-end[0])*(start[1]-end[1]) >= 0 {
		t.Fatalf("rows should ripple in opposite directions: %v -> %v", start, end)
	}
	// At this font size the two sampled phases span roughly 0.6 px at 2%.
	for row := range start {
		if delta := math.Abs(end[row] - start[row]); delta < 0.4 || delta > 0.7 {
			t.Fatalf("unexpected movement while reading: %v -> %v", start, end)
		}
	}
	track.Playing = false
	v.Frame()
	paused := bytes.Clone(v.Image().Pix)
	v.Advance(time.Second)
	if !bytes.Equal(paused, v.Image().Pix) {
		t.Fatal("paused lyrics still moving")
	}
}

func TestPlayerMistFocusColors(t *testing.T) {
	p, a := testPlayer(t)
	p.layout = playerLayoutIndex("focus")
	p.effect = playerEffectIndex("mist")
	a.media.track.Position = 0
	a.media.track.Title, a.media.track.Artist = "", ""
	v := ui.NewTester(func(c *ui.Context) { p.view(c, a) }, 160, 90)
	img := v.Image()
	// Sample the whole band so individual wisps can move freely.
	var red, green, blue int
	for x := 0; x < 160; x++ {
		pixel := img.RGBAAt(x, 45)
		red += int(pixel.R)
		green += int(pixel.G)
		blue += int(pixel.B)
	}
	red, green, blue = red/160, green/160, blue/160
	if red < 100 || red > 125 || green < red-6 || green > red+3 || blue-red < 40 || blue-red > 65 {
		t.Fatalf("expected a lavender middle, got rgb(%d, %d, %d)", red, green, blue)
	}
	if int(img.RGBAAt(0, 0).B) > blue-50 || int(img.RGBAAt(0, 89).B) > blue-40 {
		t.Fatal("expected darker corners around the mist")
	}
}

func TestPlayerMistArtworkColors(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		p, a := testPlayer(t)
		p.layout = playerLayoutIndex("focus")
		p.effect = playerEffectIndex("mist")
		a.media.track.Position = 0
		a.media.track.Title, a.media.track.Artist = "", ""
		a.media.artworkColor = ui.Hex("#db4321")
		v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 160, 90, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce}})
		if c := v.Image().RGBAAt(80, 45); c.R <= c.G || c.R <= c.B {
			t.Fatalf("ReduceMotion=%v: expected red thumbnail mist, got %v", reduce, c)
		}
		p.art.tones = [3]ui.Color{ui.Hex("#123623"), ui.Hex("#21bb42"), ui.Hex("#85eeb1")}
		v.Frame()
		v.Advance(500 * time.Millisecond)
		if c := v.Image().RGBAAt(80, 45); c.G <= c.R || c.G <= c.B {
			t.Fatalf("ReduceMotion=%v: expected green original artwork mist, got %v", reduce, c)
		}
	}
}

func TestPlayerMistDriftWithoutCapture(t *testing.T) {
	p, a := testPlayer(t)
	p.effect = playerEffectIndex("mist")
	a.media.track.Playing = true
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(painter *ui.Painter, r ui.Rect) {
			p.drawBackground(painter, r, playerFrame{effect: p.effect}, a.media.track.Playing)
		})
	}, 128, 80)
	// Measure the moving cloud band without lyrics or fading controls.
	before := bytes.Clone(v.Image().Pix[128*4*20 : 128*4*60])
	v.Advance(time.Second)
	after := v.Image().Pix[128*4*20 : 128*4*60]
	var change float64
	for i := 0; i < len(before); i += 4 {
		change += math.Abs(float64(before[i]) - float64(after[i]))
	}
	if mean := change / (128 * 40); p.mistClock < 0.8 || mean < 3 {
		t.Fatalf("mist barely moved without spectrum input: clock=%v mean change=%.2f", p.mistClock, mean)
	}
	a.media.track.Playing = false
	v.Frame()
	start := p.mistClock
	v.Advance(time.Second)
	if p.mistClock-start > 0.2 {
		t.Fatal("mist did not slow down when paused")
	}
}

func TestPlayerFocusLineFit(t *testing.T) {
	p, a := testPlayer(t)
	p.opacity = 0
	const short = "Boy 有什么话开不了口?"
	const long = "让风吹过我们的窗前，等到天亮以后再一起去看海"
	a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{lines: lyrics.Lines{{At: 79, Text: short}, {At: 83, Text: long}}}
	v := ui.NewTester(func(c *ui.Context) { w, h := c.Size(); p.focusLayout(c, a, w, h) }, 800, 500)
	for _, dims := range [][2]int{{800, 500}, {1470, 919}, {360, 740}, {2560, 1080}} {
		v.SetSize(dims[0], dims[1])
		a.media.track.Position = 80
		v.Frame()
		line, ok := v.Find(short)
		if !ok || line.H > float32(dims[0])*0.09 || line.H > float32(dims[1])*0.15 {
			t.Fatalf("short phrase should fit on one line at %v: %v", dims, line)
		}
		a.media.track.Position = 84
		v.Frame()
		wrapped, ok := v.Find(long)
		if !ok || wrapped.H <= line.H || wrapped.H > line.H*2.2 || wrapped.X < 0 || wrapped.X+wrapped.W > float32(dims[0]) {
			t.Fatalf("long phrase should wrap into two lines at %v: %v", dims, wrapped)
		}
	}
}

func TestPlayerWordEffectMenu(t *testing.T) {
	p, a := testPlayer(t)
	v := ui.NewTester(func(c *ui.Context) { p.view(c, a) }, 960, 640)
	for _, option := range []playerWordOption{{wordSustain, "长音辉光"}, {wordLens, "追焦"}, {wordPrism, "棱镜"}, {wordSilk, "流绸"}, {wordDefault, "布局默认"}} {
		if err := v.Click("更多选项"); err != nil {
			t.Fatal(err)
		}
		if err := v.ChooseMenuItem("逐字效果", option.name); err != nil {
			t.Fatal(err)
		}
		saved, err := loadSettings(a.settingsPath())
		if err != nil || saved.PlayerWordEffect != option.id || a.settings.PlayerWordEffect != option.id || p.layout != 0 || p.effect != 0 {
			t.Fatalf("%s: saved=%q active=%q layout=%d background=%d err=%v", option.name, saved.PlayerWordEffect, a.settings.PlayerWordEffect, p.layout, p.effect, err)
		}
	}
	if err := os.WriteFile(a.settingsPath(), []byte(`{"playerWordEffect":"unknown"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if saved, err := loadSettings(a.settingsPath()); err != nil || saved.PlayerWordEffect != wordDefault {
		t.Fatalf("unknown effect: %q, %v", saved.PlayerWordEffect, err)
	}
}

func TestPlayerDefaultWordGlow(t *testing.T) {
	p, _ := testPlayer(t)
	const width = 200
	line := lyrics.Line{Text: "海风", Words: []lyrics.Word{{Text: "海风", Start: 0, End: 1.2}}}
	l := playerLyricState{}
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ink).Center().Children(func() {
			p.currentLyric(c, line, l, width, 48, ui.Center)
		})
	}, width, 96)
	for _, tc := range []struct {
		text string
		pos  float64
		blur bool
	}{
		{"海风", 0, false}, {"海风", 0.3, true}, {"海风", 0.6, true},
		{"海风", 0.9, true}, {"海风", 1.2, false}, {"海风", 0.6, true},
		{"🌙", 0.6, false},
	} {
		line.Text, line.Words[0].Text = tc.text, tc.text
		l.pos = tc.pos
		p.scene.accelerated = false
		v.Frame()
		want := bytes.Clone(v.Image().Pix)
		count := len(v.Texts())
		p.scene.accelerated = true
		v.Frame()
		// Only the active word needs an extra blurred layer. It must stay
		// behind the sharp fill, clipped to the same moving boundary.
		if tc.blur {
			count++
		}
		if len(v.Texts()) != count {
			t.Fatalf("%q at %.2f got %d text nodes, want %d", tc.text, tc.pos, len(v.Texts()), count)
		}
		// The two blur kernels round differently along glyph edges. Use
		// the same peak and mean limits as grouped shadows across fonts.
		var sum, peak int
		for i, got := range v.Image().Pix {
			diff := int(got) - int(want[i])
			sum += max(diff, -diff)
			peak = max(peak, diff, -diff)
		}
		if !tc.blur && peak != 0 || peak > 24 || sum > len(want)/2 {
			t.Fatalf("%q at %.2f: shadow delta peak %d, mean %.3f", tc.text, tc.pos, peak, float64(sum)/float64(len(want)))
		}
	}
}

func TestPlayerWordEffectFrames(t *testing.T) {
	p, a := testPlayer(t)
	line := a.lyrics.cache[songForTrack(a.media.track)].lines[0]
	l := playerLyricState{pos: 80.25}
	view := func(c *ui.Context) {
		ui.Box(c).Fill().Background(ink).Children(func() { p.currentLyric(c, line, l, 300, 44, ui.Center) })
	}
	v := ui.NewTester(view, 300, 72)
	frames := map[wordEffect][]byte{}
	for _, option := range playerWordEffects {
		l.effect = option.id
		v.Frame()
		frame := bytes.Clone(v.Image().Pix)
		for id, previous := range frames {
			if bytes.Equal(frame, previous) {
				t.Fatalf("identical effects %q and %q", id, l.effect)
			}
		}
		frames[l.effect] = frame
		v.Advance(time.Second)
		if !bytes.Equal(frame, v.Image().Pix) {
			t.Fatalf("%q moved while paused", l.effect)
		}
		l.pos = 79.25
		v.Frame()
		if bytes.Equal(frame, v.Image().Pix) {
			t.Fatalf("%q ignored seek", l.effect)
		}
		l.pos = 80.25
	}
	reduced := ui.NewTesterWith(view, 300, 72, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	if !reduced.HasText(line.Text) {
		t.Fatal("missing plain lyric with reduced motion")
	}
	line.Words = nil
	v.Frame()
	if !v.HasText(line.Text) {
		t.Fatal("missing plain lyric without timing")
	}
}

func TestPlayerWordEffectLayouts(t *testing.T) {
	for i, layout := range playerLayouts {
		p, a := testPlayer(t)
		p.layout = i
		a.settings.PlayerWordEffect = wordLens
		ui.NewTester(func(c *ui.Context) { layout.render(p, c, a, 960, 640) }, 960, 640)
		if len(p.words.rows) == 0 {
			t.Fatalf("%s skipped timed lyric", layout.name)
		}
	}
}

func TestPlayerWordFront(t *testing.T) {
	row := cachedWordRow{lineW: 120, spans: []wordSpanLayout{
		{start: 1, end: 1.2, endX: 40},
		{start: 1.2, end: 2.6, startX: 40, endX: 80},
		{start: 3.2, end: 3.5, startX: 80, endX: 120},
	}}
	previous := float32(-100)
	for i := 70; i <= 380; i++ {
		x, strength := row.wordFront(float64(i)/100, 50)
		if x < previous || strength < 0 || strength > 1 {
			t.Fatalf("at %d: front=%f after %f, strength=%f", i, x, previous, strength)
		}
		previous = x
	}
	_, join := row.wordFront(1.2, 50)
	_, sustain := row.wordFront(1.9, 50)
	rest, quiet := row.wordFront(2.9, 50)
	end, settled := row.wordFront(3.8, 50)
	if join <= 0 || sustain <= join || rest != 80 || quiet != 0 || end <= row.lineW || settled != 0 {
		t.Fatalf("join=%f sustain=%f rest=(%f,%f) end=(%f,%f)", join, sustain, rest, quiet, end, settled)
	}
}

func TestSustainMotion(t *testing.T) {
	for _, tc := range []struct{ elapsed, duration float64 }{{0.15, 0.3}, {0, 2}, {2 + wordRelease, 2}} {
		if scale, glow := sustainMotion(tc.elapsed, tc.duration); scale != 0 || glow != 0 {
			t.Fatalf("unexpected emphasis at %+v: %v %v", tc, scale, glow)
		}
	}
	rise, light := sustainMotion(0.28, 2)
	peak, bright := sustainMotion(1.5, 2)
	medium, _ := sustainMotion(0.55, 0.8)
	fall, fade := sustainMotion(1.93, 2)
	rest, tail := sustainMotion(2.12, 2)
	if !(rise > light && light > 0 && peak > rise && peak > medium && medium > 0 && bright > light && peak > 0.95 && bright > 0.95) {
		t.Fatalf("attack: rise=%v light=%v peak=%v bright=%v medium=%v", rise, light, peak, bright, medium)
	}
	if !(fall < peak && fade < bright && fall > 0 && fade > fall && rest == 0 && tail > 0 && tail < fade) {
		t.Fatalf("release: fall=%v fade=%v rest=%v tail=%v", fall, fade, rest, tail)
	}
}

func TestSustainMotionSmoothRelease(t *testing.T) {
	// A held note should have one continuous rise and fall. At 60 Hz the
	// glyph should change by less than 0.75% of its original size per frame.
	for _, duration := range []float64{0.8, 1.4, 2, 4} {
		var previous float32
		falling := false
		for frame := 0; frame <= int((duration+wordRelease)*60); frame++ {
			swell, _ := sustainMotion(float64(frame)/60, duration)
			delta := swell - previous
			if delta < 0 {
				falling = true
			}
			if (falling && delta > 0) || math.Abs(float64(delta)*sustainScale) > 0.0075 {
				t.Fatalf("duration %.2f frame %d: swell %.5f to %.5f", duration, frame, previous, swell)
			}
			previous = swell
		}
	}
}

func TestSustainDisplayFrames(t *testing.T) {
	p, a := testPlayer(t)
	line := a.lyrics.cache[songForTrack(a.media.track)].lines[0]
	l := playerLyricState{effect: wordSustain, rate: 1}
	v := ui.NewTester(func(c *ui.Context) {
		p.currentLyric(c, line, l, 120, 16, ui.Center)
	}, 120, 30)
	for _, tc := range []struct {
		pos              float64
		playing, animate bool
	}{
		{79.25, true, true}, // short syllable
		{80, true, true},    // sustained syllable
		{80, false, false},
		{81.05, true, true}, // halo tail
		{81.2, true, false},
	} {
		l.pos, l.playing = tc.pos, tc.playing
		v.Frame()
		if v.FramePending() != tc.animate {
			t.Fatalf("position %v playing=%v: display frame pending=%v", l.pos, l.playing, v.FramePending())
		}
	}
}

func TestSustainRepaintsOnlyTheLyricRow(t *testing.T) {
	p, a := testPlayer(t)
	lines := lyrics.Lines{
		{At: 10, Text: "海风", Words: []lyrics.Word{
			{Text: "海", Start: 10, End: 10.4},
			{Text: "风", Start: 11, End: 12.4},
		}},
		{At: 13, Text: "潮汐"},
	}
	a.lyrics.cache[songForTrack(a.media.track)] = lyricCacheEntry{lines: lines}
	a.settings.PlayerWordEffect = wordSustain
	now := time.Now()
	track := &a.media.track
	track.Position, track.Sampled, track.Playing, track.Rate = 10, now, true, 2
	builds, stillPaints := 0, 0
	v := ui.NewTesterWith(func(c *ui.Context) {
		builds++
		c.Root().Background(ink)
		ui.Box(c).Size(1, 1).Draw(func(*ui.Painter, ui.Rect) { stillPaints++ })
		l := a.playerLyrics(c)
		p.currentLyric(c, lines[l.index], l, 120, 24, ui.Center)
	}, 120, 50, ui.TesterOptions{Now: now})
	initialBuilds, initialPaints := builds, stillPaints
	start := bytes.Clone(v.Image().Pix)
	v.Advance(130 * time.Millisecond)
	if bytes.Equal(start, v.Image().Pix) || builds != initialBuilds || stillPaints != initialPaints {
		t.Fatalf("short word: extra builds=%d, static paints=%d", builds-initialBuilds, stillPaints-initialPaints)
	}
	v.Advance(150 * time.Millisecond)
	gap := bytes.Clone(v.Image().Pix)
	v.Advance(180 * time.Millisecond)
	if v.FramePending() || !bytes.Equal(gap, v.Image().Pix) {
		t.Fatal("kept animating between words")
	}
	v.Advance(300 * time.Millisecond)
	if !v.FramePending() || bytes.Equal(gap, v.Image().Pix) || builds != initialBuilds {
		t.Fatal("long note did not resume on the paint clock at double speed")
	}
	v.Advance(580 * time.Millisecond)
	if v.FramePending() || builds != initialBuilds {
		t.Fatal("lyric should settle after the glow tail without rebuilding")
	}
	v.Advance(200 * time.Millisecond)
	if !v.HasText("潮汐") {
		t.Fatal("missed line change after the last word")
	}
}

func TestSustainStableGlyphs(t *testing.T) {
	p, _ := testPlayer(t)
	line := lyrics.Line{Text: "海风吹过", Words: []lyrics.Word{
		{Text: "海", Start: 1, End: 1.35},
		{Text: "风", Start: 1.35, End: 2.8},
		{Text: "吹过", Start: 2.8, End: 3.1},
	}}
	l := playerLyricState{effect: wordSustain}
	v := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.RGB(0, 0, 0))
		ui.Box(c).Absolute().Left(7.3).Top(12.4).Children(func() {
			p.currentLyric(c, line, l, 183, 33.25, ui.Center)
		})
	}, 200, 80)
	// Switching between the static and animated glyphs should leave the
	// same pixels in place, even when the row is between device pixels.
	for _, scale := range []float32{1, 1.25, 2} {
		v.SetScale(scale)
		for _, at := range []float64{1, 1.35, 2.8, 2.8 + wordRelease, 3.1} {
			l.pos = at - 1e-6
			v.Frame()
			before := bytes.Clone(v.Image().Pix)
			v.Advance(2 * time.Microsecond)
			l.pos = at + 1e-6
			v.Frame()
			peak := 0
			for i, b := range v.Image().Pix {
				d := int(b) - int(before[i])
				peak = max(peak, d, -d)
			}
			if peak > 2 {
				t.Errorf("scale %v at %v: glyph jumped by %d levels", scale, at, peak)
			}
		}
	}
}

func TestSustainGlowAndOverlappingWord(t *testing.T) {
	p, _ := testPlayer(t)
	line := lyrics.Line{Text: "海风", Words: []lyrics.Word{
		{Text: "海", Start: 1, End: 2.5},
		{Text: "风", Start: 2.5, End: 2.8},
	}}
	l := playerLyricState{pos: 2.54, effect: wordSustain}
	v := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.RGB(0, 0, 0))
		ui.Box(c).Fill().Center().Children(func() {
			p.currentLyric(c, line, l, 200, 38, ui.Center)
		})
	}, 200, 96)
	v.SetScale(2)
	// The next word must still be visible during the previous word's release.
	img := v.Image()
	var peak uint8
	for y := range img.Bounds().Dy() {
		for x := 220; x < 290; x++ {
			peak = max(peak, img.RGBAAt(x, y).R)
		}
	}
	if peak < 90 {
		t.Fatal("next word missing during the halo tail")
	}
	l.pos = 1.8
	v.Frame()
	img = v.Image()
	// Check the halo in the clear space to the left of the first glyph.
	left := int(200 - p.words.rows[0].lineW)
	peak = 0
	for y := range img.Bounds().Dy() {
		for x := left - 28; x < left-10; x++ {
			peak = max(peak, img.RGBAAt(x, y).R)
		}
	}
	if peak == 0 {
		t.Fatal("long note lost its glow")
	}
	paused := bytes.Clone(v.Image().Pix)
	v.Advance(time.Second)
	if !bytes.Equal(paused, v.Image().Pix) || v.FramePending() {
		t.Fatal("paused seek advanced the highlight")
	}
}

func TestPlayerMistMenuKeepsLayout(t *testing.T) {
	for index, layout := range playerLayouts {
		t.Run(layout.id, func(t *testing.T) {
			p, a := testPlayer(t)
			p.layout, a.settings.PlayerLayout = index, layout.id
			v := ui.NewTester(func(c *ui.Context) { p.view(c, a) }, 960, 640)
			if err := v.Click("更多选项"); err != nil {
				t.Fatal(err)
			}
			if err := v.Click("背景效果"); err != nil {
				t.Fatal(err)
			}
			mist, ok := v.Find("暮色云雾")
			if !ok {
				t.Fatal("missing background choice")
			}
			v.Move(mist.X+10, mist.Y+10)
			if err := v.Click("暮色云雾"); err != nil {
				t.Fatal(err)
			}
			if err := v.Click("更多选项"); err != nil {
				t.Fatal(err)
			}
			if err := v.Click("播放布局"); err != nil {
				t.Fatal(err)
			}
			for i, item := range playerLayouts {
				row, ok := v.AccessByRole(ui.RoleMenuItemRadio, item.name)
				if !ok || row.Checked != (i == index) {
					t.Fatalf("layout %s: checked=%v, present=%v", item.name, row.Checked, ok)
				}
			}
			if err := v.Click("背景效果"); err != nil {
				t.Fatal(err)
			}
			bg, ok := v.AccessByRole(ui.RoleMenuItemRadio, "暮色云雾")
			saved, err := loadSettings(a.settingsPath())
			if !ok || !bg.Checked || err != nil || saved.PlayerLayout != layout.id || playerEffectIndex(saved.PlayerEffect) != playerEffectIndex("mist") {
				t.Fatalf("mist checked=%v, saved layout=%s background=%d err=%v", bg.Checked, saved.PlayerLayout, playerEffectIndex(saved.PlayerEffect), err)
			}
		})
	}
}

func TestPlayerVolume(t *testing.T) {
	p, a := testPlayer(t)
	a.expanded = false
	closed := false
	p.close = func() { closed = true }
	var applied float32
	var muted bool
	a.audioOut.setVolFn = func(v float32) error { applied = v; return nil }
	a.audioOut.setMuteFn = func(m bool) error { muted = m; return nil }
	a.applyObservedVolume(audioout.VolumeState{Level: 0.25}, time.Now(), false)
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 800, 420, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, dismiss := range []string{"toggle", "escape", "outside"} {
		if err := v.Click("调节音量"); err != nil {
			t.Fatal(err)
		}
		v.Advance(5 * time.Second)
		slider, ok := v.Find("系统音量")
		if !ok || slider.W < 90 || slider.X < 0 || slider.Y < 0 || p.opacity != 1 {
			t.Fatalf("slider %v open %v", slider, p.volumeOpen)
		}
		switch dismiss {
		case "toggle":
			if !v.HasText("25%") {
				t.Fatal(v.Texts())
			}
			v.Key(0, ui.KeyRight)
			if applied <= 0.25 || p.effect != 0 {
				t.Fatalf("right key: volume=%v effect=%v", applied, p.effect)
			}
			y := slider.Y + slider.H/2
			v.Press(slider.X+10, y)
			v.Move(slider.X+slider.W*0.75, y)
			v.Release(slider.X+slider.W*0.75, y)
			if applied < 0.7 || applied > 0.8 || a.audioOut.volumeDragging {
				t.Fatalf("volume %v dragging %v", applied, a.audioOut.volumeDragging)
			}
			if err := v.Click("静音"); err != nil || !muted {
				t.Fatalf("mute %v %v", muted, err)
			}
			if err := v.Click("取消静音"); err != nil || muted {
				t.Fatalf("unmute %v %v", muted, err)
			}
			if err := v.Click("调节音量"); err != nil {
				t.Fatal(err)
			}
		case "escape":
			v.Press(slider.X+5, slider.Y+20)
			v.Key(0, ui.KeyEscape)
			v.Release(slider.X+5, slider.Y+20)
			if a.audioOut.volumeDragging {
				t.Fatal("volume is still dragging")
			}
		case "outside":
			v.ClickAt(10, 10)
		}
		if closed || p.volumeOpen {
			t.Fatalf("%s: closed=%v open=%v", dismiss, closed, p.volumeOpen)
		}
	}
}

func TestPlayerAudioOutputAndLyrics(t *testing.T) {
	p, a := testPlayer(t)
	a.settings.HideLyricOverlay = true
	song := songForTrack(a.media.track)
	var selected string
	loads := 0
	a.audioOut.listFn = func() ([]audioout.Device, error) {
		loads++
		return []audioout.Device{{ID: "builtin", Name: "扬声器", Default: true}, {ID: "headphones", Name: "耳机"}}, nil
	}
	a.audioOut.setFn = func(id string) error { selected = id; return nil }
	a.audioOut.getVolFn = func() (audioout.VolumeState, error) { return audioout.VolumeState{Level: 0.42}, nil }
	v := ui.NewTesterWith(func(c *ui.Context) { p.view(c, a) }, 960, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	choose := func(path ...string) {
		t.Helper()
		if err := v.Click("更多选项"); err != nil {
			t.Fatal(err)
		}
		if err := v.ChooseMenuItem(path...); err != nil {
			t.Fatal(err)
		}
	}
	choose("音频输出", "耳机")
	if selected != "headphones" || loads != 1 || a.audioOut.volume.Level != 0.42 {
		t.Fatalf("output %q loads %d volume %v", selected, loads, a.audioOut.volume)
	}
	choose("歌词提前 0.5 秒")
	if a.lyricOffset(song) != 0.5 {
		t.Fatal("advance failed")
	}
	choose("重置歌词偏移 (+0.5s)")
	if a.lyricOffset(song) != 0 {
		t.Fatal("reset failed")
	}
	choose("歌词延后 0.5 秒")
	if a.lyricOffset(song) != -0.5 {
		t.Fatal("delay failed")
	}
	a.lyrics.cache[song] = lyricCacheEntry{}
	if err := v.Click("更多选项"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Find("歌词管理…"); !ok {
		t.Fatal(v.Menu())
	}
	if _, ok := v.Find("歌词提前 0.5 秒"); ok {
		t.Fatal("offset available without lyrics")
	}
}

func TestPausedEmbersSettleAndResume(t *testing.T) {
	p := fullscreenPlayer{effect: playerEffectIndex("embers")}
	playing := true
	paints := 0
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(g *ui.Painter, r ui.Rect) {
			paints++
			p.drawBackground(g, r, playerFrame{effect: p.effect}, playing)
		})
	}, 128, 80)
	playing = false
	p.energy = playerEnergy{low: 1, swell: 1}
	p.scene.switched = v.Now()
	v.Frame()
	paused := p.emberClock
	v.Advance(250 * time.Millisecond)
	if p.scene.fade <= 0 || p.scene.fade >= 1 {
		t.Fatal("paused effect skipped the crossfade")
	}
	v.Advance(3 * time.Second)
	if p.scene.fade != 1 || p.scene.frame.energy.swell > 0.006 || p.emberClock != paused {
		t.Fatal("paused embers must finish fading and lose the beat without moving")
	}
	settled := paints
	v.Advance(time.Second)
	if paints != settled {
		t.Fatalf("paused embers repainted %d times after settling", paints-settled)
	}
	playing = true
	v.Frame()
	resumed := p.emberClock
	v.Advance(400 * time.Millisecond)
	if p.emberClock <= resumed {
		t.Fatal("embers did not resume scheduled animation")
	}
}

func TestWordSeekStartsAtFirstWordAfterLateReport(t *testing.T) {
	lines := lyrics.Lines{{At: 72, Text: "前一句"}, {At: 83, Text: "远处的船", Words: []lyrics.Word{
		{Text: "远", Start: 83, End: 83.21}, {Text: "处", Start: 83.21, End: 83.43}, {Text: "的船", Start: 83.43, End: 85},
	}}}
	before := time.Unix(100, 0)
	after := before.Add(260 * time.Millisecond)
	seek := wordSeek{line: &lines[1], sampled: before, last: before, preview: 82.36}
	l := playerLyricState{lines: lines, index: 0, pos: 74, playing: true, offset: -0.64}
	for _, tc := range []struct {
		name      string
		index     int
		sampled   time.Time
		pos, want float64
	}{
		{"waiting", 0, before, 74, 83},
		{"old progress on same line", 1, before, 84, 83},
		{"pre-roll", 0, after, 82.36, 83},
		{"late report", 1, after, 83.26, 83},
		{"first word", 1, after, 83.36, 83.135},
		{"paused clock", 1, after, 83.36, 83.135},
		{"caught up", 1, after, 84.2, 84.2},
	} {
		l.index, l.pos = tc.index, tc.pos
		got := seek.display(l, 1, tc.sampled, after, 1)
		if got.index != 1 || math.Abs(got.pos-tc.want) > 0.0001 || got.offset != l.offset {
			t.Fatalf("%s: index=%d pos=%f offset=%f", tc.name, got.index, got.pos, got.offset)
		}
	}
	if seek.line != nil {
		t.Fatal("seek still active after catching up")
	}
	seek = wordSeek{line: &lines[1], sampled: before, last: before, preview: 82.36}
	l.pos = 83.7
	if got := seek.display(l, 1, after, after, 1); got.pos != l.pos || seek.line != nil {
		t.Fatal("replayed an outdated first word")
	}
}

func TestRepeatedWordSeekKeepsHighlightMoving(t *testing.T) {
	lines := lyrics.Lines{
		{At: 20, Words: []lyrics.Word{{Start: 20, End: 20.2}, {Start: 20.2, End: 22}}},
		{At: 25, Words: []lyrics.Word{{Start: 25, End: 25.2}, {Start: 25.2, End: 27}}},
	}
	now := time.Unix(100, 0)
	old := now.Add(-time.Second)
	l := playerLyricState{lines: lines, index: 0, pos: 21, playing: true}
	var seek wordSeek
	for _, index := range []int{0, 0, 1, 0, 1, 1} {
		start := lines[index].At
		seek = wordSeek{line: &lines[index], sampled: old, last: now, preview: start}
		now = now.Add(100 * time.Millisecond)
		got := seek.display(l, index, old, now, 1)
		if !got.playing || got.index != index || math.Abs(got.pos-start-0.1) > 0.001 {
			t.Fatalf("stale progress froze line %d: %+v", index, got)
		}
	}
	l.playing = false
	now = now.Add(time.Second)
	if got := seek.display(l, 1, old, now, 1); math.Abs(got.pos-25.1) > 0.001 {
		t.Fatalf("advanced during pause: %f", got.pos)
	}
	l.playing = true
	now = now.Add(100 * time.Millisecond)
	if got := seek.display(l, 1, now, now, 1); got.index != 1 || math.Abs(got.pos-25.2) > 0.001 {
		t.Fatalf("old line replaced selection: %+v", got)
	}
	l.index, l.pos = 1, 25.32
	if got := seek.display(l, 1, now, now, 1); math.Abs(got.pos-25.2) > 0.001 {
		t.Fatalf("restarted on confirmation: %f", got.pos)
	}
	l.pos = 26
	if got := seek.display(l, 1, now, now, 1); got.pos != 26 || seek.line != nil {
		t.Fatal("did not return to playback clock")
	}
	seek = wordSeek{line: &lines[1], sampled: old, last: now, preview: 25.3}
	l.pos = 25.1
	if got := seek.display(l, 1, now, now, 1); math.Abs(got.pos-25.3) > 0.001 {
		t.Fatalf("highlight rewound on slow report: %f", got.pos)
	}
	l.pos = 25.8
	if got := seek.display(l, 1, now, now, 1); got.pos != l.pos || seek.line != nil {
		t.Fatal("did not settle after slow report")
	}
}
