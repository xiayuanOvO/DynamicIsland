package island

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestProcessUsage(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("native process counters unavailable")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	id := currentThreadID()
	before := samplePerformance(true)
	after := samplePerformance(true)
	_, found := after.threads[id]
	t.Logf("tid=%d threads=%d cpu=%v rss=%d", id, len(after.threads), after.cpu, after.rss)
	if id == 0 || !found || before.cpu < 0 || after.cpu < before.cpu || after.rss == 0 || after.goroutines == 0 {
		t.Fatal("native counters unavailable or invalid")
	}
	live := samplePerformance(false)
	if live.threads != nil || live.cpu < after.cpu || live.rss == 0 || live.goroutines == 0 {
		t.Fatal("live monitor should read process counters without enumerating threads")
	}
}

func TestPerformanceSummary(t *testing.T) {
	var buf bytes.Buffer
	s := performanceSession{logger: log.New(&buf, "", 0), uiThread: 12, timings: map[string]performanceTiming{
		"绘制/频谱": {count: 2, total: 6 * time.Millisecond, longest: 4 * time.Millisecond},
	}}
	prev := performanceSample{at: time.Now(), processUsage: processUsage{cpu: time.Second, threads: map[uint64]time.Duration{12: time.Second, 20: time.Second}}}
	next := performanceSample{at: prev.at.Add(2 * time.Second), processUsage: processUsage{cpu: 2 * time.Second, threads: map[uint64]time.Duration{12: 1500 * time.Millisecond, 20: 1200 * time.Millisecond, 33: time.Second}}}
	s.report(prev, next)
	for _, part := range []string{"CPU=50.0%", "界面CPU=25.0%", "TID[20]=10.0%", "绘制/频谱 次数=2 总计=6ms 平均=3ms 最长=4ms"} {
		if !strings.Contains(buf.String(), part) {
			t.Fatalf("missing %q in %s", part, &buf)
		}
	}
	if strings.Contains(buf.String(), "TID[33]") || len(s.timings) != 0 {
		t.Fatal("counters leaked across sampling intervals")
	}
}

func TestPerformanceSwitch(t *testing.T) {
	old := performanceLogs
	performanceLogs = &appLogStore{}
	performanceLogs.init(filepath.Join(t.TempDir(), "performance.log"))
	defer func() {
		setPerformanceLogging(false)
		performanceLogs = old
	}()
	a := island{settingsPage: settingsPageDebug, statePath: filepath.Join(t.TempDir(), "settings.json")}
	view := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
	if err := view.Click("开启调试模式"); err != nil {
		t.Fatal(err)
	}
	if activePerformance.Load() != nil {
		t.Fatal("performance logging enabled by default")
	}
	if err := view.Click("记录性能日志"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if activePerformance.Load() == nil || !strings.Contains(performanceLogs.text(), "开始采样") {
		t.Fatal("debug switch did not start a sampling session")
	}
	if err := view.Click("显示性能监控悬浮窗"); err != nil {
		t.Fatal(err)
	}
	if a.monitor != nil || activePerformance.Load() == nil {
		t.Fatal("hiding the monitor should leave performance logging enabled")
	}
	if err := view.Click("显示性能监控悬浮窗"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("记录性能日志"); err != nil {
		t.Fatal(err)
	}
	if a.monitor == nil {
		t.Fatal("stopping performance logging should leave the monitor running")
	}
	data, err := os.ReadFile(performanceLogs.path)
	if err != nil || activePerformance.Load() != nil || !bytes.Contains(data, []byte("构建/设置")) || !bytes.Contains(data, []byte("停止采样")) {
		t.Fatalf("missing final report: %q, %v", data, err)
	}
	if err := view.Click("记录性能日志"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("开启调试模式"); err != nil {
		t.Fatal(err)
	}
	if a.monitor != nil || activePerformance.Load() != nil || strings.Count(performanceLogs.text(), "停止采样") != 2 {
		t.Fatal("leaving debug mode should stop both the monitor and logging")
	}
}

func TestPerformanceMonitorRates(t *testing.T) {
	m := &performanceMonitor{}
	prev := performanceSample{at: time.Now(), processUsage: processUsage{cpu: time.Second, rss: 120 * mib}, allocated: 8 * mib, gc: 5}
	m.sample(prev, false)
	if len(m.cpu) != 0 || len(m.hz) != 0 || m.alloc != "—" || m.gc != "—" || m.rss[0] != 120 {
		t.Fatal("only absolute values are available before the first interval")
	}
	for i := range 120 {
		at := prev.at.Add(time.Duration(i) * time.Second / 60)
		m.frame(at)
		m.frame(at) // The alert and the root painted in the same frame.
	}
	next := performanceSample{
		at: prev.at.Add(2 * time.Second), processUsage: processUsage{cpu: 4 * time.Second, rss: 128 * mib},
		heap: 12 * mib, allocated: 11 * mib, gc: 6, goroutines: 34,
	}
	m.sample(next, false)
	if m.hz[0] != 60 || m.cpu[0] != 150 || m.alloc != "1.5 MiB/s" || m.gc != "0.5 次/s" {
		t.Fatalf("expected rates over the actual elapsed time, got %+v", m)
	}
	a := island{monitor: m, debugMode: true}
	m.nextSample = next.at.Add(time.Second)
	view := ui.NewTesterWith(func(c *ui.Context) { m.view(c, &a) }, monitorWidth, monitorHeight, ui.TesterOptions{Now: next.at})
	for _, text := range []string{"主窗重绘", "60.0", "Hz", "CPU", "150.0", "常驻内存", "128.0", "12.0 MiB", "1.5 MiB/s", "34", "0.5 次/s"} {
		if !view.HasText(text) {
			t.Fatalf("missing %q in %v", text, view.Texts())
		}
	}
	for range monitorPoints {
		next.at = next.at.Add(time.Second)
		m.sample(next, false)
	}
	if len(m.hz) != monitorPoints || m.hz[0] != 0 || m.hz[monitorPoints-1] != 0 || len(m.rss) != monitorPoints {
		t.Fatal("the monitor should bound history and show zero when the window is idle")
	}
	next.at = next.at.Add(time.Second)
	next.processUsage = processUsage{cpu: -1}
	m.sample(next, true)
	view.Frame()
	if !view.HasText("全屏重绘") || len(m.hz) != 0 || len(m.cpu) != 0 || len(m.rss) != 0 {
		t.Fatalf("stale values after switching windows or losing counters: %v", view.Texts())
	}
	if err := view.Click("关闭性能监控"); err != nil {
		t.Fatal(err)
	}
	if a.monitor != nil || !a.debugMode {
		t.Fatal("closing the floating window should leave debug mode enabled")
	}
}

func TestPerformanceMonitorDraws(t *testing.T) {
	a := island{monitor: &performanceMonitor{}}
	a.settings.IdleItems = defaultIdleItems
	for i, item := range a.settings.IdleItems {
		a.settings.IdleItems[i].Hidden = item.ID != idleItemClock
	}
	a.shownFrame = a.targetFrame()
	a.animation.to = a.shownFrame
	a.canvas.bounds = mygo.Rectangle{Width: int(a.shownFrame.width), Height: int(a.shownFrame.height)}
	a.cursorPoint = func() mygo.Point { return mygo.Point{Y: -100} }
	view := ui.NewTesterWith(a.view, a.canvas.bounds.Width, a.canvas.bounds.Height, ui.TesterOptions{Now: time.Unix(0, 0)})
	if a.monitor.frames != 1 || view.FramePending() {
		t.Fatalf("the monitor should count the first paint without requesting another, got %d", a.monitor.frames)
	}
	view.Advance(50 * time.Millisecond)
	view.Frame()
	if a.monitor.frames != 2 {
		t.Fatalf("missed the main window repaint: %d", a.monitor.frames)
	}
}

func TestPerformanceIntervalAndIdleWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := performanceLogs
		performanceLogs = &appLogStore{}
		defer func() {
			setPerformanceLogging(false)
			performanceLogs = old
		}()
		setPerformanceLogging(true)
		synctest.Wait()
		for range 60 {
			timer := measurePerformance()
			time.Sleep(time.Millisecond)
			timer.finish("绘制/频谱")
		}
		time.Sleep(performanceInterval)
		synctest.Wait()
		got := performanceLogs.text()
		if strings.Count(got, "绘制/频谱") != 1 || !strings.Contains(got, "次数=60 总计=60ms") || !strings.Contains(got, "主窗构建=0") {
			t.Fatalf("unexpected report: %s", got)
		}
		time.Sleep(performanceInterval)
		synctest.Wait()
		if got := performanceLogs.text(); strings.Count(got, "绘制/频谱") != 1 || strings.Count(got, "主窗构建=0") != 2 {
			t.Fatalf("idle report reused old work: %s", got)
		}
	})
}

