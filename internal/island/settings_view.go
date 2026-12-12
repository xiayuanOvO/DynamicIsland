package island

import (
	"fmt"
	"slices"
	"time"

	"dynamicisland/internal/battery"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	settingsPageIdle         = "idle"
	settingsPageMedia        = "media"
	settingsPageClipboard    = "clipboard"
	settingsPageRecord       = "record"
	settingsPageTheme        = "theme"
	settingsPageApp          = "app"
	settingsPageDebug        = "debug"
	settingsSidebarWidth     = 182
	settingsPageInset        = 28
	settingsCardPadX         = 16
	settingsCardRadius       = 12
	settingsControlWidth     = 228
	settingsWideControlWidth = 288
	settingsControlHeight    = 30
	settingsRowHeight        = 46
	cardPreviewInset         = 10
	cardPreviewGap           = 14
)

var settingsPages = [...]struct {
	id, name string
	icon     *ui.SVG
}{
	{settingsPageIdle, "空闲", svg(`<rect x="3" y="6" width="18" height="12" rx="6"/><path d="M9 11v2m6-2v2"/>`)},
	{settingsPageMedia, "媒体", svg(`<path d="M9 18V6l11-3v12M9 9l11-3"/><ellipse cx="6" cy="18" rx="3" ry="2.5"/><ellipse cx="17" cy="15" rx="3" ry="2.5"/>`)},
	{settingsPageClipboard, "剪贴板", clipboardIcon},
	{settingsPageRecord, "录屏", svg(`<rect x="3" y="5" width="18" height="14" rx="3"/><circle cx="12" cy="12" r="3.2" fill="currentColor"/>`)},
	{settingsPageTheme, "主题", svg(`<circle cx="12" cy="12" r="8"/><path d="M12 4v16m0 0a8 8 0 0 0 0-16" fill="currentColor"/>`)},
	{settingsPageApp, "应用", svg(`<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 9h18m-14 5h5m-5 3h9"/>`)},
	{settingsPageDebug, "调试模式", svg(`<path d="M2 12h5l3-9 4 18 3-9h5"/>`)},
}

func settingsCard(c *ui.Context, children func()) {
	dark := c.Theme().Dark
	colors := colorsFor(dark)
	card := ui.Column(c).FillWidth().Shrink(0).
		Radius(settingsCardRadius).
		Background(colors.settingsCard).
		Border(1, colors.settingsCardBorder).
		Clip()
	if !dark {
		card.Shadow(0, 1, 3, 0, ink.Alpha(0.04))
	}
	card.Children(children)
}

func settingsSection(c *ui.Context, label string, children func()) {
	ui.Column(c).FillWidth().Shrink(0).Gap(7).Children(func() {
		ui.Text(c, label).Padding(0, 4).FontSize(11.5).FontWeight(650).
			TextColor(c.Theme().TextMuted).Role(ui.RoleHeading).Level(2)
		settingsCard(c, children)
	})
}

func settingsRow(c *ui.Context) ui.Element {
	return ui.Row(c).FillWidth().MinHeight(settingsRowHeight).
		Padding(7, settingsCardPadX).Shrink(0).Gap(12).AlignItems(ui.Center)
}

func settingsDivider(c *ui.Context) {
	ui.Box(c).AlignSelf(ui.Stretch).Height(1).Margin(0, settingsCardPadX).Shrink(0).
		Background(colorsFor(c.Theme().Dark).hairline)
}

func paintSettingsBrandMark(p *ui.Painter, r ui.Rect, dark bool) {
	pillBg := ui.Hex("#1c1d22")
	eyeColor := white
	if dark {
		pillBg = ui.Hex("#262936")
	}
	p.Fill(r, pillBg, r.H/2)
	eyeW, eyeH := float32(2.2), float32(4.4)
	eyeY := r.Y + (r.H-eyeH)/2
	cx := r.X + r.W/2
	p.Fill(ui.Rect{X: cx - 4.2, Y: eyeY, W: eyeW, H: eyeH}, eyeColor, eyeW/2)
	p.Fill(ui.Rect{X: cx + 2.0, Y: eyeY, W: eyeW, H: eyeH}, eyeColor, eyeW/2)
}

