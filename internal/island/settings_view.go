package island

import (
	"fmt"
	"time"

	"dynamicisland/internal/battery"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	settingsPageIdle      = "idle"
	settingsPageMedia     = "media"
	settingsPageClipboard = "clipboard"
	settingsPageRecord    = "record"
	settingsPageTheme     = "theme"
	settingsPageApp       = "app"
	settingsSidebarWidth  = 164
	settingsPageInset     = 28
	settingsControlWidth  = 226
	settingsRowHeight     = 48
	cardPreviewInset      = 10
	cardPreviewGap        = 14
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
}

func settingsCard(c *ui.Context, children func()) {
	colors := colorsFor(c.Theme().Dark)
	ui.Column(c).FillWidth().Shrink(0).
		DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, colors.hairline, 0)
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, colors.hairline, 0)
		}).Children(children)
}

func settingsSection(c *ui.Context, label string, children func()) {
	ui.Column(c).FillWidth().Shrink(0).Gap(8).Children(func() {
		ui.Text(c, label).FontSize(11.5).FontWeight(650).TextColor(c.Theme().TextMuted).Role(ui.RoleHeading).Level(2)
		settingsCard(c, children)
	})
}

func settingsRow(c *ui.Context) ui.Element {
	return ui.Row(c).FillWidth().Height(settingsRowHeight).Shrink(0).Gap(12).AlignItems(ui.Center)
}

func settingsDivider(c *ui.Context) {
	ui.Box(c).AlignSelf(ui.Stretch).Height(1).Shrink(0).Background(colorsFor(c.Theme().Dark).hairline)
}

