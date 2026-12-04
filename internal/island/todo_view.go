package island

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	todoPreviewMinHeight = 52
	todoPreviewHeader    = 23
	todoPreviewRowHeight = 34
	todoPreviewRows      = 3
	todoPreviewPadding   = 7
	todoListHeight       = 240
	todoEditorGap        = 10
	todoEditorTitle      = 32
	todoEditorName       = 34
	todoEditorRow        = 30
	todoEditorStatus     = 16
	todoEditorHeight     = todoEditorTitle + todoEditorName + 2*todoEditorRow + 3*todoEditorGap
	todoEditorSchedule   = 3*todoEditorRow + 3*todoEditorGap
)

var (
	todoReminderLabels = []string{"不提醒", "准时提醒", "提前 5 分钟", "提前 15 分钟", "提前 30 分钟", "提前 1 小时"}
	todoRepeatLabels   = []string{"不重复", "每天", "工作日", "每周"}
)

type todoDraft struct {
	item      todoItem
	scheduled bool
}

func (item todoItem) overdue(now time.Time) bool {
	return !item.Done && !item.Due.IsZero() && item.Due.Before(now)
}

func formatTodoNextDue(due, now time.Time) string {
	d := due.Local()
	n := now.Local()
	tomorrow := n.AddDate(0, 0, 1)
	switch {
	case d.Year() == n.Year() && d.YearDay() == n.YearDay():
		return "今天 " + d.Format("15:04")
	case d.Year() == tomorrow.Year() && d.YearDay() == tomorrow.YearDay():
		return "明天 " + d.Format("15:04")
	case d.Year() == n.Year():
		return d.Format("01-02 15:04")
	default:
		return d.Format("2006-01-02 15:04")
	}
}

func (item todoItem) deadlineLabel(now time.Time) string {
	due := item.Due.Local()
	format := "01-02 15:04"
	if due.Year() != now.Year() {
		format = "2006-01-02 15:04"
	} else if due.YearDay() == now.YearDay() {
		format = "今天 15:04"
	}
	text := due.Format(format)
	if idx := slices.Index(todoRepeatValues, item.Repeat); idx > 0 {
		text += " · " + todoRepeatLabels[idx]
	}
	if !item.Done && due.Before(now) {
		text = "已逾期 · " + text
	}
	return text
}

func (t *todoComponent) detailHeight() int {
	if t.draft != nil {
		height := todoEditorHeight
		if t.draft.scheduled {
			height += todoEditorSchedule
		}
		if t.problem != "" {
			height += todoEditorStatus + todoEditorGap
		}
		return height
	}
	return todoListHeight
}

func (t *todoComponent) previewHeight() int {
	rows := 0
	for _, item := range t.items {
		if item.Done || rows == todoPreviewRows {
			break
		}
		rows++
	}
	return max(todoPreviewMinHeight, todoPreviewHeader+rows*todoPreviewRowHeight+2*todoPreviewPadding)
}

func (a *island) todoCard(c *ui.Context, progress, opacity float32, frame islandFrame) ui.Element {
	slot, ok := a.panelWidgetLayout().slot(widgetTodo)
	if !ok {
		previewWidth := float32(panelBodyWidth)
		if a.clipboard.Recording {
			previewWidth = overviewToolCardWidth
		}
		slot = panelWidgetSlot{
			id:   widgetTodo,
			size: a.effectiveWidgetSize(widgetTodo),
			rect: ui.Rect{W: previewWidth, H: float32(a.toolsPreviewHeight())},
		}
	}
	return a.todoCardInSlot(c, slot, progress, opacity, frame)
}