func settingsSidebarGlass(c *ui.Context, el ui.Element, vibrant bool) {
	dark := c.Theme().Dark
	var start, end, glow, sheen ui.Color
	switch {
	case dark && vibrant:
		start, end = ui.Hex("#181b24").Alpha(0.46), ui.Hex("#11131a").Alpha(0.38)
		glow, sheen = white.Alpha(0.05), white.Alpha(0.09)
	case dark:
		start, end = ui.Hex("#191c25"), ui.Hex("#13151c")
		glow, sheen = white.Alpha(0.045), white.Alpha(0.08)
	case vibrant:
		start, end = white.Alpha(0.38), ui.Hex("#eef1f7").Alpha(0.24)
		glow, sheen = white.Alpha(0.32), white.Alpha(0.65)
	default:
		start, end = ui.Hex("#eff2f7"), ui.Hex("#e5e9f1")
		glow, sheen = white.Alpha(0.45), white.Alpha(0.75)
	}
	el.Gradient(start, end, 170).Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.15, Y: 0.04}, Radius: r.H * 0.72,
			Stops: []ui.GradientStop{
				{Color: glow, At: 0},
				{Color: ui.Transparent, At: 1},
			},
		}, 0)
		for y := r.Y; y < r.Y+r.H; y += 128 {
			for x := r.X; x < r.X+r.W; x += 128 {
				p.Image(grain, ui.Rect{X: x, Y: y, W: 128, H: 128}, ui.Contain)
			}
		}
		// Subtle vertical specular highlight along the inner right glass edge.
		p.Fill(ui.Rect{X: r.X + r.W - 1, Y: r.Y, W: 1, H: r.H}, sheen, 0)
	})
}

