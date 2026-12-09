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

func (p *fullscreenPlayer) transport(c *ui.Context, a *island, width float32, inline bool) {
	if p.opacity <= 0 {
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
			more := playerButton(c.Key("style"), playerMoreIcon, "播放样式").Absolute().Left(-10).Top(0)
			more.PopoverMenuButton(func(menu *ui.Menu) {
				menu.Item("播放布局").Disabled(true)
				for i, layout := range playerLayouts {
					if menu.Item(layout.name).Radio(i == p.layout).Chosen() {
						p.selectLayout(a, i, c.Now())
					}
				}
				menu.Separator()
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
					menu.Separator()
				}
				menu.Item("背景效果").Disabled(true)
				for i, effect := range playerEffects {
					if menu.Item(effect.name).Radio(i == p.effect).Chosen() {
						p.selectEffect(a, i, c.Now())
					}
				}
			}, ui.PopoverMenuButtonOptions{
				Open: &p.stylesOpen, At: ui.AnchorTopStart, Self: ui.AnchorBottomStart,
				Panel: func(panel ui.Element) {
					panel.MinWidth(168).Radius(14).Background(ui.Hex("#202024").Alpha(0.96)).Border(1, white.Alpha(0.12))
				},
			})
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
		})
	})
}
