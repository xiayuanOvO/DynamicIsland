package nowplaying

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func stubDarwinPlayers(t *testing.T, music, spotify bool) {
	t.Helper()
	check, read := runningPlayers, readPlayerState
	t.Cleanup(func() { runningPlayers, readPlayerState = check, read })
	runningPlayers = func() (bool, bool) { return music, spotify }
	readPlayerState = func(context.Context, string) ([]byte, error) { return nil, context.DeadlineExceeded }
}

func TestReadKeepsSystemTimelineWithArtworkFallback(t *testing.T) {
	stubDarwinPlayers(t, true, true)
	for _, tt := range []struct {
		name, source, artwork string
		wantLoader            bool
	}{
		{"Music with no artwork", "com.apple.Music", "", true},
		{"Music with artwork", "com.apple.Music", "Y292ZXI=", false},
		{"Spotify with no artwork", "com.spotify.client", "", true},
		{"Spotify with artwork", "com.spotify.client", "Y292ZXI=", false},
		{"other app with no artwork", "com.example.player", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			payload, err := json.Marshal(map[string]any{
				"bundleIdentifier": tt.source, "contentItemIdentifier": "12345",
				"title": "夜行列车", "artist": "林海风", "album": "远方", "artworkData": tt.artwork,
				"playing": true, "duration": 240, "elapsedTimeNow": 112,
			})
			if err != nil {
				t.Fatal(err)
			}
			adapter := filepath.Join(t.TempDir(), "media-control")
			script := "#!/bin/sh\ncat <<'PAYLOAD'\n" + string(payload) + "\nPAYLOAD\n"
			if err := os.WriteFile(adapter, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			track, err := Read(t.Context(), adapter, true)
			if err != nil {
				t.Fatal(err)
			}
			if track.Source != tt.source || track.ID != "12345" || track.Position != 112 || track.Duration != 240 || !track.CanSeek() {
				t.Fatalf("system metadata was replaced: %+v", track)
			}
			if (track.ArtworkLoader != nil) != tt.wantLoader || (len(track.Artwork) > 0) != (tt.artwork != "") {
				t.Errorf("artwork bytes = %d, fallback available = %v", len(track.Artwork), track.ArtworkLoader != nil)
			}
		})
	}
}

func TestSpotifyArtworkLoaderDownloadsHTTPSArtwork(t *testing.T) {
	origURL := fetchSpotifyArtworkURL
	origDownload := downloadArtworkURL
	t.Cleanup(func() {
		fetchSpotifyArtworkURL = origURL
		downloadArtworkURL = origDownload
	})

	var gotTitle, gotArtist, gotURL string
	fetchSpotifyArtworkURL = func(_ context.Context, title, artist string) string {
		gotTitle, gotArtist = title, artist
		return "https://i.scdn.co/image/example"
	}
	downloadArtworkURL = func(_ context.Context, rawURL string) []byte {
		gotURL = rawURL
		return []byte("jpeg-bytes")
	}

	loader := spotifyArtworkLoader(Track{Source: "com.spotify.client", Title: "再見太難", Artist: "利得彙"})
	data := loader(t.Context())
	if gotTitle != "再見太難" || gotArtist != "利得彙" || gotURL != "https://i.scdn.co/image/example" || string(data) != "jpeg-bytes" {
		t.Fatalf("unexpected loader result: title=%q artist=%q url=%q data=%q", gotTitle, gotArtist, gotURL, data)
	}
}

func TestRunningDarwinPlayersDoesNotPanic(t *testing.T) {
	// Smoke test that NSWorkspace.runningApplications via purego/objc succeeds.
	_, _ = runningDarwinPlayers()
}

func TestRunningDarwinPlayersConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 25 {
				_, _ = runningDarwinPlayers()
			}
		}()
	}
	wg.Wait()
}

