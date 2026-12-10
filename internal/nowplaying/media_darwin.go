package nowplaying

import (
	"bufio"
	"bytes"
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
	"sync"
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

	musicBundleCF objc.ID

	// isMusicRunning is a variable so tests can stub NSWorkspace checks.
	isMusicRunning  = isAppleMusicRunning
	readPlayerState = func(ctx context.Context, source string) ([]byte, error) {
		if source == "com.spotify.client" {
			return runMusicScript(ctx, "spotify-state")
		}
		return runMusicScript(ctx)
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
	musicBundleCF = stringCF(0, "com.apple.Music", utf8)
}

func isAppleMusicRunning() bool {
	if musicBundleCF == 0 {
		return false
	}
	wsClass := objc.GetClass("NSWorkspace")
	if wsClass == 0 {
		return false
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
		return false
	}
	apps := workspace.Send(selRunningApplications)
	if apps == 0 {
		return false
	}
	count := objc.Send[uint](apps, selArrayCount)
	for i := range count {
		app := apps.Send(selObjectAtIndex, i)
		if app == 0 {
			continue
		}
		bid := app.Send(selBundleIdentifier)
		if bid != 0 && objc.Send[bool](bid, selIsEqualToString, musicBundleCF) {
			return true
		}
	}
	return false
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

const musicScriptSource = "applescript:com.apple.Music"

func Read(ctx context.Context, adapter string, withArtwork bool) (Track, error) {
	track, hasTimeline, err := readSystemMedia(ctx, adapter, withArtwork)
	resolved := resolveDarwinTrack(ctx, track, hasTimeline)
	if resolved.Title != "" {
		return resolved, nil
	}
	return resolved, err
}

func resolveDarwinTrack(ctx context.Context, track Track, hasTimeline bool) Track {
	isMusic := track.Source == "com.apple.Music"
	isSpotify := track.Source == "com.spotify.client"
	if isSpotify && track.Title != "" && len(track.Artwork) == 0 {
		track.ArtworkLoader = spotifyArtworkLoader(track)
	}
	systemPlaying := track.Title != "" && track.Playing && hasTimeline && (isMusic || isSpotify)
	if track.Title != "" && track.Playing && !isMusic && !systemPlaying {
		return track
	}
	if systemPlaying {
		if isMusic && len(track.Artwork) == 0 {
			track.ArtworkLoader = musicArtworkLoader("", track)
		}
		if track.Rate != 1 {
			return track
		}
	}
	source := "com.apple.Music"
	if systemPlaying && isSpotify {
		source = track.Source
	} else if !isMusicRunning() {
		return track
	}
	data, musicErr := readPlayerState(ctx, source)
	if musicErr == nil && len(data) > 0 {
		var music Track
		if json.Unmarshal(data, &music) == nil && music.Title != "" {
			if systemPlaying {
				music.Source = source
				// MediaRemote can lead or lag the player clock. Keep transport
				// identity and artwork, and use the position at its actual sample time.
				if music.Playing && music.ArtworkKey() == track.ArtworkKey() && !music.Sampled.IsZero() {
					track.Position, track.Sampled = music.Position, music.Sampled
				}
				return track
			}
			music.Source = musicScriptSource
			if music.Sampled.IsZero() {
				music.Sampled = time.Now()
			}
			music.Rate = 1
			music.Previous, music.Next, music.Toggle, music.Seek = true, true, true, true
			if isMusic && track.Title == music.Title && track.Artist == music.Artist {
				music.Artwork = track.Artwork
			}
			if music.ID != "" {
				music.ArtworkLoader = musicArtworkLoader(music.ID, music)
			}
			return music
		}
	}
	return track
}

func Watch(ctx context.Context, adapter string, onTrack func(Track)) {
	if adapter == "" {
		return
	}
	const (
		minBackoff = 500 * time.Millisecond
		maxBackoff = 10 * time.Second
	)
	backoff := minBackoff
	for ctx.Err() == nil {
		started := time.Now()
		gotEvent, wakeRestart, err := runDarwinStream(ctx, adapter, onTrack)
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

func runDarwinStream(ctx context.Context, adapter string, onTrack func(Track)) (gotEvent bool, wakeRestart bool, err error) {
	streamCtx, cancelStream := context.WithCancel(ctx)
	defer cancelStream()

	cmd := exec.Command(adapter, "stream", "--no-diff", "--debounce=50")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false, false, err
	}
	if err := cmd.Start(); err != nil {
		return false, false, err
	}

	var restart bool
	var replacement *Track
	var stateMu sync.Mutex
	var lastTrack Track
	var lastEventAt time.Time
	interval := staleCheckInterval
	silenceThreshold := staleSilenceThreshold
	// Only signal the process group while its leader is still unreaped.
	var bg sync.WaitGroup
	bg.Go(func() {
		<-streamCtx.Done()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = stdout.Close()
	})

	bg.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		lastTick := time.Now()
		for {
			select {
			case <-streamCtx.Done():
				return
			case now := <-ticker.C:
				if sleepWakeDetected(lastTick, now, interval) {
					restart = true
					cancelStream()
					return
				}
				lastTick = now

				stateMu.Lock()
				cur := lastTrack
				observed := lastEventAt
				sinceEvent := now.Sub(observed)
				hasEvent := !lastEventAt.IsZero()
				stateMu.Unlock()

				if !hasEvent || !cur.Playing || sinceEvent < min(2*time.Second, interval) {
					continue
				}
				ended := cur.Duration > 0 && cur.Elapsed(now) >= cur.Duration+1.5
				silent := sinceEvent >= silenceThreshold
				if !ended && !silent {
					continue
				}

				probeCtx, cancelProbe := context.WithTimeout(streamCtx, 3*time.Second)
				probed, probeErr := Read(probeCtx, adapter, false)
				cancelProbe()
				if probeErr != nil || streamCtx.Err() != nil {
					continue
				}
				if trackChangedForWatchdog(cur, probed) {
					fullCtx, cancelFull := context.WithTimeout(streamCtx, 3*time.Second)
					if full, err := Read(fullCtx, adapter, true); err == nil {
						probed = full
					}
					cancelFull()
					stateMu.Lock()
					if lastEventAt != observed || streamCtx.Err() != nil {
						stateMu.Unlock()
						continue
					}
					replacement = &probed
					restart = true
					cancelStream()
					stateMu.Unlock()
					return
				}
				stateMu.Lock()
				if lastEventAt == observed {
					lastEventAt = now
				}
				stateMu.Unlock()
			}
		}
	})

	reader := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, readErr := reader.ReadBytes('\n')
		line = bytes.TrimSpace(line)
		if len(line) > 0 {
			var event struct {
				Type    string          `json:"type"`
				Payload json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(line, &event) == nil && event.Type == "data" && len(event.Payload) > 0 {
				if track, hasTimeline, decodeErr := decodeSystemMediaPayload(event.Payload); decodeErr == nil {
					gotEvent = true
					resolved := resolveDarwinTrack(streamCtx, track, hasTimeline)
					stateMu.Lock()
					lastTrack = resolved
					lastEventAt = time.Now()
					stateMu.Unlock()
					if streamCtx.Err() == nil {
						onTrack(resolved)
					}
				}
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				readErr = nil
			}
			cancelStream()
			bg.Wait()
			waitErr := cmd.Wait()
			// Deliver watchdog updates on the same goroutine as stream events.
			if replacement != nil && ctx.Err() == nil {
				onTrack(*replacement)
			}
			if readErr != nil {
				return gotEvent, restart, readErr
			}
			return gotEvent, restart, waitErr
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
	if command.Source == musicScriptSource {
		_, err := runMusicScript(ctx, string(command.Action), strconv.FormatFloat(command.Position, 'f', 3, 64))
		return err
	}
	args := []string{string(command.Action)}
	if command.Action == Seek {
		args = append(args, "--micros", strconv.FormatInt(int64(command.Position*1e6), 10))
	}
	return exec.CommandContext(ctx, adapter, args...).Run()
}

func trackChangedForWatchdog(prev, next Track) bool {
	if prev.Title != next.Title || prev.Artist != next.Artist || prev.Album != next.Album || prev.Playing != next.Playing {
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
