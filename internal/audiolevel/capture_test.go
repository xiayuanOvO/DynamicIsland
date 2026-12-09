package audiolevel

import "testing"

func TestCaptureWakesOnlyForVisibleChanges(t *testing.T) {
	wakes := 0
	c := Capture{wake: func() { wakes++ }}
	if _, changing := c.Levels(Bars{}); changing {
		t.Fatal("silent bars should settle")
	}
	c.publish(Bars{})
	c.publish(Bars{0.01})
	if wakes != 0 {
		t.Fatal("silence or subpixel noise woke the window")
	}
	c.publish(Bars{0.6})
	c.publish(Bars{0.8})
	levels, changing := c.Levels(Bars{})
	if wakes != 1 || !changing || levels[0] != 0.8 {
		t.Fatalf("expected one wake and latest levels, got %d, %v, %v", wakes, changing, levels)
	}
	if _, changing := c.Levels(levels); changing {
		t.Fatal("constant audio should settle")
	}
	c.publish(Bars{0.79})
	c.publish(Bars{})
	if wakes != 2 {
		t.Fatal("a return to silence should wake the window for the decay")
	}
}

func TestCaptureChangeWhileWindowSettles(t *testing.T) {
	for range 100 {
		woke := false
		c := Capture{wake: func() { woke = true }}
		done := make(chan struct{})
		go func() {
			c.publish(Bars{1})
			close(done)
		}()
		_, changing := c.Levels(Bars{})
		<-done
		if changing == woke {
			t.Fatalf("expected either a visible change or a wake, got changing=%t woke=%t", changing, woke)
		}
	}
}

func TestSnapshotDisarmsSettledWake(t *testing.T) {
	c := Capture{wake: func() { t.Fatal("an animated rim already schedules the next frame") }}
	c.Levels(Bars{})
	c.Snapshot()
	c.publish(Bars{0.8})
	if got := c.Snapshot(); got[0] != 0.8 {
		t.Fatalf("snapshot missed the latest sample: %v", got)
	}
}
