package island

import (
	"fmt"
	"time"

	"dynamicisland/internal/battery"
	"github.com/egoist/mygo/ui"
)

const (
	stageStatusHeight = 46
	stageMainHeight   = 164
	stageFooterHeight = 36
)

func (a *island) stageAvailable(id panelWidgetID) bool {
	switch id {
	case widgetMedia:
		return a.media.track.Title != ""
	case widgetClipboard:
		return a.clipboard.Recording
	case widgetTodo:
		return true
	default:
		return false
	}
}

func (a *island) resolvedStage() panelWidgetID {
	if a.activeStage != "" && a.stageAvailable(a.activeStage) {
		return a.activeStage
	}
	if a.media.track.Title != "" {
		return widgetMedia
	}
	return widgetTodo
}

func (a *island) stageStatusStripHeight() int {
	if len(a.battery.readings) > 0 || a.idle.weather.condition != "" {
		return stageStatusHeight
	}
	return 0
}

func (a *island) stageOverviewHeight() int {
	return panelHeaderHeight + a.stageStatusStripHeight() + stageMainHeight + stageFooterHeight
}

func (a *island) idleCapsuleHitItem(localX float32) idleItemID {
	items := a.settings.idleItems()
	base, batteries := a.idleCapsuleMetrics(items)
	targetWidth := max(compactHeight, base+batteries*idleBatteryStep)
	minimumWidth := max(compactHeight, base)
	innerWidth := max(float32(compactHeight), a.shownFrame.width-2*a.notchEarWidth())
	available := min(float32(targetWidth), max(float32(minimumWidth), innerWidth))
	batteries = min(batteries, int((available-float32(base))/idleBatteryStep))
	contentWidth := float32(base + batteries*idleBatteryStep)
	width := max(compactHeight, contentWidth)
	left := max(0, (innerWidth-available)/2) + available - width
	x := left + (width-contentWidth)/2 + idleCapsulePadding
	if a.shownFrame.notch > 0.001 {
		x += a.notchEarWidth()
	}

	for _, item := range items {
		if item.Hidden {
			continue
		}
		var itemW float32
		switch item.ID {
		case idleItemWeather:
			if a.idle.weather.condition == "" {
				continue
			}
			itemW = float32(idleItemSpecs[item.ID].width)
		case idleItemBattery:
			if batteries == 0 {
				continue
			}
			itemW = float32(batteries*idleBatteryStep - idleCapsuleGap)
		default:
			itemW = float32(idleItemSpecs[item.ID].width)
		}
		if localX >= x-2 && localX <= x+itemW+2 {
			return item.ID
		}
		x += itemW + idleCapsuleGap
	}
	return ""
}

func (a *island) openFromCapsuleClick(localX float32) {
	switch a.mode() {
	case islandModePlayback:
		a.activeStage = widgetMedia
		a.setExpanded(true)
	case islandModeTodo:
		a.activeStage = widgetTodo
		a.setExpanded(true)
	default:
		if a.idleCapsuleHitItem(localX) == idleItemWeather && a.idle.weather.condition != "" {
			a.openWeather()
			return
		}
		if a.media.track.Title != "" {
			a.activeStage = widgetMedia
		} else {
			a.activeStage = widgetTodo
		}
		a.setExpanded(true)
	}
}

func (a *island) extendHoverGrace() {
	a.leaveSince = time.Now().Add(800 * time.Millisecond)
}