func (a *island) todoCardInSlot(c *ui.Context, slot panelWidgetSlot, progress, opacity float32, frame islandFrame) ui.Element {
	previewHeight := slot.rect.H
	detailHeight := float32(a.todos.detailHeight())
	if progress == 1 && frame.open == 1 {
		detailHeight = frame.height - panelHeaderHeight - panelBodyBottomPadding
	}
	height := previewHeight + (detailHeight-previewHeight)*progress
	surface := panelCardSurface(c.Key("todo-surface"), progress, slot.rect.W, height).
		Label("待办卡片").Opacity(opacity).IgnoreInput(a.clipboard.open || a.idle.weatherOpen || opacity < panelCardInputStart)
	surface.Children(func() {
		if progress < panelCardPreviewEnd {
			a.todoPreviewWithSize(c, previewHeight, 1-animationPhase(progress, 0, panelCardPreviewEnd), slot.size)
		}
		if progress > panelCardPreviewEnd {
			ui.Column(c.Key("todo-detail")).Absolute().Top(0).Left(0).Right(0).
				Height(detailHeight).Opacity(animationPhase(progress, panelCardPreviewEnd, panelCardDetailEnd)).
				IgnoreInput(!a.todos.open || progress < panelCardInputStart).Children(func() { a.todoView(c, frame) })
		}
	})
	return surface
}

func (a *island) todoPreview(c *ui.Context, height, opacity float32) {
	a.todoPreviewWithSize(c, height, opacity, a.effectiveWidgetSize(widgetTodo))
}

func (a *island) todoPreviewWithSize(c *ui.Context, height, opacity float32, size widgetSize) {
	dragging := a.widgetDrag.active() || a.editingWidgets
	colors := colorsFor(c.Theme().Dark)
	card := ui.ButtonBase(c.Key("todo-card")).Column().Absolute().Top(0).Left(0).Right(0).
		Height(height).Radius(widgetCardRadius).Cursor(ui.CursorPointer).Label("查看待办事项").
		Opacity(opacity).IgnoreInput(a.todos.open || dragging)
	if card.Hovered() && !dragging {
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

	if size == widgetSizeSmall {
		card.Padding(10, 12).Gap(5).Children(func() {
			ui.Row(c.Key("todo-preview-heading")).FillWidth().Height(22).Shrink(0).
				Gap(6).AlignItems(ui.Center).Children(func() {
				widgetHeaderBadge(c, todoIcon, 12)
				ui.Text(c, "待办事项").SingleLine().FontSize(11.5).FontWeight(650).TextColor(c.Theme().Text)
				if pendingCount > 0 {
					ui.Text(c, fmt.Sprintf("%d", pendingCount)).Shrink(0).Padding(1, 6).Radius(8).
						Background(c.Theme().Accent.Alpha(0.14)).FontSize(10).FontWeight(650).FontFeatures("tnum").
						TextColor(c.Theme().Accent)
				}
				ui.Box(c).Grow(1)
				if iconButton(c.Key("quick-add-todo"), plusIcon, "新建待办").Size(20, 20).Radius(10).
					Disabled(a.todos.loadFailed || dragging).Clicked() && !a.widgetDrag.suppressClick {
					quickAdded = true
					a.openNewTodo(c.Now())
				}
			})
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)
			if pendingCount == 0 {
				ui.Box(c).FillWidth().Grow(1).Center().Children(func() {
					ui.Text(c, "暂无待办").FontSize(11.5).TextColor(c.Theme().TextMuted)
				})
				return
			}
			ui.Scroll(c.Key("todo-preview-list")).FillWidth().Grow(1).MinHeight(0).Children(func() {
				for _, item := range a.todos.items {
					if item.Done {
						break
					}
					ui.Row(c.Key(item.ID)).FillWidth().Height(29).Shrink(0).
						Gap(7).AlignItems(ui.Center).Children(func() {
						done := item.Done
						if ui.Checkbox(c.Key("done"), &done, "").Label("完成状态 " + item.Title).Changed() {
							item.Done = done
							if ok, nextDue := a.changeTodoAt(item, false, c.Now()); ok && !nextDue.IsZero() {
								c.Toast("已完成，下次：" + formatTodoNextDue(nextDue, c.Now()))
							}
						}
						ui.Text(c, item.Title).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").
							FontSize(12).FontWeight(550).TextColor(c.Theme().Text)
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
	} else {
		card.Padding(10, 12).Gap(5).Children(func() {
			ui.Row(c.Key("todo-preview-heading")).FillWidth().Height(22).Shrink(0).
				Gap(7).AlignItems(ui.Center).Children(func() {
				widgetHeaderBadge(c, todoIcon, 12)
				ui.Text(c, "待办事项").SingleLine().FontSize(11.5).FontWeight(650).TextColor(c.Theme().Text)
				if pendingCount > 0 {
					ui.Text(c, fmt.Sprintf("%d", pendingCount)).Shrink(0).Padding(1, 6).Radius(8).
						Background(c.Theme().Accent.Alpha(0.14)).FontSize(10).FontWeight(650).FontFeatures("tnum").
						TextColor(c.Theme().Accent)
				}
				ui.Box(c).Grow(1)
				if iconButton(c.Key("quick-add-todo"), plusIcon, "新建待办").Size(22, 22).Radius(11).
					Disabled(a.todos.loadFailed || dragging).Clicked() && !a.widgetDrag.suppressClick {
					quickAdded = true
					a.openNewTodo(c.Now())
				}
			})
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)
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
					ui.Row(c.Key(item.ID)).FillWidth().Height(todoPreviewRowHeight).Shrink(0).
						Gap(8).AlignItems(ui.Center).Children(func() {
						done := item.Done
						if ui.Checkbox(c.Key("done"), &done, "").Label("完成状态 " + item.Title).Changed() {
							item.Done = done
							if ok, nextDue := a.changeTodoAt(item, false, c.Now()); ok && !nextDue.IsZero() {
								c.Toast("已完成，下次：" + formatTodoNextDue(nextDue, c.Now()))
							}
						}
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, item.Title).SingleLine().Ellipsis("…").FontSize(12.5).FontWeight(600).TextColor(c.Theme().Text)
							if !item.Due.IsZero() {
								dueColor := c.Theme().TextMuted
								if item.overdue(c.Now()) {
									dueColor = colors.problem
								}
								ui.Text(c, item.deadlineLabel(c.Now())).SingleLine().Ellipsis("…").FontSize(9.5).FontFeatures("tnum").TextColor(dueColor)
							}
						})
					})
				}
			})
		})
	}
	if card.Clicked() && !quickAdded && !a.widgetDrag.suppressClick && !dragging {
		a.openTodos()
	}
}

