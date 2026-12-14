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
	pomodoroFocus      = 25 * time.Minute
	defaultCustomMins  = int(pomodoroFocus / time.Minute)
	pomodoroBreak      = 5 * time.Minute
	minCustomTimerMins = 1
	maxCustomTimerMins = 180
	dialSliderMaxMins  = 60
)

type timerPhase uint8

const (
	timerIdle timerPhase = iota
	timerRunning
	timerPaused
	timerDone
)

type timerStage string

const (
	timerCountdown timerStage = ""
	timerFocus     timerStage = "专注"
	timerBreak     timerStage = "休息"
)

type timerComponent struct {
	stage      timerStage
	phase      timerPhase
	total      time.Duration
	remaining  time.Duration
	endAt      time.Time
	customMins int
	watch      *time.Timer
	seq        uint64
	notifyFn   func(title, body string, chime bool)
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
	stage := timerCountdown
	if d == pomodoroFocus {
		stage = timerFocus
	}
	a.startTimerStage(stage, d, now)
}

func (a *island) startTimerStage(stage timerStage, d time.Duration, now time.Time) {
	if d <= 0 {
		return
	}
	t := &a.timer
	t.stage = stage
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
	t.stage = timerCountdown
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
	label := formatTimerDurationLabel(t.total)
	title := "倒计时结束"
	body := label + "倒计时已完成"
	chime := t.stage != timerCountdown
	if t.stage == timerFocus {
		a.startTimerStage(timerBreak, pomodoroBreak, now)
		title = "专注结束"
		label = "休息 " + formatTimerDurationLabel(pomodoroBreak)
		body = "接下来" + label
	} else {
		t.seq++
		t.stopWatch()
		t.phase = timerDone
		t.remaining = 0
		t.endAt = time.Time{}
		if t.stage == timerBreak {
			title = "休息结束"
			label = "番茄钟已完成"
			body = "本轮番茄钟已完成"
		}
	}
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertTimer, timerTitle: title, timerLabel: label}, now)
	if t.notifyFn != nil {
		t.notifyFn(title, body, chime)
		return
	}
	go func() {
		notice := mygo.NewNotification(mygo.NotificationOptions{
			ID:     fmt.Sprintf("timer-done-%d", now.UnixNano()),
			Title:  title,
			Body:   body,
			Silent: chime && playTimerChime(),
		})
		_ = notice.Show()
	}()
}

func (a *island) openTimer() {
	a.activeStage = widgetTimer
	a.todos.open = false
	a.clipboard.open = false
	a.idle.citySearch = nil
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

func paintTimerDial(p *ui.Painter, r ui.Rect, fraction float32, running, paused, done bool, accent, text ui.Color) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	outerR := min(r.W, r.H) / 2
	ringR := outerR - 7.5
	tickOuter := outerR - 1
	f := min(1, max(0, fraction))

	// Subtle ambient glow inside the dial when running or finished.
	if running || done {
		glowAlpha := float32(0.14)
		if done {
			glowAlpha = 0.22
		}
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.5, Y: 0.5},
			Radius: outerR * 0.95,
			Stops: []ui.GradientStop{
				{Color: accent.Alpha(glowAlpha), At: 0},
				{Color: ui.Transparent, At: 1},
			},
		}, outerR)
	}

	// 24 precision dial ticks around the rim.
	const tickCount = 24
	for i := range tickCount {
		angle := 2 * math.Pi * float64(i) / tickCount
		major := i%6 == 0
		inner := tickOuter - 2.6
		stroke := float32(1.0)
		alpha := float32(0.11)
		if major {
			inner = tickOuter - 4.4
			stroke = 1.35
			alpha = 0.24
		}
		sin, cos := float32(math.Sin(angle)), float32(math.Cos(angle))
		var tick ui.Path
		tick.MoveTo(cx+inner*sin, cy-inner*cos)
		tick.LineTo(cx+tickOuter*sin, cy-tickOuter*cos)
		p.StrokePath(&tick, stroke, text.Alpha(alpha))
	}

	// Inner progress track & active arc.
	ringColor := accent
	if paused {
		ringColor = text.Alpha(0.45)
	}
	drawTimerRing(p, r, ringR, 3.0, f, ringColor, text.Alpha(0.10))

	// Luminous tip dot at the end of the progress arc.
	if f > 0.01 && f < 0.999 {
		angle := 2 * math.Pi * float64(f)
		dx := cx + ringR*float32(math.Sin(angle))
		dy := cy - ringR*float32(math.Cos(angle))
		p.Fill(ui.Rect{X: dx - 3.5, Y: dy - 3.5, W: 7, H: 7}, ringColor.Alpha(0.28), 3.5)
		p.Fill(ui.Rect{X: dx - 2, Y: dy - 2, W: 4, H: 4}, ringColor, 2)
	}
}