func (a *island) stageBody(c *ui.Context, frame islandFrame) bool {
	opacity := frame.content
	todo, clipboard, weather := frame.todo, frame.clipboard, frame.weather
	if c.Preferences().ReduceMotion {
		todo, clipboard, weather = 0, 0, 0
		if a.todos.open {
			todo = 1
		}
		if a.clipboard.open {
			clipboard = 1
		}
		if a.idle.weatherOpen {
			weather = 1
		}
	}
	if !a.clipboard.Recording {
		clipboard = 0
	}
	progress := max(todo, clipboard, weather)
	overviewOpacity := 1 - animationPhase(progress, 0, panelCardPreviewEnd)

	body := ui.Column(c.Key("body")).Width(panelWidth-2).Shrink(0).
		Opacity(opacity).Translate(0, 10*(1-opacity)).IgnoreInput(!a.expanded || opacity < 0.80)

	showWave := false
	body.Children(func() {
		if progress > panelCardPreviewEnd {
			detailOpacity := animationPhase(progress, panelCardPreviewEnd, panelCardDetailEnd)
			switch {
			case a.todos.open || todo >= max(clipboard, weather):
				detailH := float32(a.todos.detailHeight())
				if todo == 1 && frame.open == 1 {
					detailH = frame.height - panelHeaderHeight
				}
				ui.Column(c.Key("todo-detail")).FillWidth().Height(detailH).Shrink(0).
					Opacity(detailOpacity).IgnoreInput(!a.todos.open || progress < panelCardInputStart).
					Children(func() { a.todoView(c, frame) })
			case a.clipboard.open || clipboard >= weather:
				interactive := a.expanded && opacity >= 0.80 && a.clipboard.open && progress >= panelCardInputStart
				ui.Column(c.Key("clipboard-detail")).FillWidth().Height(clipboardPanelHeight).Shrink(0).
					Opacity(detailOpacity).IgnoreInput(!interactive).
					Children(func() { a.clipboardView(c, interactive, writeClipboardEntry) })
			default:
				ui.Column(c.Key("weather-detail")).FillWidth().Height(weatherDetailHeight).Shrink(0).
					Label("天气卡片").Opacity(detailOpacity).IgnoreInput(!a.idle.weatherOpen || progress < panelCardInputStart).
					Children(func() { a.weatherDetailView(c) })
			}
			return
		}

		if statusH := a.stageStatusStripHeight(); statusH > 0 {
			ui.Box(c.Key("stage-status-wrap")).FillWidth().Height(float32(statusH)).Shrink(0).
				Opacity(overviewOpacity).IgnoreInput(progress > 0).Children(func() {
				a.stageStatusStrip(c)
			})
		}

		stage := a.resolvedStage()
		ui.Box(c.Key("stage-main")).FillWidth().Height(stageMainHeight).Shrink(0).
			Opacity(overviewOpacity).IgnoreInput(progress > 0).Children(func() {
			switch stage {
			case widgetMedia:
				showWave = a.mediaWidget(c, widgetSizeMedium, panelBodyWidth, stageMainHeight) && opacity > 0
			case widgetClipboard:
				a.clipboardPreviewCardWithSize(c, stageMainHeight, 1, widgetSizeMedium, writeClipboardEntry)
			default:
				a.todoPreviewWithSize(c, stageMainHeight, 1, widgetSizeMedium)
			}
		})

		ui.Box(c.Key("stage-footer-wrap")).FillWidth().Height(stageFooterHeight).Shrink(0).
			Opacity(overviewOpacity).IgnoreInput(progress > 0).Children(func() {
			a.stageIconRail(c)
		})
	})
	return showWave
}

func (a *island) stageStatusStrip(c *ui.Context) {
	colors := colorsFor(c.Theme().Dark)
	text := c.Theme().Text
	mutedText := c.Theme().TextMuted

	ui.Row(c.Key("stage-status-strip")).Fill().Padding(0, 20).Gap(12).AlignItems(ui.Center).
		DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, colors.hairline, 0)
		}).Children(func() {
		if len(a.battery.readings) > 0 {
			ui.ScrollHorizontal(c.Key("stage-batteries")).Grow(1).MinWidth(0).Height(30).Scrollbars(false).
				Gap(12).AlignItems(ui.Center).Label("设备电量").Children(func() {
				for _, reading := range a.battery.readings {
					stageBatteryPill(c, reading)
				}
			})
		} else {
			ui.Box(c).Grow(1)
		}

		if a.idle.weather.condition != "" {
			w := a.idle.weather
			high, low, hasRange := a.weatherTodayRange(c.Now())
			btn := ui.ButtonBase(c.Key("stage-weather")).Row().Height(30).Shrink(0).
				Padding(0, 8).Gap(6).Radius(8).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Label("查看天气详情")
			if btn.Hovered() {
				btn.Background(colors.cardHover)
			}
			btn.Children(func() {
				if w.icon != nil {
					ui.Image(c, weatherSurfaceIcon(c, w.icon)).Size(17, 17).Shrink(0).Fit(ui.Contain)
				}
				ui.Text(c, fmt.Sprintf("%d°", w.temperature)).FontSize(13.5).FontWeight(700).FontFeatures("tnum").
					SingleLine().TextColor(text)
				ui.Text(c, w.condition).FontSize(11.5).FontWeight(550).SingleLine().TextColor(mutedText)
				if hasRange {
					ui.Text(c, fmt.Sprintf("%d°/%d°", high, low)).FontSize(10.5).FontFeatures("tnum").
						SingleLine().TextColor(mutedText.Alpha(0.8))
				}
			})
			if btn.Clicked() {
				a.openWeather()
			}
		}
	})
}