func (a *island) settingsView(c *ui.Context) {
	settingsTheme := settingsThemes[a.resolvedTheme()]
	c.SetTheme(settingsTheme)
	c.Root().Background(settingsTheme.Background)
	if a.settingsPage == "" {
		a.settingsPage = settingsPageIdle
	}
	if a.updates.announcement != "" {
		c.Announce(a.updates.announcement)
		a.updates.announcement = ""
	}

	ui.Row(c.Key("settings")).Fill().AlignItems(ui.Stretch).Children(func() {
		ui.Column(c.Key("settings-sidebar-wrap")).Width(settingsSidebarWidth).FillHeight().Shrink(0).
			Background(colorsFor(c.Theme().Dark).sidebar).Children(func() {
			ui.Row(c.Key("settings-brand")).FillWidth().Shrink(0).Padding(22, 18, 10).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(9, 9).Shrink(0).Radius(4.5).Background(c.Theme().Accent)
				ui.Text(c, "灵动岛").FontSize(14).FontWeight(700).TextColor(c.Theme().Text).SingleLine()
			})
			ui.Sidebar(c.Key("settings-sidebar"), &a.settingsPage, func() {
				for _, page := range settingsPages {
					ui.SidebarItem(c, page.id, page.icon, page.name).Height(38).Radius(10).Cursor(ui.CursorPointer)
				}
			}).FillWidth().Grow(1).Padding(6, 12, 18).Gap(4).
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
			a.showLogs, a.logClearErr = false, ""
		}
		ui.Box(c).Width(1).Shrink(0).FillHeight().Background(c.Theme().Border)
		ui.Column(c.Key("settings-content")).Grow(1).FillHeight().MinWidth(0).Children(func() {
			for _, page := range settingsPages {
				if page.id == a.settingsPage {
					ui.Row(c.Key("settings-page-header")).FillWidth().Shrink(0).
						Padding(22, settingsPageInset, 16).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(28, 28).Shrink(0).Radius(8).Center().
							Background(c.Theme().Accent.Alpha(0.14)).Children(func() {
							ui.Icon(c, page.icon).Size(15, 15).TextColor(c.Theme().Accent)
						})
						ui.Text(c.Key("settings-page-title"), page.name).
							FontSize(21).FontWeight(700).TextColor(c.Theme().Text).Role(ui.RoleHeading).Level(1)
					})
					break
				}
			}
			changed := false
			ui.Scroll(c.Key(a.settingsPage)).FillWidth().Grow(1).MinHeight(0).Padding(0, settingsPageInset, 20).Gap(16).Children(func() {
				switch a.settingsPage {
				case settingsPageIdle:
					settingsSection(c.Key("idle-display-settings"), "显示项目", func() { changed = a.idleDisplaySettings(c) })
					settingsCard(c.Key("idle-weather-settings"), func() {
						if a.weatherSettings(c) {
							changed = true
						}
						settingsDivider(c)
						settingsRow(c.Key("weather-source-settings")).Children(func() {
							const label = "天气源"
							ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
							if ui.Segmented(c.Key("weather-source"), &a.settings.WeatherSource, "Open-Meteo", "wttr.in").
								FillEqually().Width(settingsControlWidth).Height(32).FontSize(12).Label(label).Changed() {
								a.idle.refreshAt = time.Time{}
								changed = true
							}
						})
					})
					settingsCard(c.Key("idle-battery-settings"), func() {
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
					settingsCard(c.Key("clipboard-settings"), func() { a.clipboardSettings(c) })
				case settingsPageRecord:
					if a.recordSettings(c) {
						changed = true
					}
				case settingsPageTheme:
					settingsCard(c.Key("theme-settings"), func() {
						settingsRow(c).Children(func() {
							const label = "外观"
							ui.Text(c, label).Grow(1).FontSize(13).AccessHidden(true)
							if ui.Segmented(c.Key("appearance"), &a.settings.Theme, "浅色", "深色", "跟随系统").
								FillEqually().Width(246).Height(36).FontSize(12).Label(label).Changed() {
								changed = true
								if a.settingsWindow != nil {
									a.applyTheme()
								}
								c.AnimationFrame()
							}
						})
					})
				case settingsPageApp:
					settingsCard(c.Key("app-settings"), func() {
						settingsRow(c.Key("launch-at-login-settings")).Children(func() {
							const label = "开机启动"
							ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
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
						settingsDivider(c)
						if supportsFullscreenHiding {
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
							settingsDivider(c)
						}
						a.toggleShortcutSettings(c)
						settingsDivider(c)
						settingsRow(c.Key("update-settings")).Children(func() {
							ui.Column(c).Grow(1).Gap(1).Children(func() {
								ui.Text(c, "软件更新").FontSize(13).TextColor(c.Theme().Text)
								if version := mygo.App.Version(); version != "" {
									ver := ui.ButtonBase(c.Key("app-version")).Row().AlignSelf(ui.Start).Justify(ui.Start).AlignItems(ui.Center).
										Label("版本 " + version)
									ver.Children(func() {
										ui.Text(c, "版本 "+version).FontSize(11).TextColor(c.Theme().TextMuted)
									})
									if ver.Clicked() {
										now := c.Now()
										if now.Sub(a.versionClickAt) > 2*time.Second {
											a.versionClicks = 0
										}
										a.versionClickAt = now
										a.versionClicks++
										if a.versionClicks >= 5 {
											a.debugUnlocked = true
											a.versionClicks = 0
										}
									}
								}
							})
							a.updateControl(c)
						})
						settingsDivider(c)
						a.appLogSettings(c)
					})
					if a.debugUnlocked {
						a.appDebugSettings(c)
					}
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

func (a *island) mediaSettings(c *ui.Context) bool {
	changed := false
	settingsSection(c.Key("music-card-settings"), "音乐卡片", func() {
		settingsRow(c.Key("compact-media-style")).Children(func() {
			ui.Text(c, "收起样式").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Segmented(c.Key("compact-media-mode"), &a.settings.CompactMediaStyle, "律动", "歌词", "歌词律动").
				FillEqually().Width(settingsControlWidth).Height(30).FontSize(12).Label("播放收起样式").Changed() {
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("cover-style")).Children(func() {
			ui.Text(c, "封面样式").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Segmented(c.Key("cover-mode"), &a.settings.CoverStyle, "方形", "黑胶").
				FillEqually().Width(settingsControlWidth).Height(30).FontSize(12).Label("封面样式").Changed() {
				changed = true
			}
		})
		ui.Column(c.Key("card-preview-area")).FillWidth().Padding(8, 0, cardPreviewGap).Children(func() {
			ui.Column(c.Key("card-preview")).FillWidth().
				Radius(12).Background(colorsFor(c.Theme().Dark).mediaPreview).
				Border(1, colorsFor(c.Theme().Dark).hairline).Clip().Label("音乐卡片预览").
				Children(func() { a.mediaCardPreview(c) })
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
		if !a.settings.HideLyricOverlay {
			style := &a.settings.LyricStyle
			settingsDivider(c)
			settingsRow(c.Key("lyric-translation-settings")).Children(func() {
				const label = "显示翻译歌词"
				ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				if ui.Switch(c.Key("show-lyric-translation"), &a.settings.ShowLyricTranslation).Label(label).Changed() {
					changed = true
				}
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-size-settings")).Children(func() {
				ui.Text(c, "歌词字号").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				ui.Row(c).Width(settingsControlWidth).Gap(8).AlignItems(ui.Center).Children(func() {
					size := float64(style.fontSize())
					if ui.Slider(c.Key("lyric-font-size"), &size, lyricMinFontSize, lyricMaxFontSize).
						Step(1).Grow(1).Height(24).Label("歌词字号").Changed() {
						style.FontSize = int(size)
						changed = true
					}
					ui.Text(c, fmt.Sprint(style.fontSize())).Width(20).FontSize(12).TextAlign(ui.End).TextColor(c.Theme().TextMuted).AccessHidden(true)
				})
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-lines-settings")).Children(func() {
				ui.Text(c, "歌词行数").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				ui.Row(c).Width(settingsControlWidth).Gap(8).AlignItems(ui.Center).Children(func() {
					count := float64(a.settings.lyricLines())
					if ui.Slider(c.Key("lyric-line-count"), &count, lyricMinLines, lyricMaxLines).
						Step(1).Grow(1).Height(24).Label("歌词行数").Changed() {
						a.settings.LyricLineCount = int(count)
						changed = true
					}
					ui.Text(c, fmt.Sprint(a.settings.lyricLines())).Width(28).FontSize(12).TextAlign(ui.End).TextColor(c.Theme().TextMuted).AccessHidden(true)
				})
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-gap-settings")).Children(func() {
				ui.Text(c, "歌词间距").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				ui.Row(c).Width(settingsControlWidth).Gap(8).AlignItems(ui.Center).Children(func() {
					gap := float64(a.settings.lyricGap())
					if ui.Slider(c.Key("lyric-gap"), &gap, lyricMinGap, lyricMaxGap).
						Step(1).Grow(1).Height(24).Label("歌词间距").Changed() {
						v := int(gap)
						a.settings.LyricGap = &v
						changed = true
					}
					ui.Text(c, fmt.Sprint(a.settings.lyricGap())).Width(28).FontSize(12).TextAlign(ui.End).TextColor(c.Theme().TextMuted).AccessHidden(true)
				})
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-color-settings")).Children(func() {
				ui.Text(c, "歌词高亮颜色").Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
				color := style.highlightColor()
				if color != white && ui.Button(c.Key("reset-lyric-color"), "恢复默认").Height(36).FontSize(12).
					Label("恢复默认歌词颜色").Clicked() {
					style.Color, color = nil, white
					changed = true
				}
				if ui.ColorWell(c.Key("lyric-highlight-color"), &color).Height(36).Label("歌词高亮颜色").Changed() {
					style.Color = &color
					changed = true
				}
			})
			settingsDivider(c)
			settingsRow(c.Key("lyric-transition-settings")).Children(func() {
				ui.Text(c, "歌词过渡").Grow(1).FontSize(13).TextColor(c.Theme().Text)
				if ui.Segmented(c.Key("lyric-transition"), &a.settings.LyricTransition, "上移", "淡入", "缩放", "关闭").
					FillEqually().Width(settingsControlWidth).Height(36).FontSize(12).Label("歌词过渡").Changed() {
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
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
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
			ui.Text(c, size).FontSize(12).TextColor(c.Theme().TextMuted)
			if ui.Button(c.Key("clear-lyric-cache"), "清理缓存").Height(40).FontSize(12).
				Disabled(lyrics.cacheBytes == 0 && lyrics.cacheSizeErr == nil && lyrics.cacheClearErr == nil).Clicked() {
				lyrics.cacheVersion++
				active := lyrics.cache[lyrics.song]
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
				FillEqually().Width(settingsControlWidth).Height(30).FontSize(12).Label("律动效果").Changed() {
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("rim-glow-settings")).Children(func() {
			ui.Text(c, "边框流光").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Segmented(c.Key("rim-glow"), &a.settings.RimGlow, "律动", "流光", "关闭").
				FillEqually().Width(settingsControlWidth).Height(30).FontSize(12).Label("边框流光").Changed() {
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("wave-settings")).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "颜色").FontSize(13).SingleLine().Shrink(0).TextColor(c.Theme().Text)
				ui.Box(c.Key("wave-preview")).Size(38, 22).Shrink(0).Label("律动预览").
					Draw(func(p *ui.Painter, r ui.Rect) {
						levels := [...]float32{0.16, 0.38, 0.62, 0.52, 0.60, 0.40, 0.14}
						paintMediaBars(p, r, levels[:], 1, 1, a.settings.waveColor(a.media.artworkColor, c.Theme().Dark))
					})
			})
			if ui.Segmented(c.Key("wave-mode"), &a.settings.Mode, "默认", "自定义", "跟随海报").
				FillEqually().Width(settingsControlWidth).Height(30).FontSize(12).Label("律动配色模式").Changed() {
				changed = true
			}
		})
		if a.settings.Mode == waveCustom {
			settingsDivider(c)
			ui.Column(c).FillWidth().Padding(10, 14, 14).Children(func() {
				if ui.ColorPicker(c.Key("wave-color"), &a.settings.Color).FillWidth().Label("自定义律动柱颜色").Changed() {
					changed = true
				}
			})
		}
	})
	return changed
}

func (a *island) appDebugSettings(c *ui.Context) {
	settingsSection(c.Key("debug-settings"), "调试", func() {
		settingsRow(c.Key("debug-low-battery")).Children(func() {
			ui.Text(c, "蓝牙低电量提醒").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Button(c.Key("trigger-debug-low-battery"), "模拟触发").Height(34).FontSize(12).Clicked() {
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
			if ui.Button(c.Key("trigger-debug-rain"), "模拟显示").Height(34).FontSize(12).Clicked() {
				a.showCapsuleAlert(capsuleAlertTomorrowRain, battery.Reading{}, c.Now())
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("debug-todo-reminder")).Children(func() {
			ui.Text(c, "待办到期提醒").Grow(1).FontSize(13).TextColor(c.Theme().Text)
			if ui.Button(c.Key("trigger-debug-todo"), "模拟提醒").Height(34).FontSize(12).Clicked() {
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
			if ui.Button(c.Key("reset-debug-state"), "重置").Height(34).FontSize(12).Clicked() {
				a.clearCapsuleAlert()
				a.battery.notifiedLow = nil
				a.idle.rainAlertDate = ""
				a.idle.weather.rainDates = nil
				a.idle.forecastUntil = time.Time{}
				a.idle.refreshAt = time.Time{}
			}
		})
	})
}
