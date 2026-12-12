package island

import (
	"log"
	"math"
	"time"

	"dynamicisland/internal/lyrics"
	"github.com/egoist/mygo/ui"
)

// The compact, desktop and full-screen views share one playback clock.
type lyricAlignment struct {
	song        lyrics.Song
	first       *lyrics.Line
	estimator   *lyrics.Alignment
	since       time.Time
	lastUpdate  time.Time
	lastReport  time.Time
	offset      float64
	exhaustedAt float64
}

func (a *island) alignLyrics(c *ui.Context, song lyrics.Song, entry lyricCacheEntry) {
	s := &a.lyrics.alignment
	_, manual := a.lyrics.offsets[lyricOffsetKey(song)]
	preview := a.lyricMgr.hasPreview && !a.lyricMgr.committed && a.lyricMgr.song == song
	if len(entry.lines) == 0 || manual || preview {
		*s = lyricAlignment{}
		return
	}
	now := c.Now()
	track := a.media.track
	// A repeat or backward seek can supply the missing earlier sections.
	retry := s.exhaustedAt > 0 && track.Elapsed(now) < s.exhaustedAt-1
	if s.song != song || s.first != &entry.lines[0] || retry {
		*s = lyricAlignment{song: song, first: &entry.lines[0], since: now, offset: entry.autoOffset}
		if entry.autoOffset == 0 && !track.EstimatedPosition {
			s.estimator = lyrics.NewAlignment(entry.lines)
			if s.estimator == nil {
				log.Print("lyric sync: insufficient timeline")
			}
		} else if entry.autoOffset != 0 {
			log.Printf("lyric sync: cached offset=%.0fms", entry.autoOffset*1000)
		}
	}
	if !track.Playing || track.Rate != 1 || track.EstimatedPosition || a.media.scrubbing {
		s.since = now
		s.lastUpdate = now
		return
	}
	if s.offset != entry.autoOffset {
		// Slew by at most 100 ms per second so a correction never reverses playback.
		step := min(0.02, max(0, now.Sub(s.lastUpdate).Seconds()*0.1))
		s.offset += max(-step, min(step, entry.autoOffset-s.offset))
		if math.Abs(s.offset-entry.autoOffset) < 0.001 {
			s.offset = entry.autoOffset
			log.Printf("lyric sync: applied offset=%.0fms", s.offset*1000)
		} else {
			c.After(32 * time.Millisecond)
		}
	}
	s.lastUpdate = now
	if s.estimator == nil {
		return
	}
	capture := a.media.capture
	if a.player != nil {
		capture = a.player.capture
	} else {
		a.lyrics.needsAudio = true
	}
	// Drain a small batch even when the displayed spectrum is stationary.
	if capture == nil {
		if a.player == nil && a.win != nil && a.win.IsVisible() {
			c.After(250 * time.Millisecond)
		}
		return
	}
	c.After(750 * time.Millisecond)
	pos := track.Elapsed(now)
	for {
		select {
		case frame, ok := <-capture.Onsets():
			if !ok {
				log.Print("lyric sync: capture stopped")
				s.estimator = nil
				return
			}
			sample, detector := frame.Harmonic, "harmonic"
			if s.estimator.UsesWords() && !frame.Syllable.At.IsZero() {
				sample, detector = frame.Syllable, "syllable"
			}
			if sample.At.Before(s.since) || now.Sub(sample.At) > time.Second {
				continue
			}
			// Project the sample onto the raw player timeline, before any offset.
			offset, done := s.estimator.Observe(pos-now.Sub(sample.At).Seconds(), sample.Strength)
			if done || now.Sub(s.lastReport) >= 15*time.Second {
				log.Printf("lyric sync: position=%.1fs %s detector=%s", pos, s.estimator, detector)
				s.lastReport = now
			}
			if !done {
				continue
			}
			if s.estimator.Exhausted() {
				s.exhaustedAt = pos
			}
			s.estimator = nil
			if offset != 0 {
				entry.autoOffset = offset
				a.lyrics.cache[song] = entry
				if a.statePath != "" {
					if err := a.lyrics.diskCache.SaveAlignment(song, entry.lines, offset); err != nil {
						log.Printf("save lyric alignment: %v", err)
					}
				}
				c.After(32 * time.Millisecond)
			}
			return
		default:
			return
		}
	}
}
