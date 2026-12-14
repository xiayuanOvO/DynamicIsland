package island

import (
	"fmt"
	"math"
	"slices"
	"time"

	"dynamicisland/internal/audioout"
	"dynamicisland/internal/battery"
	"github.com/egoist/mygo/ui"
)

type capsuleAlertKind int

const (
	capsuleAlertNone capsuleAlertKind = iota
	capsuleAlertLowBattery
	capsuleAlertTomorrowRain
	capsuleAlertTodo
	capsuleAlertTimer
	capsuleAlertVolume
)

const (
	bellRingDuration        = 1600 * time.Millisecond
	capsuleAlertEnter       = 320 * time.Millisecond
	capsuleAlertHold        = 4400 * time.Millisecond
	capsuleAlertExit        = 320 * time.Millisecond
	capsuleAlertDuration    = capsuleAlertEnter + capsuleAlertHold + capsuleAlertExit
	capsuleVolumeEnter      = 200 * time.Millisecond
	capsuleVolumeHold       = 1500 * time.Millisecond
	capsuleVolumeExit       = 240 * time.Millisecond
	capsuleVolumeDuration   = capsuleVolumeEnter + capsuleVolumeHold + capsuleVolumeExit
	capsuleAlertWidth       = 200
	capsuleAlertTodoWidth   = 220
	capsuleAlertVolumeWidth = 208
	startupAlertDelay       = 3 * time.Second
	maxAlertQueue           = 8
)

func (k capsuleAlertKind) priority() int {
	switch k {
	case capsuleAlertVolume:
		return 4
	case capsuleAlertTimer, capsuleAlertTodo:
		return 3
	case capsuleAlertLowBattery:
		return 2
	case capsuleAlertTomorrowRain:
		return 1
	default:
		return 0
	}
}

func (k capsuleAlertKind) defersOnStartup() bool {
	return k == capsuleAlertLowBattery || k == capsuleAlertTomorrowRain
}

func (alert capsuleAlert) dedupKey() string {
	switch alert.kind {
	case capsuleAlertLowBattery:
		return "battery:" + batteryAlertKey(alert.device)
	case capsuleAlertTomorrowRain:
		return "rain"
	case capsuleAlertTodo:
		return "todo:" + alert.todo.ID
	case capsuleAlertTimer:
		return "timer:" + alert.timerTitle + ":" + alert.timerLabel
	case capsuleAlertVolume:
		return "volume"
	default:
		return ""
	}
}

type capsuleAlert struct {
	kind       capsuleAlertKind
	device     battery.Reading
	todo       todoItem
	moreTodos  []todoItem
	timerTitle string
	timerLabel string
	volume     audioout.VolumeState
	startedAt  time.Time
	until      time.Time
}

func (a *island) showCapsuleAlert(kind capsuleAlertKind, device battery.Reading, now time.Time) {
	a.presentCapsuleAlert(capsuleAlert{kind: kind, device: device}, now)
}

func (a *island) showTodoCapsuleAlert(item todoItem, now time.Time) {
	a.presentCapsuleAlert(capsuleAlert{kind: capsuleAlertTodo, todo: item}, now)
}

func (a *island) presentCapsuleAlert(alert capsuleAlert, now time.Time) {
	alert.startedAt = now
	alert.until = now.Add(capsuleAlertDuration)
	a.alert = alert
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) canShowCapsuleAlert() bool {
	if a.expanded || a.dock.side.isSide() || a.hiddenForFullscreen || a.hiddenByUser {
		return false
	}
	if a.win != nil && !a.win.IsVisible() {
		return false
	}
	return true
}

func (a *island) requeueInterruptedAlert(now time.Time) {
	if a.alert.kind == capsuleAlertNone || a.alert.kind == capsuleAlertVolume {
		return
	}
	_, exit := a.capsuleAlertTimings()
	if now.Before(a.alert.until.Add(-exit)) {
		a.insertAlertQueue(a.alert, true)
	}
}

