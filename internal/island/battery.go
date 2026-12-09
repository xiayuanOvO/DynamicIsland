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
	showOverview := a.expanded && !a.todos.open && !a.clipboard.open && !a.idle.weatherOpen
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
	if a.todos.draft != nil {
		a.todos.open = true
		a.showPanel()
		a.extendHoverGrace()
		return
	}
	a.editingWidgets = false
	a.todos.open = false
	a.todos.leaving = nil
	a.clipboard.open, a.clipboard.confirmClear = false, false
	a.idle.weatherOpen = false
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

func (a *island) batteryWidget(c *ui.Context, size widgetSize, width, height float32) {
	switch size {
	case widgetSizeSmall:
		a.batterySmallCard(c, width, height)
	case widgetSizeLarge:
		a.batteryLargeCard(c, width, height)
	default:
		a.batteryMediumCard(c, width, height)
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

func (a *island) batteryMediumCard(c *ui.Context, width, height float32) {
	card := styleWidgetCard(c, ui.Column(c.Key("battery-medium")).Size(width, height).Shrink(0).
		Padding(10, 14).Justify(ui.Center)).Label("设备电量")
	card.Children(func() {
		if len(a.battery.readings) > 4 {
			ui.ScrollHorizontal(c.Key("battery-medium-scroll")).FillWidth().Height(102).Shrink(0).
				AlignItems(ui.Center).Gap(10).Children(func() {
				for _, reading := range a.battery.readings {
					batteryMediumCell(c, reading)
				}
			})
			return
		}
		ui.Row(c.Key("battery-medium-row")).FillWidth().Justify(ui.SpaceAround).AlignItems(ui.Center).Children(func() {
			for _, reading := range a.battery.readings {
				batteryMediumCell(c, reading)
			}
		})
	})
}

func batteryMediumCell(c *ui.Context, reading battery.Reading) {
	const ringSize, iconSize, stroke float32 = 48, 19, 3.8
	radius := ringSize/2 - 3
	name := batteryDeviceName(reading)
	display, value := "—", "电量未知"
	known := reading.Percent != battery.UnknownPercent
	if known {
		display = fmt.Sprintf("%d%%", reading.Percent)
		value = display
	}
	text := c.Theme().Text
	color := batteryRingColor(reading, known, c.Theme().Dark, text.Alpha(0.42))
	if reading.Charging {
		value += " · 充电中"
	}
	cell := ui.Column(c.Key(reading.ID)).Size(86, 98).Shrink(0).Gap(5).AlignItems(ui.Center).Justify(ui.Center).
		Label(name).Value(value)
	if known {
		cell.Role(ui.RoleMeter).Range(0, 100, float64(reading.Percent))
	} else {
		cell.Role(ui.RoleText).Label(name + " · " + value)
	}
	cell.Children(func() {
		ui.Box(c).Size(ringSize, ringSize).Shrink(0).Center().AccessHidden(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawBatteryRing(p, r, radius, stroke, reading.Percent, known, color, text, false)
			}).Children(func() {
			ui.Icon(c, batteryDeviceIcon(reading)).Size(iconSize, iconSize).TextColor(text).IgnoreInput(true)
			if reading.Charging {
				ui.Box(c).Absolute().Right(0).Bottom(0).Size(15, 15).Radius(7.5).
					Background(lightColors.charging).Border(1.25, white).Center().IgnoreInput(true).Children(func() {
					ui.Icon(c, chargingIcon).Size(8.5, 8.5).TextColor(white)
				})
			}
		})
		ui.Column(c).FillWidth().Gap(1).AlignItems(ui.Center).AccessHidden(true).IgnoreInput(true).Children(func() {
			ui.Text(c, name).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Center).
				FontSize(10.5).FontWeight(500).TextColor(c.Theme().TextMuted)
			ui.Text(c, display).FontSize(12.5).FontWeight(650).FontFeatures("tnum").SingleLine().
				TextColor(text)
		})
	})
}

