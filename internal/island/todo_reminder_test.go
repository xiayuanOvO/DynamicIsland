package island

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func newReminderIsland(t *testing.T, items ...todoItem) *island {
	t.Helper()
	return &island{
		statePath: filepath.Join(t.TempDir(), "settings.json"),
		todos:     todoComponent{items: items, delivering: make(map[string]context.CancelFunc)},
	}
}

func TestTodoSnoozeSurvivesRestartAndFiresOnce(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 55, 30, 0, time.Local)
	item := todoItem{ID: "report", Title: "周报", Due: now.Add(5 * time.Minute), LeadMinutes: 15, Repeat: todoRepeatWeekly, Notified: true}
	a := newReminderIsland(t, item)
	until := now.Add(15 * time.Minute)
	if !a.snoozeTodo(item.ID, until, now) {
		t.Fatal("could not snooze an acknowledged reminder")
	}

	b := newReminderIsland(t)
	b.statePath = a.statePath
	b.loadTodos()
	if b.todos.loadFailed || !b.todos.nextReminderAt().Equal(until) {
		t.Fatalf("next reminder after restart = %v, want %v", b.todos.nextReminderAt(), until)
	}
	var calls int
	deliver := func(_ context.Context, got todoItem, finish func(error)) {
		calls++
		if got.ID != item.ID || !got.Due.Equal(item.Due) || got.Repeat != item.Repeat || got.LeadMinutes != item.LeadMinutes {
			t.Fatalf("snooze changed the original schedule: %+v", got)
		}
		finish(nil)
	}
	b.checkTodoReminders(until.Add(-time.Nanosecond), deliver)
	if calls != 0 || b.alert.kind != capsuleAlertNone {
		t.Fatal("snoozed reminder fired early")
	}
	b.checkTodoReminders(until, deliver)
	b.checkTodoReminders(until.Add(time.Hour), deliver)
	if calls != 1 || b.alert.kind != capsuleAlertTodo || b.alert.todo.ID != item.ID || !b.alert.todo.Due.Equal(item.Due) {
		t.Fatalf("expected one reminder with the original deadline, got %d, %+v", calls, b.alert)
	}
	b.loadTodos()
	if !b.todos.nextReminderAt().IsZero() || !b.todos.items[0].SnoozeUntil.IsZero() {
		t.Fatal("delivered snooze survived restart")
	}
}

func TestTodoSnoozeIgnoresLateDeliveryAndStaleDraft(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	item := todoItem{ID: "id", Title: "待确认", Due: now}
	a := newReminderIsland(t, item)
	var ctx context.Context
	var done func(error)
	start := func(c context.Context, _ todoItem, finish func(error)) { ctx, done = c, finish }
	a.checkTodoReminders(now, start)
	if done == nil || !a.todos.nextReminderAt().IsZero() {
		t.Fatal("in-flight notification should not be scheduled again")
	}
	until := now.Add(5 * time.Minute)
	if !a.snoozeTodo(item.ID, until, now) || ctx.Err() == nil || a.alert.kind != capsuleAlertNone {
		t.Fatal("snooze should dismiss the current alert and cancel pending delivery")
	}
	done(nil)
	if !a.todos.nextReminderAt().Equal(until) {
		t.Fatal("late callback consumed a new snooze")
	}
	draft := a.todos.items[0]
	a.checkTodoReminders(until.Add(time.Hour), start)
	done(nil)
	draft.Title = "新标题"
	if !a.changeTodo(draft, false) || !a.todos.nextReminderAt().IsZero() {
		t.Fatal("saving a stale editor restored an already delivered snooze")
	}
}