func TestWatchStreamsUpdatesAndCleansUpProcess(t *testing.T) {
	stubDarwinPlayers(t, false, false)

	dir := t.TempDir()
	countFile := filepath.Join(dir, "invocations")
	adapter := filepath.Join(dir, "media-control")
	script := `#!/bin/sh
echo 1 >> "` + countFile + `"
printf '%s\n' '{"type":"data","diff":false,"payload":{}}'
printf '%s\n' '{"type":"data","diff":false,"payload":{"bundleIdentifier":"com.spotify.client","contentItemIdentifier":"sp-1","title":"灯塔","artist":"林海风","album":"远方","playing":true,"duration":240,"elapsedTime":12.5,"playbackRate":1,"timestamp":"2026-11-25T02:50:01Z"}}'
sleep 30
`
	if err := os.WriteFile(adapter, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	tracks := make(chan Track, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		Watch(ctx, adapter, func(track Track) {
			tracks <- track
		})
	}()

	select {
	case first := <-tracks:
		if first.Title != "" || first.Playing {
			t.Fatalf("expected initial idle track, got %+v", first)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial idle stream event")
	}

	select {
	case second := <-tracks:
		wantSampled, _ := time.Parse(time.RFC3339, "2026-11-25T02:50:01Z")
		if second.Source != "com.spotify.client" || second.Title != "灯塔" || !second.Playing ||
			second.Position != 12.5 || second.Duration != 240 || !second.Sampled.Equal(wantSampled) {
			t.Fatalf("unexpected streamed track: %+v", second)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for playing stream event")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not terminate promptly after context cancellation")
	}

	raw, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Fields(string(raw)); len(lines) != 1 {
		t.Fatalf("expected exactly 1 media-control process invocation, got %d", len(lines))
	}
}

func TestWatchRestartsOnUnexpectedExit(t *testing.T) {
	stubDarwinPlayers(t, false, false)

	dir := t.TempDir()
	countFile := filepath.Join(dir, "invocations")
	adapter := filepath.Join(dir, "media-control")
	script := `#!/bin/sh
echo 1 >> "` + countFile + `"
n=$(wc -l < "` + countFile + `" | tr -d ' ')
if [ "$n" = "1" ]; then
  printf '%s\n' '{"type":"data","diff":false,"payload":{"bundleIdentifier":"com.spotify.client","title":"第一首","playing":true,"duration":180,"elapsedTime":1}}'
  exit 1
fi
printf '%s\n' '{"type":"data","diff":false,"payload":{"bundleIdentifier":"com.spotify.client","title":"第二首","playing":true,"duration":200,"elapsedTime":5}}'
sleep 30
`
	if err := os.WriteFile(adapter, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	tracks := make(chan Track, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		Watch(ctx, adapter, func(track Track) {
			tracks <- track
		})
	}()

	for _, want := range []string{"第一首", "第二首"} {
		select {
		case got := <-tracks:
			if got.Title != want {
				t.Fatalf("got title %q, want %q", got.Title, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %q", want)
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not exit after cancel")
	}
}

func TestWatchRecoversWhenStreamMissesTrackChange(t *testing.T) {
	stubDarwinPlayers(t, false, false)
	origInterval := staleCheckInterval
	origSilence := staleSilenceThreshold
	staleCheckInterval = 60 * time.Millisecond
	staleSilenceThreshold = 120 * time.Millisecond
	t.Cleanup(func() {
		staleCheckInterval = origInterval
		staleSilenceThreshold = origSilence
	})

	dir := t.TempDir()
	adapter := filepath.Join(dir, "media-control")
	script := `#!/bin/sh
if [ "$1" = "get" ]; then
  printf '%s\n' '{"bundleIdentifier":"com.apple.Music","contentItemIdentifier":"new-2","title":"几分之几","artist":"卢广仲","album":"几分之几 - Single","playing":true,"duration":228,"elapsedTimeNow":12,"playbackRate":1}'
  exit 0
fi
printf '%s\n' '{"type":"data","diff":false,"payload":{"bundleIdentifier":"com.apple.Music","contentItemIdentifier":"old-1","title":"慢冷","artist":"梁静茹","album":"我好吗？-太阳如常升起","playing":true,"duration":250,"elapsedTimeNow":30,"playbackRate":1}}'
sleep 30
`
	if err := os.WriteFile(adapter, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	tracks := make(chan Track, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		Watch(ctx, adapter, func(track Track) {
			tracks <- track
		})
	}()

	gotOld, gotNew := false, false
	deadline := time.After(3 * time.Second)
	for !(gotOld && gotNew) {
		select {
		case track := <-tracks:
			if track.Title == "慢冷" {
				gotOld = true
			}
			if track.Title == "几分之几" && track.Artist == "卢广仲" {
				gotNew = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for stale-stream recovery (gotOld=%v gotNew=%v)", gotOld, gotNew)
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not exit after cancel")
	}
}

func TestDarwinStreamSerializesWatchdogCallback(t *testing.T) {
	interval, silence := staleCheckInterval, staleSilenceThreshold
	staleCheckInterval, staleSilenceThreshold = 20*time.Millisecond, 20*time.Millisecond
	defer func() { staleCheckInterval, staleSilenceThreshold = interval, silence }()
	adapter := filepath.Join(t.TempDir(), "media-control")
	script := `#!/bin/sh
if [ "$1" = get ]; then
  echo '{"title":"replacement","playing":true,"duration":180,"elapsedTime":1}'
  exit 0
fi
echo '{"type":"data","payload":{"title":"initial","playing":true,"duration":180,"elapsedTime":1}}'
sleep 30
`
	if err := os.WriteFile(adapter, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	replaced := make(chan struct{})
	got, restart, _ := runDarwinStream(ctx, adapter, nil, func(track Track) {
		switch track.Title {
		case "initial":
			select {
			case <-replaced:
				t.Error("watchdog callback overlapped the stream callback")
			case <-time.After(250 * time.Millisecond):
			}
		case "replacement":
			close(replaced)
		}
	})
	if !got || !restart {
		t.Fatalf("got event = %v, restart = %v", got, restart)
	}
	select {
	case <-replaced:
	default:
		t.Fatal("missing watchdog update")
	}
}

func TestMusicPlayerClockPreservesSystemControls(t *testing.T) {
	stubDarwinPlayers(t, true, false)
	now := time.Unix(100, 0)
	system := Track{Title: "示例", Artist: "歌手", Album: "专辑", Source: "com.apple.Music", ID: "remote", Playing: true, Rate: 1, Position: 43.3, Duration: 200, Sampled: now, Seek: true, Artwork: []byte("cover")}
	for _, tc := range []struct {
		name     string
		album    string
		playing  bool
		position float64
		want     float64
	}{
		{"system ahead", "专辑", true, 43.1, 43.5},
		{"already aligned", "专辑", true, 43.4, 43.8},
		{"different recording", "现场", true, 27, 43.8},
		{"paused during read", "专辑", false, 27, 43.8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			readPlayerState = func(context.Context, string) ([]byte, error) {
				return json.Marshal(map[string]any{"title": system.Title, "artist": system.Artist, "album": tc.album, "playing": tc.playing, "position": tc.position, "sampled": now.Add(100 * time.Millisecond), "id": "local"})
			}
			got := resolveDarwinTrack(t.Context(), system, true)
			if elapsed := got.Elapsed(now.Add(500 * time.Millisecond)); math.Abs(elapsed-tc.want) > 1e-6 || got.Source != system.Source || got.ID != system.ID || !got.Seek || string(got.Artwork) != "cover" {
				t.Fatalf("elapsed %.3f, track %+v", elapsed, got)
			}
		})
	}
	readPlayerState = func(context.Context, string) ([]byte, error) { return nil, context.DeadlineExceeded }
	if got := resolveDarwinTrack(t.Context(), system, true); got.Sampled != now || got.Position != system.Position {
		t.Fatal("lost system clock on script failure")
	}
}

func TestSpotifyClockCorrectsLateSystemProgress(t *testing.T) {
	stubDarwinPlayers(t, false, true)
	now := time.Unix(100, 0)
	system := Track{Source: "com.spotify.client", Title: "示例", Artist: "歌手", Album: "录音室", ID: "remote", Position: 42, Sampled: now, Playing: true, Rate: 1, Duration: 200, Seek: true}
	for _, tc := range []struct {
		name, album string
		playing     bool
		want        float64
	}{
		{"late system clock", "录音室", true, 43.543},
		{"different version", "现场", true, 43},
		{"paused during query", "录音室", false, 43},
	} {
		t.Run(tc.name, func(t *testing.T) {
			readPlayerState = func(_ context.Context, source string) ([]byte, error) {
				if source != system.Source {
					t.Fatalf("unexpected clock source: %s", source)
				}
				return json.Marshal(map[string]any{"title": system.Title, "artist": system.Artist, "album": tc.album, "playing": tc.playing, "position": 42.643, "sampled": now.Add(100 * time.Millisecond)})
			}
			got := resolveDarwinTrack(t.Context(), system, true)
			if math.Abs(got.Elapsed(now.Add(time.Second))-tc.want) > 1e-6 || got.Source != system.Source || got.ID != system.ID || !got.Seek || got.ArtworkLoader == nil || got.Duration != system.Duration {
				t.Fatalf("unexpected Spotify timeline or metadata: %+v", got)
			}
		})
	}
}

func TestSpotifyFallbackBehindPausedBrowser(t *testing.T) {
	stubDarwinPlayers(t, false, true)
	browser := Track{Source: "com.microsoft.edgemac", Title: "网页视频", Duration: 120, Position: 90, Artwork: []byte("browser")}
	if got := resolveDarwinTrack(t.Context(), browser, true); !got.SameSong(browser) {
		t.Fatal("a failed Spotify read should leave the system session intact")
	}
	playing := true
	reads := 0
	readPlayerState = func(_ context.Context, source string) ([]byte, error) {
		reads++
		if source != spotifyBundle {
			t.Fatalf("unexpected source %q", source)
		}
		return json.Marshal(map[string]any{
			"title": "示例歌曲", "artist": "测试歌手", "id": "spotify:track:example", "playing": playing,
			"position": 23.5, "duration": 210.5, "sampled": time.Unix(100, 0),
		})
	}
	for _, system := range []Track{browser, {}} {
		got := resolveDarwinTrack(t.Context(), system, system.Title != "")
		if got.Source != spotifyScriptSource || !got.Playing || got.Title != "示例歌曲" || got.ID != "spotify:track:example" ||
			got.Duration != 210.5 || got.Elapsed(time.Unix(101, 0)) != 24.5 || !got.CanSeek() || !got.Toggle || !got.Next || !got.Previous ||
			got.ArtworkLoader == nil || len(got.Artwork) != 0 {
			t.Fatalf("incomplete Spotify fallback: %+v", got)
		}
	}
	playing = false
	if got := resolveDarwinTrack(t.Context(), browser, true); !got.SameSong(browser) || got.Playing {
		t.Fatal("paused Spotify should not take over another session")
	}
	browser.Playing, playing = true, true
	if got := resolveDarwinTrack(t.Context(), browser, true); !got.SameSong(browser) || reads != 3 {
		t.Fatal("a playing system session should not be interrupted or trigger Spotify probes")
	}
}

func TestSpotifyScriptDurationAndControlTarget(t *testing.T) {
	// Exercise the embedded script against a local object, never a real player.
	script := musicScript
	t.Cleanup(func() { musicScript = script })
	musicScript = `
function run(args) {
    let action = "";
    const player = {
        running: () => true, playerState: () => "playing", playerPosition: () => 12.5,
        currentTrack: { id: () => "example", name: () => "Song", artist: () => "Artist",
                        album: () => "Album", duration: () => 210500 },
        playpause: () => action = "toggle-play-pause",
        previousTrack: () => action = "previous-track",
        nextTrack: () => action = "next-track"
    };
    function Application(bundle) {
        if (bundle !== "com.spotify.client") throw new Error("wrong player");
        return player;
    }
    const readOrControl = ` + script + `;
    const result = readOrControl(args);
    if (args[1] === "seek" && player.playerPosition === 42.25) action = "seek";
    if (args[1] && action !== args[1]) throw new Error("wrong action");
    return result;
}`
	got := readDarwinPlayer(t.Context(), spotifyBundle)
	if got.Source != spotifyScriptSource || got.Duration != 210.5 || got.Position != 12.5 || !got.Playing {
		t.Fatalf("invalid script timeline: %+v", got)
	}
	for _, action := range []Action{Toggle, Previous, Next, Seek} {
		if err := Control(t.Context(), "", Command{Action: action, Source: got.Source, Position: 42.25}); err != nil {
			t.Fatalf("Spotify %s: %v", action, err)
		}
	}
}

func TestSpotifyChangesWhileSystemStreamStaysPaused(t *testing.T) {
	stubDarwinPlayers(t, false, true)
	adapter := filepath.Join(t.TempDir(), "media-control")
	script := `#!/bin/sh
browser='{"bundleIdentifier":"com.microsoft.edgemac","title":"网页视频","playing":false}'
if [ "$1" = get ]; then
  echo "$browser"
  exit 0
fi
echo '{"type":"data","payload":'"$browser"'}'
sleep 30
`
	if err := os.WriteFile(adapter, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	changed := make(chan struct{}, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	states := []string{"", "第一首", "第二首", "", "第二首"}
	index := 0
	readPlayerState = func(context.Context, string) ([]byte, error) {
		return json.Marshal(map[string]any{"title": states[index], "playing": states[index] != "", "sampled": time.Now()})
	}
	got, restart, _ := runDarwinStream(ctx, adapter, changed, func(track Track) {
		want := states[index]
		if want != "" && (track.Source != spotifyScriptSource || !track.Playing || track.Title != want) ||
			want == "" && (track.Playing || track.Title != "网页视频") {
			t.Fatalf("step %d: unexpected track %+v", index, track)
		}
		index++
		if index == len(states) {
			cancel()
		} else {
			changed <- struct{}{}
		}
	})
	if !got || restart || index != len(states) {
		t.Fatalf("processed %d of %d updates, restart=%v", index, len(states), restart)
	}
}
