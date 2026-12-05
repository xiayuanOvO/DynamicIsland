package island

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	compactTimerWidth  = 148
	defaultCustomMins  = 10
	minCustomTimerMins = 1
	maxCustomTimerMins = 180
)

type timerPhase uint8

const (
	timerIdle timerPhase = iota
	timerRunning
	timerPaused
	timerDone
)

type timerComponent struct {
	phase      timerPhase
	total      time.Duration
	remaining  time.Duration
	endAt      time.Time
	customMins int
	watch      *time.Timer
	seq        uint64
	notifyFn   func(title, body string)
}

func (t *timerComponent) active() bool {
	return t.phase == timerRunning || t.phase == timerPaused
}

func (t *timerComponent) customMinutes() int {
	if t.customMins < minCustomTimerMins {
		return defaultCustomMins
	}
	if t.customMins > maxCustomTimerMins {
		return maxCustomTimerMins
	}
	return t.customMins
}

func (t *timerComponent) timeLeft(now time.Time) time.Duration {
	switch t.phase {
	case timerRunning:
		if rem := t.endAt.Sub(now); rem > 0 {
			return rem
		}
		return 0
	case timerPaused:
		if t.remaining > 0 {
			return t.remaining
		}
		return 0
	case timerIdle, timerDone:
		return 0
	default:
		return 0
	}
}

func (t *timerComponent) progress(now time.Time) float32 {
	if t.total <= 0 {
		return 0
	}
	rem := t.timeLeft(now)
	if rem <= 0 {
		return 0
	}
	if rem >= t.total {
		return 1
	}
	return float32(rem) / float32(t.total)
}

func (t *timerComponent) stopWatch() {
	if t.watch != nil {
		t.watch.Stop()
		t.watch = nil
	}
}

func (a *island) scheduleTimerWatch(d time.Duration, seq uint64) {
	a.timer.stopWatch()
	if a.win == nil || d <= 0 {
		return
	}
	win := a.win
	a.timer.watch = time.AfterFunc(d, func() {
		win.Update(func() {
			if a.timer.seq != seq {
				return
			}
			a.checkTimer(time.Now())
		})
	})
}

func (a *island) startTimer(d time.Duration, now time.Time) {
	if d <= 0 {
		return
	}
	t := &a.timer
	t.seq++
	t.phase = timerRunning
	t.total = d
	t.remaining = d
	t.endAt = now.Add(d)
	a.scheduleTimerWatch(d, t.seq)
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) pauseTimer(now time.Time) {
	t := &a.timer
	if t.phase != timerRunning {
		return
	}
	rem := t.timeLeft(now)
	if rem <= 0 {
		a.finishTimer(now)
		return
	}
	t.seq++
	t.stopWatch()
	t.phase = timerPaused
	t.remaining = rem
	t.endAt = time.Time{}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) resumeTimer(now time.Time) {
	t := &a.timer
	if t.phase != timerPaused {
		return
	}
	if t.remaining <= 0 {
		a.finishTimer(now)
		return
	}
	t.seq++
	t.phase = timerRunning
	t.endAt = now.Add(t.remaining)
	a.scheduleTimerWatch(t.remaining, t.seq)
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) addTimerDuration(delta time.Duration, now time.Time) {
	t := &a.timer
	if delta <= 0 {
		return
	}
	switch t.phase {
	case timerRunning:
		rem := t.timeLeft(now) + delta
		t.seq++
		t.total += delta
		t.remaining = rem
		t.endAt = now.Add(rem)
		a.scheduleTimerWatch(rem, t.seq)
	case timerPaused:
		t.total += delta
		t.remaining += delta
	case timerIdle, timerDone:
		return
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) cancelTimer() {
	t := &a.timer
	t.seq++
	t.stopWatch()
	t.phase = timerIdle
	t.total = 0
	t.remaining = 0
	t.endAt = time.Time{}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) checkTimer(now time.Time) bool {
	t := &a.timer
	if t.phase != timerRunning {
		return false
	}
	if now.Before(t.endAt) {
		return false
	}
	a.finishTimer(now)
	return true
}

func (a *island) finishTimer(now time.Time) {
	t := &a.timer
	t.seq++
	t.stopWatch()
	t.phase = timerDone
	t.remaining = 0
	t.endAt = time.Time{}
	label := formatTimerDurationLabel(t.total)
	a.showTimerCapsuleAlert(label, now)
	title := "倒计时结束"
	body := label + "倒计时已完成"
	if t.notifyFn != nil {
		t.notifyFn(title, body)
	} else {
		notice := mygo.NewNotification(mygo.NotificationOptions{
			ID:    fmt.Sprintf("timer-done-%d", now.UnixNano()),
			Title: title,
			Body:  body,
		})
		go func() { _ = notice.Show() }()
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) openTimer() {
	a.activeStage = widgetTimer
	a.todos.open = false
	a.clipboard.open = false
	a.idle.weatherOpen = false
	a.setExpanded(true)
	a.extendHoverGrace()
}

func formatTimerClock(d time.Duration) string {
	if d <= 0 {
		return "00:00"
	}
	secs := int(math.Ceil(d.Seconds()))
	hours := secs / 3600
	mins := (secs % 3600) / 60
	remSecs := secs % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, mins, remSecs)
	}
	return fmt.Sprintf("%02d:%02d", mins, remSecs)
}

