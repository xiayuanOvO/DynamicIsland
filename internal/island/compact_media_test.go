package island

import (
	"path/filepath"
	"testing"
	"time"

	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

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

	s := appSettings{Color: accent, CompactMediaStyle: compactMediaLyric}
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
