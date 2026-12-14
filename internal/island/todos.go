package island

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	noTodoReminder         = -1
	todoRepeatNone         = ""
	todoRepeatDaily        = "daily"
	todoRepeatWeekdays     = "weekdays"
	todoRepeatWeekly       = "weekly"
	todoRepeatDebounce     = 400 * time.Millisecond
	todoUndoDuration       = 8 * time.Second
	todoNotificationPrefix = "todo-"
)

var (
	todoLeadMinutes  = []int{noTodoReminder, 0, 5, 15, 30, 60}
	todoRepeatValues = []string{todoRepeatNone, todoRepeatDaily, todoRepeatWeekdays, todoRepeatWeekly}
)

type todoItem struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Due         time.Time `json:"due,omitzero"`
	LeadMinutes int       `json:"leadMinutes"`
	Repeat      string    `json:"repeat,omitempty"`
	Done        bool      `json:"done,omitempty"`
	Notified    bool      `json:"notified,omitempty"`
	SnoozeUntil time.Time `json:"snoozeUntil,omitzero"`
}

func nextTodoDue(due time.Time, repeat string, now time.Time) time.Time {
	next := due
	advance := func(t time.Time) time.Time {
		switch repeat {
		case todoRepeatDaily:
			return t.AddDate(0, 0, 1)
		case todoRepeatWeekdays:
			t = t.AddDate(0, 0, 1)
			for t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				t = t.AddDate(0, 0, 1)
			}
			return t
		case todoRepeatWeekly:
			return t.AddDate(0, 0, 7)
		default:
			return t
		}
	}
	next = advance(next)
	for repeat != todoRepeatNone && !next.After(now) {
		next = advance(next)
	}
	return next
}

func (item todoItem) hasReminder() bool {
	return !item.Done && !item.Due.IsZero() && item.LeadMinutes != noTodoReminder
}

func (item todoItem) reminderAt() time.Time {
	if !item.hasReminder() {
		return time.Time{}
	}
	// Notified accounts for the original reminder. A snooze is a separate,
	// one-shot reminder for this occurrence, even after its deadline.
	if !item.SnoozeUntil.IsZero() || item.Notified {
		return item.SnoozeUntil
	}
	return item.Due.Add(-time.Duration(item.LeadMinutes) * time.Minute)
}

func (item todoItem) canSnooze(now time.Time) bool {
	return item.hasReminder() && (item.Notified || !now.Before(item.reminderAt()))
}

type todoComponent struct {
	items         []todoItem
	undo          *todoUndo
	open          bool
	revealID      string
	reminderGroup map[string]time.Time // ID and deadline of each occurrence opened together
	draft         *todoDraft
	leaving       *todoDraft
	loadFailed    bool
	problem       string
	delivering    map[string]context.CancelFunc
	reminderWake  refreshTimer
	rescheduled   map[string]time.Time
}

// Keep only the affected rows. Other reminders can finish during the undo window.
type todoUndo struct {
	items   []todoItem
	index   int
	status  string
	expires time.Time
}

func (t *todoComponent) pendingUndo(now time.Time) *todoUndo {
	if t.undo != nil && !now.Before(t.undo.expires) {
		t.undo = nil
	}
	return t.undo
}

func (t *todoComponent) next() *todoItem {
	if len(t.items) == 0 || t.items[0].Done {
		return nil
	}
	return &t.items[0]
}

func sortTodos(items []todoItem) {
	slices.SortStableFunc(items, func(a, b todoItem) int {
		switch {
		case a.Done != b.Done:
			if a.Done {
				return 1
			}
			return -1
		case a.Due.IsZero() != b.Due.IsZero():
			if a.Due.IsZero() {
				return 1
			}
			return -1
		default:
			return a.Due.Compare(b.Due)
		}
	})
}

func (a *island) todosPath() string {
	return a.dataPath("todos.json")
}

func (a *island) loadTodos() {
	a.todos.undo = nil
	var items []todoItem
	data, err := os.ReadFile(a.todosPath())
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	} else if err == nil {
		err = json.Unmarshal(data, &items)
		if err == nil {
			seen := make(map[string]bool, len(items))
			for i, item := range items {
				if item.ID == "" || seen[item.ID] || strings.TrimSpace(item.Title) == "" ||
					!slices.Contains(todoLeadMinutes, item.LeadMinutes) || !slices.Contains(todoRepeatValues, item.Repeat) {
					err = fmt.Errorf("无效的待办事项 %d", i+1)
					break
				}
				seen[item.ID] = true
				if !item.Due.IsZero() {
					items[i].Due = item.Due.Local()
				}
			}
		}
	}
	a.todos.loadFailed = err != nil
	if err != nil {
		log.Printf("load todos: %v", err)
		a.todos.problem = "待办读取失败"
		return
	}
	sortTodos(items)
	a.todos.items, a.todos.problem = items, ""
	a.scheduleTodoReminders()
}

