package island

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestLyricContextMenuFollowsPlaybackMode(t *testing.T) {
	track := nowplaying.Track{Title: "测试曲目", Playing: true}
	paused := nowplaying.Track{Title: track.Title}
	tests := []struct {
		name       string
		track      nowplaying.Track
		todo       bool
		lyricStyle bool
		hide       bool
		side       dockSide
		manage     bool
		offset     bool
	}{
		{name: "胶囊歌词", track: track, lyricStyle: true, hide: true, manage: true, offset: true},
		{name: "仅桌面歌词", track: track, manage: true, offset: true},
		{name: "隐藏桌面歌词", track: track, hide: true, manage: true},
		{name: "侧边停靠仅律动", track: track, lyricStyle: true, hide: true, side: dockRight, manage: true},
		{name: "播放优先于待办", track: track, todo: true, manage: true, offset: true},
		{name: "暂停", track: paused, lyricStyle: true},
		{name: "待办", todo: true, lyricStyle: true},
		{name: "播放器未提供曲目", track: nowplaying.Track{Title: " ", Playing: true}, lyricStyle: true},
		{name: "空闲", lyricStyle: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var a island
			a.media.track, a.dock.side = tt.track, tt.side
			a.settings.HideLyricOverlay = tt.hide
			if tt.lyricStyle {
				a.settings.CompactMediaStyle = compactMediaLyric
			}
			if tt.todo {
				a.todos.items = []todoItem{{ID: "test", Title: "测试待办"}}
			}
			frame := a.targetFrame()
			view := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().ContextMenu(a.menu).Children(func() { a.header(c, 0) })
			}, int(frame.width), int(frame.height))
			view.RightClickAt(frame.width/2, frame.height/2)
			menu := view.Menu()
			if !slices.Contains(menu, "隐藏灵动岛") ||
				!slices.Contains(menu, "设置…") ||
				slices.Contains(menu, "回到屏幕顶部") ||
				slices.Contains(menu, "退出") ||
				slices.Contains(menu, "歌词管理…") != tt.manage ||
				slices.Contains(menu, "歌词提前 0.5 秒") != tt.offset ||
				slices.Contains(menu, "歌词延后 0.5 秒") != tt.offset {
				t.Fatalf("menu = %v, want hide/settings without recenter/quit, lyric manager %t and timing controls %t", menu, tt.manage, tt.offset)
			}
			if tt.lyricStyle && tt.offset {
				view.CloseMenu()
				view.Key(0, ui.KeyTab)
				view.Key(ui.Shift, ui.KeyF10)
				if !slices.Contains(view.Menu(), "歌词管理…") {
					t.Fatalf("keyboard context menu is missing lyric manager: %v", view.Menu())
				}
				if err := view.ChooseMenuItem("歌词提前 0.5 秒"); err != nil {
					t.Fatal(err)
				}
				if got := a.lyricOffset(songForTrack(tt.track)); got != lyricOffsetStep {
					t.Errorf("lyric offset = %.1f, want %.1f", got, lyricOffsetStep)
				}
			}
		})
	}
}

func TestLyricGapSettingsAndBounds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	// Default when unset.
	s, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.lyricGap() != lyricDefaultGap {
		t.Fatalf("default lyricGap = %d, want %d", s.lyricGap(), lyricDefaultGap)
	}

	// Zero and negative values persist distinctly from nil default.
	for _, want := range []int{0, -16, 32} {
		v := want
		s.LyricGap = &v
		if err := s.save(path); err != nil {
			t.Fatal(err)
		}
		loaded, err := loadSettings(path)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.lyricGap() != want {
			t.Fatalf("loaded lyricGap = %d, want %d", loaded.lyricGap(), want)
		}
	}

	// Out-of-range values clamp cleanly.
	tooLow := -999
	s.LyricGap = &tooLow
	if err := s.save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.lyricGap() != lyricMinGap {
		t.Fatalf("clamped low lyricGap = %d, want %d", loaded.lyricGap(), lyricMinGap)
	}

	// lyricBoundsWithGap adjusts Y directly and clamps inside work area.
	area := mygo.Rectangle{X: 0, Y: 38, Width: 1440, Height: 862}
	anchor := mygo.Rectangle{X: 600, Y: 52, Width: 240, Height: 40}
	bDefault := lyricBoundsWithGap(anchor, area, dockNone, lyricDefaultFontSize, false, lyricDefaultLines, lyricDefaultGap)
	bCloser := lyricBoundsWithGap(anchor, area, dockNone, lyricDefaultFontSize, false, lyricDefaultLines, -14)
	if bDefault.Y != anchor.Y+anchor.Height+lyricDefaultGap {
		t.Fatalf("default lyric Y = %d, want %d", bDefault.Y, anchor.Y+anchor.Height+lyricDefaultGap)
	}
	if bCloser.Y != anchor.Y+anchor.Height-14 {
		t.Fatalf("closer lyric Y = %d, want %d", bCloser.Y, anchor.Y+anchor.Height-14)
	}
	if bCloser.Y >= bDefault.Y {
		t.Fatalf("negative gap should raise lyrics: closer=%d default=%d", bCloser.Y, bDefault.Y)
	}
}

