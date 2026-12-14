package island

import (
	"crypto/rand"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	todoListHeight     = 240
	todoEditorGap      = 10
	todoEditorTitle    = 32
	todoEditorName     = 34
	todoEditorRow      = 30
	todoEditorStatus   = 16
	todoEditorHeight   = detailPadTop + detailPadBottom + todoEditorTitle + todoEditorName + 2*todoEditorRow + 3*todoEditorGap
	todoEditorSchedule = 3*todoEditorRow + 3*todoEditorGap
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
	text := formatTodoNextDue(item.Due, now)
	if idx := slices.Index(todoRepeatValues, item.Repeat); idx > 0 {
		text += " · " + todoRepeatLabels[idx]
	}
	if item.overdue(now) {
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

func (a *island) openTodos() {
	t := &a.todos
	a.clipboard.open, a.clipboard.confirmClear = false, false
	a.idle.citySearch = nil
	if t.loadFailed {
		a.loadTodos()
	}
	t.open = true
	t.revealID = ""
	t.reminderGroup = nil
	a.showPanel()
}

func (a *island) openTodoCapsule() {
	alert := a.alert
	a.clearCapsuleAlert()
	a.openTodos()
	a.todos.revealID = alert.todo.ID
	if len(alert.moreTodos) > 0 {
		group := make(map[string]time.Time, 1+len(alert.moreTodos))
		group[alert.todo.ID] = alert.todo.Due
		for _, item := range alert.moreTodos {
			group[item.ID] = item.Due
		}
		a.todos.reminderGroup = group
	}
}

func (a *island) openTodoReminder(id string) {
	a.dismissTodoAlert(id)
	a.openTodos()
	a.todos.revealID = id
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
	ui.Themed(c.Key("todos"), panelTheme(c)).Fill().MinHeight(0).Padding(detailPadTop, detailPadX, detailPadBottom).Background(ui.Transparent).Children(func() {
		ui.Box(c.Key("todo-pages")).Fill().MinHeight(0).Children(func() {
			if editor < 1 {
				// Focus is discarded while the opening panel ignores input.
				// Wait for the list to be visible, including on return from a draft.
				revealID := ""
				if t.draft == nil && frame.todo >= panelCardDetailEnd && frame.content >= panelCardDetailEnd && editor <= 1-panelCardDetailEnd {
					revealID, t.revealID = t.revealID, ""
				}
				ui.Column(c.Key("todo-list-page")).Absolute().Top(0).Left(0).Right(0).Bottom(footer).
					Gap(detailHeaderBodyGap).Opacity(1-editor).Translate(0, -6*editor).
					IgnoreInput(t.draft != nil).Children(func() { a.todoList(c, revealID) })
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
	})
}

func (a *island) todoList(c *ui.Context, revealID string) {
	t := &a.todos
	detailHeaderRow(c, "todo-header", func() {
		detailBackButton(c, func() {
			t.open = false
			a.extendHoverGrace()
		})
		ui.Text(c, "待办事项").Grow(1).FontSize(detailTitleFontSize).FontWeight(650).TextColor(c.Theme().Text)
		a.todoUndoButton(c, detailHeaderHeight)
		if ui.PrimaryButton(c.Key("add"), "新建待办").Label("新建待办").Height(detailHeaderHeight).Disabled(t.loadFailed).Clicked() {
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
		items := t.items
		group := t.reminderGroup
		inGroup := func(item todoItem) bool {
			due, ok := group[item.ID]
			return ok && !item.Done && item.Due.Equal(due)
		}
		ui.Scroll(c.Key("todo-list")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			// Two headings and three full rows fit in the normal list viewport.
			heading := func(key, label string, color ui.Color) {
				ui.Text(c.Key(key), label).Height(14).Shrink(0).Padding(0, 2).FontSize(11).TextColor(color)
			}
			// Keep the stored order intact for scheduling, completion and undo.
			grouped := false
			if group != nil {
				for _, item := range items {
					if !inGroup(item) {
						continue
					}
					if !grouped {
						heading("reminders", "本次提醒", c.Theme().Accent)
					}
					a.todoRow(c, item, revealID, grouped)
					grouped = true
				}
			}
			divider := false
			for i, item := range items {
				if grouped && inGroup(item) {
					continue
				}
				if grouped && !divider && !item.Done {
					heading("other", "其他待办", c.Theme().TextMuted)
				}
				if item.Done && (i == 0 || !items[i-1].Done) {
					divider = false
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
						if clearBtn.Clicked() && a.clearCompletedTodos(c.Now()) {
							c.Announce(t.undo.status + "，可撤销")
						}
					})
				}
				a.todoRow(c, item, revealID, divider)
				divider = true
			}
		})
	}
}

func (a *island) todoRow(c *ui.Context, item todoItem, revealID string, divider bool) {
	row := ui.Row(c.Key(item.ID)).FillWidth().Height(50).Shrink(0).Padding(0, 8).
		Gap(8).AlignItems(ui.Center).Radius(10)
	if row.FocusWithin() {
		row.Background(c.Theme().Accent.Alpha(0.09))
	} else if row.Hovered() {
		row.Background(colorsFor(c.Theme().Dark).cardHover)
	}
	if divider {
		row.DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X + 8, Y: r.Y, W: r.W - 16, H: 1}, colorsFor(p.Theme().Dark).hairline, 0)
		})
	}
	row.Children(func() {
		a.todoCheckbox(c, item)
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
				ui.Text(c, item.deadlineLabel(c.Now())).SingleLine().Ellipsis("…").FontSize(11).TextColor(dueColor)
			}
		})
		if revealID == item.ID && !item.Done {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
			edit.Focus()
		}
		if edit.Clicked() {
			draft := todoDraft{item: item, scheduled: !item.Due.IsZero()}
			if !draft.scheduled {
				draft.item.Due = c.Now().Add(time.Hour).Truncate(time.Minute)
				draft.item.LeadMinutes = 15
			}
			a.todos.draft = &draft
		}
		if item.canSnooze(c.Now()) {
			a.todoSnoozeButton(c, item)
		}
	})
}

