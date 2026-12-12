package island

import (
	"bytes"
	_ "embed"
	"image/jpeg"
	"slices"
	"time"

	"dynamicisland/internal/audiolevel"
	"dynamicisland/internal/battery"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

const (
	stageRailBottom = iota
	stageRailTop
)

type stageRailOrder [5]panelWidgetID
type hiddenStages map[panelWidgetID]bool

var defaultStageRailOrder = stageRailOrder{widgetMedia, widgetTodo, widgetTimer, widgetClipboard, widgetWeather}

var stageRailSpecs = map[panelWidgetID]struct {
	label string
	icon  *ui.SVG
}{
	widgetMedia:     {"媒体", mediaIcon},
	widgetTodo:      {"待办", todoIcon},
	widgetTimer:     {"倒计时", timerIcon},
	widgetClipboard: {"剪贴板", clipboardIcon},
	widgetWeather:   {"天气", weatherTabIcon},
}

func (o stageRailOrder) normalized() stageRailOrder {
	if o == (stageRailOrder{}) {
		return o
	}
	var result stageRailOrder
	index := 0
	for _, id := range o {
		if _, known := stageRailSpecs[id]; known && !slices.Contains(result[:index], id) {
			result[index] = id
			index++
		}
	}
	for _, id := range defaultStageRailOrder {
		if !slices.Contains(result[:index], id) {
			result[index] = id
			index++
		}
	}
	return result
}

func (s appSettings) stageRailItems() stageRailOrder {
	if s.StageRailOrder == (stageRailOrder{}) {
		return defaultStageRailOrder
	}
	return s.StageRailOrder
}

func (o *stageRailOrder) move(from, to int) {
	id := o[from]
	if from < to {
		copy(o[from:to], o[from+1:to+1])
	} else {
		copy(o[to+1:from+1], o[to:from])
	}
	o[to] = id
}

func (a *island) stageRailSettings(c *ui.Context) bool {
	changed := false
	var preview ui.Element
	ui.Column(c.Key("card-preview-area")).FillWidth().Padding(14, settingsCardPadX, 12).Children(func() {
		preview = ui.Box(c.Key("stage-rail-preview")).FillWidth().Height(176).Center().
			Radius(10).Border(1, colorsFor(c.Theme().Dark).hairline).Clip().Label("导航栏预览")
	})
	settingsDivider(c)
	settingsRow(c.Key("stage-rail-position-row")).Children(func() {
		const label = "位置"
		ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
		changed = ui.Segmented(c.Key("stage-rail-position"), &a.settings.StageRailPosition, "底部", "顶部").
			FillEqually().Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label(label).Changed()
	})
	settingsDivider(c)
	items, tagsChanged := a.stageRailOrderTags(c)
	preview.Children(func() { a.stageRailPreview(c, items) })
	return changed || tagsChanged
}

type stageRailDrag struct {
	id       panelWidgetID
	order    stageRailOrder
	x, grabX float32
	dropped  bool
}

func (a *island) stageRailOrderTags(c *ui.Context) (stageRailOrder, bool) {
	const chipWidth, chipGap, toggleWidth = 72, 5, 19
	const step = chipWidth + chipGap
	theme := c.Theme()
	colors := colorsFor(theme.Dark)
	row := ui.Row(c.Key("stage-rail-order")).FillWidth().Padding(12, settingsCardPadX, 14).
		Gap(chipGap).Justify(ui.Center).AlignItems(ui.Center).Role(ui.RoleList).Label("按钮顺序")
	drag := ui.Local(row, "drag", func() stageRailDrag { return stageRailDrag{} })
	saved := a.settings.stageRailItems()
	items := saved
	if drag.id != "" || drag.dropped {
		items = drag.order
	}
	drag.dropped = false
	edited := items
	hidden := a.settings.StageRailHidden
	var toggle panelWidgetID
	row.Children(func() {
		for index, id := range items {
			item := stageRailSpecs[id]
			chip := ui.Box(c.Key(id)).Size(chipWidth, 30).Shrink(0).Radius(8).
				Cursor(ui.CursorGrab).Focusable().Role(ui.RoleListItem).Label(item.label)
			canToggle := hidden[id] || len(hidden) < len(items)-1
			dragging := drag.id == id
			if dragging {
				chip.Cursor(ui.CursorGrabbing).ZIndex(1)
			}
			chip.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Button != 0 {
					return false
				}
				switch ev.Kind {
				case ui.InputPointerDown:
					if canToggle && ev.X >= chipWidth-toggleWidth {
						return false
					}
					*drag = stageRailDrag{id: id, order: items, x: float32(index*step) + ev.X, grabX: ev.X}
					return true
				case ui.InputPointerMove, ui.InputPointerUp:
					if drag.id != id {
						return false
					}
					if ev.Canceled {
						*drag = stageRailDrag{}
						return true
					}
					// The hit box stays in its slot while only its contents follow the pointer.
					drag.x = float32(index*step) + ev.X
					left := drag.x - drag.grabX
					from := slices.Index(drag.order[:], id)
					to := from
					for to > 0 && left < float32((to-1)*step) {
						to--
					}
					for to < len(items)-1 && left > float32((to+1)*step) {
						to++
					}
					drag.order.move(from, to)
					if ev.Kind == ui.InputPointerUp {
						drag.id, drag.dropped = "", true
					}
					return true
				default:
					return false
				}
			}).ContextMenu(func(menu *ui.Menu) {
				if menu.Item("左移").Disabled(index == 0).Chosen() {
					edited.move(index, index-1)
				}
				if menu.Item("右移").Disabled(index == len(items)-1).Chosen() {
					edited.move(index, index+1)
				}
			}).Children(func() {
				surface := ui.Row(c).Fill().Radius(8).Border(1, colors.pillBorder).Background(colors.pillBg).
					AlignItems(ui.Center).IgnoreInput(dragging)
				if dragging {
					left := min(max(0, drag.x-drag.grabX), float32((len(items)-1)*step))
					surface.Translate(left-float32(index*step), 0).
						Background(colors.settingsCard.Mix(theme.Accent, 0.12)).Border(1, theme.Accent.Alpha(0.55)).
						Shadow(0, 2, 5, 0, ink.Alpha(0.16))
				} else if chip.Hovered() {
					surface.Background(colors.pillHover)
				}
				surface.Children(func() {
					labelColor := theme.Text
					action, icon := "关闭", playerCloseIcon
					if hidden[id] {
						labelColor = theme.TextMuted
						action, icon = "开启", plusIcon
					}
					ui.Row(c).Grow(1).Gap(2).Center().IgnoreInput(true).AccessHidden(true).Children(func() {
						ui.Icon(c, item.icon).Size(12, 12).Shrink(0).TextColor(theme.TextMuted)
						ui.Text(c, item.label).SingleLine().FontSize(11.5).TextColor(labelColor)
					})
					if canToggle {
						button := iconButton(c.Key("toggle"), icon, action+item.label).Size(toggleWidth, 24).Radius(6)
						if button.Clicked() {
							toggle = id
						}
					}
				})
			})
			if drag.id == "" {
				if index > 0 && chip.Shortcut(0, ui.KeyLeft) {
					edited.move(index, index-1)
				} else if index < len(items)-1 && chip.Shortcut(0, ui.KeyRight) {
					edited.move(index, index+1)
				}
			}
		}
	})
	if drag.id != "" || (edited == saved && toggle == "") {
		return edited, false
	}
	if edited != saved {
		a.settings.StageRailOrder = edited
	}
	if toggle != "" {
		if hidden[toggle] {
			delete(hidden, toggle)
		} else {
			if hidden == nil {
				hidden = make(hiddenStages)
				a.settings.StageRailHidden = hidden
			}
			hidden[toggle] = true
			if a.activeStage == toggle {
				a.activeStage = ""
				a.idle.citySearch = nil
			}
		}
	}
	c.AnimationFrame()
	return edited, true
}