func stageBatteryPill(c *ui.Context, reading battery.Reading) {
	known := reading.Percent != battery.UnknownPercent
	display, value := "—", "电量未知"
	if known {
		display = fmt.Sprintf("%d%%", reading.Percent)
		value = display
	}
	if reading.Charging {
		value += " · 充电中"
	}
	text := c.Theme().Text
	color := batteryRingColor(reading, known, c.Theme().Dark, text.Alpha(0.35))
	item := ui.Row(c.Key(reading.ID)).Shrink(0).Gap(5).AlignItems(ui.Center).Label(batteryDeviceName(reading)).Value(value)
	if known {
		item.Role(ui.RoleMeter).Range(0, 100, float64(reading.Percent))
	} else {
		item.Role(ui.RoleText).Label(batteryDeviceName(reading) + " · " + value)
	}
	item.Children(func() {
		ui.Box(c).Size(22, 22).Shrink(0).Center().AccessHidden(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawBatteryRing(p, r, 8.8, 2.1, reading.Percent, known, color, text, false)
			}).Children(func() {
			ui.Icon(c, batteryDeviceIcon(reading)).Size(10.5, 10.5).TextColor(text).IgnoreInput(true)
			if reading.Charging {
				ui.Box(c).Absolute().Right(-1).Bottom(-1).Size(10, 10).Radius(5).
					Background(lightColors.charging).Border(1, white).Center().IgnoreInput(true).Children(func() {
					ui.Icon(c, chargingIcon).Size(6.5, 6.5).TextColor(white)
				})
			}
		})
		ui.Text(c, display).FontSize(11.5).FontWeight(650).FontFeatures("tnum").SingleLine().TextColor(text).AccessHidden(true)
	})
}

func (a *island) stageIconRail(c *ui.Context) {
	colors := colorsFor(c.Theme().Dark)
	active := a.resolvedStage()
	stages := []struct {
		id    panelWidgetID
		label string
		icon  *ui.SVG
	}{
		{widgetMedia, "媒体", mediaIcon},
		{widgetTodo, "待办", todoIcon},
		{widgetClipboard, "剪贴板", clipboardIcon},
	}

	ui.Row(c.Key("overview-footer")).Fill().Justify(ui.Center).AlignItems(ui.Center).Gap(8).
		DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, colors.hairline, 0)
		}).Children(func() {
		for _, item := range stages {
			if !a.stageAvailable(item.id) {
				continue
			}
			isActive := active == item.id
			btn := ui.ButtonBase(c.Key("stage-icon-"+string(item.id))).Size(34, 26).Shrink(0).
				Radius(7).Center().Cursor(ui.CursorPointer).Label(item.label)
			if isActive {
				btn.Background(c.Theme().Accent.Alpha(0.14)).TextColor(c.Theme().Accent)
			} else {
				btn.TextColor(c.Theme().TextMuted)
				if btn.Hovered() {
					btn.Background(colors.cardHover).TextColor(c.Theme().Text)
				}
			}
			btn.Children(func() {
				ui.Icon(c, item.icon).Size(14, 14)
			})
			if btn.Clicked() {
				a.activeStage = item.id
				a.extendHoverGrace()
			}
		}

		ui.Box(c).Size(1, 12).Shrink(0).Margin(0, 2).Background(colors.hairline)

		settingsBtn := ui.ButtonBase(c.Key("open-settings")).Size(28, 26).Shrink(0).
			Radius(7).Center().TextColor(c.Theme().TextMuted).Cursor(ui.CursorPointer).Label("设置")
		if settingsBtn.Hovered() {
			settingsBtn.Background(colors.cardHover).TextColor(c.Theme().Text)
		}
		settingsBtn.Children(func() {
			ui.Icon(c, settingsIcon).Size(14, 14)
		})
		if settingsBtn.Clicked() {
			a.openSettings()
		}
	})
}