func TestTodoSnoozeEditCompleteAndCancel(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	item := todoItem{ID: "task", Title: "发邮件", Due: now.Add(10 * time.Minute), LeadMinutes: 15, Notified: true}
	until := now.Add(time.Hour)
	for _, tc := range []struct {
		name string
		edit func(*todoItem)
		want time.Time
	}{
		{"rename", func(i *todoItem) { i.Title = "发周报" }, until},
		{"deadline", func(i *todoItem) { i.Due = now.Add(2 * time.Hour) }, now.Add(105 * time.Minute)},
		{"lead", func(i *todoItem) { i.LeadMinutes = 5 }, now.Add(5 * time.Minute)},
		{"disabled", func(i *todoItem) { i.LeadMinutes = noTodoReminder }, time.Time{}},
		{"complete", func(i *todoItem) { i.Done = true }, time.Time{}},
		{"repeat", func(i *todoItem) { i.Repeat = todoRepeatDaily; i.Done = true }, item.Due.AddDate(0, 0, 1).Add(-15 * time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newReminderIsland(t, item)
			if !a.snoozeTodo(item.ID, until, now) {
				t.Fatal("could not snooze")
			}
			edited := a.todos.items[0]
			tc.edit(&edited)
			if ok, _ := a.changeTodoAt(edited, false, now); !ok {
				t.Fatal("edit failed")
			}
			a.loadTodos()
			if got := a.todos.nextReminderAt(); !got.Equal(tc.want) {
				t.Fatalf("next reminder = %v, want %v", got, tc.want)
			}
			if !tc.want.Equal(until) && !a.todos.items[0].SnoozeUntil.IsZero() {
				t.Fatal("old snooze retained across a schedule change")
			}
		})
	}
	a := newReminderIsland(t, item)
	if !a.snoozeTodo(item.ID, until, now) || !a.snoozeTodo(item.ID, time.Time{}, now) {
		t.Fatal("could not cancel snooze")
	}
	a.loadTodos()
	if !a.todos.nextReminderAt().IsZero() || !a.todos.items[0].canSnooze(now) {
		t.Fatal("cancel should keep the original reminder acknowledged")
	}
	if !a.snoozeTodo(item.ID, until, now) || !a.changeTodo(item, true) || !a.todos.nextReminderAt().IsZero() {
		t.Fatal("deleting the task should remove its reminder")
	}
}

