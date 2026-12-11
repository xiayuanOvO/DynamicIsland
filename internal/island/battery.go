package island

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"dynamicisland/internal/battery"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	batteryRowHeight            = 50
	batteryRowGap               = 10
	lowBatteryThreshold         = 15
	lowBatteryCriticalThreshold = 5
	lowBatteryCriticalDrop      = 5
	lowBatteryResetThreshold    = 20
	lowBatteryRenotifyInterval  = 24 * time.Hour
)

type islandBattery struct {
	readings  []battery.Reading
	refresh   refreshTimer
	reading   bool
	notifyLow func(battery.Reading)
}

var (
	batteryIcon     = svg(`<rect x="4" y="7" width="15" height="10" rx="2"/><path d="M22 10v4M7 10h5v4H7z"/>`)
	computerIcon    = svg(`<rect x="5" y="5" width="14" height="11" rx="1"/><path d="m5 16-2 3h18l-2-3"/>`)
	mouseIcon       = svg(`<rect x="6" y="3" width="12" height="18" rx="6"/><path d="M12 6v4"/>`)
	keyboardIcon    = svg(`<rect x="2" y="6" width="20" height="12" rx="2"/><path d="M6 10h.1m4 0h.1m4 0h.1m4 0h.1M6 14h.1m4 0h8"/>`)
	trackpadIcon    = svg(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M9 16h6"/>`)
	headphonesIcon  = svg(`<path d="M4 14v-2a8 8 0 0 1 16 0v2"/><rect x="4" y="12" width="4" height="7" rx="2"/><rect x="16" y="12" width="4" height="7" rx="2"/>`)
	earbudIcon      = svg(`<path d="M15 10v9a2 2 0 0 1-4 0v-6H9a4 4 0 0 1 0-8h3a3 3 0 0 1 3 3v2Z"/><path d="M8 8v2"/>`)
	batteryCaseIcon = svg(`<rect x="4" y="6" width="16" height="12" rx="4"/><path d="M5 11h14m-7 3h.1"/>`)
	chargingIcon    = svg(`<path d="m14 3-8 10h5l-1 8 8-10h-5Z" fill="currentColor" stroke-width="1"/>`)
)

func (a *island) refreshBattery() {
	b := &a.battery
	if !battery.Supported || b.reading || a.win == nil {
		return
	}
	b.reading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		apply := func(snapshot battery.Snapshot) {
			readings := snapshot.Merge(b.readings)
			if !slices.Equal(readings, b.readings) {
				b.readings = readings
				if a.batteryVisible() && a.win.IsVisible() {
					a.win.Invalidate()
				}
			}
			a.checkLowBattery(time.Now())
		}
		timer := measurePerformance()
		snapshot := battery.ReadIncremental(ctx, func(partial battery.Snapshot) {
			mygo.RunOnMain(func() { apply(partial) })
		})
		timer.finish("后台/电量查询")
		mygo.RunOnMain(func() {
			b.reading = false
			apply(snapshot)
			b.refresh.schedule(30*time.Second, a.updateBattery)
		})
	}()
}

func (a *island) batteryVisible() bool {
	showOverview := a.expanded && !a.todos.open && !a.clipboard.open && a.resolvedStage() != widgetWeather
	showIdle := a.showsIdleCapsule() && a.settings.showsIdleItem(idleItemBattery)
	return showOverview || showIdle
}

func (a *island) updateBattery() {
	watchLow := a.settings.LowBatteryAlert && a.mode() == islandModePlayback
	if a.battery.refresh.timer == nil && (a.batteryVisible() || watchLow) && a.win.IsVisible() {
		a.refreshBattery()
	}
}

func batteryDeviceName(reading battery.Reading) string {
	switch reading.Part {
	case battery.Left:
		return reading.Name + " 左耳"
	case battery.Right:
		return reading.Name + " 右耳"
	case battery.Case:
		return reading.Name + " 充电盒"
	default:
		return reading.Name
	}
}