func (a *island) changeTodo(item todoItem, remove bool) bool {
	return a.changeTodoAt(item, remove, time.Now())
}

func (a *island) changeTodoAt(item todoItem, remove bool, now time.Time) bool {
	defer measurePerformance().finish("操作/修改待办")
	t := &a.todos
	index := slices.IndexFunc(t.items, func(other todoItem) bool { return other.ID == item.ID })
	before := t.items
	items := slices.Clone(before)
	completing := index >= 0 && item.Done && !before[index].Done
	rescheduled := false
	switch {
	case remove:
		if index < 0 {
			return false
		}
		items = slices.Delete(items, index, index+1)
	case index < 0:
		items = append(items, item)
	default:
		previous := items[index]
		// The editor may have opened before a notification was delivered.
		// Only carry live reminder state across edits to the same schedule.
		item.SnoozeUntil = time.Time{}
		if completing && item.Repeat != todoRepeatNone && !item.Due.IsZero() {
			if last, ok := t.rescheduled[item.ID]; ok && now.Sub(last) < todoRepeatDebounce {
				return false
			}
			item.Due = nextTodoDue(item.Due, item.Repeat, now)
			item.Done = false
			item.Notified = false
			rescheduled = true
		} else if previous.Due.Equal(item.Due) && previous.LeadMinutes == item.LeadMinutes {
			item.Notified = previous.Notified
			if item.hasReminder() {
				item.SnoozeUntil = previous.SnoozeUntil
			}
		} else {
			item.Notified = false
		}
		items[index] = item
	}
	sortTodos(items)
	if !a.commitTodoChange(items, index) {
		return false
	}
	if remove || completing {
		status := "已完成待办"
		if remove {
			status = "已删除待办"
		} else if rescheduled {
			status = "下次 " + formatTodoNextDue(item.Due, now)
		}
		t.undo = &todoUndo{items: []todoItem{before[index]}, index: index, status: status, expires: now.Add(todoUndoDuration)}
	}
	if rescheduled {
		if t.rescheduled == nil {
			t.rescheduled = make(map[string]time.Time)
		}
		t.rescheduled[item.ID] = now
	}
	return true
}

func (a *island) snoozeTodo(id string, until, now time.Time) bool {
	items := a.todos.items
	index := slices.IndexFunc(items, func(item todoItem) bool { return item.ID == id })
	if index < 0 || !items[index].canSnooze(now) {
		return false
	}
	if until.IsZero() {
		if items[index].SnoozeUntil.IsZero() {
			return false
		}
	} else if !until.After(now) {
		return false
	}
	items = slices.Clone(items)
	items[index].Notified = true
	items[index].SnoozeUntil = until.Round(0)
	return a.commitTodoChange(items, index)
}

// Commit the list before updating the panel or canceling a pending reminder.
func (a *island) commitTodoChange(items []todoItem, previousIndex int) bool {
	t := &a.todos
	if err := saveJSON(a.todosPath(), items); err != nil {
		log.Printf("save todos: %v", err)
		t.problem = "待办保存失败"
		return false
	}
	if previousIndex >= 0 {
		old := t.items[previousIndex]
		cancel := t.delivering[old.ID]
		if cancel != nil {
			cancel()
			delete(t.delivering, old.ID)
		}
		a.dismissTodoAlert(old.ID)
		if a.win != nil && (old.Notified || cancel != nil) {
			mygo.NewNotification(mygo.NotificationOptions{ID: todoNotificationPrefix + old.ID}).Close()
		}
	}
	t.items, t.problem, t.undo = items, "", nil
	a.scheduleTodoReminders()
	if a.win != nil {
		a.win.Invalidate()
	}
	return true
}

