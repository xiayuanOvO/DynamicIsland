package island

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

const (
	stageRailBottom = iota
	stageRailTop
)

type stageRailOrder [5]panelWidgetID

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
	items := a.settings.stageRailItems()
	edited := items
	changed := false
	colors := colorsFor(c.Theme().Dark)
	ui.Column(c.Key("card-preview-area")).FillWidth().Padding(14, settingsCardPadX, 12).Children(func() {
		ui.Box(c.Key("stage-rail-preview")).FillWidth().Height(122).Center().
			Radius(10).Background(colors.mediaPreview).Border(1, colors.hairline).Clip().Label("导航栏预览").
			Children(func() { a.stageRailPreview(c, items) })
	})
	settingsDivider(c)
	settingsRow(c.Key("stage-rail-position-row")).Children(func() {
		const label = "位置"
		ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
		changed = ui.Segmented(c.Key("stage-rail-position"), &a.settings.StageRailPosition, "底部", "顶部").
			FillEqually().Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label(label).Changed()
	})
	settingsDivider(c)
	list := &a.stageRailSettingsList
	list.KeepOffset = true
	list.Key = func(i int) any { return items[i] }
	list.Reorder = func(rows []int, before int) {
		from := rows[0]
		if from < before {
			before--
		}
		edited.move(from, before)
	}
	ui.List(c.Key("stage-rail-order"), list, len(items)).
		FillWidth().Height(float32(len(items) * settingsRowHeight)).Shrink(0).Label("按钮顺序").
		Rows(func(row ui.ListRow) {
			c, index := row.Context, row.Index
			item := stageRailSpecs[items[index]]
			r := ui.Row(c).FillWidth().Height(settingsRowHeight).Padding(0, settingsCardPadX).Shrink(0).
				Gap(8).AlignItems(ui.Center).Cursor(ui.CursorGrab).Focusable().Label(item.label)
			if index > 0 {
				r.DrawOver(func(p *ui.Painter, rect ui.Rect) {
					p.Fill(ui.Rect{X: rect.X + settingsCardPadX, Y: rect.Y, W: rect.W - 2*settingsCardPadX, H: 1}, colors.hairline, 0)
				})
			}
			r.ContextMenu(func(menu *ui.Menu) {
				if menu.Item("上移").Disabled(index == 0).Chosen() {
					edited.move(index, index-1)
				}
				if menu.Item("下移").Disabled(index == len(items)-1).Chosen() {
					edited.move(index, index+1)
				}
			}).Children(func() {
				ui.Icon(c, idleReorderIcon).Size(15, 15).Shrink(0).TextColor(c.Theme().TextMuted.Alpha(0.75)).AccessHidden(true).IgnoreInput(true)
				ui.Icon(c, item.icon).Size(14, 14).Shrink(0).TextColor(c.Theme().TextMuted).AccessHidden(true).IgnoreInput(true)
				ui.Text(c, item.label).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true).IgnoreInput(true)
			})
			if index > 0 && r.Shortcut(0, ui.KeyUp) {
				edited.move(index, index-1)
			} else if index < len(items)-1 && r.Shortcut(0, ui.KeyDown) {
				edited.move(index, index+1)
			}
		})
	if edited != items {
		a.settings.StageRailOrder = edited
		changed = true
	}
	if changed {
		c.AnimationFrame()
	}
	return changed
}

func (a *island) stageRailPreview(c *ui.Context, items stageRailOrder) {
	colors := colorsFor(c.Theme().Dark)
	panel := ui.Column(c.Key("stage-rail-preview-panel")).Width(298).Padding(7, 10).Gap(2).
		Radius(windowRadius).Clip().IgnoreInput(true).AccessHidden(true)
	glassSurface(c, panel, false, false)
	panel.Children(func() {
		showRail := func() {
			ui.Box(c.Key("stage-rail-preview-rail")).FillWidth().Height(stageFooterHeight).Shrink(0).
				Children(func() { a.renderStageRail(c, items, items[0], true) })
		}
		railOnTop := a.settings.StageRailPosition == stageRailTop
		if railOnTop {
			showRail()
		}
		ui.Row(c.Key("stage-rail-preview-content")).FillWidth().Height(48).Shrink(0).Padding(3, 5).
			Gap(8).AlignItems(ui.Stretch).Label("主内容示意").Children(func() {
			ui.Row(c).Grow(2).Radius(7).Border(1, colors.pillBorder).Padding(0, 8).Gap(8).
				AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(22, 22).Shrink(0).Radius(5).Background(colors.pillBg)
				ui.Column(c).Gap(5).Children(func() {
					ui.Box(c).Size(46, 3).Radius(1.5).Background(colors.pillBorder)
					ui.Box(c).Size(30, 3).Radius(1.5).Background(colors.pillBg)
				})
			})
			ui.Column(c).Grow(1).Radius(7).Border(1, colors.pillBorder).Gap(5).Center().Children(func() {
				ui.Box(c).Size(32, 3).Radius(1.5).Background(colors.pillBorder)
				ui.Box(c).Size(20, 3).Radius(1.5).Background(colors.pillBg)
			})
		})
		if !railOnTop {
			showRail()
		}
	})
}
