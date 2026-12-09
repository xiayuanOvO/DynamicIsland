package island

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestLyricOverlayWrapsOnlyCurrentLine(t *testing.T) {
	long := strings.Repeat("远处的列车经过海岸和街道，", 5)
	longer := strings.Repeat("风把歌声带到安静的花园，", 6)
	short := "夜色渐渐散去"
	tests := []struct {
		name               string
		from, to           string
		fromWraps, toWraps bool
	}{
		{"short to long", short, long, false, true},
		{"long to short", long, short, true, false},
		{"long to long", long, longer, true, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			o := lyricOverlay{rows: [3]string{longer + "前", test.from, test.to}, side: dockRight}
			view := ui.NewTester(o.view, 436, lyricOverlayHeight)
			bounds := func(line string) ui.Rect {
				t.Helper()
				r, ok := view.Find(line)
				if !ok {
					t.Fatalf("lyric is missing: %q", line)
				}
				return r
			}
			checkHeight := func(r ui.Rect, wrapped bool) {
				t.Helper()
				if wrapped && r.H != 52 || !wrapped && r.H >= 30 {
					t.Fatalf("unexpected text height %v (two lines: %v)", r.H, wrapped)
				}
			}
			beforeFrom, beforeTo := bounds(test.from), bounds(test.to)
			checkHeight(bounds(o.rows[0]), false)
			checkHeight(beforeFrom, test.fromWraps)
			checkHeight(beforeTo, false)

			before := append([]byte(nil), view.Image().Pix...)
			o.outgoing, o.transitionAt = o.rows[0], view.Now()
			o.rows = [3]string{test.from, test.to, longer + "后"}
			view.Frame()
			if !bytes.Equal(before, view.Image().Pix) {
				t.Fatal("transition should start at the previous layout")
			}
			view.Advance(lyricTransitionDuration / 3)
			view.Frame()
			if bounds(test.from).Y >= beforeFrom.Y || bounds(test.to).Y >= beforeTo.Y {
				t.Fatal("both lines should move up during the transition")
			}
			view.Advance(lyricTransitionDuration)
			view.Frame()
			checkHeight(bounds(test.from), false)
			checkHeight(bounds(test.to), test.toWraps)
			checkHeight(bounds(o.rows[2]), false)
		})
	}
}

func TestLyricOverlayTransitionStyles(t *testing.T) {
	tests := []struct {
		name         string
		style        int
		reduceMotion bool
		animates     bool
	}{
		{"fade", lyricTransitionFade, false, true},
		{"zoom", lyricTransitionZoom, false, true},
		{"no animation", lyricTransitionNone, false, false},
		{"reduced motion with slide", lyricTransitionSlide, true, false},
		{"reduced motion with fade", lyricTransitionFade, true, false},
		{"reduced motion with zoom", lyricTransitionZoom, true, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			current := strings.Repeat("风把歌声带过安静的海面，", 5)
			o := lyricOverlay{rows: [3]string{"落日照在窗上", current, "天色慢慢暗下来"}, side: dockRight, transition: test.style}
			view := ui.NewTesterWith(o.view, 436, lyricOverlayHeight, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: test.reduceMotion},
			})
			settled := view.Image()
			o.outgoing, o.transitionAt = "上一段歌声", view.Now()
			view.Frame()
			start := view.Image()
			if changed := !bytes.Equal(settled.Pix, start.Pix); changed != test.animates {
				t.Fatalf("initial frame changed = %t, want %t", changed, test.animates)
			}
			if !view.HasText(current) {
				t.Fatal("the new lyric should be present from the first frame")
			}
			view.Advance(lyricTransitionDuration / 3)
			if changed := !bytes.Equal(start.Pix, view.Image().Pix); changed != test.animates {
				t.Fatalf("intermediate frame changed = %t, want %t", changed, test.animates)
			}
			view.Advance(lyricTransitionDuration)
			if !bytes.Equal(settled.Pix, view.Image().Pix) {
				t.Fatal("the lyric did not settle at its normal appearance")
			}
		})
	}
}