func (a *island) clearCompletedTodos(now time.Time) bool {
	t := &a.todos
	// sortTodos keeps all completed rows together at the end.
	first := slices.IndexFunc(t.items, func(item todoItem) bool { return item.Done })
	if first < 0 {
		return false
	}
	completed := t.items[first:]
	if !a.commitTodoChange(slices.Clone(t.items[:first]), -1) {
		return false
	}
	t.undo = &todoUndo{
		items: slices.Clone(completed), index: first, expires: now.Add(todoUndoDuration),
		status: fmt.Sprintf("已清空 %d 项", len(completed)),
	}
	return true
}

func (a *island) undoTodoChange(now time.Time) bool {
	t := &a.todos
	undo := t.pendingUndo(now)
	if undo == nil || t.draft != nil {
		return false
	}
	// A completed item may have moved to a different row or advanced to
	// the next occurrence. Remove that version before restoring its old slot.
	id := undo.items[0].ID
	index := slices.IndexFunc(t.items, func(item todoItem) bool { return item.ID == id })
	items := slices.Clone(t.items)
	if index >= 0 {
		items = slices.Delete(items, index, index+1)
	}
	items = slices.Insert(items, undo.index, undo.items...)
	if !a.commitTodoChange(items, index) {
		undo.expires = now.Add(todoUndoDuration)
		return false
	}
	delete(t.rescheduled, id)
	return true
}

// Delivery finishes on the UI thread, where edits and the delivery record are serialized.
func (a *island) checkTodoReminders(now time.Time, deliver func(context.Context, todoItem, func(error))) {
	t := &a.todos
	// Keep one capsule per check, in deadline order, even on resume.
	var alert capsuleAlert
	for _, item := range t.items {
		at := item.reminderAt()
		if at.IsZero() || now.Before(at) || t.delivering[item.ID] != nil {
			continue
		}
		if alert.kind == capsuleAlertNone {
			alert = capsuleAlert{kind: capsuleAlertTodo, todo: item}
		} else {
			alert.moreTodos = append(alert.moreTodos, item)
		}
		ctx, cancel := context.WithCancel(context.Background())
		t.delivering[item.ID] = cancel
		deliver(ctx, item, func(err error) {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				// Retry on an edit or restart without repeatedly requesting permission.
				log.Printf("notify todo: %v", err)
				t.problem = "系统通知未送达 · " + item.Title
				if a.win != nil {
					a.win.Invalidate()
					if a.win.IsVisible() {
						a.setExpanded(true)
					}
				}
			} else {
				delete(t.delivering, item.ID)
				cancel()
				for i := range t.items {
					if t.items[i].ID == item.ID {
						t.items[i].Notified = true
						t.items[i].SnoozeUntil = time.Time{}
						break
					}
				}
				if err := saveJSON(a.todosPath(), t.items); err != nil {
					log.Printf("save todo reminder: %v", err)
					t.problem = "提醒记录保存失败"
					if a.win != nil {
						a.win.Invalidate()
					}
				}
			}
		})
	}
	if alert.kind == capsuleAlertTodo {
		a.enqueueCapsuleAlert(alert, now)
		if a.win != nil && t.open {
			a.win.Invalidate()
		}
	}
}

func (t *todoComponent) nextReminderAt() time.Time {
	var next time.Time
	for _, item := range t.items {
		at := item.reminderAt()
		if !at.IsZero() && t.delivering[item.ID] == nil && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	return next
}

func (a *island) scheduleTodoReminders() {
	t := &a.todos
	t.reminderWake.stop()
	if a.win == nil || t.delivering == nil {
		return
	}
	if next := t.nextReminderAt(); !next.IsZero() {
		// Recheck wall time periodically in case the system clock changes.
		t.reminderWake.schedule(min(time.Until(next), time.Minute), a.runTodoReminders)
	}
}

func (a *island) runTodoReminders() {
	a.checkTodoReminders(time.Now(), func(ctx context.Context, item todoItem, finish func(error)) {
		notice := mygo.NewNotification(mygo.NotificationOptions{
			ID: todoNotificationPrefix + item.ID, Group: "todos", Title: item.Title,
			Body: "截止时间 " + item.Due.Format("2006-01-02 15:04"),
		})
		go func() {
			err := notice.ShowContext(ctx)
			mygo.RunOnMain(func() { finish(err) })
		}()
	})
	a.scheduleTodoReminders()
}

func (a *island) watchTodoReminders() {
	t := &a.todos
	t.delivering = make(map[string]context.CancelFunc)
	off := mygo.Power.OnResume(a.runTodoReminders)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		off()
		t.reminderWake.stop()
		for _, cancel := range t.delivering {
			cancel()
		}
	})
	a.runTodoReminders()
}
