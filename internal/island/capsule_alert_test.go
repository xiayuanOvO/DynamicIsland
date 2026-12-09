package island

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"dynamicisland/internal/audioout"
	"dynamicisland/internal/battery"
	"github.com/egoist/mygo/ui"
)

func TestTomorrowRainAlertWindowPersistenceAndSettings(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "settings.json")

	// Default and legacy settings without tomorrowRainAlert should default to enabled.
	if err := os.WriteFile(statePath, []byte(`{"lowBatteryAlert":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSettings(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.TomorrowRainAlert {
		t.Fatal("expected TomorrowRainAlert to default to true for existing configs")
	}

	loc := time.Local
	morning := time.Date(2026, 12, 9, 9, 30, 0, 0, loc)
	evening := time.Date(2026, 12, 9, 17, 5, 0, 0, loc)
	tomorrow := "2026-12-10"

	a := &island{
		statePath: statePath,
		settings:  loaded,
		idle: idleInfo{
			weather: idleWeather{
				condition: "多云",
				rainDates: []string{tomorrow},
			},
			forecastUntil: evening.Add(24 * time.Hour),
		},
	}

	// Morning should not trigger, and next delay should wake at 17:00 if closer than base delay.
	a.maybeTriggerRainAlert(morning)
	if a.alert.kind != capsuleAlertNone {
		t.Fatalf("rain alert should not trigger before %d:00, got %+v", tomorrowRainAlertStartHour, a.alert)
	}
	beforeEvening := time.Date(2026, 12, 9, 16, 40, 0, 0, loc)
	if got := a.weatherNextDelay(beforeEvening, time.Hour); got != 20*time.Minute {
		t.Fatalf("weatherNextDelay before evening = %v, want 20m", got)
	}

	// Evening triggers once and persists to data/alerts.json.
	a.maybeTriggerRainAlert(evening)
	if a.alert.kind != capsuleAlertTomorrowRain {
		t.Fatalf("expected tomorrow rain alert in evening, got %+v", a.alert)
	}

	// Restarting with a fresh island instance should not re-trigger on the same day & city.
	restarted := &island{
		statePath: statePath,
		settings:  loaded,
		idle: idleInfo{
			weather: idleWeather{
				condition: "多云",
				rainDates: []string{tomorrow},
			},
			forecastUntil: evening.Add(24 * time.Hour),
		},
	}
	restarted.loadAlertState()
	restarted.maybeTriggerRainAlert(evening.Add(15 * time.Minute))
	if restarted.alert.kind != capsuleAlertNone {
		t.Fatalf("restarted island should suppress duplicate rain alert for same day/city, got %+v", restarted.alert)
	}

	// Switching to another city with rain tomorrow should alert for the new city.
	restarted.settings.WeatherCity = weatherCity{ID: 101, Name: "杭州", Latitude: 30.25, Longitude: 120.17}
	restarted.maybeTriggerRainAlert(evening.Add(20 * time.Minute))
	if restarted.alert.kind != capsuleAlertTomorrowRain {
		t.Fatalf("switching city should allow rain alert for new city, got %+v", restarted.alert)
	}

	// Disabling TomorrowRainAlert should persist as false and block alerts.
	restarted.settings.TomorrowRainAlert = false
	if err := restarted.settings.save(statePath); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadSettings(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.TomorrowRainAlert {
		t.Fatal("disabled TomorrowRainAlert should remain false after reload")
	}
	restarted.settings = reloaded
	restarted.clearAllCapsuleAlerts()
	restarted.resetAlertState()
	restarted.maybeTriggerRainAlert(evening.Add(30 * time.Minute))
	if restarted.alert.kind != capsuleAlertNone {
		t.Fatalf("disabled TomorrowRainAlert should suppress rain alert, got %+v", restarted.alert)
	}
}

func TestLowBatteryPersistenceCriticalAndDailyRenotify(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "settings.json")
	baseTime := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)

	runCheck := func(percent int, charging bool, at time.Time) (int, capsuleAlertKind) {
		var notified int
		a := &island{
			statePath: statePath,
			settings:  appSettings{LowBatteryAlert: true},
			battery: islandBattery{
				readings: []battery.Reading{
					{ID: "mouse-1", Name: "ROG Keris", Kind: battery.Mouse, Percent: percent, Charging: charging},
				},
				notifyLow: func(battery.Reading) { notified++ },
			},
		}
		a.loadAlertState()
		a.checkLowBattery(at)
		return notified, a.alert.kind
	}

	// First drop to 14% notifies once.
	if n, kind := runCheck(14, false, baseTime); n != 1 || kind != capsuleAlertLowBattery {
		t.Fatalf("initial 14%% should notify once, got n=%d kind=%v", n, kind)
	}

	// Restarting while still at 14% or 12% should stay quiet.
	if n, kind := runCheck(14, false, baseTime.Add(10*time.Minute)); n != 0 || kind != capsuleAlertNone {
		t.Fatalf("restart at 14%% should not re-notify, got n=%d kind=%v", n, kind)
	}
	if n, kind := runCheck(12, false, baseTime.Add(20*time.Minute)); n != 0 || kind != capsuleAlertNone {
		t.Fatalf("restart at 12%% should not re-notify, got n=%d kind=%v", n, kind)
	}

	// Dropping to critical 5% (down >= 5% from 14%) re-notifies once.
	if n, kind := runCheck(5, false, baseTime.Add(time.Hour)); n != 1 || kind != capsuleAlertLowBattery {
		t.Fatalf("critical drop to 5%% should re-notify once, got n=%d kind=%v", n, kind)
	}
	// Restarting while still at 5% or 4% should not repeat.
	if n, kind := runCheck(5, false, baseTime.Add(2*time.Hour)); n != 0 || kind != capsuleAlertNone {
		t.Fatalf("restart at 5%% should not repeat critical alert, got n=%d kind=%v", n, kind)
	}
	if n, kind := runCheck(4, false, baseTime.Add(3*time.Hour)); n != 0 || kind != capsuleAlertNone {
		t.Fatalf("restart at 4%% should not repeat critical alert, got n=%d kind=%v", n, kind)
	}

	// Next day (24h later) while still low should gently re-notify once.
	if n, kind := runCheck(12, false, baseTime.Add(25*time.Hour)); n != 1 || kind != capsuleAlertLowBattery {
		t.Fatalf("low battery still present after 24h should re-notify, got n=%d kind=%v", n, kind)
	}

	// Charging clears persisted state so the next low-battery drop notifies again.
	if n, _ := runCheck(12, true, baseTime.Add(26*time.Hour)); n != 0 {
		t.Fatalf("charging should not notify, got n=%d", n)
	}
	if n, kind := runCheck(14, false, baseTime.Add(27*time.Hour)); n != 1 || kind != capsuleAlertLowBattery {
		t.Fatalf("after charging reset, 14%% should notify again, got n=%d kind=%v", n, kind)
	}
}

func TestCapsuleAlertStartupDelayQueueAndPriority(t *testing.T) {
	a := &island{
		settings: appSettings{LowBatteryAlert: true, TomorrowRainAlert: true},
	}
	view := ui.NewTester(func(c *ui.Context) { a.header(c, 0) }, capsuleAlertTodoWidth, idleCapsuleHeight)
	start := view.Now()
	a.alertHoldUntil = start.Add(startupAlertDelay)

	mouse := battery.Reading{ID: "mouse-1", Name: "无线鼠标", Kind: battery.Mouse, Percent: 12}
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertTomorrowRain}, start)
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertLowBattery, device: mouse}, start)
	view.Frame()
	if a.alert.kind != capsuleAlertNone {
		t.Fatalf("deferred alerts should wait for startup delay, got %+v", a.alert)
	}

	// Strong todo reminder bypasses startup delay immediately.
	dueTodo := todoItem{ID: "todo-1", Title: "提交周报", Due: start.Add(10 * time.Minute)}
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertTodo, todo: dueTodo}, start)
	if a.alert.kind != capsuleAlertTodo {
		t.Fatalf("strong todo alert should show immediately during startup delay, got %+v", a.alert)
	}
	view.Frame() // Real window invalidates on presentCapsuleAlert.

	// After todo alert finishes (past startup delay), low battery should precede rain by priority.
	view.Advance(capsuleAlertDuration + 50*time.Millisecond)
	if a.alert.kind != capsuleAlertLowBattery || a.alert.device.ID != "mouse-1" {
		t.Fatalf("low battery should dequeue before tomorrow rain, got %+v", a.alert)
	}
	// While rain is queued behind low battery, capsule should keep alert width during exit.
	if !a.capsuleAlertWantsWidth(view.Now().Add(capsuleAlertDuration - capsuleAlertExit/2)) {
		t.Fatal("capsule should preserve alert width during exit when another alert is queued")
	}

	// After low battery finishes, tomorrow rain plays next.
	view.Advance(capsuleAlertDuration + 50*time.Millisecond)
	if a.alert.kind != capsuleAlertTomorrowRain {
		t.Fatalf("tomorrow rain should dequeue after low battery, got %+v", a.alert)
	}

	// Strong timer alert interrupting rain re-queues rain so it plays after timer ends.
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertTimer, timerTitle: "专注结束", timerLabel: "休息 5 分钟"}, view.Now())
	if a.alert.kind != capsuleAlertTimer {
		t.Fatalf("timer alert should preempt tomorrow rain, got %+v", a.alert)
	}
	view.Frame()
	view.Advance(capsuleAlertDuration + 50*time.Millisecond)
	if a.alert.kind != capsuleAlertTomorrowRain {
		t.Fatalf("interrupted rain alert should resume after timer alert finishes, got %+v", a.alert)
	}
}

func TestCapsuleAlertClickNavigationAndEscapeDismiss(t *testing.T) {
	a := &island{
		idle: idleInfo{
			weather: idleWeather{condition: "小雨", temperature: 16, icon: weatherRainIcon},
		},
		battery: islandBattery{
			readings: []battery.Reading{
				{ID: "mouse-1", Name: "鼠标", Kind: battery.Mouse, Percent: 10},
			},
		},
	}
	view := ui.NewTester(func(c *ui.Context) {
		a.header(c, 0)
		a.shortcuts(c)
	}, capsuleAlertWidth, idleCapsuleHeight)

	// Clicking tomorrow rain capsule clears alert and opens weather detail.
	a.showCapsuleAlert(capsuleAlertTomorrowRain, battery.Reading{}, view.Now())
	view.Frame()
	if err := view.Click("展开灵动岛"); err != nil {
		t.Fatal(err)
	}
	if a.alert.kind != capsuleAlertNone || !a.expanded || !a.idle.weatherOpen {
		t.Fatalf("clicking rain alert should open weather detail, got alert=%v expanded=%v weatherOpen=%v", a.alert.kind, a.expanded, a.idle.weatherOpen)
	}

	// Clicking low battery capsule clears alert and opens main panel with battery overview.
	a.expanded = false
	a.idle.weatherOpen = false
	a.todos.open = true
	a.showCapsuleAlert(capsuleAlertLowBattery, a.battery.readings[0], view.Now())
	view.Frame()
	if err := view.Click("展开灵动岛"); err != nil {
		t.Fatal(err)
	}
	if a.alert.kind != capsuleAlertNone || !a.expanded || a.todos.open || a.idle.weatherOpen {
		t.Fatalf("clicking low battery alert should open main panel overview, got alert=%v expanded=%v todos=%v weather=%v",
			a.alert.kind, a.expanded, a.todos.open, a.idle.weatherOpen)
	}

	// Pressing Escape dismisses an active non-volume alert while collapsed.
	a.expanded = false
	a.showCapsuleAlert(capsuleAlertTomorrowRain, battery.Reading{}, view.Now())
	view.Frame()
	view.Key(0, ui.KeyEscape)
	if a.alert.kind != capsuleAlertNone {
		t.Fatalf("pressing Escape should dismiss active capsule alert, got %+v", a.alert)
	}
}

func TestIdleSettingsHasTomorrowRainSwitch(t *testing.T) {
	a := island{
		statePath:    filepath.Join(t.TempDir(), "settings.json"),
		settingsPage: settingsPageIdle,
		settings:     appSettings{LowBatteryAlert: true, TomorrowRainAlert: true},
	}
	view := ui.NewTester(a.settingsView, settingsWidth, settingsHeight+240)
	view.UseScreenReader()
	if !view.HasText("明日有雨提醒") {
		t.Fatalf("idle settings should show tomorrow rain alert switch: %v", view.Texts())
	}
	for range 30 {
		if view.Focused("明日有雨提醒") {
			break
		}
		view.Key(0, ui.KeyTab)
	}
	if !view.Focused("明日有雨提醒") {
		t.Fatal("tomorrow rain switch should be reachable by keyboard focus")
	}
	view.Key(0, ui.KeySpace)
	if a.settings.TomorrowRainAlert {
		t.Fatal("toggling tomorrow rain switch should disable TomorrowRainAlert")
	}
}

func TestBatteryNotificationClickPreservesActiveTodoDraft(t *testing.T) {
	due := time.Date(2026, 12, 10, 14, 30, 0, 0, time.Local)
	draft := &todoDraft{
		item: todoItem{
			Title:       "未保存的待办草稿",
			Due:         due,
			LeadMinutes: 15,
		},
		scheduled: true,
	}
	a := &island{
		expanded: true,
		todos: todoComponent{
			open:  true,
			draft: draft,
		},
		battery: islandBattery{
			readings: []battery.Reading{
				{ID: "mouse-1", Name: "无线鼠标", Kind: battery.Mouse, Percent: 10},
			},
		},
	}

	// Clicking a low-battery system notification while editing a todo draft must not drop the draft.
	a.handleNotificationClick("battery-mouse-1:0")
	if !a.expanded || !a.todos.open || a.todos.draft != draft || a.todos.draft.item.Title != "未保存的待办草稿" {
		t.Fatalf("battery notification click should preserve active todo draft, got expanded=%v todosOpen=%v draft=%+v",
			a.expanded, a.todos.open, a.todos.draft)
	}

	// Once no todo draft is active, clicking the battery notification opens the main panel overview.
	a.todos.draft = nil
	a.handleNotificationClick("battery-mouse-1:0")
	if !a.expanded || a.todos.open || a.todos.draft != nil {
		t.Fatalf("battery notification click without draft should open main panel, got expanded=%v todosOpen=%v draft=%+v",
			a.expanded, a.todos.open, a.todos.draft)
	}
}

func TestQueuedAlertWaitsWhilePanelExpandedOrHidden(t *testing.T) {
	a := &island{
		settings: appSettings{LowBatteryAlert: true, TomorrowRainAlert: true},
		idle: idleInfo{
			weather: idleWeather{condition: "晴", temperature: 18, icon: weatherSunIcon},
		},
		battery: islandBattery{
			readings: []battery.Reading{
				{ID: "mouse-1", Name: "无线鼠标", Kind: battery.Mouse, Percent: 10},
			},
		},
	}
	view := ui.NewTester(func(c *ui.Context) {
		a.advanceCapsuleAlert(c.Now())
		a.header(c, 0)
	}, capsuleAlertWidth, idleCapsuleHeight)

	// Queue low battery and tomorrow rain together.
	now := view.Now()
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertLowBattery, device: a.battery.readings[0]}, now)
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertTomorrowRain}, now)
	view.Frame()
	if a.alert.kind != capsuleAlertLowBattery || len(a.alertQueue) != 1 {
		t.Fatalf("expected low battery active and rain queued, got alert=%+v queue=%+v", a.alert, a.alertQueue)
	}

	// Clicking the low-battery alert expands the panel; staying open longer than capsuleAlertDuration
	// must not dequeue or expire the queued rain alert.
	if err := view.Click("展开灵动岛"); err != nil {
		t.Fatal(err)
	}
	if !a.expanded || a.alert.kind != capsuleAlertNone {
		t.Fatalf("clicking low battery alert should expand panel and clear current alert, got expanded=%v alert=%+v", a.expanded, a.alert)
	}
	view.Advance(2 * capsuleAlertDuration)
	if a.alert.kind != capsuleAlertNone || len(a.alertQueue) != 1 || a.alertQueue[0].kind != capsuleAlertTomorrowRain {
		t.Fatalf("queued rain alert should stay waiting while panel is expanded, got alert=%+v queue=%+v", a.alert, a.alertQueue)
	}

	// Collapsing the panel should finally present the queued rain alert for its full duration.
	a.expanded = false
	view.Frame()
	if a.alert.kind != capsuleAlertTomorrowRain || len(a.alertQueue) != 0 {
		t.Fatalf("collapsing panel should dequeue waiting rain alert, got alert=%+v queue=%+v", a.alert, a.alertQueue)
	}
	view.Advance(capsuleAlertEnter)
	if !view.HasText("明日有雨") {
		t.Fatalf("queued rain alert should be visible after collapsing panel: %v", view.Texts())
	}

	// Enqueuing an alert while hidden for fullscreen should also wait until visible again.
	view.Advance(capsuleAlertDuration)
	a.hiddenForFullscreen = true
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertLowBattery, device: a.battery.readings[0]}, view.Now())
	view.Advance(2 * capsuleAlertDuration)
	if a.alert.kind != capsuleAlertNone || len(a.alertQueue) != 1 {
		t.Fatalf("alert enqueued while hidden for fullscreen should wait in queue, got alert=%+v queue=%+v", a.alert, a.alertQueue)
	}
	a.hiddenForFullscreen = false
	view.Frame()
	if a.alert.kind != capsuleAlertLowBattery {
		t.Fatalf("queued alert should present after leaving fullscreen, got %+v", a.alert)
	}
}

func TestVolumeHUDResumesInterruptedCapsuleAlert(t *testing.T) {
	a := &island{}
	view := ui.NewTester(func(c *ui.Context) {
		a.advanceCapsuleAlert(c.Now())
		a.header(c, 0)
	}, capsuleAlertVolumeWidth, idleCapsuleHeight)

	// Start with a tomorrow rain alert just appearing.
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertTomorrowRain}, view.Now())
	view.Frame()
	view.Advance(capsuleAlertEnter)
	if !view.HasText("明日有雨") {
		t.Fatalf("expected tomorrow rain alert before volume change: %v", view.Texts())
	}

	// Adjusting volume interrupts the rain alert without discarding it; continuous adjustments keep extending HUD.
	a.showVolumeCapsuleHUD(audioout.VolumeState{Level: 0.60}, view.Now())
	view.Frame()
	view.Advance(capsuleVolumeEnter)
	if a.alert.kind != capsuleAlertVolume || !view.HasText("60%") {
		t.Fatalf("expected volume HUD to preempt rain alert, got kind=%v texts=%v", a.alert.kind, view.Texts())
	}
	a.showVolumeCapsuleHUD(audioout.VolumeState{Level: 0.72}, view.Now())
	view.Frame()
	if len(a.alertQueue) != 1 || a.alertQueue[0].kind != capsuleAlertTomorrowRain {
		t.Fatalf("expected interrupted rain alert to remain queued once, got %+v", a.alertQueue)
	}

	// After volume HUD finishes, the interrupted rain alert resumes and displays cleanly.
	view.Advance(capsuleVolumeHold + capsuleVolumeExit + 50*time.Millisecond)
	if a.alert.kind != capsuleAlertTomorrowRain {
		t.Fatalf("expected interrupted rain alert to resume after volume HUD, got %+v", a.alert)
	}
	view.Advance(capsuleAlertEnter)
	if !view.HasText("明日有雨") {
		t.Fatalf("resumed rain alert should be visible after volume HUD ends: %v", view.Texts())
	}

	// Strong todo alerts interrupted by volume HUD should also resume afterward.
	todo := todoItem{ID: "todo-1", Title: "提交周报", Due: view.Now().Add(10 * time.Minute)}
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertTodo, todo: todo}, view.Now())
	view.Frame()
	a.showVolumeCapsuleHUD(audioout.VolumeState{Level: 0.50}, view.Now())
	view.Frame()
	view.Advance(capsuleVolumeDuration + 50*time.Millisecond)
	if a.alert.kind != capsuleAlertTodo || a.alert.todo.ID != "todo-1" {
		t.Fatalf("expected interrupted todo alert to resume after volume HUD, got %+v", a.alert)
	}
}