func TestCompactMediaLyricStyle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	s := appSettings{Color: accent, CompactMediaStyle: compactMediaLyric, HideLyricOverlay: true}
	if err := s.save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CompactMediaStyle != compactMediaLyric {
		t.Fatalf("CompactMediaStyle = %d, want %d", loaded.CompactMediaStyle, compactMediaLyric)
	}

	a := island{settings: loaded}
	a.media.track = nowplaying.Track{
		Title:    "泡沫",
		Artist:   "邓紫棋",
		Playing:  true,
		Duration: 240,
		Position: 91,
		Rate:     1,
		Sampled:  time.Now(),
	}
	frame := a.targetFrame()
	if frame.width != compactMediaLyricWidth || frame.height != idleCapsuleHeight {
		t.Fatalf("compact lyric frame = %.0fx%.0f, want %dx%d", frame.width, frame.height, compactMediaLyricWidth, idleCapsuleHeight)
	}

	// Falls back to track title when no lyric line is available yet.
	a.shownFrame = frame
	view := ui.NewTester(func(c *ui.Context) { a.header(c, 0) }, int(frame.width), int(frame.height))
	if !view.HasText("泡沫") {
		t.Fatalf("expected track title fallback when lyric empty, texts=%v", view.Texts())
	}

	// Displays current playing lyric line with word-by-word sweep when word timestamps are available.
	a.lyrics.rows[1] = "都将成为泡沫"
	a.lyrics.words = []lyrics.Word{
		{Start: 90.0, End: 90.6, Text: "都将"},
		{Start: 90.6, End: 91.2, Text: "成为"},
		{Start: 91.2, End: 92.0, Text: "泡沫"},
	}
	a.lyrics.sampledAt = time.Now()
	a.lyrics.sampledPos = 90.9
	a.lyrics.playRate = 1
	view.Frame()
	if !view.HasText("都将成为泡沫") {
		t.Fatalf("expected word-by-word lyric line in compact capsule, texts=%v", view.Texts())
	}
	if len(a.lyrics.compactWordLayout.rows) == 0 || len(a.lyrics.compactWordLayout.rows[0].spans) != 3 {
		t.Fatalf("expected 3 cached word spans in compact capsule, got %+v", a.lyrics.compactWordLayout.rows)
	}

	// Switching back to wave style restores compactMediaWidth and hides lyric text.
	a.settings.CompactMediaStyle = compactMediaWave
	waveFrame := a.targetFrame()
	if waveFrame.width != compactMediaWidth {
		t.Fatalf("compact wave frame width = %.0f, want %d", waveFrame.width, compactMediaWidth)
	}
	a.shownFrame = waveFrame
	view.SetSize(int(waveFrame.width), int(waveFrame.height))
	if _, ok := view.Find("播放律动"); !ok {
		t.Fatalf("expected wave view in compactMediaWave mode, texts=%v", view.Texts())
	}
}

