package island

import (
	"context"
	"math"
	"testing"
	"testing/synctest"
	"time"

	"dynamicisland/internal/battery"
	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

func stageLyricFixture() (*island, lyrics.Lines) {
	a := &island{expanded: true, settings: appSettings{HideLyricOverlay: true, ShowLyricTranslation: true}}
	a.media.track = nowplaying.Track{Source: "test", Title: "测试曲目", Duration: 120, Position: 21, Seek: true}
	lines := lyrics.Lines{
		{At: 0, Text: "The first verse"},
		{At: 10, Text: "Rain on the river", Translation: "雨落在河上"},
		{At: 20, Text: "The tide is rising", Translation: "潮水正在上涨"},
		{At: 30, Text: "The boat sails away", Translation: "小船驶远了"},
		{At: 40, Text: "The lights fade"},
		{At: 50, Text: "The last verse"},
	}
	a.lyrics.cache = map[lyrics.Song]lyricCacheEntry{songForTrack(a.media.track): {lines: lines}}
	return a, lines
}

func TestStageLyricsLayoutAndFallback(t *testing.T) {
	for _, theme := range []int{themeLight, themeDark} {
		a, lines := stageLyricFixture()
		track := a.media.track
		a.media.track.Seek = false
		a.idle.weather.condition, a.idle.weather.temperature = "多云", 22
		a.battery.readings = []battery.Reading{{ID: "mac", Kind: battery.Computer, Percent: 84}}
		base := a.targetFrame()
		view := ui.NewTesterWith(func(c *ui.Context) {
			c.SetTheme(islandThemes[theme])
			a.stageBody(c, a.targetFrame())
		}, panelWidth, int(base.height), ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})

		statusVisible := func() bool { return view.HasText("22°") && view.HasText("84%") }
		area, ok := view.Find("歌词")
		if !ok || view.HasText("回到当前") || view.HasText("22°") || view.HasText("84%") {
			t.Fatalf("theme %d: unexpected media overview %v", theme, view.Texts())
		}
		lastBottom := area.Y
		var lastTop float32
		for i, line := range lines[1:4] {
			original, hasOriginal := view.Find(line.Text)
			translation, hasTranslation := view.Find(line.Translation)
			if !hasOriginal || !hasTranslation || original.Y < lastBottom ||
				translation.Y < original.Y+original.H || translation.Y+translation.H > area.Y+area.H ||
				original.X != area.X+16 || translation.X != original.X {
				t.Fatalf("theme %d: unexpected lyric or translation bounds: %v %v in %v", theme, original, translation, area)
			}
			if i > 0 && math.Abs(float64(original.Y-lastTop-45)) > 1 {
				t.Fatalf("theme %d: bilingual pitch = %v, want 45", theme, original.Y-lastTop)
			}
			lastTop = original.Y
			lastBottom = translation.Y + translation.H
		}
		if _, ok := view.AccessByRole(ui.RoleButton, lines[2].Text); ok {
			t.Fatal("lyrics should be read-only when the track cannot seek")
		}
		media, _ := view.Find("媒体卡片")
		if gap := area.X - (media.X + media.W); gap != 14 {
			t.Fatalf("theme %d: media-to-divider gap = %v, want 14", theme, gap)
		}
		a.settings.ShowLyricTranslation = false
		view.Frame()
		for i, line := range lines[:5] {
			original, ok := view.Find(line.Text)
			if !ok || original.Y < area.Y || original.Y+original.H > area.Y+area.H ||
				original.X != area.X+16 || (line.Translation != "" && view.HasText(line.Translation)) {
				t.Fatalf("theme %d: unexpected single-language row %d: %v, text %v", theme, i, original, view.Texts())
			}
			if i > 0 && math.Abs(float64(original.Y-lastTop-31)) > 1 {
				t.Fatalf("theme %d: monolingual pitch = %v, want 31", theme, original.Y-lastTop)
			}
			lastTop = original.Y
		}

		a.clipboard.Recording = true
		for _, stage := range []panelWidgetID{widgetTodo, widgetTimer, widgetClipboard} {
			a.activeStage = stage
			view.Frame()
			if !statusVisible() || view.HasText(lines[2].Text) {
				t.Fatalf("stage %s did not show the status column: %v", stage, view.Texts())
			}
		}

		a.activeStage = widgetMedia
		a.media.track.Position, a.media.track.Duration = 0, 0
		view.Frame()
		if !statusVisible() || view.HasText(lines[2].Text) {
			t.Fatalf("track without progress did not fall back to status: %v", view.Texts())
		}
		a.media.track = track
		song := songForTrack(track)
		a.lyrics.cache[song] = lyricCacheEntry{}
		view.Frame()
		statusMedia, _ := view.Find("媒体卡片")
		if !statusVisible() || view.HasText(lines[2].Text) || media != statusMedia {
			t.Fatalf("track without lyrics changed the media layout or lost status: %v, media %v -> %v", view.Texts(), media, statusMedia)
		}
		a.battery.readings, a.idle.weather.condition = nil, ""
		view.Frame()
		fullMedia, _ := view.Find("媒体卡片")
		if fullMedia.W <= media.W {
			t.Fatal("empty right column still occupies space")
		}
		a.lyrics.cache[song] = lyricCacheEntry{lines: lines}
		view.Frame()
		if !view.HasText(lines[2].Text) {
			t.Fatal("lyrics need to appear even without weather or battery data")
		}
		if got := a.targetFrame(); got.height != base.height || got.width != base.width ||
			a.stageOverviewHeight() != panelHeaderHeight+156+stageFooterHeight {
			t.Fatalf("lyrics changed the expanded dimensions: %v -> %v", base, got)
		}
	}
}

