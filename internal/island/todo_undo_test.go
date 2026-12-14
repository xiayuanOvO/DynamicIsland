package island

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTodoUndoRepeatFromStage(t *testing.T) {
	now := time.Date(2026, 12, 31, 17, 55, 0, 0, time.Local)
	item := todoItem{ID: "daily", Title: "复盘", Due: now.Add(5 * time.Minute), Repeat: todoRepeatDaily,
		LeadMinutes: 15, Notified: true, SnoozeUntil: now.Add(time.Hour)}
	other := todoItem{ID: "other", Title: "确认", Due: item.Due, LeadMinutes: noTodoReminder}
	a := newReminderIsland(t, item, other)
	a.expanded = true
	v := ui.NewTesterWith(func(c *ui.Context) {
		a.stageBody(c, a.targetFrame())
	}, panelWidth, a.panelHeight(), ui.TesterOptions{Now: now})
	complete := func() {
		t.Helper()
		if err := v.Click("完成状态 复盘"); err != nil {
			t.Fatal(err)
		}
		if a.todos.open || !v.HasText("下次 明天 18:00") || a.todos.items[1].ID != item.ID {
			t.Fatalf("completion should show the next occurrence on stage: %v", v.Texts())
		}
	}
	complete()
	if err := v.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	if a.todos.open || !slices.Equal(a.todos.items, []todoItem{item, other}) || !a.todos.nextReminderAt().Equal(item.SnoozeUntil) {
		t.Fatalf("undo should restore original row and snooze on stage: %+v", a.todos.items)
	}
	// Undo also resets the guard against accidental double-clicks.
	complete()
	v.Advance(todoUndoDuration)
	v.Key(ui.Cmd, ui.KeyZ)
	if _, ok := v.Find("撤销"); ok || a.todos.items[1].Due.Equal(item.Due) {
		t.Fatal("expired undo should be unavailable both on stage and via the keyboard")
	}
}

func TestTodoUndoDeleteUsesSavedItemAndLeavesEditorShortcutsAlone(t *testing.T) {
	item := todoItem{ID: "a", Title: "寄件", LeadMinutes: noTodoReminder}
	a := newReminderIsland(t, item)
	a.openTodos()
	v := ui.NewTester(func(c *ui.Context) {
		a.todoView(c, a.targetFrame())
		a.shortcuts(c)
	}, panelWidth-2, todoListHeight)
	click := func(name string) {
		t.Helper()
		if err := v.Click(name); err != nil {
			t.Fatal(err, v.Texts())
		}
	}
	click("编辑 寄件")
	v.Type("未保存")
	click("删除待办")
	undo, ok := v.Find("撤销")
	add, _ := v.Find("新建待办")
	if !ok || undo.H != detailHeaderHeight || undo.Y != add.Y || undo.X+undo.W > add.X || !v.HasText("暂无待办") {
		t.Fatalf("undo should fit in the empty list header: %+v, %+v, %v", undo, add, v.Texts())
	}
	click("新建待办")
	v.Type("草稿")
	v.Key(ui.Cmd, ui.KeyZ)
	if a.todos.draft == nil || a.todos.draft.item.Title != "" || len(a.todos.items) != 0 {
		t.Fatal("undo in the editor should only undo typing")
	}
	click("取消")
	v.Key(ui.Cmd, ui.KeyZ)
	if !v.HasText(item.Title) || a.todos.undo != nil {
		t.Fatalf("keyboard undo did not restore original title: %v", v.Texts())
	}
	a.loadTodos()
	if !slices.Equal(a.todos.items, []todoItem{item}) {
		t.Fatalf("expected saved item after restart, got %+v", a.todos.items)
	}
}

