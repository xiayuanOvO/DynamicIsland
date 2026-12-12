package island

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

func TestLyricAlignmentPlaybackAndManualOverride(t *testing.T) {
	track := nowplaying.Track{Title: "示例歌曲", Artist: "测试歌手", Album: "专辑", Duration: 180, Position: 10.1, Rate: 1, Playing: true}
	song := songForTrack(track)
	a := island{statePath: filepath.Join(t.TempDir(), "settings.json"), media: islandMedia{track: track}}
	lines := lyrics.Lines{{At: 8, Text: "第一句"}, {At: 10, Text: "第二句"}}
	a.lyrics.cache = map[lyrics.Song]lyricCacheEntry{song: {lines: lines, autoOffset: -0.32}}
	var player playerLyricState
	view := ui.NewTester(func(c *ui.Context) {
		a.media.track.Sampled = c.Now()
		a.updateLyrics(c, islandFrame{}, 300, 40)
		player = a.playerLyrics(c)
	}, 300, 40)
	view.Frame()
	if a.lyrics.rows[1] != "第一句" || player.index != 0 || player.offset != -0.32 || a.lyrics.lyricOffset != player.offset {
		t.Fatalf("expected one cached offset in both views, row %q, player %+v", a.lyrics.rows[1], player)
	}
	a.setLyricOffset(song, 0.5)
	view.Frame()
	if a.lyrics.rows[1] != "第二句" || player.index != 1 || player.offset != 0.5 {
		t.Fatal("manual correction did not replace the learned offset")
	}
	a.setLyricOffset(song, 0)
	reloaded := island{statePath: a.statePath}
	reloaded.lyrics.cache = a.lyrics.cache
	reloaded.loadLyricOffsets()
	if reloaded.lyricOffset(song) != 0 {
		t.Fatal("manual reset reapplied the old calibration")
	}
}

func TestLyricAlignmentSlewsAndResetsOnReplacement(t *testing.T) {
	track := nowplaying.Track{Title: "测试", Artist: "歌手", Duration: 200, Position: 12, Rate: 1, Playing: true}
	song := songForTrack(track)
	a := island{media: islandMedia{track: track}}
	entry := lyricCacheEntry{lines: lyrics.Lines{{At: 10, Text: "第一句"}}}
	view := ui.NewTester(func(c *ui.Context) { a.alignLyrics(c, song, entry) }, 100, 40)
	view.Frame()
	entry.autoOffset = 0.32
	view.Advance(100 * time.Millisecond)
	view.Frame()
	if got := a.lyricOffset(song); got <= 0 || got > 0.011 {
		t.Fatalf("offset jumped to %f", got)
	}
	for range 40 {
		view.Advance(100 * time.Millisecond)
	}
	if math.Abs(a.lyricOffset(song)-0.32) > 0.001 {
		t.Fatalf("offset did not settle: %v", a.lyricOffset(song))
	}
	entry = lyricCacheEntry{lines: lyrics.Lines{{At: 9.5, Text: "第一句"}}}
	view.Frame()
	if a.lyricOffset(song) != 0 {
		t.Fatal("replaced lyrics inherited stale calibration")
	}
}

func TestLyricAlignmentSuspendsDuringPreviewAndManualChanges(t *testing.T) {
	track := nowplaying.Track{Title: "示例", Artist: "歌手", Playing: true, Rate: 1, Duration: 120}
	song := songForTrack(track)
	a := island{media: islandMedia{track: track}}
	var lines lyrics.Lines
	for i := range 8 {
		lines = append(lines, lyrics.Line{At: float64(i+1) * 3, Text: "歌词"})
	}
	a.lyrics.cache = map[lyrics.Song]lyricCacheEntry{song: {lines: lines}}
	a.lyricMgr = lyricManager{song: song, hasPreview: true}
	view := ui.NewTester(func(c *ui.Context) { a.playbackLines(c, song) }, 200, 100)
	view.Frame()
	if a.lyrics.alignment.estimator != nil {
		t.Fatal("preview started calibration")
	}
	a.lyricMgr.committed = true
	view.Frame()
	if a.lyrics.alignment.estimator == nil {
		t.Fatal("confirmed lyrics did not resume calibration")
	}
	a.setLyricOffset(song, -0.5)
	view.Frame()
	if a.lyrics.alignment.estimator != nil || a.lyricOffset(song) != -0.5 {
		t.Fatal("manual adjustment must stop calibration")
	}
}

func TestLyricAlignmentRetriesAfterIncompletePlayback(t *testing.T) {
	track := nowplaying.Track{Title: "示例", Playing: true, Rate: 1, Duration: 180, Position: 172}
	song := songForTrack(track)
	a := island{media: islandMedia{track: track}}
	var entry lyricCacheEntry
	for i := range 10 {
		entry.lines = append(entry.lines, lyrics.Line{At: float64(i+1) * 10, Text: "歌词"})
	}
	s := &a.lyrics.alignment
	*s = lyricAlignment{song: song, first: &entry.lines[0], exhaustedAt: 170}
	view := ui.NewTester(func(c *ui.Context) { a.media.track.Sampled = c.Now(); a.alignLyrics(c, song, entry) }, 100, 40)
	view.Frame()
	if s.estimator != nil {
		t.Fatal("restarted during outro")
	}
	a.media.track.Position = 0
	view.Frame()
	if s.estimator == nil || s.exhaustedAt != 0 {
		t.Fatal("repeat did not restart incomplete analysis")
	}
}
