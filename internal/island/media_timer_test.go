package island

import (
	"testing"
	"time"

	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

func TestMediaTimerHoverAndNavigation(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)
	for _, lyric := range []bool{false, true} {
		a := &island{}
		a.media.track = nowplaying.Track{Title: "示例媒体标题与胶囊布局预览", Playing: true, Position: 84, Duration: 180}
		width := compactMediaWidth
		if lyric {
			width = compactMediaLyricWidth
			a.settings.CompactMediaStyle = compactMediaLyric
			a.settings.RimGlow = rimGlowLyricWave
		}
		a.startTimer(pomodoroFocus, now.Add(-9*time.Minute-17*time.Second))
		v := ui.NewTesterWith(func(c *ui.Context) { a.header(c, 0) }, width, idleCapsuleHeight, ui.TesterOptions{Now: now})
		ring, ok := v.Find("查看倒计时")
		if !ok || ring.W != 32 || v.HasText("15:43") || a.targetFrame().width != float32(width) {
			t.Fatalf("expected a compact ring at the original width: %+v %v", ring, v.Texts())
		}
		cover, _ := v.Find("专辑封面")
		x, y := ring.X+ring.W/2, ring.Y+ring.H/2
		v.Move(x, y)
		peek, _ := v.Find("查看倒计时")
		if !v.HasText("专注") || !v.HasText("15:43") || peek.X+peek.W != ring.X+ring.W || a.expanded {
			t.Fatalf("timer should open to the left in the capsule: %+v %v", peek, v.Texts())
		}
		if after, _ := v.Find("专辑封面"); after != cover {
			t.Fatalf("hover moved the cover: %+v -> %+v", cover, after)
		}
		if lyric {
			for _, label := range []string{"歌词律动", a.media.track.Title} {
				if box, ok := v.Find(label); !ok || box.X+box.W > peek.X || box.X < cover.X+cover.W {
					t.Fatalf("%s overlaps the timer or cover: %+v", label, box)
				}
			}
		} else if wave, ok := v.Find("播放律动"); !ok || wave.W < 16 || wave.X+wave.W > peek.X || v.HasText("1:24") {
			t.Fatalf("unexpected waveform during hover: %+v %v", wave, v.Texts())
		}
		v.Advance(time.Second)
		if !v.HasText("15:42") {
			t.Fatal(v.Texts())
		}
		v.Move(20, y)
		if v.HasText("15:42") || (!lyric && !v.HasText("1:24")) {
			t.Fatalf("leaving the timer did not restore media: %v", v.Texts())
		}
		a.pauseTimer(v.Now())
		v.Frame()
		v.Move(x, y)
		v.Advance(2 * time.Second)
		if !v.HasText("倒计时已暂停") || !v.HasText("15:42") {
			t.Fatalf("paused timer did not hold its value: %v", v.Texts())
		}
		v.ClickAt(x, y)
		if !a.expanded || a.resolvedStage() != widgetTimer || a.timer.phase != timerPaused {
			t.Fatal("ring click should open the timer without changing its state")
		}
		a.setExpanded(false)
		v.Frame()
		v.ClickAt(20, y)
		if !a.expanded || a.resolvedStage() != widgetMedia {
			t.Fatal("media area should still open playback")
		}
	}
}

func TestMediaTimerDragFocusAndVisibility(t *testing.T) {
	a := &island{}
	a.media.track = nowplaying.Track{Title: "测试媒体", Playing: true}
	v := ui.NewTester(func(c *ui.Context) { a.header(c, 0) }, compactMediaWidth, idleCapsuleHeight)
	if v.HasText("查看倒计时") {
		t.Fatal("idle timer should not reserve a control")
	}
	a.startTimer(90*time.Minute, v.Now())
	v.Frame()
	v.Move(180, 20)
	v.Press(180, 20)
	v.Move(168, 20)
	if a.press == nil || !a.press.moved {
		t.Fatal("timer must share the window drag gesture")
	}
	v.Release(168, 20)
	if a.expanded {
		t.Fatal("dragging the ring opened a panel")
	}
	v.Move(20, 20)
	for range 3 {
		v.Key(0, ui.KeyTab)
		if v.HasText("1:30:00") {
			break
		}
	}
	if !v.Focused("查看倒计时") || !v.HasText("1:30:00") {
		t.Fatalf("keyboard focus should reveal the long clock: %v", v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	if !a.expanded || a.activeStage != widgetTimer {
		t.Fatal("Enter did not open the timer")
	}
	a.setExpanded(false)
	a.settings.StageRailHidden = map[panelWidgetID]bool{widgetTimer: true}
	v.Frame()
	if v.HasText("查看倒计时") {
		t.Fatal("hidden timer should not be reachable from playback")
	}
	a.settings.StageRailHidden = nil
	a.dock.side = dockLeft
	v.SetSize(compactHeight, compactHeight)
	if v.HasText("查看倒计时") || !v.HasText("播放律动") {
		t.Fatal("side dock should keep the compact waveform")
	}
}

func TestCompactTimerWaitsForNextVisibleChange(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)
	a := &island{}
	notices := 0
	a.timer.notifyFn = func(string, string, bool) { notices++ }
	a.startTimer(time.Minute, now.Add(-58*time.Second-750*time.Millisecond))
	builds := 0
	v := ui.NewTesterWith(func(c *ui.Context) {
		builds++
		a.header(c, 0)
	}, compactTimerWidth, idleCapsuleHeight, ui.TesterOptions{Now: now})
	initial := builds
	v.Advance(249 * time.Millisecond)
	if builds != initial || !v.HasText("00:02") {
		t.Fatal("timer refreshed before the visible second changed")
	}
	v.Advance(time.Millisecond)
	if !v.HasText("00:01") {
		t.Fatal("missed a fractional second boundary")
	}
	a.media.track = nowplaying.Track{Title: "播放中", Playing: true}
	v.SetSize(compactMediaWidth, idleCapsuleHeight)
	v.Advance(time.Second + capsuleAlertEnter)
	if notices != 1 || !v.HasText("倒计时结束") || v.HasText("查看倒计时") {
		t.Fatalf("completion should take priority over the timer ring: %v", v.Texts())
	}
}

func TestMediaTimerRingSleepsBetweenUpdates(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)
	a := &island{}
	a.media.track = nowplaying.Track{Title: "测试媒体", Playing: true}
	a.settings.CompactMediaStyle = compactMediaLyric
	a.startTimer(pomodoroFocus, now)
	builds := 0
	v := ui.NewTesterWith(func(c *ui.Context) {
		builds++
		a.header(c, 0)
	}, compactMediaLyricWidth, idleCapsuleHeight, ui.TesterOptions{Now: now})
	initial := builds
	v.Advance(10 * time.Second)
	if builds != initial {
		t.Fatal("ring without a clock should not wake every second")
	}
	v.Advance(3 * time.Second)
	if builds == initial {
		t.Fatal("ring did not advance during static playback")
	}
	a.pauseTimer(v.Now())
	v.Frame()
	initial = builds
	v.Advance(time.Minute)
	if builds != initial {
		t.Fatal("paused ring scheduled a redraw")
	}
	a.cancelTimer()
	v.Frame()
	if v.HasText("查看倒计时") {
		t.Fatal("canceled timer left a ring")
	}
}