func (a *island) todoCheckbox(c *ui.Context, item todoItem) {
	done := item.Done
	if !ui.Checkbox(c.Key("done"), &done, "").Label("完成状态 " + item.Title).Changed() {
		return
	}
	// Unchecking the just-completed row should restore its snooze, too.
	if undo := a.todos.pendingUndo(c.Now()); !done && undo != nil && undo.items[0].ID == item.ID {
		a.undoTodoChange(c.Now())
		return
	}
	item.Done = done
	if a.changeTodoAt(item, false, c.Now()) && a.todos.undo != nil {
		c.Announce(a.todos.undo.status + "，可撤销")
	}
}

func (a *island) todoUndoButton(c *ui.Context, height float32) bool {
	t := &a.todos
	undo := t.pendingUndo(c.Now())
	if undo == nil || t.draft != nil {
		return false
	}
	status, color := undo.status, c.Theme().TextMuted
	if !t.open && t.problem != "" {
		status, color = t.problem, colorsFor(c.Theme().Dark).problem
	}
	ui.Text(c, status).MinWidth(0).SingleLine().Ellipsis("…").FontSize(11).TextColor(color)
	button := ui.ButtonBase(c.Key("undo")).Height(height).Shrink(0).Padding(0, 6).Radius(6).
		Center().Cursor(ui.CursorPointer).Label("撤销")
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		ui.Text(c, "撤销").FontSize(12).FontWeight(600).TextColor(c.Theme().Accent)
	})
	if !button.Clicked() && !c.Shortcut(ui.Cmd, ui.KeyZ) {
		return false
	}
	if a.undoTodoChange(c.Now()) {
		c.Announce("已撤销")
	} else {
		c.Announce(t.problem)
	}
	return true
}

func (a *island) todoSnoozeButton(c *ui.Context, item todoItem) {
	now := c.Now()
	label := "稍后提醒"
	color := c.Theme().TextMuted
	if item.SnoozeUntil.After(now) {
		label = strings.TrimPrefix(formatTodoNextDue(item.SnoozeUntil, now), "今天 ") + " 再提醒"
		color = c.Theme().Accent
	}
	button := ui.ButtonBase(c.Key("snooze")).Height(30).Shrink(0).Padding(0, 8).Radius(8).
		Gap(5).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(label + " " + item.Title)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
		color = c.Theme().Text
	}
	button.Children(func() {
		ui.Icon(c, bellIcon).Size(14, 14).TextColor(color)
		ui.Text(c, label).SingleLine().FontSize(11.5).FontFeatures("tnum").TextColor(color)
	})
	button.PopoverMenuButton(func(menu *ui.Menu) {
		// The list shows minutes. Prefer the exact deadline over an
		// equivalent relative choice and omit the current reminder.
		current := item.SnoozeUntil.Truncate(time.Minute)
		deadline := item.Due.Truncate(time.Minute)
		choose := func(text string, until time.Time) {
			if menu.Item(text).ID(text).Chosen() && a.snoozeTodo(item.ID, until, now) {
				if until.IsZero() {
					c.Announce("已取消稍后提醒")
				} else {
					c.Announce(formatTodoNextDue(until, now) + " 再提醒")
				}
			}
		}
		preset := func(label string, delay time.Duration) {
			until := now.Add(delay)
			minute := until.Truncate(time.Minute)
			if !minute.Equal(current) && !minute.Equal(deadline) {
				choose(label, until)
			}
		}
		preset("5 分钟后", 5*time.Minute)
		preset("15 分钟后", 15*time.Minute)
		preset("1 小时后", time.Hour)
		if item.Due.After(now) && !deadline.Equal(current) {
			choose("截止时", item.Due)
		}
		if item.SnoozeUntil.After(now) {
			menu.Separator()
			choose("取消稍后提醒", time.Time{})
		}
	}, ui.PopoverMenuButtonOptions{
		At: ui.AnchorTopStart, Self: ui.AnchorTopEnd,
		Item: func(row ui.Element) { row.Padding(5, 10) },
	})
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
	ui.Text(c, title).Height(todoEditorTitle).Shrink(0).FontSize(detailTitleFontSize).FontWeight(650).TextColor(c.Theme().Text)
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
		if existing && iconButton(c.Key("delete"), trashIcon, "删除待办").Clicked() && a.changeTodoAt(d.item, true, c.Now()) {
			a.todos.closeEditor()
			c.Announce(a.todos.undo.status + "，可撤销")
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
