package island

import (
	"fmt"
	"strings"
	"time"

	"dynamicisland/internal/battery"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

const (
	stageMainHeight   = 156
	stageFooterHeight = 34
	stageRightWidth   = 204
	stageSplitGap     = 14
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

func (a *island) stageHasRightColumn() bool {
	return len(a.battery.readings) > 0 || a.idle.weather.condition != ""
}

func (a *island) stageOverviewHeight() int {
	return panelHeaderHeight + stageMainHeight + stageFooterHeight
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

		hasRight := a.stageHasRightColumn()
		stage := a.resolvedStage()
		ui.Row(c.Key("stage-split")).FillWidth().Height(stageMainHeight).Shrink(0).
			Padding(4, 18, 2).Gap(stageSplitGap).AlignItems(ui.Stretch).
			Opacity(overviewOpacity).IgnoreInput(progress > 0).Children(func() {
			ui.Box(c.Key("stage-left")).Grow(1).MinWidth(0).FillHeight().Clip().Children(func() {
				switch stage {
				case widgetMedia:
					showWave = a.stageMediaPanel(c, opacity > 0)
				case widgetClipboard:
					a.stageClipboardPanel(c)
				default:
					a.stageTodoPanel(c)
				}
			})
			if hasRight {
				ui.Column(c.Key("stage-right")).Width(stageRightWidth).Shrink(0).FillHeight().
					Justify(ui.SpaceBetween).Gap(6).Children(func() {
					a.stageRightColumn(c)
				})
			}
		})

		ui.Box(c.Key("stage-footer-wrap")).FillWidth().Height(stageFooterHeight).Shrink(0).
			Opacity(overviewOpacity).IgnoreInput(progress > 0).Children(func() {
			a.stageIconRail(c)
		})
	})
	return showWave
}

func (a *island) stageMediaPanel(c *ui.Context, visible bool) bool {
	m := &a.media
	s := a.settings
	track := m.track
	source := track.Source
	var control func(nowplaying.Action, float64)
	var onOpen func()
	if !a.widgetDrag.active() && !a.widgetDrag.suppressClick && !a.editingWidgets {
		control = func(action nowplaying.Action, position float64) {
			a.requestMedia(nowplaying.Command{Action: action, Source: source, Position: position})
		}
		if strings.TrimSpace(source) != "" {
			onOpen = a.openMediaSource
		}
	}

	var position float64
	if !track.IsNetEase() || track.HasPosition() {
		position = track.Elapsed(c.Now())
	}
	duration := track.Duration
	if duration <= 0 && m.catalogDuration > 0 {
		duration = m.catalogDuration
		position = min(position, duration)
	}
	if m.action == nowplaying.Seek {
		position = m.scrub
	} else if m.pending.Action == nowplaying.Seek {
		position = m.pending.Position
	}
	if control != nil && track.Playing && a.expanded {
		c.After(200 * time.Millisecond)
	}
	fraction := float32(0)
	if duration > 0 {
		fraction = float32(position / duration)
	}
	large := s.MediaCardStyle == mediaCardLargeCover

	panel := ui.Column(c.Key("media")).Fill().Padding(6, 4, 4).Justify(ui.SpaceBetween).Label("媒体卡片")
	panel.Children(func() {
		ui.Row(c.Key("track")).FillWidth().Height(74).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
			m.coverButton(c.Key("cover"), 72, onOpen)
			ui.Column(c.Key("metadata")).Grow(1).MinWidth(0).Height(72).Justify(ui.SpaceBetween).Clip().Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					ui.Text(c, track.Title).FillWidth().SingleLine().Ellipsis("…").
						FontSize(14.5).FontWeight(700).TextColor(c.Theme().Text)
					if track.Artist != "" {
						ui.Text(c, track.Artist).FillWidth().SingleLine().Ellipsis("…").
							FontSize(11.5).TextColor(c.Theme().TextMuted)
					}
				})
				ui.Row(c.Key("controls")).FillWidth().Height(32).Gap(8).AlignItems(ui.Center).Children(func() {
					if iconButton(c.Key("previous"), previousIcon, "上一首").Size(26, 26).Radius(13).
						Disabled(!track.Previous || m.action != "").Clicked() && control != nil {
						control(nowplaying.Previous, 0)
					}
					if mediaPlayButton(c, track.Playing, 30).
						Disabled(!track.Toggle || m.action != "").Clicked() && control != nil {
						control(nowplaying.Toggle, 0)
					}
					if iconButton(c.Key("next"), nextIcon, "下一首").Size(26, 26).Radius(13).
						Disabled(!track.Next || m.action != "").Clicked() && control != nil {
						control(nowplaying.Next, 0)
					}
				})
			})
		})

		ui.Column(c.Key("progress")).FillWidth().Gap(2).Children(func() {
			var wave ui.Element
			if control != nil && track.CanSeek() {
				if !m.scrubbing {
					m.scrub = position
				}
				wave = ui.SliderBase(c.Key("seek"), &m.scrub, 0, track.Duration).
					Cursor(ui.CursorPointer).Label("播放进度").Disabled(m.action != "" || !a.expanded)
				changed := wave.Changed()
				button, pressed := wave.PressedButton()
				held := pressed && button == 0
				if m.scrubbing || changed {
					position = m.scrub
					if !held {
						control(nowplaying.Seek, position)
					}
					m.scrubbing = held
				}
			} else {
				wave = ui.Box(c.Key("waveform"))
				m.scrubbing = false
			}
			waveH := float32(26)
			if large {
				waveH = 14
			}
			wave.FillWidth().Height(waveH).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				color := s.waveColor(m.artworkColor, c.Theme().Dark)
				if large {
					bar := ui.Rect{X: r.X, Y: r.Y + (r.H-4)/2, W: r.W, H: 4}
					p.Fill(bar, p.Theme().Text.Alpha(0.14), 2)
					bar.W *= min(1, max(0, fraction))
					p.Fill(bar, color.Alpha(0.94), min(2, bar.W/2))
				} else {
					paintMediaBars(p, r, m.wave[:], 1, fraction, color)
				}
			})
			ui.Row(c.Key("times")).FillWidth().Height(14).Shrink(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, mediaTime(position)).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				ui.Box(c).Grow(1)
				if duration > 0 {
					ui.Text(c, mediaTime(duration)).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				}
			})
		})
	})
	return !large && visible
}