//go:embed stage_rail_preview_cover.jpg
var stageRailSampleCoverData []byte

var stageRailSampleCover = func() *ui.Bitmap {
	cover, err := jpeg.Decode(bytes.NewReader(stageRailSampleCoverData))
	if err != nil {
		return nil
	}
	return ui.NewBitmap(cover)
}()

var stageRailSampleWave, stageRailSampleWavePeaks = func() (wave, peaks audiolevel.Bars) {
	levels := [...]float32{0.50, 0.68, 0.81, 0.66, 0.45, 0.55, 0.75, 0.48, 0.30, 0.42, 0.25, 0.34, 0.20, 0.14, 0.29, 0.22, 0.12}
	for i := range wave {
		wave[i] = levels[i*len(levels)/len(wave)] * [...]float32{0.88, 1.0, 0.73, 0.94, 0.81}[i%5]
		peaks[i] = wave[i] + 0.07
	}
	return wave, peaks
}()

type stageRailPreviewSnapshot struct {
	initialized bool
	hasPosition bool
	track       nowplaying.Track
	position    float64
	vinylAngle  float32
}

func (s *stageRailPreviewSnapshot) sync(live nowplaying.Track, vinylAngle float32, now time.Time) nowplaying.Track {
	if !s.initialized || !s.track.SameSong(live) || (!s.hasPosition && live.HasPosition()) {
		s.initialized = true
		s.track = live
		s.hasPosition = live.HasPosition()
		s.position = live.Elapsed(now)
		s.vinylAngle = vinylAngle
	}
	track := s.track
	track.Position = s.position
	track.Rate = 0
	track.Sampled = time.Time{}
	if live.Duration > 0 {
		track.Duration = live.Duration
	}
	track.Playing = live.Playing
	track.Previous = live.Previous
	track.Next = live.Next
	track.Toggle = live.Toggle
	track.ArtworkLoader = nil
	track.Seek = false
	return track
}