func TestLyricOverlayFitsLargeWrappedLyricsWithCustomColor(t *testing.T) {
	current := strings.Repeat("风把歌声带过海面，", 7)
	green := ui.RGB(24, 255, 86)
	o := lyricOverlay{
		rows:  [3]string{"窗外的天色", current, "海上的灯火"},
		style: lyricStyle{FontSize: lyricMaxFontSize, Color: &green},
	}
	anchor := mygo.Rectangle{X: 400, Y: 10, Width: 200, Height: 40}
	screen := mygo.Rectangle{Width: 1000, Height: 800}
	bounds := lyricBounds(anchor, screen, dockNone, o.style.fontSize())
	if bounds.Height <= lyricOverlayHeight {
		t.Fatalf("large lyrics should get a taller window, got %+v", bounds)
	}
	view := ui.NewTester(o.view, bounds.Width, bounds.Height)
	var bottom float32
	for _, line := range o.rows {
		r, ok := view.Find(line)
		if !ok || r.Y < bottom || r.Y+r.H > float32(bounds.Height) {
			t.Fatalf("line %q was clipped or overlapped: %+v", line, r)
		}
		bottom = r.Y + r.H
	}
	pixels := view.Image().Pix
	for i := 0; i < len(pixels); i += 4 {
		if pixels[i+1] > 200 && pixels[i] < 100 && pixels[i+2] < 140 {
			return
		}
	}
	t.Fatal("the wrapped current line did not render in the selected color")
}

func TestLyricOverlayScrollsOverflowingSecondLine(t *testing.T) {
	twoLines := "天亮以前路灯把影子拉得很长，等第一班车穿过安静的街道"
	overflow := strings.Repeat("🎶远处有风，海面正在泛起微光。", 5) + "此刻天亮"
	tests := []struct {
		name, line   string
		reduceMotion bool
		scrolls      bool
	}{
		{"fits on two lines", twoLines, false, false},
		{"overflows two lines", overflow, false, true},
		{"reduced motion", overflow, true, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			o := lyricOverlay{rows: [3]string{"风从海上吹来", test.line, "列车到了"}, side: dockRight}
			view := ui.NewTesterWith(o.view, 436, lyricOverlayHeight, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: test.reduceMotion},
			})
			o.currentSince = view.Now()
			o.lineEndsAt = view.Now().Add(8 * time.Second)
			view.Frame()
			before := view.Image()
			view.Advance(lyricScrollDelay / 2)
			view.Frame()
			if !bytes.Equal(before.Pix, view.Image().Pix) {
				t.Fatal("lyrics moved during the initial reading pause")
			}

			view.Advance(time.Second)
			view.Frame()
			moving := view.Image()
			if changed := !bytes.Equal(before.Pix, moving.Pix); changed != test.scrolls {
				t.Fatalf("horizontal scrolling = %v, want %v", changed, test.scrolls)
			}
			if !test.scrolls {
				return
			}
			firstLine := (lyricOverlayHeight/2 - 8) * before.Stride
			if !bytes.Equal(before.Pix[:firstLine], moving.Pix[:firstLine]) {
				t.Fatal("the first line moved with the second")
			}

			view.Advance(o.lineEndsAt.Sub(view.Now()) - lyricScrollHold/2)
			view.Frame()
			end := view.Image()
			view.Advance(lyricScrollHold / 4)
			view.Frame()
			if !bytes.Equal(end.Pix, view.Image().Pix) {
				t.Fatal("scrolling should already be stopped before the next lyric")
			}

			o.outgoing, o.previousOffset, o.transitionAt = o.rows[0], o.scroll.offset(view.Now()), view.Now()
			o.currentSince = view.Now()
			o.lineEndsAt = view.Now().Add(4 * time.Second)
			o.scroll = lyricScroll{}
			o.rows = [3]string{test.line, o.rows[2], "天边逐渐亮起来"}
			view.Frame()
			if !bytes.Equal(end.Pix, view.Image().Pix) {
				t.Fatal("the previous lyric should keep its horizontal position when the upward transition starts")
			}
		})
	}
}