func (a *island) openTodos() {
	t := &a.todos
	a.editingWidgets = false
	a.clipboard.open, a.clipboard.confirmClear = false, false
	a.idle.weatherOpen = false
	if t.loadFailed {
		a.loadTodos()
	}
	t.open = true
	a.showPanel()
}

func (a *island) openNewTodo(now time.Time) {
	a.openTodos()
	if !a.todos.loadFailed {
		a.todos.draft = &todoDraft{item: todoItem{Due: now.Add(time.Hour).Truncate(time.Minute), LeadMinutes: 15}}
	}
}

func (t *todoComponent) closeEditor() {
	t.leaving, t.draft = t.draft, nil
}

func (a *island) todoView(c *ui.Context, frame islandFrame) {
	t := &a.todos
	editor := min(1, max(0, frame.editor))
	draft := t.draft
	if draft == nil {
		draft = t.leaving
		if editor == 0 {
			t.leaving = nil
		}
	}
	var footer float32
	if t.problem != "" {
		footer = todoEditorStatus + todoEditorGap
	}
	ui.Themed(c.Key("todos"), panelTheme(c)).Fill().MinHeight(0).Background(ui.Transparent).Children(func() {
		if editor < 1 {
			ui.Column(c.Key("todo-list-page")).Absolute().Top(0).Left(0).Right(0).Bottom(footer).
				Gap(todoEditorGap).Opacity(1-editor).Translate(0, -6*editor).
				IgnoreInput(t.draft != nil).Children(func() { a.todoList(c) })
		}
		if draft != nil && editor > 0 {
			ui.Column(c.Key("todo-editor-page")).Absolute().Top(0).Left(0).Right(0).Bottom(footer).
				Gap(todoEditorGap).Opacity(editor).Translate(0, 6*(1-editor)).
				IgnoreInput(t.draft == nil).Children(func() { a.todoEditor(c, draft, min(1, max(0, frame.schedule))) })
		}
		if t.problem != "" {
			ui.Text(c, t.problem).Absolute().Bottom(0).Left(0).Right(0).Height(todoEditorStatus).
				FontSize(11).TextColor(colorsFor(c.Theme().Dark).problem).SingleLine().Ellipsis("…")
		}
	})
}

