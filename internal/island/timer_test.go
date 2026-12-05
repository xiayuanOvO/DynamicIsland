package island

import (
	"testing"
	"time"

	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

func TestTimerLifecycleAndCompletionAlert(t *testing.T) {
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	var notifiedTitle, notifiedBody string
	a := island{
		timer: timerComponent{
			notifyFn: func(title, body string) {
				notifiedTitle, notifiedBody = title, body
			},
		},
	}

	a.startTimer(25*time.Minute, now)
	if a.timer.phase != timerRunning || !a.timer.active() {
		t.Fatalf("expected timerRunning, got %v", a.timer.phase)
	}
	if a.mode() != islandModeTimer {
		t.Fatalf("expected islandModeTimer while running, got %v", a.mode())
	}
	if got := a.timer.timeLeft(now.Add(10 * time.Minute)); got != 15*time.Minute {
		t.Fatalf("timeLeft = %v, want 15m", got)
	}

	// Pause preserves remaining duration and keeps islandModeTimer.
	a.pauseTimer(now.Add(10 * time.Minute))
	if a.timer.phase != timerPaused || a.timer.timeLeft(now.Add(20*time.Minute)) != 15*time.Minute {
		t.Fatalf("paused timer state invalid: phase=%v left=%v", a.timer.phase, a.timer.timeLeft(now.Add(20*time.Minute)))
	}
	if a.mode() != islandModeTimer {
		t.Fatalf("expected islandModeTimer while paused, got %v", a.mode())
	}

	// +1 minute while paused extends both total and remaining.
	a.addTimerDuration(time.Minute, now.Add(20*time.Minute))
	if a.timer.total != 26*time.Minute || a.timer.remaining != 16*time.Minute {
		t.Fatalf("after +1m paused: total=%v remaining=%v", a.timer.total, a.timer.remaining)
	}

	// Resume and advance past end triggers completion, capsule alert, and notification.
	resumeAt := now.Add(20 * time.Minute)
	a.resumeTimer(resumeAt)
	if a.checkTimer(resumeAt.Add(15 * time.Minute)) {
		t.Fatal("timer should not finish before endAt")
	}
	finishAt := resumeAt.Add(16 * time.Minute)
	if !a.checkTimer(finishAt) {
		t.Fatal("expected timer to finish at endAt")
	}
	if a.timer.phase != timerDone {
		t.Fatalf("expected timerDone, got %v", a.timer.phase)
	}
	if a.alert.kind != capsuleAlertTimer || a.alert.timerLabel != "26 分钟" {
		t.Fatalf("expected timer capsule alert, got kind=%v label=%q", a.alert.kind, a.alert.timerLabel)
	}
	if notifiedTitle != "倒计时结束" || notifiedBody != "26 分钟倒计时已完成" {
		t.Fatalf("unexpected notification: %q / %q", notifiedTitle, notifiedBody)
	}

	// Cancel returns to idle.
	a.cancelTimer()
	if a.timer.phase != timerIdle || a.timer.active() {
		t.Fatalf("expected timerIdle after cancel, got %v", a.timer.phase)
	}
}

func TestTimerModePriorityAndCapsuleClick(t *testing.T) {
	now := time.Now()
	a := island{
		todos: todoComponent{items: []todoItem{{ID: "1", Title: "写周报"}}},
	}
	a.startTimer(5*time.Minute, now)

	// Timer takes precedence over todo when not playing media.
	if a.mode() != islandModeTimer {
		t.Fatalf("expected islandModeTimer over todo, got %v", a.mode())
	}
	a.openFromCapsuleClick(0)
	if !a.expanded || a.activeStage != widgetTimer {
		t.Fatalf("clicking timer capsule should expand timer stage, got expanded=%v stage=%q", a.expanded, a.activeStage)
	}

	// Active media playback still takes precedence over timer in collapsed capsule.
	a.media.track = nowplaying.Track{Title: "晴天", Playing: true}
	if a.mode() != islandModePlayback {
		t.Fatalf("expected islandModePlayback over timer, got %v", a.mode())
	}
}

func TestTimerStageAndCompactViewInteractions(t *testing.T) {
	a := island{
		expanded:    true,
		activeStage: widgetTimer,
		timer: timerComponent{
			notifyFn: func(string, string) {},
		},
	}
	a.shownFrame = a.targetFrame()

	view := ui.NewTester(func(c *ui.Context) {
		a.stageBody(c, a.shownFrame)
	}, panelWidth, a.stageOverviewHeight()+panelBodyBottomPadding)
	if !view.HasText("25 分") || !view.HasText("10 分钟") {
		t.Fatalf("timer idle panel missing preset/custom controls: %v", view.Texts())
	}

	// Click 25m preset to start immediately.
	if err := view.Click("开始 25 分钟倒计时"); err != nil {
		t.Fatal(err)
	}
	if a.timer.phase != timerRunning || a.timer.total != 25*time.Minute {
		t.Fatalf("expected 25m running timer, got phase=%v total=%v", a.timer.phase, a.timer.total)
	}
	if !view.HasText("暂停") || !view.HasText("+1 分") {
		t.Fatalf("running timer missing expected controls: %v", view.Texts())
	}

	// Pause and verify resume button appears.
	if err := view.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if a.timer.phase != timerPaused || !view.HasText("继续") || !view.HasText("已暂停") {
		t.Fatalf("paused timer state/UI mismatch: phase=%v texts=%v", a.timer.phase, view.Texts())
	}

	// Collapsed capsule displays compact timer readout.
	a.expanded = false
	a.shownFrame = a.targetFrame()
	compact := ui.NewTester(func(c *ui.Context) {
		a.header(c, 0)
	}, compactTimerWidth, idleCapsuleHeight)
	if !compact.HasText("25:00") {
		t.Fatalf("compact timer capsule missing readout: %v", compact.Texts())
	}
}

func TestFormatTimerClock(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "00:00"},
		{900 * time.Millisecond, "00:01"},
		{65 * time.Second, "01:05"},
		{25 * time.Minute, "25:00"},
		{time.Hour + 2*time.Minute + 3*time.Second, "1:02:03"},
	}
	for _, tc := range cases {
		if got := formatTimerClock(tc.d); got != tc.want {
			t.Errorf("formatTimerClock(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}