func TestPerformanceAndAppLogIsolation(t *testing.T) {
	oldApp, oldPerf, oldOutput := appLogs, performanceLogs, log.Writer()
	appLogs, performanceLogs = &appLogStore{}, &appLogStore{}
	dir := t.TempDir()
	initAppLogging(filepath.Join(dir, "settings.json"))
	defer func() {
		setPerformanceLogging(false)
		flushLogs()
		log.SetOutput(oldOutput)
		appLogs, performanceLogs = oldApp, oldPerf
	}()

	log.Print("普通应用记录")
	setPerformanceLogging(true)
	log.Print("mygo: frame 7 took 18 ms: build 2")
	log.Print("mygo: 60 frames a second, uncapped: 16.7 ms a frame")
	setPerformanceLogging(false)
	if _, err := os.Stat(appLogs.path); !os.IsNotExist(err) {
		t.Fatal("stopping performance logging also flushed the pending app batch")
	}
	flushLogs()
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "logs", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	app, perf := read("app.log"), read("performance.log")
	if !strings.Contains(app, "普通应用记录") || strings.Contains(app, "[性能]") || strings.Contains(app, "mygo:") ||
		strings.Contains(perf, "普通应用记录") || !strings.Contains(perf, "停止采样") || strings.Count(perf, "mygo:") != 2 {
		t.Fatalf("unexpected log routing: app=%q performance=%q", app, perf)
	}

	a := island{settingsPage: settingsPageDebug, debugMode: true, statePath: filepath.Join(dir, "settings.json")}
	view := ui.NewTester(a.settingsView, settingsWidth, settingsHeight+540)
	if _, ok := view.Find("打开性能日志目录"); !ok || view.HasText(performanceLogs.text()) {
		t.Fatal("debug settings should offer the performance log directory without inline logs")
	}
	if err := view.Click("清理性能日志"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(performanceLogs.path); !os.IsNotExist(err) || performanceLogs.text() != "" || read("app.log") != app {
		t.Fatal("clearing performance logs should leave application logs intact")
	}
	performanceLogs.Write([]byte("保留的性能记录\n"))
	if err := view.Click("应用"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("清理运行日志"); err != nil {
		t.Fatal(err)
	}
	flushLogs()
	if _, err := os.Stat(appLogs.path); !os.IsNotExist(err) || appLogs.text() != "" || read("performance.log") != "保留的性能记录\n" {
		t.Fatal("clearing application logs should leave pending performance logs intact")
	}
}
