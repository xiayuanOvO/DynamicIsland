package island

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"dynamicisland/internal/audiolevel"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestWaveVisibilityFollowsRenderedMedia(t *testing.T) {
	for _, tc := range []struct {
		name       string
		lyrics     bool
		dock       dockSide
		expanded   bool
		size       widgetSize
		largeCover bool
		hideMedia  bool
		detail     bool
		wantWave   bool
	}{
		{name: "wave capsule", wantWave: true},
		{name: "lyrics capsule", lyrics: true},
		{name: "lyrics setting with side dock", lyrics: true, dock: dockRight, wantWave: true},
		{name: "default medium media card", expanded: true, lyrics: true, wantWave: true},
		{name: "todo stage hides media wave", expanded: true, hideMedia: true},
		{name: "todo detail covers media widget", expanded: true, detail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := island{expanded: tc.expanded}
			a.media.track = nowplaying.Track{Title: "测试曲目", Playing: true}
			a.dock.side = tc.dock
			a.todos.open = tc.detail
			if tc.hideMedia {
				a.activeStage = widgetTodo
			}
			if tc.lyrics {
				a.settings.CompactMediaStyle = compactMediaLyric
			}
			if tc.largeCover {
				a.settings.MediaCardStyle = mediaCardLargeCover
			}
			frame := a.targetFrame()
			var showWave bool
			ui.NewTester(func(c *ui.Context) {
				showWave = a.header(c, frame.open)
				if a.expanded {
					bodyWave := a.body(c, frame)
					showWave = showWave || bodyWave
				}
			}, int(frame.width), int(frame.height))
			if showWave != tc.wantWave {
				t.Fatalf("rendered wave visibility = %t, want %t", showWave, tc.wantWave)
			}
		})
	}
}

func TestWaveFrameRateChangesDuringPlayback(t *testing.T) {
	a := island{}
	a.media.wave[0] = 1
	a.settings.WaveFPS = 24
	view := ui.NewTester(func(c *ui.Context) { a.updateWave(c, true) }, 1, 1)
	for _, fps := range []int{24, 30, 60, 90, 240} {
		a.settings.WaveFPS = fps
		view.Frame()
		before := a.media.waveFrameAt
		interval := time.Second / time.Duration(fps)
		view.Advance(interval - time.Nanosecond)
		if a.media.waveFrameAt != before {
			t.Fatalf("%d FPS advanced early", fps)
		}
		view.Advance(time.Nanosecond)
		if elapsed := a.media.waveFrameAt.Sub(before); elapsed != interval {
			t.Fatalf("%d FPS advanced after %v, want %v", fps, elapsed, interval)
		}
	}
	a.settings.WaveFPS = 0
	view.Frame()
	if !view.FramePending() {
		t.Fatal("unlimited mode should request the next display frame")
	}
}

func TestUpdateWaveStopsAnimationWhenSpectrumIsHidden(t *testing.T) {
	a := island{media: islandMedia{track: nowplaying.Track{Title: "测试曲目"}}}
	a.settings.WaveFPS = 30
	a.media.wave[0] = 1
	showWave := true
	view := ui.NewTester(func(c *ui.Context) { a.updateWave(c, showWave) }, 1, 1)
	first := a.media.wave[0]
	if view.FramePending() || first <= 0 {
		t.Fatal("settling bars should wait for the next 30 FPS tick")
	}
	view.Advance(20 * time.Millisecond)
	view.Frame() // An unrelated interaction redraws the window.
	if a.media.wave[0] != first {
		t.Fatal("an early redraw advanced the spectrum")
	}
	view.Advance(14 * time.Millisecond)
	if a.media.wave[0] >= first {
		t.Fatal("the spectrum did not advance on its original deadline")
	}

	showWave = false
	view.Frame()
	if view.FramePending() || a.media.wave != (audiolevel.Bars{}) || !a.media.waveFrameAt.IsZero() {
		t.Fatal("hiding the spectrum should clear its bars and stop requesting animation frames")
	}
}

