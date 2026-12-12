package nowplaying

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

var (
	selSharedWorkspace     = objc.RegisterName("sharedWorkspace")
	selRunningApplications = objc.RegisterName("runningApplications")
	selBundleIdentifier    = objc.RegisterName("bundleIdentifier")
	selIsEqualToString     = objc.RegisterName("isEqualToString:")
	selArrayCount          = objc.RegisterName("count")
	selObjectAtIndex       = objc.RegisterName("objectAtIndex:")
	selAlloc               = objc.RegisterName("alloc")
	selInit                = objc.RegisterName("init")
	selDrain               = objc.RegisterName("drain")

	musicBundleCF, spotifyBundleCF, spotifyChangedCF objc.ID

	runningPlayers  = runningDarwinPlayers
	readPlayerState = func(ctx context.Context, source string) ([]byte, error) {
		return runMusicScript(ctx, source)
	}

	// Watchdog intervals for detecting silent/stale MediaRemote streams (overridable in tests).
	staleCheckInterval    = 5 * time.Second
	staleSilenceThreshold = 15 * time.Second
)

func init() {
	_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return
	}
	var stringCF func(uintptr, string, uint32) objc.ID
	purego.RegisterLibFunc(&stringCF, cf, "CFStringCreateWithCString")
	const utf8 = 0x08000100
	musicBundleCF = stringCF(0, musicBundle, utf8)
	spotifyBundleCF = stringCF(0, spotifyBundle, utf8)
	spotifyChangedCF = stringCF(0, "com.spotify.client.PlaybackStateChanged", utf8)
}

func runningDarwinPlayers() (music, spotify bool) {
	if musicBundleCF == 0 {
		return false, false
	}
	wsClass := objc.GetClass("NSWorkspace")
	if wsClass == 0 {
		return false, false
	}
	// NSAutoreleasePool is thread-local; pin the goroutine to one OS thread
	// so drain always runs on the same thread that created the pool.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	poolClass := objc.GetClass("NSAutoreleasePool")
	if poolClass != 0 {
		pool := objc.ID(poolClass).Send(selAlloc).Send(selInit)
		defer pool.Send(selDrain)
	}
	workspace := objc.ID(wsClass).Send(selSharedWorkspace)
	if workspace == 0 {
		return false, false
	}
	apps := workspace.Send(selRunningApplications)
	if apps == 0 {
		return false, false
	}
	count := objc.Send[uint](apps, selArrayCount)
	for i := range count {
		app := apps.Send(selObjectAtIndex, i)
		if app == 0 {
			continue
		}
		bid := app.Send(selBundleIdentifier)
		if bid != 0 {
			music = music || objc.Send[bool](bid, selIsEqualToString, musicBundleCF)
			spotify = spotify || objc.Send[bool](bid, selIsEqualToString, spotifyBundleCF)
		}
	}
	return music, spotify
}

func Adapter() string {
	resources, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return ""
	}
	adapter, _ := exec.LookPath(filepath.Join(resources, "media-control", "bin", "media-control"))
	return adapter
}

//go:embed music_darwin.js
var musicScript string

//go:embed artwork_darwin.applescript
var musicArtworkScript string

const (
	musicBundle         = "com.apple.Music"
	spotifyBundle       = "com.spotify.client"
	musicScriptSource   = "applescript:" + musicBundle
	spotifyScriptSource = "applescript:" + spotifyBundle
)

func Read(ctx context.Context, adapter string, withArtwork bool) (Track, error) {
	track, hasTimeline, err := readSystemMedia(ctx, adapter, withArtwork)
	resolved := resolveDarwinTrack(ctx, track, hasTimeline)
	if resolved.Title != "" {
		return resolved, nil
	}
	return resolved, err
}