func (a *island) todoList(c *ui.Context) {
	t := &a.todos
	ui.Row(c).FillWidth().Height(32).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
		if iconButton(c.Key("back"), backIcon, "返回岛面板").Clicked() {
			t.open = false
		}
		ui.Text(c, "待办事项").Grow(1).FontSize(17).FontWeight(650).TextColor(c.Theme().Text)
		if ui.PrimaryButton(c.Key("add"), "新建待办").Height(30).Disabled(t.loadFailed).Clicked() {
			t.draft = &todoDraft{item: todoItem{Due: c.Now().Add(time.Hour).Truncate(time.Minute), LeadMinutes: 15}}
		}
	})
	if len(t.items) == 0 && !t.loadFailed {
		ui.Box(c).FillWidth().Grow(1).Center().Children(func() {
			ui.Text(c, "暂无待办").FontSize(13).TextColor(c.Theme().TextMuted)
		})
	} else {
		if next := t.next(); next != nil && !next.Due.IsZero() {
			c.After(time.Minute - c.Now().Sub(c.Now().Truncate(time.Minute)))
		}
		ui.Scroll(c.Key("todo-list")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			for i, item := range t.items {
				if item.Done && (i == 0 || !t.items[i-1].Done) {
					ui.Row(c.Key("completed-header")).FillWidth().Padding(4, 2).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "已完成").Grow(1).FontSize(11).TextColor(c.Theme().TextMuted)
						clearBtn := ui.ButtonBase(c.Key("clear-completed")).Padding(2, 6).Radius(5).
							Cursor(ui.CursorPointer).Label("清空已完成")
						if clearBtn.Hovered() {
							clearBtn.Background(c.Theme().SurfaceHover)
						}
						clearBtn.Children(func() {
							ui.Text(c, "清空已完成").FontSize(11).TextColor(c.Theme().TextMuted)
						})
						if clearBtn.Clicked() {
							a.clearCompletedTodos()
						}
					})
				}
				row := ui.Row(c.Key(item.ID)).FillWidth().Height(50).Shrink(0).Padding(0, 8).
					Gap(8).AlignItems(ui.Center).Radius(10)
				if row.Hovered() {
					row.Background(colorsFor(c.Theme().Dark).cardHover)
				}
				if i+1 < len(t.items) && item.Done == t.items[i+1].Done {
					row.DrawOver(func(p *ui.Painter, r ui.Rect) {
						p.Fill(ui.Rect{X: r.X + 8, Y: r.Y + r.H - 1, W: r.W - 16, H: 1}, colorsFor(p.Theme().Dark).hairline, 0)
					})
				}
				row.Children(func() {
					done := item.Done
					if ui.Checkbox(c.Key("done"), &done, "").Label("完成状态 " + item.Title).Changed() {
						updated := item
						updated.Done = done
						if ok, nextDue := a.changeTodoAt(updated, false, c.Now()); ok && !nextDue.IsZero() {
							c.Toast("已完成，下次：" + formatTodoNextDue(nextDue, c.Now()))
						}
					}
					edit := ui.ButtonBase(c.Key("edit")).Column().Grow(1).MinWidth(0).Height(46).Justify(ui.Center).AlignItems(ui.Stretch).TextAlign(ui.Start).
						Gap(2).Radius(6).Cursor(ui.CursorPointer).Label("编辑 " + item.Title)
					edit.Children(func() {
						color := c.Theme().Text
						if item.Done {
							color = c.Theme().TextMuted
						}
						ui.Text(c, item.Title).FontSize(13).FontWeight(550).TextColor(color).SingleLine().Ellipsis("…")
						if !item.Due.IsZero() {
							dueColor := c.Theme().TextMuted
							if item.overdue(c.Now()) {
								dueColor = colorsFor(c.Theme().Dark).problem
							}
							ui.Text(c, item.deadlineLabel(c.Now())).SingleLine().FontSize(11).TextColor(dueColor)
						}
					})
					if edit.Clicked() {
						draft := todoDraft{item: item, scheduled: !item.Due.IsZero()}
						if !draft.scheduled {
							draft.item.Due = c.Now().Add(time.Hour).Truncate(time.Minute)
							draft.item.LeadMinutes = 15
						}
						t.draft = &draft
					}
				})
			}
		})
	}
}