func (a *island) enqueueCapsuleAlert(alert capsuleAlert, now time.Time) {
	if alert.kind == capsuleAlertNone {
		return
	}
	if !a.canShowCapsuleAlert() {
		a.insertAlertQueue(alert, false)
		return
	}
	if alert.kind.defersOnStartup() && now.Before(a.alertHoldUntil) {
		a.insertAlertQueue(alert, false)
		a.scheduleStartupAlertWake(now)
		return
	}
	a.advanceCapsuleAlert(now)
	if a.alert.kind == capsuleAlertNone {
		a.presentCapsuleAlert(alert, now)
		return
	}
	if alert.dedupKey() != "" && alert.dedupKey() == a.alert.dedupKey() {
		return
	}
	if alert.kind.priority() > a.alert.kind.priority() {
		a.requeueInterruptedAlert(now)
		a.presentCapsuleAlert(alert, now)
		return
	}
	a.insertAlertQueue(alert, false)
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) insertAlertQueue(alert capsuleAlert, frontOfTier bool) {
	alert.startedAt = time.Time{}
	alert.until = time.Time{}
	key := alert.dedupKey()
	if key != "" {
		for i := range a.alertQueue {
			if a.alertQueue[i].dedupKey() == key {
				a.alertQueue[i] = alert
				return
			}
		}
	}
	prio := alert.kind.priority()
	idx := len(a.alertQueue)
	for i, existing := range a.alertQueue {
		if frontOfTier {
			if existing.kind.priority() <= prio {
				idx = i
				break
			}
		} else if existing.kind.priority() < prio {
			idx = i
			break
		}
	}
	a.alertQueue = append(a.alertQueue, capsuleAlert{})
	copy(a.alertQueue[idx+1:], a.alertQueue[idx:])
	a.alertQueue[idx] = alert
	if len(a.alertQueue) > maxAlertQueue {
		a.alertQueue = a.alertQueue[:maxAlertQueue]
	}
}

func (a *island) scheduleStartupAlertWake(now time.Time) {
	if a.win == nil || !now.Before(a.alertHoldUntil) {
		return
	}
	delay := a.alertHoldUntil.Sub(now)
	a.alertWake.schedule(delay, func() {
		if a.advanceCapsuleAlert(time.Now()) && a.win != nil {
			a.win.Invalidate()
		}
	})
}

func (a *island) alertReady(alert capsuleAlert, now time.Time) bool {
	return !alert.kind.defersOnStartup() || !now.Before(a.alertHoldUntil)
}

func (a *island) hasReadyQueuedAlert(now time.Time) bool {
	for _, item := range a.alertQueue {
		if a.alertReady(item, now) {
			return true
		}
	}
	return false
}

func (a *island) advanceCapsuleAlert(now time.Time) bool {
	changed := false
	if a.alert.kind != capsuleAlertNone && !now.Before(a.alert.until) {
		a.alert = capsuleAlert{}
		changed = true
	}
	if a.alert.kind == capsuleAlertNone && len(a.alertQueue) > 0 && a.canShowCapsuleAlert() {
		for i, item := range a.alertQueue {
			if !a.alertReady(item, now) {
				continue
			}
			a.alertQueue = slices.Delete(a.alertQueue, i, i+1)
			item.startedAt = now
			item.until = now.Add(capsuleAlertDuration)
			a.alert = item
			return true
		}
	}
	return changed
}

// Return true when removing this occurrence empties the capsule.
func (alert *capsuleAlert) removeTodo(id string) bool {
	if alert.kind != capsuleAlertTodo {
		return false
	}
	if alert.todo.ID != id {
		alert.moreTodos = slices.DeleteFunc(alert.moreTodos, func(item todoItem) bool { return item.ID == id })
		return false
	}
	if len(alert.moreTodos) == 0 {
		return true
	}
	alert.todo = alert.moreTodos[0]
	alert.moreTodos = alert.moreTodos[1:]
	return false
}