func TestLyricScrollAdjustsToPlaybackDeadline(t *testing.T) {
	now := time.Unix(1000, 0)
	const overflow = 420
	longEnd, shortEnd := now.Add(8*time.Second), now.Add(3*time.Second)
	var normal, faster lyricScroll
	normal.retarget(now, now, longEnd, overflow)
	faster.retarget(now, now, shortEnd, overflow)
	sample := now.Add(time.Second)
	if normal.offset(sample) <= 0 || faster.offset(sample) <= normal.offset(sample) {
		t.Fatal("a shorter line duration should produce faster scrolling")
	}
	for _, scroll := range []lyricScroll{normal, faster} {
		if scroll.offset(scroll.deadline.Add(-lyricScrollHold)) != overflow {
			t.Fatal("the full tail should be visible before the deadline")
		}
	}

	distance := normal.offset(sample)
	normal.retarget(sample, now, shortEnd, overflow)
	if normal.offset(sample) != distance || normal.offset(shortEnd) != overflow {
		t.Fatal("an earlier deadline should speed up scrolling from the current position")
	}
	nextSample := sample.Add(time.Second)
	distance = normal.offset(nextSample)
	normal.retarget(nextSample, now, longEnd, overflow)
	if normal.offset(nextSample) != distance || normal.finish.Before(longEnd.Add(-lyricScrollHold)) {
		t.Fatal("a later deadline should slow scrolling from the current position")
	}

	var tight lyricScroll
	tightEnd := now.Add(1600 * time.Millisecond)
	tight.retarget(now, now, tightEnd, overflow)
	if tight.start.Sub(now) >= lyricScrollDelay || !tight.finish.Before(tightEnd) || tight.offset(tightEnd) != overflow {
		t.Fatal("shorter reading pauses should let the tail appear before a tight deadline")
	}

	var veryShort lyricScroll
	veryShort.retarget(now, now, now.Add(time.Second), overflow)
	if veryShort.start != now || veryShort.offset(now.Add(time.Second)) != lyricScrollMaxRate {
		t.Fatal("when time is tight, scrolling should start immediately at the maximum speed")
	}
}

func TestDesktopLyricsToggleKeepsInlineLyrics(t *testing.T) {
	a := island{settings: appSettings{CompactMediaStyle: compactMediaLyric}}
	a.media.track = nowplaying.Track{Title: "测试曲目", Playing: true, Position: 10, Rate: 1, Sampled: time.Now()}
	a.lyrics.cache = map[lyrics.Song]lyricCacheEntry{
		songForTrack(a.media.track): {lines: lyrics.Lines{{At: 0, Text: "测试歌词"}}},
	}
	frame := a.targetFrame()
	w, h := int(frame.width), int(frame.height)
	view := ui.NewTester(func(c *ui.Context) { a.updateLyrics(c, frame, w, h) }, w, h)
	for _, hidden := range []bool{false, true, false} {
		a.settings.HideLyricOverlay = hidden
		view.Frame()
		if (a.lyrics.anchor == (mygo.Rectangle{})) != hidden || a.lyrics.rows[1] != "测试歌词" {
			t.Fatalf("hidden = %t: anchor = %v, inline lyric = %q", hidden, a.lyrics.anchor, a.lyrics.rows[1])
		}
	}
}