func (a *island) stageTodoPanel(c *ui.Context) {
	colors := colorsFor(c.Theme().Dark)
	card := ui.ButtonBase(c.Key("todo-card")).Column().Fill().Padding(6, 6, 4).Gap(6).
		Radius(12).Cursor(ui.CursorPointer).Label("查看待办事项")
	if card.Hovered() {
		card.Background(colors.cardHover)
	}
	quickAdded := false
	pendingCount := 0
	for _, item := range a.todos.items {
		if item.Done {
			break
		}
		pendingCount++
	}
	card.Children(func() {
		ui.Row(c.Key("todo-preview-heading")).FillWidth().Height(22).Shrink(0).
			Gap(6).AlignItems(ui.Center).Children(func() {
			widgetHeaderBadge(c, todoIcon, 13)
			ui.Text(c, "待办事项").SingleLine().FontSize(12).FontWeight(650).TextColor(c.Theme().TextMuted)
			if pendingCount > 0 {
				ui.Text(c, fmt.Sprintf("%d", pendingCount)).Shrink(0).FontSize(11).FontWeight(700).FontFeatures("tnum").
					TextColor(c.Theme().Accent)
			}
			ui.Box(c).Grow(1)
			if iconButton(c.Key("quick-add-todo"), plusIcon, "新建待办").Size(22, 22).Radius(6).
				Disabled(a.todos.loadFailed).Clicked() {
				quickAdded = true
				a.openNewTodo(c.Now())
			}
		})
		if pendingCount == 0 {
			ui.Box(c).FillWidth().Grow(1).Center().Children(func() {
				ui.Text(c, "暂无待办").FontSize(12).TextColor(c.Theme().TextMuted)
			})
			return
		}
		ui.Scroll(c.Key("todo-preview-list")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			for _, item := range a.todos.items {
				if item.Done {
					break
				}
				ui.Row(c.Key(item.ID)).FillWidth().Height(30).Shrink(0).Gap(7).AlignItems(ui.Center).Children(func() {
					done := item.Done
					if ui.Checkbox(c.Key("done"), &done, "").Label("完成状态 " + item.Title).Changed() {
						item.Done = done
						if ok, nextDue := a.changeTodoAt(item, false, c.Now()); ok && !nextDue.IsZero() {
							c.Toast("已完成，下次：" + formatTodoNextDue(nextDue, c.Now()))
						}
					}
					ui.Text(c, item.Title).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").
						FontSize(12.5).FontWeight(550).TextColor(c.Theme().Text)
					if !item.Due.IsZero() {
						dueText := item.Due.Local().Format("15:04")
						if item.overdue(c.Now()) {
							ui.Text(c, dueText).Shrink(0).Padding(1, 6).Radius(6).
								Background(colors.problem.Alpha(0.16)).FontSize(9.5).FontWeight(650).FontFeatures("tnum").
								TextColor(colors.problem)
						} else {
							ui.Text(c, dueText).Shrink(0).FontSize(10).FontWeight(500).FontFeatures("tnum").
								TextColor(c.Theme().TextMuted)
						}
					}
				})
			}
		})
	})
	if card.Clicked() && !quickAdded {
		a.openTodos()
	}
}