func (a *island) dismissTodoAlert(id string) {
	if a.alert.removeTodo(id) {
		a.clearCapsuleAlert()
	}
	for i := len(a.alertQueue) - 1; i >= 0; i-- {
		if a.alertQueue[i].removeTodo(id) {
			a.alertQueue = slices.Delete(a.alertQueue, i, i+1)
		}
	}
}

func (a *island) clearAllCapsuleAlerts() {
	a.alertWake.stop()
	a.alert = capsuleAlert{}
	a.alertQueue = nil
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) hasDismissibleCapsuleAlert(now time.Time) bool {
	return a.alert.kind != capsuleAlertNone && a.alert.kind != capsuleAlertVolume && now.Before(a.alert.until)
}

func (a *island) showVolumeCapsuleHUD(vol audioout.VolumeState, now time.Time) {
	if a.alert.kind == capsuleAlertVolume && now.Before(a.alert.until) {
		startedAt := a.alert.startedAt
		if settled := now.Add(-capsuleVolumeEnter); settled.Before(startedAt) {
			startedAt = settled
		}
		a.alert.volume = vol
		a.alert.startedAt = startedAt
		a.alert.until = now.Add(capsuleVolumeHold + capsuleVolumeExit)
	} else {
		a.requeueInterruptedAlert(now)
		a.alert = capsuleAlert{
			kind:      capsuleAlertVolume,
			volume:    vol,
			startedAt: now,
			until:     now.Add(capsuleVolumeDuration),
		}
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) capsuleAlertTimings() (enter, exit time.Duration) {
	if a.alert.kind == capsuleAlertVolume {
		return capsuleVolumeEnter, capsuleVolumeExit
	}
	return capsuleAlertEnter, capsuleAlertExit
}

func (a *island) clearCapsuleAlert() {
	a.alert = capsuleAlert{}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) capsuleAlertWantsWidth(now time.Time) bool {
	if a.alert.kind == capsuleAlertNone {
		return false
	}
	if !now.Before(a.alert.until) {
		return false
	}
	if a.hasReadyQueuedAlert(now) {
		return true
	}
	_, exit := a.capsuleAlertTimings()
	return now.Before(a.alert.until.Add(-exit))
}

func (a *island) capsuleAlertBaseWidth() float32 {
	switch a.alert.kind {
	case capsuleAlertTodo:
		return capsuleAlertTodoWidth
	case capsuleAlertVolume:
		return capsuleAlertVolumeWidth
	default:
		return capsuleAlertWidth
	}
}

func (a *island) capsuleAlertTargetWidth() float32 {
	w := a.capsuleAlertBaseWidth()
	if a.mode() == islandModeIdle {
		return max(w, float32(a.idleCapsuleWidth()))
	}
	return w
}

func (a *island) activeCapsuleAlert(now time.Time, reduceMotion bool) (active bool, progress float32, exiting bool) {
	a.advanceCapsuleAlert(now)
	if a.alert.kind == capsuleAlertNone || !now.Before(a.alert.until) {
		return false, 0, false
	}
	if reduceMotion {
		return true, 1, false
	}
	enter, exit := a.capsuleAlertTimings()
	if elapsed := now.Sub(a.alert.startedAt); elapsed < enter {
		p := max(0, min(1, float32(elapsed)/float32(enter)))
		return true, ui.EaseOut(p), false
	}
	if remaining := a.alert.until.Sub(now); remaining < exit {
		p := max(0, min(1, float32(remaining)/float32(exit)))
		return true, ui.EaseOut(p), true
	}
	return true, 1, false
}

func (a *island) scheduleCapsuleAlert(c *ui.Context) {
	now := c.Now()
	remaining := a.alert.until.Sub(now)
	enter, exit := a.capsuleAlertTimings()
	elapsed := now.Sub(a.alert.startedAt)
	if a.alert.kind == capsuleAlertTodo {
		if due := a.alert.todo.Due.Sub(now); due >= 0 && due < remaining {
			c.After(due + time.Millisecond)
		}
	}
	if c.Preferences().ReduceMotion {
		c.After(remaining)
		return
	}
	ringing := (a.alert.kind == capsuleAlertTodo || a.alert.kind == capsuleAlertTimer) && elapsed < bellRingDuration
	if elapsed < enter || remaining <= exit || ringing {
		c.AnimationFrame()
		return
	}
	c.After(remaining - exit)
}

func (a *island) capsuleAlertView(c *ui.Context, opacity, progress float32, exiting bool) {
	now := c.Now()
	reduceMotion := c.Preferences().ReduceMotion
	slideY := 8 * (1 - progress)
	if exiting {
		slideY = -6 * (1 - progress)
	}
	contentWidth := a.capsuleAlertBaseWidth() - 24
	ui.Box(c.Key("capsule-alert")).Absolute().Left(0).Right(0).Top(0).Height(idleCapsuleHeight).
		Opacity(opacity).Translate(0, slideY).IgnoreInput(true).Center().Children(func() {
		switch a.alert.kind {
		case capsuleAlertNone:
		case capsuleAlertTomorrowRain:
			ui.Row(c.Key("alert-rain")).Size(contentWidth, idleCapsuleHeight).Shrink(0).
				Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				dropColor := ui.Hex("#2d7dd2")
				if c.Theme().Dark {
					dropColor = ui.Hex("#64b5f6")
				}
				ui.Box(c.Key("rain-anim-icon")).Size(22, 22).Shrink(0).Label("下雨动画").
					Draw(func(p *ui.Painter, r ui.Rect) {
						a.monitor.frame(p.Now())
						paintAnimatedRainIcon(p, r, p.Now(), dropColor)
					})
				ui.Text(c.Key("rain-alert-text"), "明日有雨").Shrink(0).SingleLine().
					FontSize(13).FontWeight(600).TextColor(c.Theme().Text)
			})
		case capsuleAlertLowBattery:
			alert := a.alert.device
			lowColor := colorsFor(c.Theme().Dark).lowBattery
			frameColor := c.Theme().Text.Alpha(0.78)
			ui.Row(c.Key("alert-low-battery")).Size(contentWidth, idleCapsuleHeight).Shrink(0).
				Gap(7).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				startedAt := a.alert.startedAt
				ui.Box(c.Key("battery-anim-icon")).Size(24, 16).Shrink(0).Label("低电量动画").
					Draw(func(p *ui.Painter, r ui.Rect) {
						a.monitor.frame(p.Now())
						paintDepletingBatteryIcon(p, r, p.Now().Sub(startedAt), lowColor, frameColor)
					})
				ui.Text(c.Key("low-battery-name"), batteryDeviceName(alert)).Grow(1).MinWidth(0).
					SingleLine().Ellipsis("…").FontSize(12).FontWeight(600).TextColor(c.Theme().Text)
				ui.Text(c.Key("low-battery-percent"), fmt.Sprintf("%d%%", alert.Percent)).Shrink(0).
					SingleLine().FontSize(12).FontWeight(650).FontFeatures("tnum").TextColor(lowColor)
			})
		case capsuleAlertTodo:
			item := a.alert.todo
			accent := c.Theme().Accent
			dueColor := accent
			if item.overdue(now) {
				dueColor = colorsFor(c.Theme().Dark).lowBattery
			}
			angle := todoBellSwingDegrees(now.Sub(a.alert.startedAt), reduceMotion)
			ui.Row(c.Key("alert-todo")).Size(contentWidth, idleCapsuleHeight).Shrink(0).
				Gap(7).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c.Key("todo-alert-icon"), bellIcon).Size(16, 16).Shrink(0).
					TextColor(dueColor).Rotate(angle).Label("待办提醒动画")
				ui.Text(c.Key("todo-alert-title"), item.Title).Grow(1).MinWidth(0).
					SingleLine().Ellipsis("…").FontSize(12).FontWeight(600).TextColor(c.Theme().Text)
				if n := len(a.alert.moreTodos); n > 0 {
					ui.Text(c.Key("todo-alert-more"), fmt.Sprintf("+%d", n)).Shrink(0).
						SingleLine().FontSize(11.5).FontWeight(650).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				}
				if label := todoAlertDueLabel(item.Due, now); label != "" {
					ui.Text(c.Key("todo-alert-due"), label).Shrink(0).
						SingleLine().FontSize(11.5).FontWeight(650).FontFeatures("tnum").TextColor(dueColor)
				}
			})
		case capsuleAlertTimer:
			angle := todoBellSwingDegrees(now.Sub(a.alert.startedAt), reduceMotion)
			ui.Row(c.Key("alert-timer")).Size(contentWidth, idleCapsuleHeight).Shrink(0).
				Gap(7).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c.Key("timer-alert-icon"), timerIcon).Size(16, 16).Shrink(0).
					TextColor(c.Theme().Accent).Rotate(angle).Label(a.alert.timerTitle)
				ui.Text(c.Key("timer-alert-title"), a.alert.timerTitle).Shrink(0).
					SingleLine().FontSize(12.5).FontWeight(650).TextColor(c.Theme().Text)
				if a.alert.timerLabel != "" {
					ui.Text(c.Key("timer-alert-label"), a.alert.timerLabel).Shrink(0).
						SingleLine().FontSize(11.5).FontWeight(550).TextColor(c.Theme().TextMuted)
				}
			})
		case capsuleAlertVolume:
			vol := a.alert.volume
			iconColor := c.Theme().Text.Alpha(0.92)
			pctColor := c.Theme().Text.Alpha(0.86)
			fillColor := c.Theme().Text.Alpha(0.92)
			if vol.Muted {
				iconColor = c.Theme().TextMuted
				pctColor = c.Theme().TextMuted
				fillColor = c.Theme().Text.Alpha(0.28)
			}
			ui.Row(c.Key("alert-volume")).Size(contentWidth, idleCapsuleHeight).Shrink(0).
				Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c.Key("volume-hud-icon"), audioVolumeIcon(vol)).Size(16, 16).Shrink(0).
					TextColor(iconColor).Label("音量提示")
				ui.Box(c.Key("volume-hud-bar")).Grow(1).MinWidth(0).Height(6).Label("音量进度").
					Draw(func(p *ui.Painter, r ui.Rect) {
						const barH = float32(5)
						y := r.Y + (r.H-barH)/2
						track := ui.Rect{X: r.X, Y: y, W: r.W, H: barH}
						p.Fill(track, c.Theme().Text.Alpha(0.16), barH/2)
						fraction := max(0, min(1, vol.Level))
						if vol.Muted {
							fraction = 0
						}
						if fraction > 0.005 {
							fillW := max(barH, r.W*fraction)
							p.Fill(ui.Rect{X: track.X, Y: track.Y, W: fillW, H: barH}, fillColor, barH/2)
						}
					})
				ui.Text(c.Key("volume-hud-pct"), formatVolumePercent(vol)).Width(32).Shrink(0).
					SingleLine().TextAlign(ui.End).FontSize(11.5).FontWeight(600).
					FontFeatures("tnum").TextColor(pctColor)
			})
		}
	})
}

