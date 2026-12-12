package audiolevel

import (
	"context"
	"sync"
	"time"
)

const SampleInterval = 32 * time.Millisecond

// Onset is a confirmed rise in pitched foreground energy.
type Onset struct {
	At       time.Time
	Strength float64
}

type Capture struct {
	onsets    chan Onset
	cancel    context.CancelFunc
	mu        sync.Mutex
	levels    Bars
	wake      func()
	waiting   bool
	displayed Bars
}

func Start(wake func()) *Capture {
	ctx, cancel := context.WithCancel(context.Background())
	capture := &Capture{cancel: cancel, wake: wake, onsets: make(chan Onset, 64)}
	go func() {
		defer close(capture.onsets)
		var analyzer spectrum
		var vocals vocalDetector
		captureSystemLevel(ctx, func(samples *[fftSize]float32, rate int) {
			center := time.Now().Add(-time.Second * fftSize / (2 * time.Duration(rate)))
			levels := analyzer.measure(samples, rate)
			// Only the capture goroutine sends. Skip separation once the
			// queue fills while no lyric view is consuming onsets.
			if len(capture.onsets) < cap(capture.onsets) {
				if onset := vocals.observe(&analyzer, levels, rate, center); !onset.At.IsZero() {
					capture.onsets <- onset
				}
			} else {
				vocals.last = time.Time{}
			}
			capture.publish(levels)
		})
		capture.publish(Bars{})
	}()
	return capture
}

func (c *Capture) publish(levels Bars) {
	c.mu.Lock()
	c.levels = levels
	wake := c.waiting && c.changed(c.displayed)
	if wake {
		c.waiting = false
	}
	c.mu.Unlock()
	if wake {
		c.wake()
	}
}

func (c *Capture) changed(displayed Bars) bool {
	for i, level := range c.levels {
		if barChanged(displayed[i], level) {
			return true
		}
	}
	return false
}

// Snapshot reads the latest sample without arming a wake when an animation
// already drives the next frame.
func (c *Capture) Snapshot() Bars {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting = false
	return c.levels
}

// Levels arms one wake-up when the bars settle. Sampling continues without
// asking the window to redraw until a visible change arrives.
func (c *Capture) Levels(displayed Bars) (Bars, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting = !c.changed(displayed)
	if c.waiting {
		c.displayed = displayed
	}
	return c.levels, !c.waiting
}

func (c *Capture) Stop() { c.cancel() }

// Onsets is independent of the display wake-up and smoothing state.
func (c *Capture) Onsets() <-chan Onset { return c.onsets }