func TestTodoUndoClearPreservesDeliveredReminder(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	pending := todoItem{ID: "p", Title: "回访", Due: now}
	first := todoItem{ID: "a", Title: "准备", Done: true}
	second := todoItem{ID: "b", Title: "确认", Done: true}
	a := newReminderIsland(t, pending, first, second)
	a.openTodos()
	v := ui.NewTesterWith(func(c *ui.Context) {
		a.todoView(c, a.targetFrame())
	}, panelWidth-2, todoListHeight, ui.TesterOptions{Now: now})
	if err := v.Click("清空已完成"); err != nil || !v.HasText("已清空 2 项") {
		t.Fatal(err, v.Texts())
	}
	a.checkTodoReminders(now, func(_ context.Context, _ todoItem, finish func(error)) { finish(nil) })
	if err := v.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	pending.Notified = true
	a.loadTodos()
	if !slices.Equal(a.todos.items, []todoItem{pending, first, second}) || !a.todos.nextReminderAt().IsZero() {
		t.Fatalf("undo rolled back another notification or lost completed rows: %+v", a.todos.items)
	}
}

func TestTodoUndoSaveFailureCanRetryUntilNextChange(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	item := todoItem{ID: "a", Title: "寄件", Due: now, Notified: true, SnoozeUntil: now.Add(time.Hour)}
	a := newReminderIsland(t, item)
	done := item
	done.Done = true
	if !a.changeTodoAt(done, false, now) {
		t.Fatal("could not complete")
	}
	path := a.statePath
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.statePath = filepath.Join(blocked, "settings.json")
	if a.undoTodoChange(now) || a.todos.problem == "" || !a.todos.items[0].Done || !a.todos.nextReminderAt().IsZero() {
		t.Fatal("failed undo changed the live list or reminder")
	}
	a.statePath = path
	if !a.undoTodoChange(now) || a.todos.problem != "" || a.todos.items[0] != item {
		t.Fatal("retry should restore the original reminder")
	}
	if !a.changeTodoAt(done, false, now) || !a.changeTodoAt(item, false, now) || a.undoTodoChange(now) {
		t.Fatal("later changes should invalidate the prior undo")
	}
}

func TestTodoUndoByUncheckingRestoresSnooze(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	item := todoItem{ID: "call", Title: "回电", Due: now, Notified: true, SnoozeUntil: now.Add(time.Hour)}
	a := newReminderIsland(t, item)
	a.openTodos()
	v := ui.NewTesterWith(func(c *ui.Context) {
		a.todoView(c, a.targetFrame())
	}, panelWidth-2, todoListHeight, ui.TesterOptions{Now: now})
	for range 2 {
		if err := v.Click("完成状态 回电"); err != nil {
			t.Fatal(err, v.Texts())
		}
	}
	if a.todos.undo != nil || !a.todos.nextReminderAt().Equal(item.SnoozeUntil) || a.todos.items[0] != item {
		t.Fatalf("unchecking should undo completion and restore the snooze: %+v", a.todos.items)
	}
}

func TestTodoUndoRepeatCancelsNextOccurrenceDelivery(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	item := todoItem{ID: "daily", Title: "复盘", Due: now.AddDate(0, 0, -1).Add(5 * time.Minute),
		Repeat: todoRepeatDaily, LeadMinutes: 15, Notified: true, SnoozeUntil: now.Add(time.Hour)}
	a := newReminderIsland(t, item)
	done := item
	done.Done = true
	if !a.changeTodoAt(done, false, now) {
		t.Fatal("could not complete overdue recurring item")
	}
	var ctx context.Context
	var finish func(error)
	a.checkTodoReminders(now, func(c context.Context, _ todoItem, f func(error)) { ctx, finish = c, f })
	if finish == nil || !a.undoTodoChange(now) || ctx.Err() == nil || a.alert.kind != capsuleAlertNone {
		t.Fatal("undo should cancel the in-flight reminder and dismiss the next occurrence")
	}
	finish(nil)
	if a.todos.items[0] != item || !a.todos.nextReminderAt().Equal(item.SnoozeUntil) {
		t.Fatal("late callback should not consume the restored snooze")
	}
}