func formatTimerDurationLabel(d time.Duration) string {
	mins := int(math.Round(d.Minutes()))
	if mins < 1 {
		secs := max(1, int(math.Round(d.Seconds())))
		return fmt.Sprintf("%d 秒", secs)
	}
	return fmt.Sprintf("%d 分钟", mins)
}

func drawTimerRing(p *ui.Painter, r ui.Rect, radius, stroke, fraction float32, activeColor, trackColor ui.Color) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	var ring ui.Path
	ring.Circle(cx, cy, radius)
	p.StrokePath(&ring, stroke, trackColor)
	f := min(1, max(0, fraction))
	if f <= 0.001 {
		return
	}
	if f >= 0.999 {
		p.StrokePath(&ring, stroke+2, activeColor.Alpha(0.18))
		p.StrokePath(&ring, stroke, activeColor)
		return
	}
	var arc ui.Path
	arc.MoveTo(cx, cy-radius)
	steps := max(4, int(math.Ceil(float64(f)*48)))
	for i := 1; i <= steps; i++ {
		angle := 2 * math.Pi * float64(f) * float64(i) / float64(steps)
		arc.LineTo(cx+radius*float32(math.Sin(angle)), cy-radius*float32(math.Cos(angle)))
	}
	p.StrokePath(&arc, stroke+2, activeColor.Alpha(0.18))
	p.StrokePath(&arc, stroke, activeColor)
}