func TestStageLyricsCollapseKeepsCachedLyrics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, lines := stageLyricFixture()
		a.idle.weather.condition, a.idle.weather.temperature = "多云", 22
		a.battery.readings = []battery.Reading{{ID: "mac", Kind: battery.Computer, Percent: 84}}
		loads := 0
		a.lyrics.loadLyrics = func(context.Context, string, lyrics.Song) (lyrics.Lines, bool) {
			loads++
			return nil, false
		}
		a.lyrics.dispatch = func(func()) {}

		frame := a.targetFrame()
		view := ui.NewTester(func(c *ui.Context) { a.stageBody(c, frame) }, panelWidth, int(frame.height))
		media, hasMedia := view.Find("媒体卡片")
		if !hasMedia || !view.HasText(lines[2].Text) {
			t.Fatalf("expanded overview is missing media or lyrics: %v", view.Texts())
		}
		a.setExpanded(false)
		frame.content = 0.5
		view.Frame()
		if !view.HasText(lines[2].Text) || !view.HasText(lines[2].Translation) ||
			view.HasText("22°") || view.HasText("84%") {
			t.Fatalf("right column changed during the fade: %v", view.Texts())
		}

		a.idle.weather.condition, a.battery.readings = "", nil
		view.Frame()
		fadingMedia, ok := view.Find("媒体卡片")
		if !ok || fadingMedia.W != media.W {
			t.Fatalf("media width changed during the fade: %v -> %v", media, fadingMedia)
		}

		a.media.track.Title = "未缓存歌词的曲目"
		view.Frame()
		synctest.Wait()
		_, hasLyrics := view.Find("歌词")
		if loads != 0 || a.lyrics.loading || hasLyrics {
			t.Fatalf("unexpected lyric lookup or stale lyrics during the fade: loads=%d, view=%v", loads, view.Texts())
		}
	})
}