func (a *island) todoEditor(c *ui.Context, d *todoDraft, schedule float32) {
	existing := d.item.ID != ""
	title := "新建待办"
	if existing {
		title = "编辑待办"
	}
	save := func() {
		name := strings.TrimSpace(d.item.Title)
		if name == "" {
			return
		}
		item := d.item
		item.Title = name
		if !existing {
			item.ID = rand.Text()
		}
		if !d.scheduled {
			item.Due, item.LeadMinutes, item.Repeat = time.Time{}, noTodoReminder, todoRepeatNone
		}
		if a.changeTodo(item, false) {
			a.todos.closeEditor()
		}
	}
	ui.Text(c, title).Height(todoEditorTitle).Shrink(0).FontSize(18).FontWeight(650).TextColor(c.Theme().Text)
	ui.Column(c.Key("todo-form")).FillWidth().Shrink(0).Children(func() {
		ui.Column(c.Key("todo-fields")).FillWidth().Shrink(0).Gap(todoEditorGap).Children(func() {
			titleInput := ui.TextInput(c.Key("title"), &d.item.Title).FillWidth().Height(todoEditorName).Shrink(0).Label("待办名称").Placeholder("待办名称").AutoFocus()
			if titleInput.Submitted() {
				save()
			}
			ui.Row(c).FillWidth().Height(todoEditorRow).Shrink(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "截止时间").Grow(1).FontSize(13).TextColor(c.Theme().Text)
				ui.Switch(c.Key("scheduled"), &d.scheduled).Label("设置截止时间")
			})
		})
		if schedule > 0 {
			section := ui.Column(c.Key("todo-schedule")).FillWidth().Height(todoEditorSchedule * schedule).Shrink(0).
				Opacity(schedule).IgnoreInput(!d.scheduled || schedule < 1)
			if schedule < 1 {
				section.Clip()
			}
			section.Children(func() {
				ui.Column(c).FillWidth().Shrink(0).Padding(todoEditorGap, 0, 0).Gap(todoEditorGap).Children(func() {
					ui.Row(c).FillWidth().Height(todoEditorRow).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.DateInput(c.Key("date"), &d.item.Due).Grow(1).Label("截止日期")
						ui.TimeInput(c.Key("time"), &d.item.Due).Label("截止时刻")
					})
					ui.Row(c).FillWidth().Height(todoEditorRow).Shrink(0).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "提醒").Grow(1).FontSize(13).TextColor(c.Theme().Text)
						label := todoReminderLabels[slices.Index(todoLeadMinutes, d.item.LeadMinutes)]
						if ui.Select(c.Key("reminder"), &label, todoReminderLabels).Width(148).Height(30).Label("提醒时间").Changed() {
							d.item.LeadMinutes = todoLeadMinutes[slices.Index(todoReminderLabels, label)]
						}
					})
					ui.Row(c).FillWidth().Height(todoEditorRow).Shrink(0).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "重复").Grow(1).FontSize(13).TextColor(c.Theme().Text)
						idx := max(0, slices.Index(todoRepeatValues, d.item.Repeat))
						repeatLabel := todoRepeatLabels[idx]
						if ui.Select(c.Key("repeat"), &repeatLabel, todoRepeatLabels).Width(148).Height(30).Label("重复周期").Changed() {
							d.item.Repeat = todoRepeatValues[slices.Index(todoRepeatLabels, repeatLabel)]
						}
					})
				})
			})
		}
	})
	ui.Row(c.Key("form-actions")).FillWidth().Height(todoEditorRow).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
		if existing && iconButton(c.Key("delete"), trashIcon, "删除待办").Clicked() && a.changeTodo(d.item, true) {
			a.todos.closeEditor()
		}
		ui.Box(c).Grow(1)
		if ui.Button(c.Key("cancel"), "取消").Height(todoEditorRow).Clicked() {
			a.todos.closeEditor()
		}
		name := strings.TrimSpace(d.item.Title)
		if ui.PrimaryButton(c.Key("save"), "保存").Height(todoEditorRow).Disabled(name == "").Clicked() {
			save()
		}
	})
}