func TestArtworkFallbackSkipsRetriesUntilTrackChanges(t *testing.T) {
	var pngData bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"missing artwork", nil},
		{"invalid artwork", []byte("invalid image")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cacheDir := t.TempDir()
				a := island{media: islandMedia{artworkCacheDir: cacheDir}}
				track := nowplaying.Track{
					Source: "com.apple.Music", ID: "content-id", Title: "示例曲目",
					ArtworkLoader: func(context.Context) []byte { return tc.data },
				}
				var complete func()
				dispatch := func(_ *mygo.Window, fn func()) { complete = fn }
				a.applyMediaTrack(track, nil, ui.Transparent, [32]byte{}, false)
				a.expanded = true
				a.maybeLoadArtwork(dispatch)
				synctest.Wait()
				if complete == nil {
					t.Fatal("expected the first artwork attempt to complete")
				}
				complete()
				complete = nil

				a.expanded = false
				track.Source, track.ID, track.Position = "applescript:com.apple.Music", "persistent-id", 42
				track.ArtworkLoader = func(context.Context) []byte { return pngData.Bytes() }
				a.applyMediaTrack(track, nil, ui.Transparent, [32]byte{}, true)
				a.expanded = true
				for range 10 {
					a.maybeLoadArtwork(dispatch)
				}
				synctest.Wait()
				if complete != nil || a.media.artwork != nil {
					t.Fatal("repeated frames and new metadata for the same artwork key should not retry the fallback")
				}

				cover := ui.NewBitmap(img)
				a.applyMediaTrack(track, cover, ui.Transparent, [32]byte{}, true)
				if a.media.artwork != cover {
					t.Fatal("a cover supplied by the player should still be displayed")
				}

				a.expanded = false
				track.ID, track.Title = "next-id", "下一首曲目"
				a.applyMediaTrack(track, nil, ui.Transparent, [32]byte{}, false)
				a.expanded = true
				a.maybeLoadArtwork(dispatch)
				synctest.Wait()
				if complete == nil {
					t.Fatal("switching tracks should allow a new artwork attempt")
				}
				complete()
				if a.media.artwork == nil {
					t.Fatal("the next track's cover should be displayed")
				}
				if data, err := os.ReadFile(artworkCachePath(cacheDir, track.ArtworkKey())); err != nil || !bytes.Equal(data, pngData.Bytes()) {
					t.Fatalf("the next track's artwork cache has %d bytes, err = %v", len(data), err)
				}
			})
		})
	}
}

func TestArtworkSurvivesResumingAppleMusic(t *testing.T) {
	cacheDir := t.TempDir()
	paused := nowplaying.Track{
		Source: "applescript:com.apple.Music", ID: "persistent-id",
		Title: "示例曲目", Artist: "示例艺人", Album: "示例专辑",
	}
	var data bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 180, G: 120, B: 60, A: 255})
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	paused.Artwork = data.Bytes()
	cover, tint, hash, _ := resolveArtwork(paused, nowplaying.Track{}, [32]byte{}, cacheDir)
	if cover == nil || tint != ui.RGB(180, 120, 60) {
		t.Fatalf("initial artwork: cover=%v, tint=%v", cover != nil, tint)
	}

	playing := paused
	playing.Source, playing.ID, playing.Playing, playing.Artwork = "com.apple.Music", "content-id", true, nil
	if cover, _, _, keep := resolveArtwork(playing, paused, hash, cacheDir); cover != nil || !keep {
		t.Fatal("resuming the same song should keep the displayed cover")
	}

	playing.Artwork = []byte("incomplete response")
	if cover, color, restoredHash, _ := resolveArtwork(playing, nowplaying.Track{}, [32]byte{}, cacheDir); cover == nil || color != tint || restoredHash != hash {
		t.Fatal("missing or invalid artwork should fall back to the cached cover after restart")
	}

	other := playing
	other.ID, other.Album, other.Artwork = "other-content-id", "另一张专辑", nil
	if cover, _, _, keep := resolveArtwork(other, playing, hash, cacheDir); cover != nil || keep {
		t.Fatal("switching albums should not reuse the previous cover")
	}
}

func TestArtworkCacheEvictsOldestCover(t *testing.T) {
	dir := t.TempDir()
	first := artworkCachePath(dir, [4]string{"player", "first"})
	second := artworkCachePath(dir, [4]string{"player", "second"})
	for i, path := range []string{first, second} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, maxArtworkCacheSize/2); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(int64(i+1), 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}

	key := [4]string{"player", "third"}
	saveArtwork(dir, key, []byte("new cover"))
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatalf("oldest cover should have been evicted: %v", err)
	}
	if _, err := os.Stat(second); err != nil {
		t.Fatalf("more recent cover should still be cached: %v", err)
	}
	if data, err := os.ReadFile(artworkCachePath(dir, key)); err != nil || string(data) != "new cover" {
		t.Fatalf("new cache entry: %q, %v", data, err)
	}
}