func TestStageLyricsWheelReturnsAfterFourSeconds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pitch float32
	}{
		{"monolingual", 31},
		{"bilingual", 45},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, lines := stageLyricFixture()
			if tc.name == "monolingual" {
				for i := range lines {
					lines[i].Translation = ""
				}
			}
			frame := a.targetFrame()
			view := ui.NewTester(func(c *ui.Context) { a.stageBody(c, frame) }, panelWidth, int(frame.height))
			area, _ := view.Find("歌词")
			x, y := area.X+area.W/2, area.Y+area.H*0.48
			atAnchor := func(i int) bool {
				row, ok := view.Find(lines[i].Text)
				return ok && math.Abs(float64(row.Y+row.H/2-y)) < 1
			}
			if !atAnchor(2) {
				t.Fatal("the active row should start at the anchor")
			}
			view.Wheel(x, y, 0, 2000)
			if !atAnchor(5) {
				t.Fatal("scrolling down should stop at the last lyric")
			}
			view.Advance(3 * time.Second)
			view.Wheel(x, y, 0, -4*tc.pitch)
			a.media.track.Position = 31
			view.Frame()
			view.Advance(4*time.Second - time.Millisecond)
			if !atAnchor(1) {
				t.Fatal("browsing moved before four seconds of inactivity")
			}
			view.Advance(100 * time.Millisecond)
			if atAnchor(1) || atAnchor(3) {
				t.Fatal("the return should be in motion after four seconds")
			}
			view.Advance(400 * time.Millisecond)
			if !atAnchor(3) {
				t.Fatal("the viewport did not return to the latest playback line")
			}
		})
	}
}

func TestStageLyricsSeekWaitsForPlayback(t *testing.T) {
	a, lines := stageLyricFixture()
	lines[3].Words = []lyrics.Word{{Start: 29.75, End: 30.5, Text: "The boat"}}
	track := &a.media.track
	a.lyrics.offsets = map[string]float64{lyricOffsetKey(songForTrack(*track)): 0.5}
	a.media.action = nowplaying.Toggle // Queue Seek behind an in-flight action to avoid OS calls.
	frame := a.targetFrame()
	view := ui.NewTester(func(c *ui.Context) { a.stageBody(c, frame) }, panelWidth, int(frame.height))
	area, _ := view.Find("歌词")
	atAnchor := func(i int) bool {
		row, ok := view.Find(lines[i].Text)
		return ok && math.Abs(float64(row.Y+row.H/2-area.Y-area.H*0.48)) < 1
	}
	if err := view.Click(lines[3].Text); err != nil {
		t.Fatal(err)
	}
	if got := a.media.pending; got.Action != nowplaying.Seek || got.Source != track.Source || got.Position != 29.25 {
		t.Fatalf("seek = %+v, want the first word time minus the lyric offset", got)
	}
	track.Sampled, track.Position = view.Now(), 29.25
	view.Frame()
	view.Advance(time.Second)
	if !atAnchor(3) {
		t.Fatal("the selected line bounced back while waiting for playback to reach it")
	}
	track.Sampled, track.Position = view.Now(), 29.5
	view.Frame()
	track.Position = 40
	view.Frame()
	view.Advance(450 * time.Millisecond)
	if !atAnchor(4) {
		t.Fatal("the viewport did not resume following after seek confirmation")
	}
}

func TestStageLyricsLoadsWithOverlayHiddenAndSchedulesPlayback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, lines := stageLyricFixture()
		a.activeStage = widgetTodo
		a.lyrics.cache = nil
		var apply func()
		a.lyrics.dispatch = func(fn func()) { apply = fn }
		a.lyrics.loadLyrics = func(context.Context, string, lyrics.Song) (lyrics.Lines, bool) { return lines, false }
		frame := a.targetFrame()
		view := ui.NewTester(func(c *ui.Context) { a.stageBody(c, frame) }, panelWidth, int(frame.height))
		synctest.Wait()
		if apply != nil || a.lyrics.loading {
			t.Fatal("the todo stage requested lyrics")
		}
		a.activeStage = widgetMedia
		track := &a.media.track
		track.Playing, track.Rate, track.Position, track.Sampled = true, 1, 29.5, view.Now()
		view.Frame()
		synctest.Wait()
		if apply == nil {
			t.Fatal("the media stage did not load lyrics with the overlay hidden")
		}
		apply()
		view.Frame()
		before, ok := view.Find(lines[3].Text)
		if !ok {
			t.Fatal("loaded lyrics are missing")
		}
		view.Advance(time.Second)
		after, ok := view.Find(lines[3].Text)
		if !ok || after.Y >= before.Y {
			t.Fatal("the viewport did not follow playback on the next line")
		}
	})
}