func TestLyricsEmptyResultRetriesAfterTTLAndRefetchClearsCache(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int32
	applyCh := make(chan func(), 4)

	a := &island{
		statePath: filepath.Join(dir, "state.json"),
		settings:  appSettings{ShowLyricTranslation: true},
	}
	a.lyrics.diskCache = lyrics.NewCache(dir)
	a.lyrics.dispatch = func(fn func()) { applyCh <- fn }
	a.lyrics.loadLyrics = func(_ context.Context, _ string, _ lyrics.Song) (lyrics.Lines, bool) {
		n := calls.Add(1)
		if n == 1 {
			// Simulate transient network timeout / empty result on first attempt.
			return nil, false
		}
		return lyrics.Lines{
			{At: 0, Text: "Hello world", Translation: "你好世界"},
			{At: 200, Text: "Next line", Translation: "下一句"},
		}, true
	}

	view := ui.NewTester(func(c *ui.Context) {
		a.updateLyrics(c, islandFrame{width: compactMediaWidth, height: idleCapsuleHeight}, compactMediaWidth, idleCapsuleHeight)
	}, compactMediaWidth, idleCapsuleHeight)

	a.media.track = nowplaying.Track{
		Title: "Hello", Artist: "Tester", Duration: 240,
		Position: 5, Rate: 1, Playing: true, Sampled: view.Now(),
	}

	// 1. First lookup returns empty (timeout).
	view.Frame()
	(<-applyCh)()
	if calls.Load() != 1 {
		t.Fatalf("expected call 1, got %d", calls.Load())
	}
	view.Frame()
	if a.lyrics.rows[1] != "" {
		t.Fatalf("expected no lyric after failed first lookup, got %q", a.lyrics.rows[1])
	}

	// 2. Within TTL cooldown, no retry should fire.
	view.Advance(lyricEmptyRetryTTL / 2)
	if calls.Load() != 1 {
		t.Fatalf("should not retry before TTL expires, calls=%d", calls.Load())
	}

	// 3. After TTL expires, automatic retry fires and loads lyrics + translation.
	view.Advance(lyricEmptyRetryTTL/2 + time.Second)
	(<-applyCh)()
	if calls.Load() != 2 {
		t.Fatalf("expected automatic retry call 2, got %d", calls.Load())
	}
	view.Frame()
	if a.lyrics.rows[1] != "Hello world" || a.lyrics.translation != "你好世界" {
		t.Fatalf("expected recovered lyric + translation, got row=%q trans=%q", a.lyrics.rows[1], a.lyrics.translation)
	}

	// 4. Manual refetch clears disk & memory cache and triggers a fresh lookup.
	a.refetchCurrentLyrics()
	if size, err := a.lyrics.diskCache.Size(); err != nil || size != 0 {
		t.Fatalf("refetch should delete current song disk cache, got size=%d err=%v", size, err)
	}
	view.Frame()
	(<-applyCh)()
	if calls.Load() != 3 {
		t.Fatalf("expected refetch call 3, got %d", calls.Load())
	}
}

func TestBilingualLyricOverlayFits16To28pxWithoutOverlapOrClipping(t *testing.T) {
	anchor := mygo.Rectangle{X: 400, Y: 10, Width: 200, Height: 40}
	area := mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 800}
	prevLine := "Previous lyric line"
	currLine := strings.Repeat("Dreaming under the quiet sky, ", 3)
	transLine := "在安静的夜空下做梦"
	nextLine := "Next lyric line"

	for _, fontSize := range []int{lyricMinFontSize, lyricDefaultFontSize, lyricMaxFontSize} {
		bounds := lyricBoundsWithTranslation(anchor, area, dockNone, fontSize, true)
		o := lyricOverlay{
			rows:            [3]string{prevLine, currLine, nextLine},
			translation:     transLine,
			showTranslation: true,
			style:           lyricStyle{FontSize: fontSize},
		}
		view := ui.NewTester(o.view, bounds.Width, bounds.Height)
		for _, reducedMotion := range []bool{false, true} {
			view.SetPreferences(ui.Preferences{ReduceMotion: reducedMotion})
			prev, ok1 := view.Find(prevLine)
			curr, ok2 := view.Find(currLine)
			trans, ok3 := view.Find(transLine)
			next, ok4 := view.Find(nextLine)
			if !ok1 || !ok2 || !ok3 || !ok4 {
				t.Fatalf("fontSize=%d reducedMotion=%t: missing bilingual lines: prev=%v curr=%v trans=%v next=%v", fontSize, reducedMotion, ok1, ok2, ok3, ok4)
			}
			if prev.Y < 0 || next.Y+next.H > float32(bounds.Height) {
				t.Fatalf("fontSize=%d reducedMotion=%t: clipped vertically inside height=%d: prev=%+v next=%+v", fontSize, reducedMotion, bounds.Height, prev, next)
			}
			if prev.Y+prev.H > curr.Y+1 || curr.Y+curr.H > trans.Y+1 || trans.Y+trans.H > next.Y+1 {
				t.Fatalf("fontSize=%d reducedMotion=%t: overlapping bilingual lines: prev=%+v curr=%+v trans=%+v next=%+v", fontSize, reducedMotion, prev, curr, trans, next)
			}
			if reducedMotion {
				gap := trans.Y - (curr.Y + curr.H)
				want := 2 * float32(fontSize) / lyricDefaultFontSize
				if gap < want-0.01 || gap > want+0.01 || curr.H < 56*float32(fontSize)/lyricDefaultFontSize-0.01 {
					t.Fatalf("fontSize=%d: static wrapped lyric height = %g and gap = %g, want the full slot with gap %g", fontSize, curr.H, gap, want)
				}
			}
		}
	}
}