func resolveDarwinTrack(ctx context.Context, track Track, hasTimeline bool) Track {
	isMusic := track.Source == musicBundle
	isSpotify := track.Source == spotifyBundle
	if isSpotify && track.Title != "" && len(track.Artwork) == 0 {
		track.ArtworkLoader = spotifyArtworkLoader(track)
	}
	if track.Title != "" && track.Playing {
		if !isMusic && !isSpotify {
			return track
		}
		if isMusic && hasTimeline && len(track.Artwork) == 0 {
			track.ArtworkLoader = musicArtworkLoader("", track)
		}
		if hasTimeline && track.Rate != 1 {
			return track
		}
		if isMusic {
			if music, _ := runningPlayers(); !music {
				return track
			}
		}
		player := readDarwinPlayer(ctx, track.Source)
		if !player.Playing || player.ArtworkKey() != track.ArtworkKey() {
			return track
		}
		if !hasTimeline {
			player.Artwork = track.Artwork
			return player
		}
		// Correct a drifting system clock without replacing its controls or artwork.
		track.Position, track.Sampled = player.Position, player.Sampled
		return track
	}

	// A paused browser can remain the system's current session while
	// Spotify is playing. Don't replace it with a paused Spotify track.
	music, spotify := runningPlayers()
	if spotify {
		if player := readDarwinPlayer(ctx, spotifyBundle); player.Playing {
			return player
		}
	}
	if music {
		if player := readDarwinPlayer(ctx, musicBundle); player.Title != "" {
			if isMusic && track.Title == player.Title && track.Artist == player.Artist {
				player.Artwork = track.Artwork
			}
			return player
		}
	}
	return track
}

func readDarwinPlayer(ctx context.Context, source string) Track {
	data, err := readPlayerState(ctx, source)
	var player Track
	if err != nil || json.Unmarshal(data, &player) != nil || player.Title == "" {
		return Track{}
	}
	player.Source = "applescript:" + source
	if player.Sampled.IsZero() {
		player.Sampled = time.Now()
	}
	player.Rate = 1
	player.Previous, player.Next, player.Toggle, player.Seek = true, true, true, true
	if source == spotifyBundle {
		player.ArtworkLoader = spotifyArtworkLoader(player)
	} else if player.ID != "" {
		player.ArtworkLoader = musicArtworkLoader(player.ID, player)
	}
	return player
}