func batteryDeviceIcon(reading battery.Reading) *ui.SVG {
	switch reading.Part {
	case battery.Left, battery.Right:
		return earbudIcon
	case battery.Case:
		return batteryCaseIcon
	case battery.Whole:
	}
	switch reading.Kind {
	case battery.Computer:
		return computerIcon
	case battery.Mouse:
		return mouseIcon
	case battery.Keyboard:
		return keyboardIcon
	case battery.Trackpad:
		return trackpadIcon
	case battery.Headphones:
		return headphonesIcon
	default:
		return batteryIcon
	}
}

func batteryAlertKey(reading battery.Reading) string {
	return fmt.Sprintf("%s:%d", reading.ID, reading.Part)
}

func shouldNotifyLowBattery(prev lowBatteryAlert, hasPrev bool, percent int, now time.Time) bool {
	if !hasPrev {
		return true
	}
	if percent <= lowBatteryCriticalThreshold && prev.Percent-percent >= lowBatteryCriticalDrop {
		return true
	}
	return !prev.NotifiedAt.IsZero() && now.Sub(prev.NotifiedAt) >= lowBatteryRenotifyInterval
}

func (a *island) openBattery() {
	if a.activeStage == widgetWeather {
		a.activeStage = ""
	}
	if a.todos.draft != nil {
		a.todos.open = true
		a.showPanel()
		a.extendHoverGrace()
		return
	}
	a.todos.open = false
	a.todos.leaving = nil
	a.clipboard.open, a.clipboard.confirmClear = false, false
	a.idle.citySearch = nil
	a.showPanel()
	a.extendHoverGrace()
}

func (a *island) checkLowBattery(now time.Time) {
	b := &a.battery
	if !a.settings.LowBatteryAlert {
		return
	}
	dirty := false
	for _, reading := range b.readings {
		if reading.Kind == battery.Computer || reading.Percent == battery.UnknownPercent {
			continue
		}
		key := batteryAlertKey(reading)
		if reading.Charging || reading.Percent > lowBatteryResetThreshold {
			if _, exists := a.alertState.LowBattery[key]; exists {
				delete(a.alertState.LowBattery, key)
				dirty = true
			}
			continue
		}
		if reading.Percent > lowBatteryThreshold {
			continue
		}
		prev, hasPrev := a.alertState.LowBattery[key]
		if !shouldNotifyLowBattery(prev, hasPrev, reading.Percent, now) {
			continue
		}
		if a.alertState.LowBattery == nil {
			a.alertState.LowBattery = make(map[string]lowBatteryAlert)
		}
		a.alertState.LowBattery[key] = lowBatteryAlert{
			Percent:    reading.Percent,
			NotifiedAt: now,
		}
		dirty = true
		r := reading
		a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertLowBattery, device: r}, now)
		if b.notifyLow != nil {
			b.notifyLow(r)
		} else {
			name := batteryDeviceName(r)
			notice := mygo.NewNotification(mygo.NotificationOptions{
				ID: "battery-" + key, Group: "battery",
				Title: name + " 电量低",
				Body:  fmt.Sprintf("剩余电量 %d%%", r.Percent),
			})
			go func() { _ = notice.Show() }()
		}
	}
	if dirty {
		a.saveAlertState()
	}
}

func batteryRingColor(reading battery.Reading, known, dark bool, fallback ui.Color) ui.Color {
	colors := colorsFor(dark)
	if reading.Charging {
		return colors.charging
	}
	if !known {
		return fallback
	}
	if reading.Percent <= 20 {
		return colors.lowBattery
	}
	if reading.Percent <= 35 {
		return colors.amber
	}
	return colors.charging
}

func drawBatteryRing(p *ui.Painter, r ui.Rect, radius, stroke float32, percent int, color, text ui.Color) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	var ring ui.Path
	ring.Circle(cx, cy, radius)
	p.StrokePath(&ring, stroke, text.Alpha(0.14))
	if percent == 100 {
		p.StrokePath(&ring, stroke+2.2, color.Alpha(0.18))
		p.StrokePath(&ring, stroke, color)
	} else if percent > 0 {
		var arc ui.Path
		arc.MoveTo(cx, cy-radius)
		steps := int(math.Ceil(float64(percent) * 0.48))
		for i := 1; i <= steps; i++ {
			angle := 2 * math.Pi * float64(percent*i) / float64(100*steps)
			arc.LineTo(cx+radius*float32(math.Sin(angle)), cy-radius*float32(math.Cos(angle)))
		}
		p.StrokePath(&arc, stroke+2.2, color.Alpha(0.18))
		p.StrokePath(&arc, stroke, color)
	}
}

