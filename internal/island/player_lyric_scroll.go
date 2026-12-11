package island

import (
	"math"
	"time"

	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

const lyricBrowseTimeout = 4 * time.Second

type playerLyricScroll struct {
	focus        float32
	until        time.Time
	seeking      bool
	seekSampled  time.Time
	seekPosition float64
}

func (s *playerLyricScroll) update(c *ui.Context, viewport ui.Element, l playerLyricState, track nowplaying.Track) {
	if s.seeking && l.index == int(s.focus) &&
		(!track.Sampled.Equal(s.seekSampled) || track.Position != s.seekPosition) {
		s.until = time.Time{}
	}
	if remaining := s.until.Sub(c.Now()); remaining > 0 {
		s.focus = viewport.Jump("line", min(s.focus, float32(len(l.lines)-1)))
		c.After(remaining)
		return
	}

	s.seeking = false
	target := float32(max(l.index, 0))
	s.focus = viewport.Animate("line", target, 400*time.Millisecond)
	// Skip long playback jumps while letting manual browsing animate back.
	if s.until.IsZero() && math.Abs(float64(s.focus-target)) > 2 {
		s.focus = viewport.Jump("line", target)
	}
	if s.focus == target {
		s.until = time.Time{}
	}
}

func (s *playerLyricScroll) browse(ev ui.InputEvent, pitch, end float32) {
	s.focus = clamp32(s.focus+ev.DY/pitch, 0, end)
	s.seeking = false
	s.until = ev.Time.Add(lyricBrowseTimeout)
}

func (s *playerLyricScroll) seek(c *ui.Context, a *island, l playerLyricState, index int) float64 {
	track := a.media.track
	s.focus = float32(index)
	s.seeking = true
	s.seekSampled, s.seekPosition = track.Sampled, track.Position
	// Hold the selected line briefly while waiting for the player to report the seek.
	s.until = c.Now().Add(1500 * time.Millisecond)
	c.Invalidate()

	line := l.lines[index]
	start := line.At
	if len(line.Words) > 0 {
		start = min(start, line.Words[0].Start)
	}
	// Allow for display delay without overshooting large manual corrections.
	const maxPreRoll = 0.8
	seekOffset := l.offset + min(maxPreRoll, max(0, -l.offset))
	position := max(0, min(track.Duration, start-seekOffset))
	a.media.scrub = position
	a.requestMedia(nowplaying.Command{Action: nowplaying.Seek, Source: track.Source, Position: position})
	return position
}