func Watch(ctx context.Context, adapter string, onTrack func(Track)) {
	if adapter == "" {
		return
	}
	const (
		minBackoff = 500 * time.Millisecond
		maxBackoff = 10 * time.Second
	)
	spotifyChanged := make(chan struct{}, 1)
	stop := observeSpotifyChanges(spotifyChanged)
	defer stop()
	backoff := minBackoff
	for ctx.Err() == nil {
		started := time.Now()
		gotEvent, wakeRestart, err := runDarwinStream(ctx, adapter, spotifyChanged, onTrack)
		if ctx.Err() != nil {
			return
		}
		if wakeRestart {
			backoff = minBackoff
			continue
		}
		if err != nil {
			log.Printf("media stream exited: %v", err)
		}
		if gotEvent || time.Since(started) > maxBackoff {
			backoff = minBackoff
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func Close() {}

// Spotify posts its own notifications even when MediaRemote keeps a
// paused browser selected. The notification only wakes the reader.
func observeSpotifyChanges(changed chan<- struct{}) func() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(selAlloc).Send(selInit)
	defer pool.Send(selDrain)

	center := objc.ID(objc.GetClass("NSDistributedNotificationCenter")).Send(objc.RegisterName("defaultCenter"))
	block := objc.NewBlock(func(_ objc.Block, _ objc.ID) {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	observer := center.Send(objc.RegisterName("addObserverForName:object:queue:usingBlock:"), spotifyChangedCF, objc.ID(0), objc.ID(0), block)
	return func() {
		center.Send(objc.RegisterName("removeObserver:"), observer)
		block.Release()
	}
}

func runDarwinStream(ctx context.Context, adapter string, spotifyChanged <-chan struct{}, onTrack func(Track)) (gotEvent bool, wakeRestart bool, err error) {
	cmd := exec.Command(adapter, "stream", "--no-diff", "--debounce=50")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false, false, err
	}
	if err := cmd.Start(); err != nil {
		return false, false, err
	}

	// Keep notifications, stream events and watchdog probes on one
	// goroutine so callbacks always see updates in order.
	events := make(chan json.RawMessage)
	var readErr error
	go func() {
		defer close(events)
		reader := bufio.NewReaderSize(stdout, 64*1024)
		for {
			line, err := reader.ReadBytes('\n')
			var event struct {
				Type    string          `json:"type"`
				Payload json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(line, &event) == nil && event.Type == "data" && len(event.Payload) > 0 {
				select {
				case events <- event.Payload:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					readErr = err
				}
				return
			}
		}
	}()
	defer func() {
		// Only signal the process group while its leader is unreaped.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = stdout.Close()
		for range events { // Wait for the pipe reader before calling Wait.
		}
		if waitErr := cmd.Wait(); err == nil {
			err = waitErr
		}
	}()

	interval, silence := staleCheckInterval, staleSilenceThreshold
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	lastTick := time.Now()
	var lastTrack Track
	var lastEventAt time.Time
	for {
		var next Track
		select {
		case <-ctx.Done():
			return gotEvent, false, nil
		case payload, ok := <-events:
			if !ok {
				return gotEvent, false, readErr
			}
			track, timeline, decodeErr := decodeSystemMediaPayload(payload)
			if decodeErr != nil {
				continue
			}
			next = resolveDarwinTrack(ctx, track, timeline)
		case <-spotifyChanged:
			if lastTrack.Playing && lastTrack.Source != spotifyScriptSource {
				continue
			}
			probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			track, probeErr := Read(probeCtx, adapter, false)
			cancel()
			if probeErr != nil || (!track.Playing && lastTrack.Source != spotifyScriptSource) {
				continue
			}
			next = track
		case now := <-ticker.C:
			if sleepWakeDetected(lastTick, now, interval) {
				return gotEvent, true, nil
			}
			lastTick = now
			sinceEvent := now.Sub(lastEventAt)
			if !lastTrack.Playing || sinceEvent < min(2*time.Second, interval) {
				continue
			}
			ended := lastTrack.Duration > 0 && lastTrack.Elapsed(now) >= lastTrack.Duration+1.5
			if !ended && sinceEvent < silence {
				continue
			}
			probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			probed, probeErr := Read(probeCtx, adapter, false)
			cancel()
			if probeErr != nil {
				continue
			}
			if !trackChangedForWatchdog(lastTrack, probed) {
				lastEventAt = now
				continue
			}
			if probed.Source == spotifyScriptSource || lastTrack.Source == spotifyScriptSource {
				next = probed
			} else {
				fullCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				if full, err := Read(fullCtx, adapter, true); err == nil {
					probed = full
				}
				cancel()
				if ctx.Err() == nil {
					onTrack(probed)
				}
				return gotEvent, true, nil
			}
		}
		if ctx.Err() == nil {
			gotEvent = true
			lastTrack, lastEventAt = next, time.Now()
			onTrack(next)
		}
	}
}

const spotifyArtworkScript = `on run argv
	if application id "com.spotify.client" is not running then return ""
	tell application id "com.spotify.client"
		set selectedTrack to current track
		if name of selectedTrack is not item 1 of argv then return ""
		if artist of selectedTrack is not item 2 of argv then return ""
		return artwork url of selectedTrack
	end tell
end run`

var fetchSpotifyArtworkURL = func(ctx context.Context, title, artist string) string {
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-", title, artist)
	cmd.Stdin = strings.NewReader(spotifyArtworkScript)
	data, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

var downloadArtworkURL = func(ctx context.Context, rawURL string) []byte {
	if !strings.HasPrefix(rawURL, "https://") {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	const maxBytes = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxBytes {
		return nil
	}
	return data
}

func spotifyArtworkLoader(track Track) func(context.Context) []byte {
	title, artist := track.Title, track.Artist
	return func(ctx context.Context) []byte {
		rawURL := fetchSpotifyArtworkURL(ctx, title, artist)
		if rawURL == "" {
			return nil
		}
		return downloadArtworkURL(ctx, rawURL)
	}
}

func musicArtworkLoader(persistentID string, track Track) func(context.Context) []byte {
	args := []string{"-s", "s", "-", persistentID, track.Title, track.Artist, track.Album}
	return func(ctx context.Context) []byte {
		cmd := exec.CommandContext(ctx, "/usr/bin/osascript", args...)
		cmd.Stdin = strings.NewReader(musicArtworkScript)
		data, err := cmd.Output()
		raw, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "«data ")
		if err != nil || !ok || len(raw) <= 6 || len(raw) > (16<<20)+6 || !strings.HasSuffix(raw, "»") {
			return nil
		}
		artwork, _ := hex.DecodeString(raw[4 : len(raw)-len("»")])
		return artwork
	}
}

func readSystemMedia(ctx context.Context, adapter string, withArtwork bool) (Track, bool, error) {
	args := []string{"get", "--now"}
	if !withArtwork {
		args = append(args, "--no-artwork")
	}
	data, err := exec.CommandContext(ctx, adapter, args...).Output()
	if err != nil {
		return Track{}, false, err
	}
	return decodeSystemMediaPayload(data)
}

func decodeSystemMediaPayload(data []byte) (Track, bool, error) {
	var payload struct {
		BundleIdentifier, ContentItemIdentifier, Title, Artist, Album string
		ArtworkData                                                   []byte
		Duration                                                      float64
		ElapsedTime                                                   *float64
		ElapsedTimeNow, PlaybackRate                                  *float64
		Playing                                                       bool
		Timestamp                                                     string
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return Track{}, false, err
	}
	sampled := time.Now()
	var position float64
	var hasElapsed bool
	if payload.ElapsedTimeNow != nil {
		position = *payload.ElapsedTimeNow
		hasElapsed = true
	} else if payload.ElapsedTime != nil {
		position = *payload.ElapsedTime
		hasElapsed = true
		if payload.Timestamp != "" {
			if ts, err := time.Parse(time.RFC3339Nano, payload.Timestamp); err == nil {
				sampled = ts
			}
		}
	}
	rate := 1.0
	if payload.PlaybackRate != nil {
		rate = *payload.PlaybackRate
	}
	return Track{
		Source: payload.BundleIdentifier, ID: payload.ContentItemIdentifier,
		Title: payload.Title, Artist: payload.Artist, Album: payload.Album,
		Artwork: payload.ArtworkData, Playing: payload.Playing, Position: position,
		Duration: payload.Duration, Rate: rate, Sampled: sampled,
		Previous: true, Next: true, Toggle: true, Seek: true,
	}, hasElapsed && payload.Duration > 0, nil
}

func Control(ctx context.Context, adapter string, command Command) error {
	if command.Source == musicScriptSource || command.Source == spotifyScriptSource {
		_, err := runMusicScript(ctx, strings.TrimPrefix(command.Source, "applescript:"), string(command.Action), strconv.FormatFloat(command.Position, 'f', 3, 64))
		return err
	}
	args := []string{string(command.Action)}
	if command.Action == Seek {
		args = append(args, "--micros", strconv.FormatInt(int64(command.Position*1e6), 10))
	}
	return exec.CommandContext(ctx, adapter, args...).Run()
}

func trackChangedForWatchdog(prev, next Track) bool {
	if prev.Source != next.Source || prev.Title != next.Title || prev.Artist != next.Artist || prev.Album != next.Album || prev.Playing != next.Playing {
		return true
	}
	// Detect single-track repeat or large seek missed by a stale stream.
	if next.Playing && prev.Duration > 0 && prev.Elapsed(next.Sampled) >= prev.Duration+1.5 && next.Position < prev.Duration-5 {
		return true
	}
	return false
}

func runMusicScript(ctx context.Context, args ...string) ([]byte, error) {
	scriptCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(scriptCtx, "/usr/bin/osascript", append([]string{"-l", "JavaScript", "-"}, args...)...)
	cmd.Stdin = strings.NewReader(musicScript)
	return cmd.Output()
}