func (a *island) settingsView(c *ui.Context) {
	defer measurePerformance().finish("构建/设置")
	settingsTheme := settingsThemes[a.resolvedTheme()]
	c.SetTheme(settingsTheme)
	vibrant := c.Vibrancy()
	if vibrant {
		c.Root().Background(ui.Transparent)
	} else {
		c.Root().Background(settingsTheme.Background)
	}
	if a.settingsPage == "" {
		a.settingsPage = settingsPageIdle
	}
	if a.updates.announcement != "" {
		c.Announce(a.updates.announcement)
		a.updates.announcement = ""
	}

	titleBar := c.TitleBar()
	ui.Row(c.Key("settings")).Fill().AlignItems(ui.Stretch).Children(func() {
		sidebarWrap := ui.Column(c.Key("settings-sidebar-wrap")).Width(settingsSidebarWidth).FillHeight().Shrink(0)
		settingsSidebarGlass(c, sidebarWrap, vibrant)
		sidebarWrap.Children(func() {
			brandTop := float32(20)
			if titleBar.Bottom > 0 {
				ui.Box(c.Key("settings-sidebar-drag")).FillWidth().Height(titleBar.Bottom).Shrink(0).DragWindow()
				brandTop = 12
			}
			ui.Row(c.Key("settings-brand")).FillWidth().Shrink(0).Padding(brandTop, 16, 12).Gap(9).AlignItems(ui.Center).DragWindow().Children(func() {
				dark := c.Theme().Dark
				ui.Box(c).Size(24, 13).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
					paintSettingsBrandMark(p, r, dark)
				})
				ui.Text(c, "灵动岛").FontSize(14.5).FontWeight(700).TextColor(c.Theme().Text).SingleLine()
			})
			ui.Sidebar(c.Key("settings-sidebar"), &a.settingsPage, func() {
				for _, page := range settingsPages {
					ui.SidebarItem(c, page.id, page.icon, page.name).Height(36).Radius(9).Cursor(ui.CursorPointer)
				}
			}).FillWidth().Grow(1).Padding(4, 10, 18).Gap(3).
				Background(ui.Transparent).Label("设置分类")
		})
		if a.settingsPage != settingsPageIdle {
			a.citySearch.open = false
		}
		if a.settingsPage != settingsPageClipboard {
			a.clipboard.editingShortcut, a.clipboard.shortcutProblem = false, ""
		}
		if a.settingsPage != settingsPageRecord {
			a.recording.editingShortcut, a.recording.shortcutProblem = false, ""
		}
		if a.settingsPage != settingsPageApp {
			a.editingHotkey, a.hotkeyProblem = false, ""
			a.openAtLoginErr = ""
			a.appLogErr = ""
		}
		if a.settingsPage != settingsPageDebug {
			a.performanceLogErr = ""
		}
		ui.Box(c).Width(1).Shrink(0).FillHeight().Background(c.Theme().Border)
		ui.Column(c.Key("settings-content")).Grow(1).FillHeight().MinWidth(0).Background(settingsTheme.Background).Children(func() {
			ui.Box(c.Key("settings-content-drag")).FillWidth().Height(max(titleBar.Height, 20)).Shrink(0).DragWindow()
			changed := false
			ui.Scroll(c.Key(a.settingsPage)).FillWidth().Grow(1).MinHeight(0).Padding(2, settingsPageInset, 24).Gap(18).Children(func() {
				switch a.settingsPage {
				case settingsPageIdle:
					settingsSection(c.Key("idle-display-settings"), "显示项目", func() { changed = a.idleDisplaySettings(c) })
					settingsSection(c.Key("idle-weather-settings"), "天气", func() {
						if a.weatherSettings(c) {
							changed = true
						}
						settingsDivider(c)
						settingsRow(c.Key("weather-source-settings")).Children(func() {
							const label = "天气源"
							ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
							if ui.Segmented(c.Key("weather-source"), &a.settings.WeatherSource, "Open-Meteo", "wttr.in").
								FillEqually().Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label(label).Changed() {
								a.idle.refresh.stop()
								changed = true
							}
						})
						settingsDivider(c)
						settingsRow(c.Key("tomorrow-rain-alert-settings")).Children(func() {
							const label = "明日有雨提醒"
							ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
							if ui.Switch(c.Key("tomorrow-rain-alert"), &a.settings.TomorrowRainAlert).Label(label).Changed() {
								changed = true
								if a.settings.TomorrowRainAlert {
									a.maybeTriggerRainAlert(c.Now())
								}
							}
						})
					})
					settingsSection(c.Key("idle-battery-settings"), "电量", func() {
						settingsRow(c.Key("low-battery-alert-settings")).Children(func() {
							const label = "蓝牙低电量提醒"
							ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
							if ui.Switch(c.Key("low-battery-alert"), &a.settings.LowBatteryAlert).Label(label).Changed() {
								changed = true
							}
						})
					})
				case settingsPageMedia:
					changed = a.mediaSettings(c)
				case settingsPageClipboard:
					settingsSection(c.Key("clipboard-settings"), "剪贴板历史", func() { a.clipboardSettings(c) })
				case settingsPageRecord:
					if a.recordSettings(c) {
						changed = true
					}
				case settingsPageTheme:
					if a.themeSettings(c) {
						changed = true
					}
				case settingsPageApp:
					settingsSection(c.Key("app-general-settings"), "通用", func() {
						settingsRow(c.Key("launch-at-login-settings")).Children(func() {
							const label = "开机启动"
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, label).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
								if a.openAtLoginErr != "" {
									ui.Text(c, a.openAtLoginErr).FontSize(11).TextColor(colorsFor(c.Theme().Dark).problem)
								}
							})
							if ui.Switch(c.Key("open-at-login"), &a.openAtLogin).Label(label).Changed() {
								a.applyOpenAtLogin(a.openAtLogin)
							}
						})
						settingsDivider(c)
						if a.displaySettings(c) {
							changed = true
						}
						if supportsFullscreenHiding {
							settingsDivider(c)
							settingsRow(c.Key("fullscreen-settings")).Children(func() {
								const label = "全屏时隐藏灵动岛"
								ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
								if ui.Switch(c.Key("hide-in-fullscreen"), &a.settings.HideInFullscreen).Label(label).Changed() {
									changed = true
									if a.win != nil {
										a.win.Update(a.syncFullscreenVisibility)
									}
								}
							})
						}
						settingsDivider(c)
						a.toggleShortcutSettings(c)
					})
					settingsSection(c.Key("app-about-settings"), "关于与维护", func() {
						settingsRow(c.Key("update-settings")).Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Text(c, "软件更新").FontSize(13).TextColor(c.Theme().Text)
								if version := mygo.App.Version(); version != "" {
									ui.Text(c, "版本 "+version).FontSize(11).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
								}
							})
							a.updateControl(c)
						})
						settingsDivider(c)
						appLogs.settings(c.Key("app-log"), "运行日志", &a.appLogErr)
					})
				case settingsPageDebug:
					a.appDebugSettings(c)
				}
			})
			if changed {
				a.settingsSaveAt = c.Now().Add(300 * time.Millisecond)
				if a.win != nil {
					a.win.Invalidate()
				}
			}
			if !a.settingsSaveAt.IsZero() {
				if remaining := a.settingsSaveAt.Sub(c.Now()); remaining > 0 {
					c.After(remaining)
				} else {
					a.saveSettings()
				}
			}
			if a.settingsSaveFailed {
				ui.Text(c, "设置保存失败").Padding(6, settingsPageInset, 12).FontSize(12).TextColor(colorsFor(c.Theme().Dark).lowBattery)
			}
		})
	})
}