func paintTimerRuler(p *ui.Painter, r ui.Rect, fraction float32, active, dimmed bool, accent, text ui.Color) {
	const bars = 36
	f := min(1, max(0, fraction))
	step := r.W / float32(bars)
	barW := max(1.5, min(2.4, step*0.42))
	fillColor := accent
	if dimmed {
		fillColor = text.Alpha(0.38)
	}
	mutedColor := text.Alpha(0.13)

	for i := range bars {
		pos := (float32(i) + 0.5) / float32(bars)
		major := i%6 == 0
		h := r.H * 0.42
		if major {
			h = r.H * 0.72
		} else if i%3 == 0 {
			h = r.H * 0.56
		}
		x := r.X + (float32(i)+0.5)*step - barW/2
		y := r.Y + (r.H-h)/2
		color := mutedColor
		if pos <= f {
			color = fillColor
		}
		p.Fill(ui.Rect{X: x, Y: y, W: barW, H: h}, color, barW/2)
	}

	// Luminous cursor needle matching the media waveform style.
	if active || f > 0 {
		px := r.X + r.W*f
		px = max(r.X+1, min(r.X+r.W-1, px))
		p.Fill(ui.Rect{X: px - 3, Y: r.Y + 2, W: 6, H: r.H - 4}, fillColor.Alpha(0.22), 3)
		p.Fill(ui.Rect{X: px - 1, Y: r.Y + 1, W: 2, H: r.H - 2}, fillColor, 1)
	}
}

func timerPrimaryButton(c *ui.Context, key string, icon *ui.SVG, label string, active bool) ui.Element {
	btn := iconButton(c.Key(key), icon, label).Size(30, 30).Radius(15)
	if active {
		btn.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
		if btn.Hovered() {
			btn.Background(c.Theme().AccentHover).TextColor(c.Theme().AccentText)
		}
	} else {
		btn.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		if btn.Hovered() {
			btn.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
		}
	}
	return btn
}