func todoBellSwingDegrees(elapsed time.Duration, reduceMotion bool) float32 {
	if reduceMotion || elapsed <= 0 || elapsed >= bellRingDuration {
		return 0
	}
	t := float64(elapsed) / float64(bellRingDuration)
	decay := math.Exp(-3.2 * t)
	return float32(16 * decay * math.Sin(t*math.Pi*5))
}

func todoAlertDueLabel(due, now time.Time) string {
	if due.IsZero() {
		return ""
	}
	d := due.Local()
	n := now.Local()
	if d.Year() == n.Year() && d.YearDay() == n.YearDay() {
		return d.Format("15:04")
	}
	return d.Format("01-02 15:04")
}

func paintAnimatedRainIcon(p *ui.Painter, r ui.Rect, now time.Time, dropColor ui.Color) {
	cloudRect := ui.Rect{X: r.X + 1, Y: r.Y - 1, W: r.W - 2, H: r.H * 0.72}
	p.Image(weatherCloudIcon, cloudRect, ui.Contain)

	const cycleMs = 900.0
	basePhase := float64(now.UnixMilli()%int64(cycleMs)) / cycleMs
	if p.Preferences().ReduceMotion {
		basePhase = 0.45
	} else {
		p.AnimationFrame()
	}

	drops := [3]struct {
		xFrac float32
		shift float64
	}{
		{0.32, 0.0},
		{0.52, 0.33},
		{0.72, 0.66},
	}
	startY := r.Y + r.H*0.58
	travel := r.H * 0.34
	dropLen := r.H * 0.17
	for _, d := range drops {
		phase := math.Mod(basePhase+d.shift, 1.0)
		alpha := float32(math.Sin(math.Pi * phase))
		if alpha <= 0.02 {
			continue
		}
		x0 := r.X + r.W*d.xFrac - float32(phase)*1.8
		y0 := startY + float32(phase)*travel
		p.Line(x0, y0, x0-1.1, y0+dropLen, 1.7, dropColor.Alpha(alpha))
	}
}