func (a *island) themeSettings(c *ui.Context) bool {
	changed := false
	settingsSection(c.Key("theme-settings"), "外观", func() {
		ui.Column(c).FillWidth().Padding(16, settingsCardPadX, 14).Children(func() {
			seg := ui.SegmentedBase(c.Key("appearance"), &a.settings.Theme, 3)
			seg.Track.Row().FillWidth().Gap(12).Label("外观").Children(func() {
				for i, item := range []struct {
					label string
					mode  int
				}{
					{"浅色", themeLight},
					{"深色", themeDark},
					{"跟随系统", themeSystem},
				} {
					selected := a.settings.Theme == item.mode
					card := seg.Segment(i).Column().Grow(1).MinWidth(0).Gap(8).
						AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(item.label)
					card.Children(func() {
						borderColor := ink.Alpha(0.12)
						if c.Theme().Dark {
							borderColor = white.Alpha(0.14)
						}
						borderWidth := float32(1)
						if selected {
							borderColor = c.Theme().Accent
							borderWidth = 2
						} else if card.Hovered() {
							borderColor = c.Theme().TextMuted.Alpha(0.55)
						}
						ui.Box(c).FillWidth().Height(76).Radius(9).
							Draw(func(p *ui.Painter, r ui.Rect) {
								paintThemeThumbnail(p, r, item.mode, borderColor, borderWidth)
							})
						labelColor := c.Theme().TextMuted
						weight := 500
						if selected {
							labelColor = c.Theme().Text
							weight = 650
						}
						ui.Text(c, item.label).FontSize(12).FontWeight(weight).
							TextColor(labelColor).SingleLine().AccessHidden(true)
					})
				}
			})
			if seg.Track.Changed() {
				changed = true
				if a.settingsWindow != nil {
					a.applyTheme()
				}
				c.AnimationFrame()
			}
		})
	})
	settingsSection(c.Key("stage-rail-settings"), "导航栏", func() {
		if a.stageRailSettings(c) {
			changed = true
		}
	})
	return changed
}