func (a *island) stageTimerPanel(c *ui.Context) {
	now := c.Now()
	a.checkTimer(now)
	t := &a.timer
	colors := colorsFor(c.Theme().Dark)
	accent := c.Theme().Accent
	text := c.Theme().Text
	muted := c.Theme().TextMuted

	panel := ui.Column(c.Key("timer")).Fill().Padding(6, 4, 4).Justify(ui.SpaceBetween).Label("倒计时")
	panel.Children(func() {
		switch t.phase {
		case timerIdle:
			ui.Column(c.Key("timer-idle")).Fill().Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c.Key("timer-presets")).FillWidth().Gap(8).Children(func() {
					for _, mins := range []int{5, 15, 25, 45} {
						label := fmt.Sprintf("%d 分", mins)
						btn := ui.ButtonBase(c.Key(fmt.Sprintf("timer-preset-%d", mins))).
							Grow(1).Height(44).Radius(10).Center().Cursor(ui.CursorPointer).
							Background(colors.pillBg).Border(1, colors.pillBorder).Label(fmt.Sprintf("开始 %d 分钟倒计时", mins))
						if btn.Hovered() {
							btn.Background(colors.pillHover).Border(1, accent.Alpha(0.45))
						}
						btn.Children(func() {
							ui.Text(c, label).FontSize(13).FontWeight(650).FontFeatures("tnum").TextColor(text)
						})
						if btn.Clicked() {
							a.startTimer(time.Duration(mins)*time.Minute, now)
							a.extendHoverGrace()
						}
					}
				})

				custom := t.customMinutes()
				ui.Row(c.Key("timer-custom")).FillWidth().Height(40).Gap(8).AlignItems(ui.Center).Children(func() {
					dec := ui.ButtonBase(c.Key("timer-dec")).Size(32, 32).Radius(8).Center().Cursor(ui.CursorPointer).
						Background(colors.pillBg).Border(1, colors.pillBorder).Disabled(custom <= minCustomTimerMins).Label("减少分钟")
					if dec.Hovered() && custom > minCustomTimerMins {
						dec.Background(colors.pillHover)
					}
					dec.Children(func() {
						ui.Icon(c, minusIcon).Size(13, 13).TextColor(text)
					})
					if dec.Clicked() {
						step := 1
						if custom > 30 {
							step = 5
						}
						t.customMins = max(minCustomTimerMins, custom-step)
						a.extendHoverGrace()
					}

					ui.Box(c.Key("timer-custom-val")).Grow(1).Height(32).Radius(8).Center().
						Background(colors.pillBg).Children(func() {
						ui.Text(c, fmt.Sprintf("%d 分钟", custom)).FontSize(13).FontWeight(600).
							FontFeatures("tnum").TextColor(text)
					})

					inc := ui.ButtonBase(c.Key("timer-inc")).Size(32, 32).Radius(8).Center().Cursor(ui.CursorPointer).
						Background(colors.pillBg).Border(1, colors.pillBorder).Disabled(custom >= maxCustomTimerMins).Label("增加分钟")
					if inc.Hovered() && custom < maxCustomTimerMins {
						inc.Background(colors.pillHover)
					}
					inc.Children(func() {
						ui.Icon(c, plusIcon).Size(13, 13).TextColor(text)
					})
					if inc.Clicked() {
						step := 1
						if custom >= 30 {
							step = 5
						}
						t.customMins = min(maxCustomTimerMins, custom+step)
						a.extendHoverGrace()
					}

					startBtn := ui.ButtonBase(c.Key("timer-start")).Height(32).Padding(0, 14).Radius(8).Center().
						Cursor(ui.CursorPointer).Background(accent).Label("开始倒计时")
					if startBtn.Hovered() {
						startBtn.Background(accent.Alpha(0.88))
					}
					startBtn.Children(func() {
						ui.Text(c, "开始").FontSize(12.5).FontWeight(650).TextColor(white)
					})
					if startBtn.Clicked() {
						a.startTimer(time.Duration(custom)*time.Minute, now)
						a.extendHoverGrace()
					}
				})
			})

		case timerRunning, timerPaused:
			if t.phase == timerRunning {
				c.After(200 * time.Millisecond)
			}
			rem := t.timeLeft(now)
			frac := t.progress(now)
			paused := t.phase == timerPaused
			barColor := accent
			if paused {
				barColor = muted
			}

			ui.Column(c.Key("timer-active")).Fill().Justify(ui.SpaceBetween).Children(func() {
				ui.Column(c.Key("timer-readout")).FillWidth().Gap(8).Children(func() {
					ui.Row(c.Key("timer-time-row")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
						ui.Text(c, formatTimerClock(rem)).FontSize(34).FontWeight(700).
							FontFeatures("tnum").SingleLine().TextColor(text)
						status := formatTimerDurationLabel(t.total)
						if paused {
							status = "已暂停"
						}
						ui.Text(c, status).FontSize(12).FontWeight(550).SingleLine().TextColor(muted)
					})
					ui.Box(c.Key("timer-bar-track")).FillWidth().Height(5).Draw(func(p *ui.Painter, r ui.Rect) {
						radius := r.H / 2
						p.Fill(r, text.Alpha(0.10), radius)
						if w := r.W * min(1, max(0, frac)); w > 0.5 {
							p.Fill(ui.Rect{X: r.X, Y: r.Y, W: max(w, r.H), H: r.H}, barColor, radius)
						}
					})
				})

				ui.Row(c.Key("timer-controls")).FillWidth().Height(34).Gap(8).AlignItems(ui.Center).Children(func() {
					if paused {
						resumeBtn := ui.ButtonBase(c.Key("timer-resume")).Grow(1).Height(34).Radius(9).Center().
							Cursor(ui.CursorPointer).Background(accent).Label("继续")
						if resumeBtn.Hovered() {
							resumeBtn.Background(accent.Alpha(0.88))
						}
						resumeBtn.Children(func() {
							ui.Text(c, "继续").FontSize(12.5).FontWeight(650).TextColor(white)
						})
						if resumeBtn.Clicked() {
							a.resumeTimer(now)
							a.extendHoverGrace()
						}
					} else {
						pauseBtn := ui.ButtonBase(c.Key("timer-pause")).Grow(1).Height(34).Radius(9).Center().
							Cursor(ui.CursorPointer).Background(colors.pillBg).Border(1, colors.pillBorder).Label("暂停")
						if pauseBtn.Hovered() {
							pauseBtn.Background(colors.pillHover)
						}
						pauseBtn.Children(func() {
							ui.Text(c, "暂停").FontSize(12.5).FontWeight(650).TextColor(text)
						})
						if pauseBtn.Clicked() {
							a.pauseTimer(now)
							a.extendHoverGrace()
						}
					}

					addBtn := ui.ButtonBase(c.Key("timer-add-1m")).Height(34).Padding(0, 12).Radius(9).Center().
						Cursor(ui.CursorPointer).Background(colors.pillBg).Border(1, colors.pillBorder).Label("增加 1 分钟")
					if addBtn.Hovered() {
						addBtn.Background(colors.pillHover)
					}
					addBtn.Children(func() {
						ui.Text(c, "+1 分").FontSize(12).FontWeight(600).TextColor(text)
					})
					if addBtn.Clicked() {
						a.addTimerDuration(time.Minute, now)
						a.extendHoverGrace()
					}

					cancelBtn := ui.ButtonBase(c.Key("timer-cancel")).Height(34).Padding(0, 12).Radius(9).Center().
						Cursor(ui.CursorPointer).Background(colors.pillBg).Border(1, colors.pillBorder).Label("取消倒计时")
					if cancelBtn.Hovered() {
						cancelBtn.Background(colors.pillHover)
					}
					cancelBtn.Children(func() {
						ui.Text(c, "取消").FontSize(12).FontWeight(600).TextColor(muted)
					})
					if cancelBtn.Clicked() {
						a.cancelTimer()
						a.extendHoverGrace()
					}
				})
			})

		case timerDone:
			ui.Column(c.Key("timer-done")).Fill().Justify(ui.SpaceBetween).Children(func() {
				ui.Column(c.Key("timer-done-info")).FillWidth().Gap(4).Children(func() {
					ui.Text(c, "00:00").FontSize(34).FontWeight(700).FontFeatures("tnum").
						SingleLine().TextColor(accent)
					ui.Text(c, formatTimerDurationLabel(t.total)+"已完成").FontSize(12.5).
						FontWeight(550).SingleLine().TextColor(muted)
				})
				ui.Row(c.Key("timer-done-actions")).FillWidth().Height(34).Gap(8).Children(func() {
					againBtn := ui.ButtonBase(c.Key("timer-again")).Grow(1).Height(34).Radius(9).Center().
						Cursor(ui.CursorPointer).Background(accent).Label("再来一次")
					if againBtn.Hovered() {
						againBtn.Background(accent.Alpha(0.88))
					}
					againBtn.Children(func() {
						ui.Text(c, "再来一次").FontSize(12.5).FontWeight(650).TextColor(white)
					})
					if againBtn.Clicked() {
						d := t.total
						if d <= 0 {
							d = time.Duration(t.customMinutes()) * time.Minute
						}
						a.startTimer(d, now)
						a.extendHoverGrace()
					}

					closeBtn := ui.ButtonBase(c.Key("timer-close")).Height(34).Padding(0, 14).Radius(9).Center().
						Cursor(ui.CursorPointer).Background(colors.pillBg).Border(1, colors.pillBorder).Label("返回")
					if closeBtn.Hovered() {
						closeBtn.Background(colors.pillHover)
					}
					closeBtn.Children(func() {
						ui.Text(c, "返回").FontSize(12).FontWeight(600).TextColor(muted)
					})
					if closeBtn.Clicked() {
						a.cancelTimer()
						a.extendHoverGrace()
					}
				})
			})
		}
	})
}