func TestMediaCardShowsProgressWithCatalogDuration(t *testing.T) {
	for _, style := range []struct {
		name string
		kind int
	}{
		{"spectrum", mediaCardDefault},
		{"large cover", mediaCardLargeCover},
	} {
		t.Run(style.name, func(t *testing.T) {
			settings := appSettings{MediaCardStyle: style.kind}
			media := islandMedia{
				track:           nowplaying.Track{Source: "cloudmusic.exe", Title: "示例曲目", Rate: 1, Playing: true, Seek: true},
				catalogDuration: 120,
			}
			view := ui.NewTester(func(c *ui.Context) {
				settings.renderMediaCard(c, &media, true, func(action nowplaying.Action, position float64) {
					t.Errorf("unexpected control: %s at %v", action, position)
				})
			}, 360, settings.cardHeight())
			media.track.Sampled = view.Now().Add(-30 * time.Second)
			view.Frame()
			elapsed, ok := view.Find("0:00")
			if !ok || !view.HasText("2:00") {
				t.Fatal("the catalog duration should be visible before an elapsed time is available")
			}
			rowEnd := int(elapsed.Y) * view.Image().Stride
			unplayed := append([]byte(nil), view.Image().Pix[:rowEnd]...)

			media.track.EstimatedPosition = true
			view.Frame()
			if !view.HasText("0:30") || bytes.Equal(unplayed, view.Image().Pix[:rowEnd]) {
				t.Fatal("the estimated position should color the played part of the track")
			}
			if _, seek := view.Find("播放进度"); seek {
				t.Fatal("a duration from the catalog should not enable seeking")
			}
			fromCatalog := append([]byte(nil), view.Image().Pix...)

			media.track.Duration = 120
			media.track.Seek = false
			view.Frame()
			if !bytes.Equal(fromCatalog, view.Image().Pix) {
				t.Fatal("catalog and native duration should render the same progress")
			}
		})
	}
}

func TestDecodeArtworkDownscalesLargeImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := range 600 {
		for x := range 800 {
			src.Set(x, y, color.RGBA{R: 40, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	cover, dominant := decodeArtwork(buf.Bytes())
	if cover == nil {
		t.Fatal("expected decoded cover")
	}
	w, h := ui.ImageSize(cover)
	if w != maxArtworkDimension || h != 198 {
		t.Fatalf("expected downscaled artwork %dx198, got %.0fx%.0f", maxArtworkDimension, w, h)
	}
	if dominant == ui.Transparent {
		t.Fatal("expected dominant color from artwork")
	}
}

func TestMediaCoverClickActivatesSourceApp(t *testing.T) {
	if missing := mediaIcon.Unsupported(); len(missing) != 0 {
		t.Fatalf("mediaIcon has unsupported SVG features: %v", missing)
	}
	for _, tc := range []struct {
		name  string
		size  widgetSize
		style int
	}{
		{"small", widgetSizeSmall, 0},
		{"medium-wave", widgetSizeMedium, 0},
		{"medium-large-cover", widgetSizeMedium, mediaCardLargeCover},
		{"large", widgetSizeLarge, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := make(chan string, 1)
			a := &island{
				expanded: true,
				settings: appSettings{MediaCardStyle: tc.style},
			}
			a.media.track = nowplaying.Track{
				Source:   "com.apple.Music",
				Title:    "晴天",
				Artist:   "周杰伦",
				Duration: 269,
				Playing:  true,
				Toggle:   true,
			}
			a.media.activateSource = func(_ context.Context, source string) error {
				called <- source
				return nil
			}
			a.shownFrame = a.targetFrame()

			cols, rows := widgetGridSpan(tc.size)
			w, h := widgetColSpanPx(cols), widgetRowSpanPx(rows)
			view := ui.NewTester(func(c *ui.Context) {
				a.mediaWidget(c, tc.size, w, h)
			}, int(w)+20, int(h)+20)

			if err := view.Click("专辑封面"); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-called:
				if got != "com.apple.Music" {
					t.Fatalf("activated source = %q, want com.apple.Music", got)
				}
			case <-time.After(time.Second):
				t.Fatal("clicking cover did not activate source app")
			}
			if a.expanded {
				t.Fatal("clicking cover should collapse the island")
			}

			// Edit mode should not trigger source activation on cover click.
			a.expanded = true
			a.editingWidgets = true
			view.Frame()
			rect, ok := view.Find("专辑封面")
			if !ok {
				t.Fatal("missing cover in edit mode")
			}
			view.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
			select {
			case got := <-called:
				t.Fatalf("cover click in edit mode should not activate %q", got)
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}

func TestWaveSharesRimDeadline(t *testing.T) {
	a := island{}
	a.settings.WaveFPS = 24
	a.media.track = nowplaying.Track{Playing: true, Title: "Test"}
	a.media.capture = &audiolevel.Capture{}
	a.media.wave[0] = 1
	interval := a.settings.waveFrameInterval()
	v := ui.NewTester(func(c *ui.Context) {
		a.updateWave(c, true)
		a.media.rimGlow.update(c.Now(), interval, true, true, false, [3]ui.Color{}, a.media.wave)
	}, 1, 1)
	first := a.media.wave[0]
	a.media.waveFrameAt = time.Time{} // The spectrum had settled between rim frames.
	v.Advance(interval / 2)
	v.Frame()
	if a.media.wave[0] != first {
		t.Fatal("a separate audio deadline advanced the bars between rim frames")
	}
	v.Advance(interval - interval/2)
	v.Frame()
	if a.media.wave[0] >= first || a.media.waveFrameAt != a.media.rimGlow.frameAt {
		t.Fatal("bars and rim did not advance together")
	}
}