func (a *island) stageRailPreview(c *ui.Context, items stageRailOrder) {
	theme := islandThemes[a.resolvedTheme()]
	start, end, glow := ui.Hex("#e2e9f5"), ui.Hex("#bdc9e2"), ui.Hex("#fff2e7").Alpha(0.74)
	if theme.Dark {
		start, end, glow = ui.Hex("#293759"), ui.Hex("#171c2d"), ui.Hex("#657cae").Alpha(0.42)
	}
	desktop := ui.Box(c.Key("desktop")).Fill().Center().Gradient(start, end, 145).Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.78, Y: 0.05}, Radius: r.W * 0.74,
			Stops: []ui.GradientStop{{Color: glow, At: 0}, {Color: ui.Transparent, At: 1}},
		}, 0)
	})
	frozen := ui.Local(desktop, "preview-snapshot", func() stageRailPreviewSnapshot { return stageRailPreviewSnapshot{} })
	desktop.Children(func() {
		// Keep services and interaction state out of the snapshot. Playback
		// progress, waveform and vinyl angle stay frozen per song while on the
		// Theme page so hover and drag repaints never cause visual jumps.
		track := frozen.sync(a.media.track, a.media.vinylAngle, c.Now())
		snapshot := island{
			settings: a.settings,
			media: islandMedia{
				track: track, catalogDuration: a.media.catalogDuration,
				artwork: a.media.artwork, artworkColor: a.media.artworkColor,
				wave: stageRailSampleWave, wavePeaks: stageRailSampleWavePeaks, vinylAngle: frozen.vinylAngle,
			},
			lyrics:   lyricOverlay{cache: a.lyrics.cache, offsets: a.lyrics.offsets},
			idle:     idleInfo{weather: a.idle.weather, cache: a.idle.cache},
			battery:  islandBattery{readings: a.battery.readings},
			audioOut: audioOutputComponent{volume: a.audioOut.volume},
		}
		snapshot.settings.StageRailOrder = items
		snapshot.clipboard.Recording = true
		if snapshot.media.track.Title == "" {
			snapshot.media.track = nowplaying.Track{
				Title: "雾海来信", Artist: "北岸电台", Position: 83, Duration: 228,
				Playing: true, Previous: true, Next: true, Toggle: true,
			}
		}
		if snapshot.media.artwork == nil {
			snapshot.media.artwork, snapshot.media.artworkColor = stageRailSampleCover, ui.Hex("#7186ca")
		}
		if !a.audioOut.volumeLoaded {
			snapshot.audioOut.volume.Level = 0.6
		}
		if snapshot.idle.weather.condition == "" {
			snapshot.settings.WeatherCity = weatherCity{Name: "上海"}
			snapshot.idle.weather = idleWeather{condition: "晴", temperature: 22, icon: weatherSunIcon}
			snapshot.idle.cache = weatherCache{
				Current: weatherCacheDay{Temperature: 22, Condition: "晴"},
				Days:    []weatherCacheDay{{Temperature: 24, MinTemp: 16, HasMin: true}},
			}
		}
		if len(snapshot.battery.readings) == 0 {
			snapshot.battery.readings = []battery.Reading{{ID: "computer", Kind: battery.Computer, Percent: 84}}
		}

		h := float32(snapshot.panelHeight())
		scale := min(0.67, 156/h)
		ui.Box(c).Size(panelWidth*scale, h*scale).Shrink(0).IgnoreInput(true).AccessHidden(true).Children(func() {
			panel := ui.Themed(c.Key("panel"), theme).Absolute().
				Left(-panelWidth*(1-scale)/2).Top(-h*(1-scale)/2).Size(panelWidth, h).
				Radius(islandCornerRadius(h)).Clip().TransformOrigin(0.5, 0.5).Scale(scale, scale).
				Shadow(0, 6, 20, 0, ink.Alpha(0.33))
			panel.Children(func() {
				glassSurface(c, panel, true, false)
				ui.Box(c).Height(panelHeaderHeight).Shrink(0)
				snapshot.renderStageBody(c, islandFrame{width: panelWidth, height: h, open: 1, content: 1}, true)
			})
		})
	})
}