func (a *island) stageTimerPanel(c *ui.Context) {
	now := c.Now()
	a.checkTimer(now)
	t := &a.timer
	accent := c.Theme().Accent
	text := c.Theme().Text
	muted := c.Theme().TextMuted

	if t.phase == timerRunning {
		c.After(200 * time.Millisecond)
	}

	custom := t.customMinutes()
	var (
		clockText  string
		statusText string
		dialFrac   float32
	)
	switch t.phase {
	case timerIdle:
		clockText = formatTimerClock(time.Duration(custom) * time.Minute)
		if time.Duration(custom)*time.Minute == pomodoroFocus {
			statusText = fmt.Sprintf("番茄钟 · 休息 %d 分", pomodoroBreak/time.Minute)
		}
		dialFrac = min(1, float32(custom)/float32(dialSliderMaxMins))
	case timerRunning:
		rem := t.timeLeft(now)
		clockText = formatTimerClock(rem)
		statusText = formatTimerDurationLabel(t.total)
		if t.stage != timerCountdown {
			statusText = string(t.stage) + " " + statusText
		}
		dialFrac = t.progress(now)
	case timerPaused:
		rem := t.timeLeft(now)
		clockText = formatTimerClock(rem)
		statusText = string(t.stage) + "已暂停"
		dialFrac = t.progress(now)
	case timerDone:
		clockText = "00:00"
		statusText = formatTimerDurationLabel(t.total) + "已完成"
		if t.stage == timerBreak {
			statusText = "番茄钟已完成"
		}
		dialFrac = 1
	}

	panel := ui.Column(c.Key("timer")).Fill().Padding(6, 4, 4).Justify(ui.SpaceBetween).Label("倒计时")
	panel.Children(func() {
		// Upper hero row (76px): matches stageMediaPanel's left 74px disc + right 72px info & controls.
		ui.Row(c.Key("timer-hero")).FillWidth().Height(76).Shrink(0).Gap(14).AlignItems(ui.Center).Children(func() {
			dialBtn := ui.ButtonBase(c.Key("timer-dial")).Size(74, 74).Shrink(0).Radius(37).Center().
				Cursor(ui.CursorPointer).Label("计时表盘")
			dialBtn.Draw(func(p *ui.Painter, r ui.Rect) {
				paintTimerDial(p, r, dialFrac, t.phase == timerRunning, t.phase == timerPaused, t.phase == timerDone, accent, text)
			})
			dialBtn.Children(func() {
				iconColor := text.Alpha(0.75)
				if t.phase == timerRunning || t.phase == timerDone {
					iconColor = accent
				} else if t.phase == timerPaused {
					iconColor = muted
				}
				ui.Icon(c, timerIcon).Size(20, 20).TextColor(iconColor).IgnoreInput(true)
			})
			if dialBtn.Clicked() {
				switch t.phase {
				case timerIdle:
					a.startTimer(time.Duration(custom)*time.Minute, now)
				case timerRunning:
					a.pauseTimer(now)
				case timerPaused:
					a.resumeTimer(now)
				case timerDone:
					a.cancelTimer()
				}
				a.extendHoverGrace()
			}

			ui.Column(c.Key("timer-meta")).Grow(1).MinWidth(0).Height(72).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c.Key("timer-readout")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					readoutColor := text
					if t.phase == timerDone {
						readoutColor = accent
					}
					ui.Text(c, clockText).FontSize(26).FontWeight(700).FontFeatures("tnum").
						SingleLine().TextColor(readoutColor)
					if statusText != "" {
						ui.Text(c, statusText).FontSize(11).FontWeight(550).SingleLine().TextColor(muted)
					}
				})

				ui.Row(c.Key("timer-controls")).FillWidth().Height(32).Gap(8).AlignItems(ui.Center).Children(func() {
					switch t.phase {
					case timerIdle:
						if iconButton(c.Key("timer-dec"), minusIcon, "减少分钟").Size(26, 26).Radius(13).
							Disabled(custom <= minCustomTimerMins).Clicked() {
							step := 1
							if custom > 30 {
								step = 5
							}
							t.customMins = max(minCustomTimerMins, custom-step)
							a.extendHoverGrace()
						}
						if timerPrimaryButton(c, "timer-start", playIcon, "开始倒计时", true).Clicked() {
							a.startTimer(time.Duration(custom)*time.Minute, now)
							a.extendHoverGrace()
						}
						if iconButton(c.Key("timer-inc"), plusIcon, "增加分钟").Size(26, 26).Radius(13).
							Disabled(custom >= maxCustomTimerMins).Clicked() {
							step := 1
							if custom >= 30 {
								step = 5
							}
							t.customMins = min(maxCustomTimerMins, custom+step)
							a.extendHoverGrace()
						}

					case timerRunning, timerPaused:
						paused := t.phase == timerPaused
						toggleIcon, toggleLabel := pauseIcon, "暂停"
						if paused {
							toggleIcon, toggleLabel = playIcon, "继续"
						}
						if timerPrimaryButton(c, "timer-toggle", toggleIcon, toggleLabel, !paused).Clicked() {
							if paused {
								a.resumeTimer(now)
							} else {
								a.pauseTimer(now)
							}
							a.extendHoverGrace()
						}
						addBtn := ui.ButtonBase(c.Key("timer-add-1m")).Height(26).Padding(0, 8).Radius(13).Center().
							Cursor(ui.CursorPointer).Label("增加 1 分钟")
						if addBtn.Hovered() {
							addBtn.Background(c.Theme().SurfaceHover)
						}
						addBtn.Children(func() {
							ui.Text(c, "+1 分").FontSize(11.5).FontWeight(600).FontFeatures("tnum").TextColor(text)
						})
						if addBtn.Clicked() {
							a.addTimerDuration(time.Minute, now)
							a.extendHoverGrace()
						}
						if iconButton(c.Key("timer-cancel"), stopIcon, "取消倒计时").Size(26, 26).Radius(13).Clicked() {
							a.cancelTimer()
							a.extendHoverGrace()
						}

					case timerDone:
						if timerPrimaryButton(c, "timer-again", replayIcon, "再来一次", true).Clicked() {
							if t.stage == timerBreak {
								a.startTimer(pomodoroFocus, now)
							} else {
								a.startTimerStage(timerCountdown, t.total, now)
							}
							a.extendHoverGrace()
						}
						if iconButton(c.Key("timer-close"), backIcon, "返回").Size(26, 26).Radius(13).Clicked() {
							a.cancelTimer()
							a.extendHoverGrace()
						}
					}
				})
			})
		})

		// Lower precision ruler row: matches stageMediaPanel's waveform + time scale.
		ui.Column(c.Key("timer-bottom")).FillWidth().Gap(3).Children(func() {
			if t.phase == timerIdle {
				sliderVal := float64(min(custom, dialSliderMaxMins))
				ruler := ui.SliderBase(c.Key("timer-ruler"), &sliderVal, minCustomTimerMins, dialSliderMaxMins).
					FillWidth().Height(24).Shrink(0).Cursor(ui.CursorPointer).Label("调整倒计时分钟")
				if ruler.Changed() {
					t.customMins = max(minCustomTimerMins, min(dialSliderMaxMins, int(math.Round(sliderVal))))
					a.extendHoverGrace()
				}
				ruler.Draw(func(p *ui.Painter, r ui.Rect) {
					paintTimerRuler(p, r, float32(sliderVal)/float32(dialSliderMaxMins), true, false, accent, text)
				})

				ui.Row(c.Key("timer-presets")).FillWidth().Height(18).Shrink(0).
					Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
					for _, mins := range []int{5, 15, int(pomodoroFocus / time.Minute), 45} {
						selected := custom == mins
						btn := ui.ButtonBase(c.Key(fmt.Sprintf("timer-preset-%d", mins))).
							Height(18).Padding(0, 7).Radius(9).Center().Cursor(ui.CursorPointer).
							Label(fmt.Sprintf("开始 %d 分钟倒计时", mins))
						labelColor := muted
						if selected {
							labelColor = accent
							btn.Background(accent.Alpha(0.12))
						} else if btn.Hovered() {
							labelColor = text
							btn.Background(c.Theme().SurfaceHover)
						}
						btn.Children(func() {
							ui.Text(c, fmt.Sprintf("%d 分", mins)).FontSize(10.5).FontWeight(600).
								FontFeatures("tnum").SingleLine().TextColor(labelColor)
						})
						if btn.Clicked() {
							t.customMins = mins
							a.startTimer(time.Duration(mins)*time.Minute, now)
							a.extendHoverGrace()
						}
					}
				})
				return
			}

			elapsed := max(time.Duration(0), t.total-t.timeLeft(now))
			elapsedFrac := float32(1)
			if t.total > 0 {
				elapsedFrac = min(1, max(0, float32(elapsed)/float32(t.total)))
			}
			ui.Box(c.Key("timer-progress-ruler")).FillWidth().Height(24).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				paintTimerRuler(p, r, elapsedFrac, t.phase == timerRunning, t.phase == timerPaused, accent, text)
			})
			ui.Row(c.Key("timer-times")).FillWidth().Height(14).Shrink(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, formatTimerClock(elapsed)).FontSize(10).FontFeatures("tnum").TextColor(muted)
				ui.Box(c).Grow(1)
				ui.Text(c, formatTimerClock(t.total)).FontSize(10).FontFeatures("tnum").TextColor(muted)
			})
		})
	})
}

