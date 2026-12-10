package island

import (
	"testing"
	"testing/synctest"
	"time"

	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestStaticCapsuleAlertWaitsForExit(t *testing.T) {
	for _, kind := range []capsuleAlertKind{capsuleAlertVolume, capsuleAlertTodo, capsuleAlertTimer, capsuleAlertLowBattery} {
		a := island{}
		builds := 0
		view := ui.NewTester(func(c *ui.Context) {
			if builds == 0 {
				a.alert = capsuleAlert{kind: kind, startedAt: c.Now().Add(-3 * time.Second), until: c.Now().Add(time.Second)}
			}
			builds++
			a.header(c, 0)
		}, compactMediaWidth, idleCapsuleHeight)
		_, exit := a.capsuleAlertTimings()
		initial := builds
		view.Advance(time.Second - exit - time.Millisecond)
		if builds != initial || view.FramePending() {
			t.Fatalf("alert %d kept redrawing during its hold", kind)
		}
		view.Advance(2 * time.Millisecond)
		if !view.FramePending() {
			t.Fatalf("alert %d missed its exit animation", kind)
		}
		view.Advance(exit + 50*time.Millisecond)
		if view.FramePending() {
			t.Fatalf("alert %d did not settle after exit", kind)
		}
	}
}

func TestWordAnimationSleepsBetweenWords(t *testing.T) {
	o := lyricOverlay{playRate: 2, words: []lyrics.Word{
		{Text: "一", Start: 0, End: 0.1}, {Text: "二", Start: 2, End: 2.5},
	}}
	builds := 0
	view := ui.NewTester(func(c *ui.Context) {
		if builds == 0 {
			o.sampledAt = c.Now()
		}
		builds++
		o.scheduleWordAnimation(c, o.positionAt(c.Now()))
	}, 1, 1)
	view.Advance(100 * time.Millisecond)
	if !view.FramePending() {
		t.Fatal("short word stopped before its lift finished")
	}
	view.Advance(100 * time.Millisecond)
	settled := builds
	view.Advance(790 * time.Millisecond)
	if builds != settled || view.FramePending() {
		t.Fatal("word gap should not render frames")
	}
	view.Advance(20 * time.Millisecond)
	if !view.FramePending() {
		t.Fatal("next word did not wake at double speed")
	}
	view.Advance(300 * time.Millisecond)
	if view.FramePending() {
		t.Fatal("finished line is still animating")
	}
}

func TestCompactClockWaitsForDisplayedSecond(t *testing.T) {
	a := island{}
	builds := 0
	view := ui.NewTester(func(c *ui.Context) {
		if builds == 0 {
			a.media.track = nowplaying.Track{Title: "测试", Playing: true, Sampled: c.Now(), Position: 1.5, Rate: 0.5, Duration: 2}
		}
		builds++
		a.header(c, 0)
	}, compactMediaWidth, idleCapsuleHeight)
	initial := builds
	view.Advance(999 * time.Millisecond)
	if builds != initial || !view.HasText("0:01") {
		t.Fatal("playback clock redrew before the displayed second changed")
	}
	view.Advance(time.Millisecond)
	if !view.HasText("0:02") {
		t.Fatal("playback clock missed the next second")
	}
	final := builds
	view.Advance(3 * time.Second)
	if builds != final {
		t.Fatal("playback clock continued drawing after the track ended")
	}
}

func TestSettledIdleCursorWaitsBetweenChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := island{}
		a.watchIdleCursor(mygo.Point{})
		time.Sleep(99 * time.Millisecond)
		if !a.face.cursorWatch.timer.Stop() {
			t.Fatal("settled gaze polled the cursor before 100 ms")
		}
	})
}

func TestIdleGazeSettlesAndRestarts(t *testing.T) {
	face := idleFaceState{}
	now := time.Now()
	for i := range 40 {
		face.lookAt(now.Add(time.Duration(i)*time.Second/30), ui.Point{X: 100})
	}
	if face.lookAt(now.Add(2*time.Second), ui.Point{X: 100}) || face.gaze.X != 1 {
		t.Fatal("stationary pointer kept moving the eyes")
	}
	if !face.lookAt(now.Add(2*time.Second+time.Second/30), ui.Point{X: -100}) {
		t.Fatal("pointer movement did not restart gaze tracking")
	}
}

func TestStaticIdleCapsuleWaitsForMinute(t *testing.T) {
	a := island{}
	a.settings.IdleItems = defaultIdleItems
	for i, item := range a.settings.IdleItems {
		a.settings.IdleItems[i].Hidden = item.ID != idleItemClock
	}
	a.shownFrame = a.targetFrame()
	builds := 0
	view := ui.NewTester(func(c *ui.Context) {
		builds++
		a.header(c, 0)
	}, int(a.shownFrame.width), idleCapsuleHeight)
	initial := builds
	next := view.Now().Truncate(time.Minute).Add(time.Minute)
	view.Advance(next.Sub(view.Now()) - time.Nanosecond)
	if builds != initial || view.FramePending() {
		t.Fatal("idle capsule kept repainting before the minute changed")
	}
	view.Advance(time.Nanosecond)
	if !view.HasText(next.Format("15:04")) {
		t.Fatal("idle clock did not wake at the next minute")
	}
}

func TestInactiveProgressAndSettledPeaksStopDrawing(t *testing.T) {
	m := islandMedia{track: nowplaying.Track{Playing: true, Position: 12, Duration: 12, Rate: 1}}
	m.wavePeaks[0] = 0.1
	builds := 0
	view := ui.NewTester(func(c *ui.Context) {
		builds++
		m.playbackProgress(c, true)
		m.updateWavePeaks(c, time.Second/24)
	}, 1, 1)
	view.Advance(time.Second)
	if m.wavePeaks != m.wave {
		t.Fatal("peaks did not finish falling")
	}
	settled := builds
	view.Advance(time.Second)
	if builds != settled {
		t.Fatal("settled peaks and a finished track should not request frames")
	}
}
