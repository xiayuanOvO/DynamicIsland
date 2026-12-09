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

	"github.com/egoist/mygo/ui"
)

func TestProcessUsage(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("native process counters unavailable")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	id := currentThreadID()
	before := samplePerformance()
	after := samplePerformance()
	_, found := after.threads[id]
	t.Logf("tid=%d threads=%d cpu=%v rss=%d", id, len(after.threads), after.cpu, after.rss)
	if id == 0 || !found || before.cpu < 0 || after.cpu < before.cpu || after.rss == 0 || after.goroutines == 0 {
		t.Fatal("native counters unavailable or invalid")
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
	a := island{settingsPage: settingsPageApp, debugUnlocked: true, statePath: filepath.Join(t.TempDir(), "settings.json")}
	view := ui.NewTester(a.settingsView, settingsWidth, settingsHeight+240)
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
	if err := view.Click("记录性能日志"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(performanceLogs.path)
	if err != nil || activePerformance.Load() != nil || !bytes.Contains(data, []byte("构建/设置")) || !bytes.Contains(data, []byte("停止采样")) {
		t.Fatalf("missing final report: %q, %v", data, err)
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
		data, err := os.ReadFile(filepath.Join(dir, name))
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

	a := island{settingsPage: settingsPageApp, debugUnlocked: true, statePath: filepath.Join(dir, "settings.json")}
	view := ui.NewTester(a.settingsView, settingsWidth, settingsHeight+540)
	if err := view.Click("查看性能日志"); err != nil {
		t.Fatal(err)
	}
	if !a.performanceViewer.open || a.appLogViewer.open || !view.HasText(performanceLogs.text()) {
		t.Fatal("the performance viewer did not open independently")
	}
	if err := view.Click("清理性能日志"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(performanceLogs.path); !os.IsNotExist(err) || performanceLogs.text() != "" || read("app.log") != app {
		t.Fatal("clearing performance logs should leave application logs intact")
	}
	performanceLogs.Write([]byte("保留的性能记录\n"))
	if err := view.Click("清理运行日志"); err != nil {
		t.Fatal(err)
	}
	flushLogs()
	if _, err := os.Stat(appLogs.path); !os.IsNotExist(err) || appLogs.text() != "" || read("performance.log") != "保留的性能记录\n" {
		t.Fatal("clearing application logs should leave pending performance logs intact")
	}
}