// Align redraws to the rounded-up clock. A small ring without a readout
// only needs a fraction of a pixel of progress per update.
func (t *timerComponent) scheduleCompactTimer(c *ui.Context, clock bool) {
	if t.phase != timerRunning {
		return
	}
	step := time.Second
	if !clock {
		step = max(step, t.total/120)
	}
	if left := t.timeLeft(c.Now()); left > 0 {
		c.After((left-time.Nanosecond)%step + time.Nanosecond)
	}
}

// Keep the ring anchored at the right edge as its readout opens to the left.
func (a *island) mediaTimerButton(c *ui.Context, alpha, shiftY float32, interactive, canClick bool) (float32, bool) {
	const size = 32
	t := &a.timer
	btn := ui.ButtonBase(c.Key("media-timer")).Absolute().Top(4).Right(4).Height(size).
		Opacity(alpha).Translate(0, shiftY).Radius(size/2).Padding(0, 6).Gap(6).
		AlignItems(ui.Center).Justify(ui.End).Cursor(ui.CursorPointer).Label("查看倒计时").
		IgnoreInput(!interactive)
	if interactive {
		btn.HandleInput(a.capsuleInput)
	}
	peek := interactive && (btn.Hovered() || btn.FocusVisible())
	t.scheduleCompactTimer(c, peek)
	width := float32(size)
	paused := t.phase == timerPaused
	var clock string
	if peek {
		clock = formatTimerClock(t.timeLeft(c.Now()))
		status := string(t.stage)
		if paused {
			status += "已暂停"
		}
		btn.Description(status + " 剩余 " + clock)
		width += 48
		if len(clock) > len("00:00") {
			width += 18
		}
		if t.stage != timerCountdown {
			width += 30
		}
		btn.Background(c.Theme().SurfaceHover)
	}
	color := c.Theme().Accent
	if paused {
		color = c.Theme().TextMuted
	}
	fraction := t.progress(c.Now())
	btn.Width(width).Children(func() {
		if peek {
			if t.stage != timerCountdown {
				ui.Text(c, string(t.stage)).FontSize(11).SingleLine().TextColor(c.Theme().Text)
			}
			ui.Text(c, clock).FontSize(12).FontWeight(650).FontFeatures("tnum").
				SingleLine().TextColor(color)
		}
		ui.Box(c.Key("ring")).Size(20, 20).Shrink(0).Center().Draw(func(p *ui.Painter, r ui.Rect) {
			drawTimerRing(p, r, 8, 2.25, fraction, color, p.Theme().Text.Alpha(0.18))
			if !paused {
				x, y := r.X+r.W/2, r.Y+r.H/2
				var hands ui.Path
				hands.MoveTo(x, y-4)
				hands.LineTo(x, y)
				hands.LineTo(x+3, y+1.5)
				p.StrokePath(&hands, 1.4, color)
			}
		}).Children(func() {
			if paused {
				ui.Icon(c, pauseIcon).Size(10, 10).TextColor(color).Label("倒计时已暂停")
			}
		})
	})
	if interactive && btn.Clicked() && canClick {
		a.openTimer()
	}
	return width, peek
}

func (a *island) compactTimerView(c *ui.Context, docked bool, alpha, offset, shiftY float32) {
	now := c.Now()
	a.checkTimer(now)
	t := &a.timer
	t.scheduleCompactTimer(c, !docked)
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
			if t.stage != timerCountdown {
				ui.Text(c.Key("compact-timer-stage"), string(t.stage)).SingleLine().FontSize(11.5).TextColor(text)
			}
			ui.Text(c.Key("compact-timer-text"), formatTimerClock(rem)).Shrink(0).SingleLine().
				FontSize(13.5).FontWeight(650).FontFeatures("tnum").TextColor(text)
		})
	})
}