func batteryIndicator(c *ui.Context, reading battery.Reading, compact bool) {
	var itemWidth, itemHeight, ringSize, iconSize, stroke float32 = 50, 44, 28, 14, 2.25
	if compact {
		itemWidth, itemHeight, ringSize, iconSize, stroke = idleBatteryItemWidth, 24, 24, 12, 1.9
	}
	radius := ringSize/2 - 2.5
	name := reading.Name
	display, value := "—", "电量未知"
	known := reading.Percent != battery.UnknownPercent
	if known {
		display = fmt.Sprintf("%d%%", reading.Percent)
		value = display
	}
	icon := batteryIcon
	switch reading.Kind {
	case battery.Computer:
		icon = computerIcon
	case battery.Mouse:
		icon = mouseIcon
	case battery.Keyboard:
		icon = keyboardIcon
	case battery.Trackpad:
		icon = trackpadIcon
	case battery.Headphones:
		icon = headphonesIcon
	case battery.Other:
	}
	switch reading.Part {
	case battery.Left:
		icon, name, display = earbudIcon, name+" 左耳", "左 "+display
	case battery.Right:
		icon, name, display = earbudIcon, name+" 右耳", "右 "+display
	case battery.Case:
		icon, name, display = batteryCaseIcon, name+" 充电盒", "盒 "+display
	case battery.Whole:
	}
	text := c.Theme().Text
	colors := colorsFor(c.Theme().Dark)
	color := text
	if reading.Charging {
		color = colors.charging
		value += " · 充电中"
	} else if known && reading.Percent <= 20 {
		color = colors.lowBattery
	}
	item := ui.Column(c.Key(reading.ID)).Size(itemWidth, itemHeight).Shrink(0).Gap(2).AlignItems(ui.Center).
		Label(name).Value(value)
	if compact {
		item.Justify(ui.Center)
	}
	if known {
		item.Role(ui.RoleMeter).Range(0, 100, float64(reading.Percent))
	} else {
		item.Role(ui.RoleText).Label(name + " · " + value)
	}
	item.Children(func() {
		ui.Box(c).Size(ringSize, ringSize).Shrink(0).Center().AccessHidden(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				cx, cy := r.X+r.W/2, r.Y+r.H/2
				var ring ui.Path
				ring.Circle(cx, cy, radius)
				if compact && !known {
					ring.Dash(0, 2, 2)
				}
				p.StrokePath(&ring, stroke, text.Alpha(0.19))
				if reading.Percent == 100 {
					p.StrokePath(&ring, stroke, color)
				} else if reading.Percent > 0 {
					var arc ui.Path
					arc.MoveTo(cx, cy-radius)
					steps := int(math.Ceil(float64(reading.Percent) * 0.48))
					for i := 1; i <= steps; i++ {
						angle := 2 * math.Pi * float64(reading.Percent*i) / float64(100*steps)
						arc.LineTo(cx+radius*float32(math.Sin(angle)), cy-radius*float32(math.Cos(angle)))
					}
					p.StrokePath(&arc, stroke, color)
				}
			}).Children(func() {
			ui.Icon(c, icon).Size(iconSize, iconSize).TextColor(text).IgnoreInput(true)
			if reading.Charging {
				ui.Box(c).Absolute().Right(-1).Bottom(0).Size(12, 12).Radius(6).
					Background(lightColors.charging).Border(1, white).Center().IgnoreInput(true).Children(func() {
					ui.Icon(c, chargingIcon).Size(9, 9).TextColor(white)
				})
			}
		})
		if !compact {
			ui.Text(c, display).FontSize(11).FontWeight(600).FontFeatures("tnum").SingleLine().
				TextColor(color).AccessHidden(true).IgnoreInput(true)
		}
	})
}
