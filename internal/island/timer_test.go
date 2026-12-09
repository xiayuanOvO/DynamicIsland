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
			notifyFn: func(title, body string, chime bool) {
				if chime {
					t.Error("ordinary countdown requested a Pomodoro chime")
				}
				notifiedTitle, notifiedBody = title, body
			},
		},
	}

	a.startTimer(24*time.Minute, now)
	if a.timer.phase != timerRunning || !a.timer.active() {
		t.Fatalf("expected timerRunning, got %v", a.timer.phase)
	}
	if a.mode() != islandModeTimer {
		t.Fatalf("expected islandModeTimer while running, got %v", a.mode())
	}
	if got := a.timer.timeLeft(now.Add(10 * time.Minute)); got != 14*time.Minute {
		t.Fatalf("timeLeft = %v, want 14m", got)
	}

	// Pause preserves remaining duration and keeps islandModeTimer.
	a.pauseTimer(now.Add(10 * time.Minute))
	if a.timer.phase != timerPaused || a.timer.timeLeft(now.Add(20*time.Minute)) != 14*time.Minute {
		t.Fatalf("paused timer state invalid: phase=%v left=%v", a.timer.phase, a.timer.timeLeft(now.Add(20*time.Minute)))
	}
	if a.mode() != islandModeTimer {
		t.Fatalf("expected islandModeTimer while paused, got %v", a.mode())
	}

	// +1 minute while paused extends both total and remaining.
	a.addTimerDuration(time.Minute, now.Add(20*time.Minute))
	if a.timer.total != 25*time.Minute || a.timer.remaining != 15*time.Minute {
		t.Fatalf("after +1m paused: total=%v remaining=%v", a.timer.total, a.timer.remaining)
	}

	// Resume and advance past end triggers completion, capsule alert, and notification.
	resumeAt := now.Add(20 * time.Minute)
	a.resumeTimer(resumeAt)
	if a.checkTimer(resumeAt.Add(14 * time.Minute)) {
		t.Fatal("timer should not finish before endAt")
	}
	finishAt := resumeAt.Add(15 * time.Minute)
	if !a.checkTimer(finishAt) {
		t.Fatal("expected timer to finish at endAt")
	}
	if a.timer.phase != timerDone {
		t.Fatalf("expected timerDone, got %v", a.timer.phase)
	}
	if a.alert.kind != capsuleAlertTimer || a.alert.timerLabel != "25 分钟" {
		t.Fatalf("expected timer capsule alert, got kind=%v label=%q", a.alert.kind, a.alert.timerLabel)
	}
	if notifiedTitle != "倒计时结束" || notifiedBody != "25 分钟倒计时已完成" {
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
			notifyFn: func(string, string, bool) {},
		},
	}
	a.shownFrame = a.targetFrame()

	view := ui.NewTester(func(c *ui.Context) {
		a.stageBody(c, a.shownFrame)
	}, panelWidth, a.stageOverviewHeight()+panelBodyBottomPadding)
	if !view.HasText("25:00") || !view.HasText("25 分") {
		t.Fatalf("timer idle panel missing dial readout or preset controls: %v", view.Texts())
	}

	// Click 25m preset to start immediately.
	if err := view.Click("开始 25 分钟倒计时"); err != nil {
		t.Fatal(err)
	}
	if a.timer.phase != timerRunning || a.timer.total != 25*time.Minute {
		t.Fatalf("expected 25m running timer, got phase=%v total=%v", a.timer.phase, a.timer.total)
	}
	if !view.HasText("+1 分") {
		t.Fatalf("running timer missing expected controls: %v", view.Texts())
	}

	// Pause via primary circular button and verify paused status appears.
	if err := view.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if a.timer.phase != timerPaused || !view.HasText("专注已暂停") {
		t.Fatalf("paused timer state/UI mismatch: phase=%v texts=%v", a.timer.phase, view.Texts())
	}

	// Collapsed capsule displays compact timer readout.
	a.expanded = false
	a.shownFrame = a.targetFrame()
	compact := ui.NewTester(func(c *ui.Context) {
		a.header(c, 0)
	}, compactTimerWidth, idleCapsuleHeight)
	if !compact.HasText("专注") || !compact.HasText("25:00") {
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

func TestPomodoroStageTransitionsAndReplay(t *testing.T) {
	var notices []string
	a := island{timer: timerComponent{notifyFn: func(title, body string, chime bool) {
		if !chime {
			t.Errorf("missing chime for %q", title)
		}
		notices = append(notices, title)
	}}}
	view := ui.NewTester(a.stageTimerPanel, 320, 150)
	if err := view.Click("开始倒计时"); err != nil {
		t.Fatal(err)
	}
	a.addTimerDuration(time.Minute, view.Now())
	view.Advance(25 * time.Minute)
	if len(notices) != 0 || !view.HasText("01:00") {
		t.Fatalf("focus ended early: %v, %v", notices, view.Texts())
	}
	view.Advance(time.Minute)
	if !view.HasText("休息 5 分钟") || !view.HasText("05:00") || a.timer.progress(view.Now()) != 1 {
		t.Fatalf("expected a full break: %v", view.Texts())
	}
	if a.checkTimer(view.Now()) || len(notices) != 1 || notices[0] != "专注结束" || a.alert.timerLabel != "休息 5 分钟" {
		t.Fatalf("unexpected focus alerts: %v, %+v", notices, a.alert)
	}
	view.Advance(time.Minute)
	a.pauseTimer(view.Now())
	a.addTimerDuration(time.Minute, view.Now())
	view.Advance(10 * time.Minute)
	if !view.HasText("休息已暂停") || !view.HasText("05:00") {
		t.Fatalf("paused break: %v", view.Texts())
	}
	if err := view.Click("继续"); err != nil {
		t.Fatal(err)
	}
	view.Advance(5 * time.Minute)
	view.Advance(time.Hour)
	if a.timer.phase != timerDone || !view.HasText("番茄钟已完成") || len(notices) != 2 || notices[1] != "休息结束" || a.alert.timerTitle != "休息结束" {
		t.Fatalf("unexpected completion: %v, %v", notices, view.Texts())
	}
	if err := view.Click("再来一次"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("专注 25 分钟") || !view.HasText("25:00") {
		t.Fatalf("replay should start a fresh focus: %v", view.Texts())
	}
	view.Advance(25 * time.Minute)
	if err := view.Click("取消倒计时"); err != nil {
		t.Fatal(err)
	}
	view.Advance(5 * time.Minute)
	if a.timer.phase != timerIdle || a.timer.stage != timerCountdown || len(notices) != 3 {
		t.Fatalf("cancelled break: phase=%v stage=%q notices=%v", a.timer.phase, a.timer.stage, notices)
	}
}