func paintDepletingBatteryIcon(p *ui.Painter, r ui.Rect, elapsed time.Duration, lowColor, frameColor ui.Color) {
	const (
		drainEnd = 900 * time.Millisecond
		blinkEnd = 2100 * time.Millisecond
	)
	if p.Preferences().ReduceMotion {
		elapsed = blinkEnd
	} else if elapsed < blinkEnd {
		p.AnimationFrame()
	}

	bodyW := r.W - 3.5
	bodyH := r.H - 2
	body := ui.Rect{X: r.X, Y: r.Y + 1, W: bodyW, H: bodyH}
	capRect := ui.Rect{X: body.X + body.W + 1.2, Y: body.Y + body.H*0.30, W: 2.0, H: body.H * 0.40}

	// Drain once from 50% down to 8%, pulse twice at empty, then stay empty without refilling.
	var fillFrac float32 = 0.08
	var fillAlpha float32 = 1
	borderColor := frameColor.Mix(lowColor, 0.85)
	if elapsed < drainEnd {
		t := ui.EaseOut(max(0, float32(elapsed)/float32(drainEnd)))
		fillFrac = 0.50*(1-t) + 0.08*t
		borderColor = frameColor.Mix(lowColor, 0.30+0.55*t)
	} else if elapsed < blinkEnd {
		t := float64(elapsed-drainEnd) / float64(blinkEnd-drainEnd)
		pulse := float32(0.25 + 0.75*math.Abs(math.Cos(t*math.Pi*2)))
		fillAlpha = pulse
		borderColor = frameColor.Mix(lowColor, 0.45+0.55*pulse)
	}

	p.Stroke(body, borderColor, 3.2, 1.5)
	p.Fill(capRect, borderColor, 1)

	pad := float32(2.4)
	innerMaxW := body.W - 2*pad
	innerH := body.H - 2*pad
	if innerMaxW > 1 && innerH > 1 {
		fillW := max(2.2, innerMaxW*fillFrac)
		fillRect := ui.Rect{X: body.X + pad, Y: body.Y + pad, W: fillW, H: innerH}
		p.Fill(fillRect, lowColor.Alpha(fillAlpha), 1.4)
	}
}
