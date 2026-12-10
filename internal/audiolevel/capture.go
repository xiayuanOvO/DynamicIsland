package audiolevel

import (
	"context"
	"sync"
	"time"
)

const SampleInterval = 32 * time.Millisecond

// Onset is a change in vocal-band energy at the center of an FFT window.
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
		var previous Bars
		captureSystemLevel(ctx, func(samples *[fftSize]float32, rate int) {
			center := time.Now().Add(-time.Second * fftSize / (2 * time.Duration(rate)))
			levels := analyzer.measure(samples, rate)
			select {
			case capture.onsets <- Onset{center, onsetStrength(previous, levels)}:
			default:
			}
			previous = levels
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

// Positive spectral flux in roughly 300–4000 Hz. Discount bass hits and
// broadband transients, which often follow the beat rather than the singer.
func onsetStrength(previous, current Bars) float64 {
	var bass, mid, high float64
	for i, level := range current {
		rise := max(0, float64(level-previous[i]))
		switch {
		case i < 16:
			bass += rise
		case i < 40:
			mid += rise
		default:
			high += rise
		}
	}
	return max(0, mid/24-0.5*(bass/16+high/12))
}
