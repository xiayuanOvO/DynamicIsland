package island

import (
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

var (
	playerMoreIcon     = svg(`<path d="M5 12h.01M12 12h.01M19 12h.01" stroke-width="3.4"/>`)
	playerPreviousIcon = svg(`<path d="M12 6v12l-9-6zM21 6v12l-9-6z" fill="currentColor"/>`)
	playerNextIcon     = svg(`<path d="M3 6v12l9-6zM12 6v12l9-6z" fill="currentColor"/>`)
)

func playerButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c).Size(44, 44).Radius(22).Center().Shrink(0).Cursor(ui.CursorPointer).Label(label).TextColor(white)
	if b.Hovered() {
		b.Background(white.Alpha(0.12))
	}
	if b.Pressed() {
		b.Scale(0.94, 0.94)
	}
	b.Children(func() { ui.Icon(c, icon).Size(24, 24) })
	return b
}

func playerPopup(panel ui.Element) ui.Element {
	return panel.Radius(14).Background(ui.Hex("#202024").Alpha(0.96)).Border(1, white.Alpha(0.12))
}

func (p *fullscreenPlayer) transport(c *ui.Context, a *island, width float32, inline bool) {
	if p.opacity <= 0 || c.WindowHidden() {
		return
	}
	m := &a.media
	track := m.track

	control := func(action nowplaying.Action, position float64) {
		a.requestMedia(nowplaying.Command{Action: action, Position: position, Source: track.Source})
	}
	bar := ui.Column(c.Key("transport")).Width(width).Gap(4).AlignItems(ui.Center).Opacity(p.opacity)
	if !inline {
		w, h := c.Size()
		bar.Absolute().Bottom(min(36, h*0.035)).Left((w - width) / 2)
	}
	bar.Children(func() {
		position, duration := m.playbackProgress(c, true)
		if duration > 0 {
			ui.Box(c.Key("timeline")).FillWidth().Height(38).Children(func() {
				var bar ui.Element
				if track.CanSeek() {
					if !m.scrubbing {
						m.scrub = position
					}
					bar = ui.SliderBase(c.Key("seek"), &m.scrub, 0, duration).Label("播放进度").Cursor(ui.CursorPointer).Disabled(m.action != "")
					button, pressed := bar.PressedButton()
					if bar.Changed() || m.scrubbing {
						position = m.scrub
						m.scrubbing = pressed && button == 0
						if !m.scrubbing {
							control(nowplaying.Seek, position)
						}
					}
				} else {
					bar = ui.Box(c.Key("progress"))
					m.scrubbing = false
				}
				bar.Absolute().Left(0).Right(0).Bottom(0).Height(26)
				showThumb := bar.Hovered() || m.scrubbing
				bar.Draw(func(p *ui.Painter, r ui.Rect) {
					line := ui.Rect{X: r.X, Y: r.Y + r.H/2 - 2, W: r.W, H: 4}
					p.Fill(line, white.Alpha(0.24), 2)
					line.W *= clamp32(float32(position/duration), 0, 1)
					p.Fill(line, white, 2)
					if track.CanSeek() && showThumb {
						p.Fill(ui.Rect{X: line.X + line.W - 5, Y: line.Y - 3, W: 10, H: 10}, white, 5)
					}
				})
				ui.Text(c, mediaTime(position)).Absolute().Left(0).Top(0).FontFeatures("tnum").FontSize(12).FontWeight(550).TextColor(white.Alpha(0.72))
				ui.Text(c, "−"+mediaTime(max(0, duration-position))).Absolute().Right(0).Top(0).FontFeatures("tnum").FontSize(12).FontWeight(550).TextColor(white.Alpha(0.72))
			})
		}
		ui.Row(c.Key("playback")).FillWidth().Height(44).Gap(4).Center().Opacity(0.86).Children(func() {
			more := playerButton(c.Key("more"), playerMoreIcon, "更多选项").Absolute().Left(-10).Top(0)
			wasOpen := p.menuOpen
			more.PopoverMenuButton(func(menu *ui.Menu) {
				ao := &a.audioOut
				menu.Submenu("音频输出", func(sub *ui.Menu) {
					sub.MaxWidth(320)
					switch {
					case ao.loading:
						sub.Item("正在查找设备…").Disabled(true)
					case ao.listFailed:
						sub.Item("无法读取设备，请重新打开菜单").Disabled(true)
					case len(ao.devices) == 0:
						sub.Item("暂无可用设备").Disabled(true)
					default:
						for _, device := range ao.devices {
							if sub.Item(device.Name).ID(device.ID).Radio(device.Default).Disabled(ao.switching).Chosen() && !device.Default {
								a.selectAudioOutput(device.ID)
							}
						}
					}
				})
				song := songForTrack(track)
				if song.Title != "" {
					a.lyricMenu(menu, track.HasPosition() && len(a.lyrics.cache[song].lines) > 0)
				}
				menu.Separator()
				menu.Submenu("播放布局", func(sub *ui.Menu) {
					for i, layout := range playerLayouts {
						if sub.Item(layout.name).Radio(i == p.layout).Chosen() {
							p.selectLayout(a, i, c.Now())
						}
					}
				})
				if !c.Preferences().ReduceMotion {
					menu.Submenu("逐字效果", func(sub *ui.Menu) {
						for _, option := range playerWordEffects {
							selected := a.settings.PlayerWordEffect == option.id
							if sub.Item(option.name).Radio(selected).Chosen() && !selected {
								a.settings.PlayerWordEffect = option.id
								p.lastInput = c.Now()
								a.settingsSaveAt = p.lastInput
								a.saveSettings()
							}
						}
					})
				}
				menu.Submenu("背景效果", func(sub *ui.Menu) {
					for i, effect := range playerEffects {
						if sub.Item(effect.name).Radio(i == p.effect).Chosen() {
							p.selectEffect(a, i, c.Now())
						}
					}
				})
			}, ui.PopoverMenuButtonOptions{
				Open: &p.menuOpen, At: ui.AnchorTopStart, Self: ui.AnchorBottomStart,
				Panel: func(panel ui.Element) {
					playerPopup(panel).MinWidth(168)
				},
			})
			if p.menuOpen && !wasOpen {
				a.refreshAudioOutputs(c.Now(), true, nil)
			}
			if playerButton(c.Key("prev"), playerPreviousIcon, "上一首").Disabled(!track.Previous || m.action != "").Clicked() {
				control(nowplaying.Previous, 0)
			}
			icon, label := playIcon, "播放"
			if track.Playing {
				icon, label = pauseIcon, "暂停"
			}
			toggle := playerButton(c.Key("toggle"), icon, label)
			if toggle.Disabled(!track.Toggle || m.action != "").Clicked() {
				control(nowplaying.Toggle, 0)
			}
			if playerButton(c.Key("next"), playerNextIcon, "下一首").Disabled(!track.Next || m.action != "").Clicked() {
				control(nowplaying.Next, 0)
			}
			vol := a.audioOut.volume
			volume := playerButton(c.Key("volume"), audioVolumeIcon(vol), "调节音量").Absolute().Right(-10).Top(0)
			if volume.Clicked() {
				p.volumeOpen = !p.volumeOpen
			}
			panel := ui.PopoverBase(c, volume, &p.volumeOpen, func(panel ui.Element) {
				playerPopup(panel).AttachTo(volume, ui.AnchorTopEnd, ui.AnchorBottomEnd)
				ui.Row(c).AlignItems(ui.Center).Padding(2, 12, 2, 2).Gap(6).Children(func() {
					mute := "静音"
					if vol.Muted {
						mute = "取消静音"
					}
					if playerButton(c.Key("mute"), audioVolumeIcon(vol), mute).Clicked() {
						a.toggleSystemMute(c.Now())
					}
					a.volumeControl(c, true, white, 112, 44).AutoFocus()
					ui.Text(c, formatVolumePercent(vol)).Width(38).TextAlign(ui.End).FontSize(12).FontFeatures("tnum").TextColor(white)
				})
			})
			if panel.Dismissed() && a.audioOut.volumeDragging {
				a.audioOut.volumeDragging = false
				a.setSystemVolume(a.audioOut.volume.Level, c.Now())
			}
		})
	})
}