func TestCompactLyricWaveStyle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := appSettings{Color: accent, CompactMediaStyle: compactMediaLyric, RimGlow: rimGlowLyricWave, HideLyricOverlay: true}
	if err := s.save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CompactMediaStyle != compactMediaLyric || loaded.RimGlow != rimGlowLyricWave {
		t.Fatalf("loaded = (CompactMediaStyle=%d, RimGlow=%d), want (%d, %d)", loaded.CompactMediaStyle, loaded.RimGlow, compactMediaLyric, rimGlowLyricWave)
	}

	a := island{settings: loaded}
	a.media.track = nowplaying.Track{
		Title:    "晴天",
		Artist:   "周杰伦",
		Playing:  true,
		Duration: 269,
		Position: 87,
		Rate:     1,
		Sampled:  time.Now(),
	}
	a.lyrics.rows[1] = "刮风这天我试过握着你手"
	a.media.wave[2] = 0.72
	a.media.wave[3] = 0.58

	frame := a.targetFrame()
	if frame.width != compactMediaLyricWidth || frame.height != idleCapsuleHeight {
		t.Fatalf("compact lyric wave frame = %.0fx%.0f, want %dx%d", frame.width, frame.height, compactMediaLyricWidth, idleCapsuleHeight)
	}
	a.shownFrame = frame

	showWave := false
	view := ui.NewTester(func(c *ui.Context) { showWave = a.header(c, 0) }, int(frame.width), int(frame.height))
	if !showWave {
		t.Fatal("expected rimGlowLyricWave in compact lyric mode to request live audio wave")
	}
	if !view.HasText("刮风这天我试过握着你手") {
		t.Fatalf("expected lyric text in compact lyric mode, texts=%v", view.Texts())
	}
	if _, ok := view.Find("歌词律动"); !ok {
		t.Fatal("expected blurred peak spectrum backdrop when RimGlow is rimGlowLyricWave")
	}
	if a.media.wavePeaks[2] < 0.72 {
		t.Fatalf("expected wavePeaks to track live wave, got %f", a.media.wavePeaks[2])
	}
}

func TestCompactLyricNoTitleFlashDuringExpandAndCollapse(t *testing.T) {
	now := time.Now()
	track := nowplaying.Track{
		Title:    "晴天",
		Artist:   "周杰伦",
		Playing:  true,
		Duration: 269,
		Position: 10,
		Rate:     1,
		Sampled:  now,
	}
	song := songForTrack(track)
	a := island{
		settings: appSettings{
			Color:             accent,
			CompactMediaStyle: compactMediaLyric,
			RimGlow:           rimGlowLyricWave,
		},
		media: islandMedia{track: track},
		lyrics: lyricOverlay{
			cache: map[lyrics.Song]lyricCacheEntry{
				song: {lines: lyrics.Lines{
					{At: 5, Text: "故事的小黄花"},
					{At: 20, Text: "从出生那年就飘着"},
				}},
			},
		},
	}

	w, h := compactMediaLyricWidth, idleCapsuleHeight
	frame := islandFrame{width: float32(w), height: float32(h), open: 0}
	showWave := false
	view := ui.NewTester(func(c *ui.Context) {
		a.updateLyrics(c, frame, w, h)
		showWave = a.header(c, frame.open)
	}, w, h)

	// 1. Settled collapsed state shows lyric line and desktop overlay anchor.
	if !view.HasText("故事的小黄花") || view.HasText("晴天") {
		t.Fatalf("collapsed state should show lyric instead of title, texts=%v", view.Texts())
	}
	if a.lyrics.anchor == (mygo.Rectangle{}) {
		t.Fatal("expected desktop lyric overlay anchor while settled collapsed")
	}

	// 2. Clicking to expand begins transition (expanded=true, open=0.2):
	// capsule must keep showing lyric (no flash back to track title) and keep wave active,
	// while desktop lyric overlay hides immediately.
	a.expanded = true
	frame.open = 0.2
	view.Frame()
	if !view.HasText("故事的小黄花") || view.HasText("晴天") {
		t.Fatalf("expanding transition flashed back to title, texts=%v", view.Texts())
	}
	if !showWave {
		t.Fatal("expected compact lyric wave to stay active while expanding")
	}
	if a.lyrics.anchor != (mygo.Rectangle{}) {
		t.Fatalf("expected desktop lyric overlay anchor cleared while expanding, got %+v", a.lyrics.anchor)
	}

	// 3. Collapsing back (expanded=false, open=0.35):
	// capsule must fade in directly with lyric (no title flash) and keep wave active.
	a.expanded = false
	frame.open = 0.35
	view.Frame()
	if !view.HasText("故事的小黄花") || view.HasText("晴天") {
		t.Fatalf("collapsing transition flashed title before lyric, texts=%v", view.Texts())
	}
	if !showWave {
		t.Fatal("expected compact lyric wave to stay active while collapsing")
	}
	if a.lyrics.anchor != (mygo.Rectangle{}) {
		t.Fatalf("expected desktop lyric overlay anchor to wait until open==0, got %+v", a.lyrics.anchor)
	}
}