func paintThemeThumbnail(p *ui.Painter, r ui.Rect, mode int, borderColor ui.Color, borderWidth float32) {
	const radius = float32(9)
	drawHalf := func(bounds ui.Rect, dark bool) {
		bg := ui.Hex("#eef0f4")
		cardBg := white
		cardLine := ui.Hex("#0f172a").Alpha(0.10)
		barBg := ui.Hex("#0f172a").Alpha(0.12)
		if dark {
			bg = ui.Hex("#13161d")
			cardBg = ui.Hex("#1e222d")
			cardLine = white.Alpha(0.10)
			barBg = white.Alpha(0.14)
		}
		p.Fill(bounds, bg, 0)
		// Mini panel card inside thumbnail.
		panelW := r.W * 0.68
		panelH := r.H * 0.44
		panelX := r.X + (r.W-panelW)/2
		panelY := r.Y + r.H*0.38
		p.Fill(ui.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}, cardBg, 6)
		p.Stroke(ui.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}, cardLine, 6, 1)
		// Subtle content skeleton bars inside mini card.
		p.Fill(ui.Rect{X: panelX + 8, Y: panelY + 8, W: panelW * 0.42, H: 4}, barBg, 2)
		p.Fill(ui.Rect{X: panelX + 8, Y: panelY + 16, W: panelW * 0.64, H: 3.5}, barBg.Alpha(0.65), 1.75)
		p.Fill(ui.Rect{X: panelX + 8, Y: panelY + 23, W: panelW * 0.34, H: 3.5}, barBg.Alpha(0.5), 1.75)
	}

	p.Clip(r, radius, func() {
		switch mode {
		case themeLight:
			drawHalf(r, false)
		case themeDark:
			drawHalf(r, true)
		default:
			mid := r.X + r.W/2
			left := ui.Rect{X: r.X, Y: r.Y, W: r.W / 2, H: r.H}
			right := ui.Rect{X: mid, Y: r.Y, W: r.W - r.W/2, H: r.H}
			p.Clip(left, 0, func() { drawHalf(r, false) })
			p.Clip(right, 0, func() { drawHalf(r, true) })
			p.Fill(ui.Rect{X: mid - 0.5, Y: r.Y, W: 1, H: r.H}, ui.Hex("#808490").Alpha(0.35), 0)
		}

		// Floating mini Dynamic Island capsule at top center.
		pillW, pillH := float32(42), float32(12)
		pill := ui.Rect{X: r.X + (r.W-pillW)/2, Y: r.Y + 9, W: pillW, H: pillH}
		pillBg := ui.Hex("#18191e")
		if mode == themeLight {
			pillBg = white
			p.Fill(pill, pillBg, pillH/2)
			p.Stroke(pill, ink.Alpha(0.14), pillH/2, 1)
			p.Fill(ui.Rect{X: pill.X + 9, Y: pill.Y + 4, W: 2, H: 4}, ui.Hex("#2e3038"), 1)
			p.Fill(ui.Rect{X: pill.X + 13.5, Y: pill.Y + 4, W: 2, H: 4}, ui.Hex("#2e3038"), 1)
			p.Fill(ui.Rect{X: pill.X + pillW - 11, Y: pill.Y + 4.5, W: 6, H: 3}, accent, 1.5)
		} else {
			p.Fill(pill, pillBg, pillH/2)
			p.Stroke(pill, white.Alpha(0.14), pillH/2, 1)
			p.Fill(ui.Rect{X: pill.X + 9, Y: pill.Y + 4, W: 2, H: 4}, white, 1)
			p.Fill(ui.Rect{X: pill.X + 13.5, Y: pill.Y + 4, W: 2, H: 4}, white, 1)
			p.Fill(ui.Rect{X: pill.X + pillW - 11, Y: pill.Y + 4.5, W: 6, H: 3}, ui.Hex("#3b82f6"), 1.5)
		}
	})

	inset := borderWidth / 2
	p.Stroke(ui.Rect{
		X: r.X + inset, Y: r.Y + inset,
		W: r.W - borderWidth, H: r.H - borderWidth,
	}, borderColor, max(0, radius-inset), borderWidth)
}