func (a *island) batterySmallCard(c *ui.Context, width, height float32) {
	card := styleWidgetCard(c, ui.Column(c.Key("battery-small")).Size(width, height).Shrink(0).
		Padding(12, 18).Justify(ui.Center)).Label("设备电量")
	card.Children(func() {
		count := min(len(a.battery.readings), 4)
		if count <= 3 {
			ui.Row(c.Key("battery-small-row")).FillWidth().Justify(ui.SpaceAround).AlignItems(ui.Center).Children(func() {
				for _, reading := range a.battery.readings[:count] {
					batteryCompactGauge(c, reading)
				}
			})
			return
		}
		ui.Column(c.Key("battery-small-grid")).FillWidth().Gap(8).Justify(ui.Center).Children(func() {
			for row := range 2 {
				ui.Row(c.Key(row)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					for col := range 2 {
						idx := row*2 + col
						if idx < count {
							batteryMiniTile(c, a.battery.readings[idx])
						} else {
							ui.Box(c).Grow(1).Height(52).AccessHidden(true)
						}
					}
				})
			}
		})
	})
}

func batteryCompactGauge(c *ui.Context, reading battery.Reading) {
	const ringSize, iconSize, stroke float32 = 50, 19, 4.0
	radius := ringSize/2 - 3.5
	name := batteryDeviceName(reading)
	display, value := "—", "电量未知"
	known := reading.Percent != battery.UnknownPercent
	if known {
		display = fmt.Sprintf("%d%%", reading.Percent)
		value = display
	}
	text := c.Theme().Text
	color := batteryRingColor(reading, known, c.Theme().Dark, text.Alpha(0.42))
	if reading.Charging {
		value += " · 充电中"
	}
	cell := ui.Column(c.Key(reading.ID)).Width(78).Height(112).Shrink(0).Gap(5).AlignItems(ui.Center).Justify(ui.Center).
		Label(name).Value(value)
	if known {
		cell.Role(ui.RoleMeter).Range(0, 100, float64(reading.Percent))
	} else {
		cell.Role(ui.RoleText).Label(name + " · " + value)
	}
	cell.Children(func() {
		ui.Box(c).Size(ringSize, ringSize).Shrink(0).Center().AccessHidden(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawBatteryRing(p, r, radius, stroke, reading.Percent, known, color, text, false)
			}).Children(func() {
			ui.Icon(c, batteryDeviceIcon(reading)).Size(iconSize, iconSize).TextColor(text).IgnoreInput(true)
			if reading.Charging {
				ui.Box(c).Absolute().Right(0).Bottom(0).Size(15, 15).Radius(7.5).
					Background(lightColors.charging).Border(1.25, white).Center().IgnoreInput(true).Children(func() {
					ui.Icon(c, chargingIcon).Size(8.5, 8.5).TextColor(white)
				})
			}
		})
		ui.Column(c).FillWidth().Gap(1).AlignItems(ui.Center).AccessHidden(true).IgnoreInput(true).Children(func() {
			ui.Text(c, name).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Center).
				FontSize(10.5).FontWeight(500).TextColor(c.Theme().TextMuted)
			ui.Text(c, display).FontSize(13).FontWeight(700).FontFeatures("tnum").SingleLine().
				TextColor(text)
		})
	})
}

func batteryMiniTile(c *ui.Context, reading battery.Reading) {
	name := batteryDeviceName(reading)
	display, value := "—", "电量未知"
	known := reading.Percent != battery.UnknownPercent
	if known {
		display = fmt.Sprintf("%d%%", reading.Percent)
		value = display
	}
	text := c.Theme().Text
	color := batteryRingColor(reading, known, c.Theme().Dark, text.Alpha(0.32))
	if reading.Charging {
		value += " · 充电中"
	}
	tile := ui.Column(c.Key(reading.ID)).Grow(1).MinWidth(0).Height(50).Padding(4, 2).
		Gap(5).Justify(ui.Center).
		Label(name).Value(value)
	if known {
		tile.Role(ui.RoleMeter).Range(0, 100, float64(reading.Percent))
	} else {
		tile.Role(ui.RoleText).Label(name + " · " + value)
	}
	tile.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).AccessHidden(true).Children(func() {
			ui.Icon(c, batteryDeviceIcon(reading)).Size(13, 13).Shrink(0).TextColor(text)
			ui.Text(c, name).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(10.5).FontWeight(550).TextColor(c.Theme().TextMuted)
			ui.Text(c, display).Shrink(0).FontSize(11).FontWeight(700).FontFeatures("tnum").TextColor(text)
		})
		pct := float32(0)
		if known {
			pct = float32(reading.Percent) / 100
		}
		ui.Box(c).FillWidth().Height(4).Shrink(0).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, text.Alpha(0.14), 2)
			if pct > 0 {
				fill := ui.Rect{X: r.X, Y: r.Y, W: r.W * min(1, max(0, pct)), H: r.H}
				p.Fill(fill, color, min(2, fill.W/2))
			}
		})
	})
}

