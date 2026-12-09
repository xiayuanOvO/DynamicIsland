package audiolevel

import (
	"context"
	"sync"
	"time"
)

const SampleInterval = 32 * time.Millisecond

type Capture struct {
	cancel    context.CancelFunc
	mu        sync.Mutex
	levels    Bars
	wake      func()
	waiting   bool
	displayed Bars
}

func Start(wake func()) *Capture {
	ctx, cancel := context.WithCancel(context.Background())
	capture := &Capture{cancel: cancel, wake: wake}
	go func() {
		var analyzer spectrum
		captureSystemLevel(ctx, func(samples *[fftSize]float32, rate int) {
			capture.publish(analyzer.measure(samples, rate))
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