func (a *island) compactTimerView(c *ui.Context, docked bool, alpha, offset, shiftY float32) {
	now := c.Now()
	a.checkTimer(now)
	t := &a.timer
	if t.phase == timerRunning {
		c.After(200 * time.Millisecond)
	}
	frac := t.progress(now)
	rem := t.timeLeft(now)
	text := c.Theme().Text
	ringColor := c.Theme().Accent
	if t.phase == timerPaused {
		ringColor = c.Theme().TextMuted
	}
	trackColor := text.Alpha(0.18)

	height := float32(idleCapsuleHeight)
	if docked {
		height = compactHeight
	}
	ui.Box(c.Key("compact-timer")).Absolute().Left(0).Right(0).Top(0).Height(height).
		Opacity(alpha).Translate(offset, shiftY).IgnoreInput(true).Center().Children(func() {
		if docked {
			ui.Box(c.Key("compact-timer-dock-ring")).Size(22, 22).Draw(func(p *ui.Painter, r ui.Rect) {
				drawTimerRing(p, r, 8.5, 2.6, frac, ringColor, trackColor)
			})
			return
		}
		ui.Row(c.Key("compact-timer-row")).Height(idleCapsuleHeight).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Box(c.Key("compact-timer-ring")).Size(18, 18).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				drawTimerRing(p, r, 7, 2.3, frac, ringColor, trackColor)
			})
			ui.Text(c.Key("compact-timer-text"), formatTimerClock(rem)).Shrink(0).SingleLine().
				FontSize(13.5).FontWeight(650).FontFeatures("tnum").TextColor(text)
		})
	})
}