func TestWordFillWidthInterpolation(t *testing.T) {
	words := []lyrics.Word{
		{Text: "窗", Start: 1.0, End: 2.0},
		{Text: "外", Start: 2.0, End: 3.0},
		{Text: "风", Start: 3.5, End: 4.5},
	}
	measure := func(s string) float32 { return float32(len([]rune(s))) * 20 }
	if got := wordFillWidth("窗外风", words, 0.5, measure); got != 0 {
		t.Fatalf("before start = %v, want 0", got)
	}
	if got := wordFillWidth("窗外风", words, 1.5, measure); got != 10 {
		t.Fatalf("mid first word = %v, want 10", got)
	}
	if got := wordFillWidth("窗外风", words, 3.2, measure); got != 40 {
		t.Fatalf("gap between words = %v, want 40", got)
	}
	if got := wordFillWidth("窗外风", words, 5.0, measure); got != 60 {
		t.Fatalf("after end = %v, want 60", got)
	}
}

func TestLyricOverlayWordByWordHighlightAdvancesPixels(t *testing.T) {
	green := ui.RGB(24, 255, 86)
	line := "故事的小黄花"
	words := []lyrics.Word{
		{Text: "故事", Start: 10.0, End: 11.0},
		{Text: "的小", Start: 11.0, End: 12.0},
		{Text: "黄花", Start: 12.0, End: 13.0},
	}
	o := lyricOverlay{
		rows:       [3]string{"前一句", line, "后一句"},
		words:      words,
		sampledPos: 10.0,
		playRate:   1.0,
		style:      lyricStyle{Color: &green},
	}
	view := ui.NewTester(o.view, 436, lyricOverlayHeight)
	o.sampledAt = view.Now()
	view.Frame()
	if !view.HasText(line) {
		t.Fatal("word-timed current line should remain discoverable")
	}
	countGreen := func(img []byte) int {
		n := 0
		for i := 0; i < len(img); i += 4 {
			if img[i+1] > 180 && img[i] < 120 && img[i+2] < 150 {
				n++
			}
		}
		return n
	}
	startGreen := countGreen(view.Image().Pix)
	view.Advance(1500 * time.Millisecond)
	view.Frame()
	midGreen := countGreen(view.Image().Pix)
	view.Advance(1500 * time.Millisecond)
	view.Frame()
	endGreen := countGreen(view.Image().Pix)
	if !(startGreen < midGreen && midGreen < endGreen) {
		t.Fatalf("expected highlighted pixels to grow across words: start=%d mid=%d end=%d", startGreen, midGreen, endGreen)
	}
}

func TestAppleWordMotionLiftAndGlow(t *testing.T) {
	if lift, glow := appleWordMotion(0, 1.0); lift != 0 || glow != 0 {
		t.Fatalf("at onset got lift=%v glow=%v, want 0/0", lift, glow)
	}
	liftMid, glowMid := appleWordMotion(0.5, 1.0)
	if liftMid >= 0 || glowMid <= 0 {
		t.Fatalf("mid-word should lift upward and glow: lift=%v glow=%v", liftMid, glowMid)
	}
	liftEnd, glowEnd := appleWordMotion(1.0, 1.0)
	if liftEnd >= 0 || glowEnd > 0.01 {
		t.Fatalf("word end should hold subtle lift and settle glow: lift=%v glow=%v", liftEnd, glowEnd)
	}
}