func TestTodoSnoozeSaveFailurePreservesDelivery(t *testing.T) {
	now := time.Now()
	item := todoItem{ID: "a", Title: "开会", Due: now}
	a := newReminderIsland(t, item)
	a.expanded = true
	var pending context.Context
	a.checkTodoReminders(now, func(ctx context.Context, _ todoItem, _ func(error)) { pending = ctx })
	if err := os.WriteFile(filepath.Dir(a.todosPath()), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if a.snoozeTodo(item.ID, now.Add(time.Hour), now) || a.todos.problem == "" || pending.Err() != nil ||
		a.todos.items[0] != item || len(a.alertQueue) != 1 || a.alertQueue[0].todo.ID != item.ID {
		t.Fatalf("failed save changed in-flight reminder or queue: %+v, %+v", a.todos, a.alertQueue)
	}
}

func TestTodoReminderOrderAndFailureRecovery(t *testing.T) {
	now := time.Now()
	a := newReminderIsland(t,
		todoItem{ID: "off", Title: "关闭", Due: now, LeadMinutes: noTodoReminder},
		todoItem{ID: "done", Title: "完成", Due: now, Done: true},
		todoItem{ID: "snooze", Title: "稍后", Due: now, Notified: true, SnoozeUntil: now.Add(20 * time.Minute)},
		todoItem{ID: "early", Title: "提前", Due: now.Add(30 * time.Minute), LeadMinutes: 30},
		todoItem{ID: "none", Title: "无截止日期"},
	)
	if !a.todos.nextReminderAt().Equal(now) {
		t.Fatal("earliest reminder should be independent of deadline order")
	}
	calls := 0
	failed := func(_ context.Context, i todoItem, finish func(error)) {
		calls++
		if i.ID != "early" {
			t.Fatalf("unexpected reminder for %s", i.ID)
		}
		finish(errors.New("notification unavailable"))
	}
	a.checkTodoReminders(now, failed)
	a.checkTodoReminders(now, failed)
	if calls != 1 || !a.todos.nextReminderAt().Equal(now.Add(20*time.Minute)) {
		t.Fatal("failed notifications should not retry in a loop")
	}
	if !a.snoozeTodo("early", now.Add(5*time.Minute), now) || !a.todos.nextReminderAt().Equal(now.Add(5*time.Minute)) || a.todos.problem != "" {
		t.Fatal("a new snooze should rearm a failed delivery")
	}
	for _, id := range []string{"off", "done", "none", "missing"} {
		if a.snoozeTodo(id, now.Add(time.Hour), now) {
			t.Fatalf("unexpected snooze for %s", id)
		}
	}
}

func TestTodoReminderOpensMatchingRowAndSnoozes(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 55, 0, 0, time.Local)
	a := newReminderIsland(t)
	for i := range 12 {
		a.todos.items = append(a.todos.items, todoItem{ID: fmt.Sprint(i), Title: fmt.Sprintf("任务 %d", i), Due: now, LeadMinutes: noTodoReminder})
	}
	item := todoItem{ID: "target", Title: "年末汇总", Due: now.Add(5 * time.Minute), LeadMinutes: 5, Notified: true}
	a.todos.items = append(a.todos.items, item, todoItem{ID: "later", Title: "明日计划", Due: now.Add(time.Hour)})
	a.alertQueue = []capsuleAlert{{kind: capsuleAlertTodo, todo: item}, {kind: capsuleAlertTimer}}
	a.handleNotificationClick("todo-" + item.ID)
	v := ui.NewTesterWith(func(c *ui.Context) {
		a.todoView(c, a.targetFrame())
		a.shortcuts(c)
	}, panelWidth-2, todoListHeight, ui.TesterOptions{Now: now})
	v.Frame()
	rect, ok := v.Find("编辑 " + item.Title)
	if !ok || !v.Focused("编辑 "+item.Title) || rect.Y < detailPadTop+detailHeaderHeight || rect.Y+rect.H > todoListHeight-detailPadBottom ||
		len(a.alertQueue) != 1 || a.alertQueue[0].kind != capsuleAlertTimer {
		t.Fatalf("click failed to reveal only the matching reminder: %+v, queue=%+v", rect, a.alertQueue)
	}
	for _, name := range []string{"任务 0", "明日计划"} {
		if _, ok := v.Find("稍后提醒 " + name); ok {
			t.Errorf("unnecessary snooze control for %s", name)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := v.Click(label + " " + item.Title); err != nil {
			t.Fatal(err, v.Texts())
		}
	}
	choose := func(option string) {
		t.Helper()
		if err := v.ChooseMenuItem(option); err != nil {
			t.Fatal(err, v.Menu())
		}
	}
	click("稍后提醒")
	if !slices.Equal(v.Menu(), []string{"15 分钟后", "1 小时后", "截止时"}) {
		t.Fatal(v.Menu())
	}
	v.Key(0, ui.KeyEscape)
	if !a.todos.open || len(v.Menu()) != 0 {
		t.Fatal("Escape should only dismiss the menu")
	}
	click("稍后提醒")
	choose("15 分钟后")
	if !a.todos.nextReminderAt().Equal(now.Add(15 * time.Minute)) {
		t.Fatal(a.todos.nextReminderAt())
	}
	click("明天 00:10 再提醒")
	if slices.Contains(v.Menu(), "15 分钟后") {
		t.Fatal("menu should omit the current reminder time")
	}
	choose("截止时")
	if !a.todos.nextReminderAt().Equal(item.Due) {
		t.Fatal("deadline reminder lost")
	}
	click("明天 00:00 再提醒")
	if slices.Contains(v.Menu(), "截止时") || slices.Contains(v.Menu(), "5 分钟后") {
		t.Fatal("menu offered another reminder at the same time")
	}
	choose("取消稍后提醒")
	if !v.HasText("稍后提醒") || !a.todos.nextReminderAt().Equal(now.Add(time.Hour)) {
		t.Fatal("cancelling should leave the other reminder intact")
	}
}

func TestTodoReminderWakeStopsWhenNothingIsPending(t *testing.T) {
	a := newReminderIsland(t, todoItem{ID: "later", Title: "计划", Due: time.Now().Add(time.Hour)})
	a.win = &mygo.Window{}
	defer a.todos.reminderWake.stop()
	a.scheduleTodoReminders()
	if a.todos.reminderWake.timer == nil {
		t.Fatal("pending reminder has no timer")
	}
	a.todos.items[0].Notified = true
	a.scheduleTodoReminders()
	if a.todos.reminderWake.timer != nil {
		t.Fatal("no reminders should leave no timer")
	}
}

func TestClearingMultipleCompletedTodosKeepsPendingSnooze(t *testing.T) {
	now := time.Now()
	reminder := todoItem{ID: "later", Title: "回访", Due: now, Notified: true, SnoozeUntil: now.Add(time.Hour)}
	a := newReminderIsland(t, reminder,
		todoItem{ID: "a", Title: "准备", Done: true},
		todoItem{ID: "b", Title: "确认", Done: true})
	a.openTodos()
	v := ui.NewTester(func(c *ui.Context) { a.todoView(c, a.targetFrame()) }, panelWidth-2, todoListHeight)
	if err := v.Click("清空已完成"); err != nil {
		t.Fatal(err)
	}
	a.loadTodos()
	if len(a.todos.items) != 1 || !a.todos.nextReminderAt().Equal(reminder.SnoozeUntil) {
		t.Fatal("clearing completed rows should preserve a pending snooze")
	}
}

func TestTodoReminderRevealAfterCapsuleAnimation(t *testing.T) {
	now := time.Now()
	a := newReminderIsland(t)
	for i := range 12 {
		a.todos.items = append(a.todos.items, todoItem{ID: fmt.Sprint(i), Title: fmt.Sprintf("待办 %d", i), Due: now, Notified: true})
	}
	item := a.todos.items[9]
	a.showTodoCapsuleAlert(item, now)
	a.shownFrame = a.targetFrame()
	a.animation = islandAnimation{from: a.shownFrame, to: a.shownFrame, started: now}
	v := ui.NewTesterWith(func(c *ui.Context) {
		ui.Column(c).Fill().Clip().Children(func() {
			a.header(c, a.shownFrame.open)
			if a.expanded {
				a.stageBody(c, a.shownFrame)
			}
		})
	}, int(a.shownFrame.width), int(a.shownFrame.height), ui.TesterOptions{Now: now})
	v.Advance(capsuleAlertEnter)
	if err := v.Click("展开灵动岛"); err != nil {
		t.Fatal(err)
	}
	if !a.todos.open || a.alert.kind != capsuleAlertNone {
		t.Fatal("capsule click failed")
	}
	at := a.animation.started
	for range int(a.animation.duration/windowFrameInterval) + 2 {
		at = at.Add(windowFrameInterval)
		a.shownFrame = a.animation.advance(at).aligned()
		v.SetSize(int(a.shownFrame.width), int(a.shownFrame.height))
		v.Advance(windowFrameInterval)
		v.Frame()
	}
	bounds, ok := v.Find("编辑 " + item.Title)
	if !ok || !v.Focused("编辑 "+item.Title) || bounds.Y < panelHeaderHeight+detailPadTop+detailHeaderHeight || bounds.Y+bounds.H > a.shownFrame.height-detailPadBottom {
		t.Fatalf("target row not focused and visible after expansion: %+v focused=%t frame=%+v", bounds, v.Focused("编辑 "+item.Title), a.shownFrame)
	}
}

func TestTodoNotificationKeepsUnfinishedDraft(t *testing.T) {
	item := todoItem{ID: "id", Title: "回访", Due: time.Now(), Notified: true}
	a := newReminderIsland(t, item)
	a.openNewTodo(time.Now())
	draft := a.todos.draft
	draft.item.Title = "正在输入"
	a.handleNotificationClick("todo-id")
	v := ui.NewTester(func(c *ui.Context) { a.todoView(c, a.targetFrame()) }, panelWidth-2, todoListHeight)
	if a.todos.draft != draft || draft.item.Title != "正在输入" || !v.Focused("待办名称") {
		t.Fatalf("notification replaced a draft: %+v, %v", a.todos.draft, v.Texts())
	}
	if err := v.Click("取消"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.Focused("编辑 回访") {
		t.Fatal("reminder should be revealed after closing the editor")
	}
}
