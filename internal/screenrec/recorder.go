package screenrec

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const (
	AudioNone   = "none"
	AudioSystem = "system"
	AudioMic    = "mic"
)

type AudioSource struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	DeviceID string `json:"deviceId,omitempty"`
}

type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// NormalizeFromPoints builds a positive-sized rectangle from two arbitrary corner points,
// clamped to [0, maxW] x [0, maxH] when maxW/maxH > 0.
func NormalizeFromPoints(x1, y1, x2, y2, maxW, maxH int) Rect {
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	if maxW > 0 {
		x1 = max(0, min(maxW, x1))
		x2 = max(0, min(maxW, x2))
	}
	if maxH > 0 {
		y1 = max(0, min(maxH, y1))
		y2 = max(0, min(maxH, y2))
	}
	return Rect{
		X:      x1,
		Y:      y1,
		Width:  x2 - x1,
		Height: y2 - y1,
	}
}

func (r Rect) Valid() bool {
	return r.Width >= 16 && r.Height >= 16
}

type Options struct {
	DisplayID     int64
	DisplayX      int
	DisplayY      int
	DisplayWidth  int
	DisplayHeight int
	Area          *Rect
	Audio         AudioSource
	OutputDir     string
	ExcludePID    int
}

type Result struct {
	Path string
	Err  error
}

type Session struct {
	outputPath string
	stopFn     func() (string, error)
	done       <-chan Result
}

func (s *Session) OutputPath() string {
	if s == nil {
		return ""
	}
	return s.outputPath
}

func (s *Session) Stop() (string, error) {
	if s == nil || s.stopFn == nil {
		return "", nil
	}
	return s.stopFn()
}

func (s *Session) Done() <-chan Result {
	if s == nil {
		return nil
	}
	return s.done
}

func NewTestSession(outputPath string, stopFn func() (string, error), done <-chan Result) *Session {
	return &Session{
		outputPath: outputPath,
		stopFn:     stopFn,
		done:       done,
	}
}

func DefaultAudioSources() []AudioSource {
	return []AudioSource{
		{ID: AudioNone, Name: "不录音", Kind: AudioNone},
	}
}

func ResolveAudioSource(sources []AudioSource, id string) AudioSource {
	for _, src := range sources {
		if src.ID == id {
			return src
		}
	}
	if runtime.GOOS == "windows" {
		// Older settings stored the DirectShow display name as the microphone ID.
		var match AudioSource
		for _, src := range sources {
			if src.Kind == AudioMic && id == "mic:"+src.Name {
				if match.ID != "" {
					match = AudioSource{}
					break
				}
				match = src
			}
		}
		if match.ID != "" {
			return match
		}
	}
	if len(sources) > 0 {
		return sources[0]
	}
	return AudioSource{ID: AudioNone, Name: "不录音", Kind: AudioNone}
}

func DefaultOutputDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "."
	}
	if runtime.GOOS == "darwin" {
		desktop := filepath.Join(home, "Desktop")
		if info, err := os.Stat(desktop); err == nil && info.IsDir() {
			return desktop
		}
	}
	videos := filepath.Join(home, "Videos")
	if info, err := os.Stat(videos); err == nil && info.IsDir() {
		return videos
	}
	return home
}

func BuildOutputPath(dir string, now time.Time) string {
	if dir == "" {
		dir = DefaultOutputDir()
	}
	name := "录屏-" + now.Format("20060102-150405") + ".mp4"
	return filepath.Join(dir, name)
}

func ListAudioSources(ctx context.Context) []AudioSource {
	return listAudioSources(ctx)
}

func Start(ctx context.Context, opts Options) (*Session, error) {
	return startRecording(ctx, opts)
}

// GenerateThumbnail returns the first video frame as a PNG, limited to maxWidth pixels wide.
func GenerateThumbnail(ctx context.Context, videoPath string, maxWidth int) ([]byte, error) {
	if videoPath == "" || maxWidth <= 0 {
		return nil, errors.New("thumbnail requires a video path and a positive width")
	}
	return generateThumbnail(ctx, videoPath, maxWidth)
}