func TestLyricOverlayLineCount1To5(t *testing.T) {
	anchor := mygo.Rectangle{X: 400, Y: 10, Width: 200, Height: 40}
	area := mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 800}

	prevH := 0
	for count := lyricMinLines; count <= lyricMaxLines; count++ {
		bounds := lyricBoundsForLines(anchor, area, dockNone, lyricDefaultFontSize, false, count)
		if bounds.Height <= prevH {
			t.Fatalf("lineCount=%d height=%d did not grow past %d", count, bounds.Height, prevH)
		}
		prevH = bounds.Height

		o := lyricOverlay{
			rows:      [3]string{"上一句歌词", "当前高亮歌词", "下一句预告一"},
			extraNext: [2]string{"下一句预告二", "下一句预告三"},
			lineCount: count,
		}
		view := ui.NewTester(o.view, bounds.Width, bounds.Height)
		if !view.HasText("当前高亮歌词") {
			t.Fatalf("lineCount=%d: missing current line", count)
		}
		if got := view.HasText("上一句歌词"); got != (count >= 3) {
			t.Fatalf("lineCount=%d: prev visible=%v, want %v", count, got, count >= 3)
		}
		if got := view.HasText("下一句预告一"); got != (count >= 2) {
			t.Fatalf("lineCount=%d: next1 visible=%v, want %v", count, got, count >= 2)
		}
		if got := view.HasText("下一句预告二"); got != (count >= 4) {
			t.Fatalf("lineCount=%d: next2 visible=%v, want %v", count, got, count >= 4)
		}
		if got := view.HasText("下一句预告三"); got != (count >= 5) {
			t.Fatalf("lineCount=%d: next3 visible=%v, want %v", count, got, count >= 5)
		}
	}
}

func TestLyricOverlayWrappedWordByWordHighlight(t *testing.T) {
	green := ui.RGB(24, 255, 86)
	words := []lyrics.Word{
		{Text: "我并", Start: 1.0, End: 1.5},
		{Text: "不在乎", Start: 1.5, End: 2.0},
		{Text: "自己究竟", Start: 2.0, End: 2.5},
		{Text: "多伤痕", Start: 2.5, End: 3.0},
		{Text: "累累在雪中", Start: 3.0, End: 3.5},
		{Text: "倒映出", Start: 3.5, End: 4.0},
		{Text: "深深的痕迹", Start: 4.0, End: 4.5},
	}
	var line string
	for _, w := range words {
		line += w.Text
	}
	o := lyricOverlay{
		rows:       [3]string{"上一句", line, "下一句"},
		words:      words,
		sampledPos: 1.0,
		playRate:   1.0,
		style:      lyricStyle{Color: &green},
	}
	view := ui.NewTester(o.view, 436, lyricOverlayHeight)
	o.sampledAt = view.Now()
	view.Frame()
	countGreen := func(img []byte) int {
		n := 0
		for i := 0; i < len(img); i += 4 {
			if img[i+1] > 180 && img[i] < 120 && img[i+2] < 150 {
				n++
			}
		}
		return n
	}
	early := countGreen(view.Image().Pix)
	view.Advance(3 * time.Second)
	view.Frame()
	late := countGreen(view.Image().Pix)
	if late <= early {
		t.Fatalf("wrapped word-timed line should highlight across both rows: early=%d late=%d", early, late)
	}
}

func TestTimedLyricsKeepWordSpacingAfterWrap(t *testing.T) {
	const size = 48
	const text = "I see the faces they say"
	for _, tc := range []struct {
		tokens []string
		second int
	}{
		{[]string{"I ", "see ", "the ", "faces ", "they ", "say"}, 1},
		{[]string{"I", " ", "see", " ", "the", " ", "faces", " ", "they", " ", "say"}, 2},
	} {
		var words []lyrics.Word
		for i, token := range tc.tokens {
			words = append(words, lyrics.Word{Text: token, Start: float64(i), End: float64(i + 1)})
		}
		ui.NewTester(func(c *ui.Context) {
			measure := func(s string) float32 {
				w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: 600})
				return w
			}
			var cache cachedWordLayout
			width := measure("I see the faces") + 1
			rows := cache.ensure(c, text, words, width, size, 600, true, c.Direction())
			if len(rows) != 2 || strings.TrimSpace(rows[1].text) != "they say" {
				t.Fatalf("unexpected wrap: %+v", rows)
			}
			for i, first := range []string{"I", "they"} {
				row := rows[i]
				second := row.spans[tc.second]
				want := measure(first+" x") - measure("x")
				if delta := second.startX - want; delta < -0.5 || delta > 0.5 {
					t.Fatalf("%q: next word at %.2f, want %.2f including space", row.text, second.startX, want)
				}
				if end := row.spans[len(row.spans)-1].endX; end > width {
					t.Fatalf("trailing space overflowed %q: %.2f > %.2f", row.text, end, width)
				}
			}
		}, 800, 240)
	}
}