func (a *island) batteryLargeCard(c *ui.Context, width, height float32) {
	text := c.Theme().Text
	colors := colorsFor(c.Theme().Dark)
	card := styleWidgetCard(c, ui.Column(c.Key("battery-large")).Size(width, height).Shrink(0).
		Padding(12, 14).Gap(8)).Label("设备电量")
	card.Children(func() {
		ui.Row(c.Key("battery-large-heading")).FillWidth().Height(22).Shrink(0).
			Gap(7).AlignItems(ui.Center).Children(func() {
			widgetHeaderBadge(c, batteryIcon, 12)
			ui.Text(c, "设备电量").Grow(1).SingleLine().FontSize(11.5).FontWeight(650).TextColor(c.Theme().Text)
			ui.Text(c, fmt.Sprintf("%d", len(a.battery.readings))).Shrink(0).Padding(1, 7).Radius(8).
				Background(c.Theme().Text.Alpha(0.07)).FontSize(10.5).FontWeight(600).FontFeatures("tnum").
				TextColor(c.Theme().TextMuted)
		})
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)
		ui.Scroll(c.Key("battery-large-list")).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
			for _, reading := range a.battery.readings {
				known := reading.Percent != battery.UnknownPercent
				display, value := "—", "电量未知"
				if known {
					display = fmt.Sprintf("%d%%", reading.Percent)
					value = display
				}
				barColor := batteryRingColor(reading, known, c.Theme().Dark, text.Alpha(0.25))
				if reading.Charging {
					value += " · 充电中"
				}
				name := batteryDeviceName(reading)
				row := ui.Row(c.Key(reading.ID)).FillWidth().Height(36).Shrink(0).Gap(10).AlignItems(ui.Center).
					Label(name).Value(value)
				if known {
					row.Role(ui.RoleMeter).Range(0, 100, float64(reading.Percent))
				} else {
					row.Role(ui.RoleText).Label(name + " · " + value)
				}
				row.Children(func() {
					ui.Box(c).Size(28, 28).Shrink(0).Center().AccessHidden(true).
						Draw(func(p *ui.Painter, r ui.Rect) {
							drawBatteryRing(p, r, 11.5, 2.2, reading.Percent, known, barColor, text, false)
						}).Children(func() {
						ui.Icon(c, batteryDeviceIcon(reading)).Size(13, 13).TextColor(text).IgnoreInput(true)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(5).AccessHidden(true).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Text(c, name).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(12.5).FontWeight(550).TextColor(text)
							if reading.Charging {
								ui.Icon(c, chargingIcon).Size(11, 11).TextColor(colors.charging)
							}
							ui.Text(c, display).Shrink(0).FontSize(12).FontWeight(650).FontFeatures("tnum").TextColor(barColor)
						})
						pct := float32(0)
						if known {
							pct = float32(reading.Percent) / 100
						}
						ui.Box(c).FillWidth().Height(5).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
							p.Fill(r, text.Alpha(0.12), 2.5)
							if pct > 0 {
								fill := ui.Rect{X: r.X, Y: r.Y, W: r.W * min(1, max(0, pct)), H: r.H}
								p.Fill(fill, barColor, min(2.5, fill.W/2))
							}
						})
					})
				})
			}
		})
	})
}

func drawBatteryRing(p *ui.Painter, r ui.Rect, radius, stroke float32, percent int, known bool, color, text ui.Color, dashUnknown bool) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	var ring ui.Path
	ring.Circle(cx, cy, radius)
	if dashUnknown && !known {
		ring.Dash(0, 2, 2)
	}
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