func (a *island) mediaSettings(c *ui.Context) bool {
	changed := false
	settingsSection(c.Key("music-card-settings"), "音乐卡片", func() {
		ui.Column(c.Key("card-preview-area")).FillWidth().Padding(14, settingsCardPadX, 12).Children(func() {
			ui.Column(c.Key("card-preview")).FillWidth().
				Radius(10).Background(colorsFor(c.Theme().Dark).mediaPreview).
				Border(1, colorsFor(c.Theme().Dark).hairline).Clip().Label("音乐卡片预览").
				Children(func() { a.mediaCardPreview(c) })
		})
		settingsDivider(c)
		settingsRow(c.Key("compact-media-style")).Children(func() {
			ui.Text(c, "收起样式").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Segmented(c.Key("compact-media-mode"), &a.settings.CompactMediaStyle, "律动", "歌词").
				FillEqually().Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label("播放收起样式").Changed() {
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("cover-style")).Children(func() {
			ui.Text(c, "封面样式").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Segmented(c.Key("cover-mode"), &a.settings.CoverStyle, "方形", "黑胶").
				FillEqually().Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label("封面样式").Changed() {
				changed = true
			}
		})
	})
	settingsSection(c.Key("lyrics-settings"), "歌词", func() {
		settingsRow(c.Key("lyric-settings")).Children(func() {
			const label = "显示桌面歌词"
			ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
			shown := !a.settings.HideLyricOverlay
			if ui.Switch(c.Key("show-lyrics"), &shown).Label(label).Changed() {
				a.settings.HideLyricOverlay = !shown
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("lyric-translation-settings")).Children(func() {
			const label = "显示翻译歌词"
			ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
			if ui.Switch(c.Key("show-lyric-translation"), &a.settings.ShowLyricTranslation).Label(label).Changed() {
				changed = true
			}
		})
		if !a.settings.HideLyricOverlay {
			style := &a.settings.LyricStyle
			settingsDivider(c)
			settingsRow(c.Key("lyric-size-settings")).Children(func() {
				ui.Text(c, "歌词字号").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				ui.Row(c).Width(settingsControlWidth).Gap(10).AlignItems(ui.Center).Children(func() {
					size := float64(style.fontSize())
					if ui.Slider(c.Key("lyric-font-size"), &size, lyricMinFontSize, lyricMaxFontSize).
						Step(1).Grow(1).Height(24).Label("歌词字号").Changed() {
						style.FontSize = int(size)
						changed = true
					}
					ui.Text(c, fmt.Sprint(style.fontSize())).Width(28).FontSize(12).FontFeatures("tnum").
						TextAlign(ui.End).TextColor(c.Theme().TextMuted).AccessHidden(true)
				})
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-lines-settings")).Children(func() {
				ui.Text(c, "歌词行数").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				ui.Row(c).Width(settingsControlWidth).Gap(10).AlignItems(ui.Center).Children(func() {
					count := float64(a.settings.lyricLines())
					if ui.Slider(c.Key("lyric-line-count"), &count, lyricMinLines, lyricMaxLines).
						Step(1).Grow(1).Height(24).Label("歌词行数").Changed() {
						a.settings.LyricLineCount = int(count)
						changed = true
					}
					ui.Text(c, fmt.Sprint(a.settings.lyricLines())).Width(28).FontSize(12).FontFeatures("tnum").
						TextAlign(ui.End).TextColor(c.Theme().TextMuted).AccessHidden(true)
				})
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-gap-settings")).Children(func() {
				ui.Text(c, "歌词间距").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				ui.Row(c).Width(settingsControlWidth).Gap(10).AlignItems(ui.Center).Children(func() {
					gap := float64(a.settings.lyricGap())
					if ui.Slider(c.Key("lyric-gap"), &gap, lyricMinGap, lyricMaxGap).
						Step(1).Grow(1).Height(24).Label("歌词间距").Changed() {
						v := int(gap)
						a.settings.LyricGap = &v
						changed = true
					}
					ui.Text(c, fmt.Sprint(a.settings.lyricGap())).Width(28).FontSize(12).FontFeatures("tnum").
						TextAlign(ui.End).TextColor(c.Theme().TextMuted).AccessHidden(true)
				})
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-color-settings")).Children(func() {
				ui.Text(c, "歌词高亮颜色").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				color := style.highlightColor()
				if color != white && ui.Button(c.Key("reset-lyric-color"), "恢复默认").Height(settingsControlHeight).FontSize(12).
					Label("恢复默认歌词颜色").Clicked() {
					style.Color, color = nil, white
					changed = true
				}
				if ui.ColorWell(c.Key("lyric-highlight-color"), &color).Height(settingsControlHeight).Label("歌词高亮颜色").Changed() {
					style.Color = &color
					changed = true
				}
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-transition-settings")).Children(func() {
				ui.Text(c, "歌词过渡").Grow(1).FontSize(13).TextColor(c.Theme().Text)
				if ui.Segmented(c.Key("lyric-transition"), &a.settings.LyricTransition, "上移", "淡入", "缩放", "关闭").
					FillEqually().Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label("歌词过渡").Changed() {
					changed = true
				}
			})
		}
		if a.usesPlaybackLyrics() {
			settingsDivider(c)
			a.lyricOffsetSettings(c)
		}
		settingsDivider(c)
		settingsRow(c.Key("lyric-cache")).Children(func() {
			lyrics := &a.lyrics
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, "歌词缓存").FontSize(13).TextColor(c.Theme().Text)
				if lyrics.cacheClearErr != nil {
					ui.Text(c, "清理失败，可重试").FontSize(11).TextColor(colorsFor(c.Theme().Dark).lowBattery)
				}
			})
			const bytesPerMB = 1_000_000
			size := fmt.Sprintf("%.2f MB", float64(lyrics.cacheBytes)/bytesPerMB)
			if lyrics.cacheSizeErr != nil {
				size = "无法读取大小"
			} else if lyrics.cacheBytes > 0 && lyrics.cacheBytes < bytesPerMB/100 {
				size = "< 0.01 MB"
			}
			ui.Text(c, size).FontSize(12).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
			if ui.Button(c.Key("clear-lyric-cache"), "清理缓存").Height(settingsControlHeight).FontSize(12).
				Disabled(lyrics.cacheBytes == 0 && lyrics.cacheSizeErr == nil && lyrics.cacheClearErr == nil).Clicked() {
				lyrics.cacheVersion++
				active := lyrics.cache[lyrics.song]
				active.autoOffset = 0
				lyrics.alignment = lyricAlignment{}
				clear(lyrics.cache)
				if len(active.lines) > 0 {
					lyrics.cache[lyrics.song] = active
				}
				lyrics.cacheClearErr = lyrics.diskCache.Clear()
				a.refreshLyricCacheSize()
				if lyrics.cacheClearErr != nil {
					c.Announce("歌词缓存清理失败，可重试")
				} else {
					c.Announce("歌词缓存已清理")
				}
			}
		})
	})
	settingsSection(c.Key("wave-color-settings"), "律动效果", func() {
		settingsRow(c.Key("wave-effect-settings")).Children(func() {
			ui.Text(c, "样式").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Segmented(c.Key("wave-effect"), &a.settings.WaveEffect, "默认", "峰值", "流体").
				FillEqually().Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label("律动效果").Changed() {
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("wave-frame-rate")).Children(func() {
			ui.Text(c, "帧率").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
			selected := waveFrameRateLabels[slices.Index(waveFrameRates, a.settings.WaveFPS)]
			if ui.Select(c.Key("wave-fps"), &selected, waveFrameRateLabels).
				Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label("律动帧率").Changed() {
				a.settings.WaveFPS = waveFrameRates[slices.Index(waveFrameRateLabels, selected)]
				a.invalidatePlayer()
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("rim-glow-settings")).Children(func() {
			ui.Text(c, "边框").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Segmented(c.Key("rim-glow"), &a.settings.RimGlow, "律动", "流光", "歌词律动", "渐变波", "关闭").
				Width(settingsWideControlWidth).Height(settingsControlHeight).FontSize(12).Label("边框").Changed() {
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("wave-settings")).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "颜色").FontSize(13).SingleLine().Shrink(0).TextColor(c.Theme().Text)
				ui.Box(c.Key("wave-preview")).Size(44, 24).Shrink(0).Radius(6).
					Background(colorsFor(c.Theme().Dark).mediaPreview).
					Border(1, colorsFor(c.Theme().Dark).hairline).Label("律动预览").
					Draw(func(p *ui.Painter, r ui.Rect) {
						inner := ui.Rect{X: r.X + 4, Y: r.Y + 2, W: r.W - 8, H: r.H - 4}
						levels := [...]float32{0.16, 0.38, 0.62, 0.52, 0.60, 0.40, 0.14}
						paintMediaBars(p, inner, levels[:], 1, 1, a.settings.waveColor(a.media.artworkColor, c.Theme().Dark))
					})
			})
			if ui.Segmented(c.Key("wave-mode"), &a.settings.Mode, "默认", "自定义", "跟随海报").
				FillEqually().Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label("律动配色模式").Changed() {
				changed = true
			}
		})
		if a.settings.Mode == waveCustom {
			settingsDivider(c)
			ui.Column(c).FillWidth().Padding(12, settingsCardPadX, 14).Children(func() {
				if ui.ColorPicker(c.Key("wave-color"), &a.settings.Color).FillWidth().Label("自定义律动柱颜色").Changed() {
					changed = true
				}
			})
		}
	})
	return changed
}

func (a *island) appDebugSettings(c *ui.Context) {
	settingsSection(c.Key("debug-settings"), "通用", func() {
		settingsRow(c.Key("debug-mode")).Children(func() {
			const label = "开启调试模式"
			ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true).IgnoreInput(true)
			if ui.Switch(c.Key("debug-switch"), &a.debugMode).Label(label).Changed() {
				if !a.debugMode {
					setPerformanceLogging(false)
					a.performanceLogErr = ""
				}
				a.showPerformanceMonitor(a.debugMode)
			}
		})
	})
	if !a.debugMode {
		return
	}
	settingsSection(c.Key("debug-performance"), "性能", func() {
		settingsRow(c.Key("monitor-settings")).Children(func() {
			const label = "显示性能监控悬浮窗"
			ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true).IgnoreInput(true)
			visible := a.monitor != nil
			if ui.Switch(c.Key("monitor-switch"), &visible).Label(label).Changed() {
				a.showPerformanceMonitor(visible)
			}
		})
		settingsDivider(c)
		performanceLogs.settings(c.Key("performance-log"), "性能日志", &a.performanceLogErr)
	})
	settingsSection(c.Key("debug-alerts"), "提醒测试", func() {
		settingsRow(c.Key("debug-low-battery")).Children(func() {
			ui.Text(c, "蓝牙低电量提醒").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Button(c.Key("trigger-debug-low-battery"), "模拟触发").Height(settingsControlHeight).FontSize(12).Clicked() {
				mock := battery.Reading{ID: "debug-mouse", Name: "测试鼠标", Kind: battery.Mouse, Percent: 5}
				a.showCapsuleAlert(capsuleAlertLowBattery, mock, c.Now())
				if a.battery.notifyLow != nil {
					a.battery.notifyLow(mock)
				} else {
					notice := mygo.NewNotification(mygo.NotificationOptions{
						ID: "battery-debug", Group: "battery",
						Title: mock.Name + " 电量低",
						Body:  "剩余电量 5%",
					})
					go func() { _ = notice.Show() }()
				}
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("debug-tomorrow-rain")).Children(func() {
			ui.Text(c, "明日有雨提醒").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Button(c.Key("trigger-debug-rain"), "模拟显示").Height(settingsControlHeight).FontSize(12).Clicked() {
				a.showCapsuleAlert(capsuleAlertTomorrowRain, battery.Reading{}, c.Now())
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("debug-todo-reminder")).Children(func() {
			ui.Text(c, "待办到期提醒").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Button(c.Key("trigger-debug-todo"), "模拟提醒").Height(settingsControlHeight).FontSize(12).Clicked() {
				now := c.Now()
				a.showTodoCapsuleAlert(todoItem{
					ID:          "debug-todo",
					Title:       "提交周报",
					Due:         now.Add(15 * time.Minute),
					LeadMinutes: 15,
				}, now)
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("debug-reset")).Children(func() {
			ui.Text(c, "调试状态").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Button(c.Key("reset-debug-state"), "重置").Height(settingsControlHeight).FontSize(12).Clicked() {
				a.clearAllCapsuleAlerts()
				a.resetAlertState()
				a.idle.weather.rainDates = nil
				a.idle.forecastUntil = time.Time{}
				a.idle.refresh.stop()
			}
		})
	})
}