func (a *island) stageClipboardPanel(c *ui.Context) {
	history := &a.clipboard
	if !history.previewLoaded && history.store != nil {
		a.refreshClipboardPreview()
	}
	colors := colorsFor(c.Theme().Dark)
	card := ui.Column(c.Key("clipboard-card")).Fill().Padding(6, 6, 4).Gap(6).Radius(12)
	if card.Hovered() {
		card.Background(colors.cardHover)
	}
	card.Children(func() {
		heading := ui.ButtonBase(c.Key("clipboard-preview-heading")).Row().FillWidth().Height(22).Shrink(0).
			Gap(6).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Label("查看剪贴板历史")
		heading.Children(func() {
			widgetHeaderBadge(c, clipboardIcon, 13)
			ui.Text(c, "剪贴板历史").SingleLine().FontSize(12).FontWeight(650).TextColor(c.Theme().TextMuted)
		})
		if heading.Clicked() {
			a.openClipboard(false)
		}
		if len(history.preview) == 0 {
			empty := ui.ButtonBase(c.Key("clipboard-preview-empty")).FillWidth().Grow(1).Center().
				Cursor(ui.CursorPointer).Label("查看剪贴板历史")
			empty.Children(func() {
				ui.Text(c, "暂无记录").FontSize(12).TextColor(c.Theme().TextMuted)
			})
			if empty.Clicked() {
				a.openClipboard(false)
			}
			return
		}
		ui.Scroll(c.Key("clipboard-preview-list")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			for i, entry := range history.preview {
				if i >= clipboardPreviewRows {
					break
				}
				text := entry.Preview
				if entry.Width != 0 && text == "" {
					text = "图片"
				}
				item := ui.ButtonBase(c.Key(entry.ID)).Row().FillWidth().Height(30).Shrink(0).
					Padding(0, 6).Gap(7).AlignItems(ui.Center).Radius(7).Cursor(ui.CursorPointer).
					Label("复制 " + text)
				if item.Hovered() {
					item.Background(colors.pillHover)
				}
				item.Children(func() {
					ui.Text(c, text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").
						FontSize(12).FontWeight(500).TextColor(c.Theme().Text)
					if !entry.CopiedAt.IsZero() {
						ui.Text(c, entry.CopiedAt.Local().Format("15:04")).Shrink(0).
							FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
					}
				})
				if item.Clicked() {
					a.useClipboardEntry(c, entry, false, writeClipboardEntry)
				}
			}
		})
	})
}

func (a *island) stageRightColumn(c *ui.Context) {
	colors := colorsFor(c.Theme().Dark)
	text := c.Theme().Text
	mutedText := c.Theme().TextMuted
	hasWeather := a.idle.weather.condition != ""
	hasBattery := len(a.battery.readings) > 0

	if hasWeather {
		w := a.idle.weather
		cityName, located := a.weatherLocationLabel()
		high, low, hasRange := a.weatherTodayRange(c.Now())
		weatherBtn := ui.ButtonBase(c.Key("stage-weather")).Column().FillWidth().
			Padding(6, 10).Radius(12).Gap(2).Justify(ui.Center).
			Cursor(ui.CursorPointer).Label("查看天气详情")
		if !hasBattery {
			weatherBtn.Grow(1)
		} else {
			weatherBtn.Height(72).Shrink(0)
		}
		if weatherBtn.Hovered() {
			weatherBtn.Background(colors.cardHover)
		}
		weatherBtn.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).Gap(3).AlignItems(ui.Center).Children(func() {
					ui.Text(c, cityName).SingleLine().Ellipsis("…").FontSize(11.5).FontWeight(650).TextColor(mutedText)
					if located {
						ui.Icon(c, locationArrowIcon).Size(9.5, 9.5).Shrink(0).TextColor(c.Theme().Accent)
					}
				})
				if w.icon != nil {
					ui.Image(c, weatherSurfaceIcon(c, w.icon)).Size(20, 20).Shrink(0).Fit(ui.Contain)
				}
				ui.Text(c, fmt.Sprintf("%d°", w.temperature)).FontSize(26).FontWeight(350).FontFeatures("tnum").
					SingleLine().TextColor(text)
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, w.condition).SingleLine().Ellipsis("…").FontSize(11).FontWeight(600).TextColor(text.Alpha(0.85))
				ui.Box(c).Grow(1)
				if hasRange {
					ui.Text(c, fmt.Sprintf("%d° / %d°", high, low)).SingleLine().
						FontSize(10.5).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
				}
			})
		})
		if weatherBtn.Clicked() {
			a.openWeather()
		}
	}

	if hasBattery {
		wrap := ui.Box(c.Key("stage-batteries")).FillWidth().Padding(2, 6).Label("设备电量")
		if !hasWeather {
			wrap.Grow(1).Center()
		} else {
			wrap.Height(68).Shrink(0).Center()
		}
		wrap.Children(func() {
			if len(a.battery.readings) > 3 {
				ui.ScrollHorizontal(c.Key("stage-battery-scroll")).FillWidth().Height(62).Scrollbars(false).
					Gap(8).AlignItems(ui.Center).Children(func() {
					for _, reading := range a.battery.readings {
						stageRightBatteryGauge(c, reading)
					}
				})
				return
			}
			ui.Row(c.Key("stage-battery-row")).FillWidth().Justify(ui.SpaceAround).AlignItems(ui.Center).Children(func() {
				for _, reading := range a.battery.readings {
					stageRightBatteryGauge(c, reading)
				}
			})
		})
	}
}

func stageRightBatteryGauge(c *ui.Context, reading battery.Reading) {
	const ringSize, iconSize, stroke float32 = 38, 15, 3.2
	radius := ringSize/2 - 2.8
	name := batteryDeviceName(reading)
	display, value := "—", "电量未知"
	known := reading.Percent != battery.UnknownPercent
	if known {
		display = fmt.Sprintf("%d%%", reading.Percent)
		value = display
	}
	if reading.Charging {
		value += " · 充电中"
	}
	text := c.Theme().Text
	color := batteryRingColor(reading, known, c.Theme().Dark, text.Alpha(0.35))
	item := ui.Column(c.Key(reading.ID)).Width(54).Height(60).Shrink(0).Gap(4).
		AlignItems(ui.Center).Justify(ui.Center).Label(name).Value(value)
	if known {
		item.Role(ui.RoleMeter).Range(0, 100, float64(reading.Percent))
	} else {
		item.Role(ui.RoleText).Label(name + " · " + value)
	}
	item.Children(func() {
		ui.Box(c).Size(ringSize, ringSize).Shrink(0).Center().AccessHidden(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawBatteryRing(p, r, radius, stroke, reading.Percent, known, color, text, false)
			}).Children(func() {
			ui.Icon(c, batteryDeviceIcon(reading)).Size(iconSize, iconSize).TextColor(text).IgnoreInput(true)
			if reading.Charging {
				ui.Box(c).Absolute().Right(-1).Bottom(-1).Size(13, 13).Radius(6.5).
					Background(lightColors.charging).Border(1.25, white).Center().IgnoreInput(true).Children(func() {
					ui.Icon(c, chargingIcon).Size(7.5, 7.5).TextColor(white)
				})
			}
		})
		ui.Text(c, display).FontSize(11).FontWeight(650).FontFeatures("tnum").SingleLine().
			TextColor(text).AccessHidden(true)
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
		Children(func() {
		for _, item := range stages {
			if !a.stageAvailable(item.id) {
				continue
			}
			isActive := active == item.id
			btn := ui.ButtonBase(c.Key("stage-icon-"+string(item.id))).Size(34, 24).Shrink(0).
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

		settingsBtn := ui.ButtonBase(c.Key("open-settings")).Size(28, 24).Shrink(0).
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
