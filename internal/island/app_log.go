package island

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	appLogBatch    = 32
	appLogDelay    = 5 * time.Second
	appLogMaxLines = 300
	appLogMaxBytes = 128 << 10
)

type appLogStore struct {
	disk        sync.Mutex
	mu          sync.Mutex
	pending     []string
	timer       *time.Timer
	writeFailed bool
	path        string
	lines       []string
}

var (
	appLogs         = &appLogStore{}
	performanceLogs = &appLogStore{}
)

// MyGo sends optional per-frame statistics through the standard Go logger.
type appLogOutput struct{}

func (appLogOutput) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("mygo: frame ")) || bytes.Contains(p, []byte(" frames a second, uncapped: ")) {
		return performanceLogs.Write(p)
	}
	return appLogs.Write(p)
}

func flushLogs() {
	performanceLogs.flush()
	appLogs.flush()
}

func initAppLogging(statePath string) {
	dir := filepath.Dir(statePath)
	appLogs.init(filepath.Join(dir, "app.log"))
	performanceLogs.init(filepath.Join(dir, "performance.log"))
	log.SetOutput(io.MultiWriter(os.Stderr, appLogOutput{}))
}

func (l *appLogStore) init(path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.path = path
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return
	}
	raw := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	if len(raw) > appLogMaxLines {
		raw = raw[len(raw)-appLogMaxLines:]
	}
	l.lines = raw
}

func (l *appLogStore) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	text := string(bytes.TrimRight(p, "\r\n"))
	if text == "" {
		return len(p), nil
	}
	lines := strings.Split(text, "\n")
	l.lines = append(l.lines, lines...)
	if len(l.lines) > appLogMaxLines {
		l.lines = l.lines[len(l.lines)-appLogMaxLines:]
	}
	if l.path != "" {
		previous := len(l.pending)
		l.pending = append(l.pending, lines...)
		if l.timer == nil {
			l.timer = time.AfterFunc(appLogDelay, l.flush)
		}
		if previous < appLogBatch && len(l.pending) >= appLogBatch {
			l.timer.Reset(0)
		}
	}
	return len(p), nil
}

// Serialize file operations without holding the log viewer's lock during I/O.
func (l *appLogStore) flush() {
	l.disk.Lock()
	defer l.disk.Unlock()
	l.mu.Lock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	if len(l.pending) == 0 {
		l.mu.Unlock()
		return
	}
	path, lines, batch := l.path, l.lines, l.pending
	l.pending = nil
	l.mu.Unlock()

	err := os.MkdirAll(filepath.Dir(path), 0700)
	if err == nil {
		data := strings.Join(batch, "\n") + "\n"
		if info, statErr := os.Stat(path); len(data) > appLogMaxBytes || (statErr == nil && info.Size()+int64(len(data)) > appLogMaxBytes) {
			data = strings.Join(lines, "\n") + "\n"
			if len(data) > appLogMaxBytes {
				data = data[len(data)-appLogMaxBytes:]
				if _, tail, _ := strings.Cut(data, "\n"); tail != "" {
					data = tail
				}
			}
			err = os.WriteFile(path, []byte(data), 0600)
		} else {
			var f *os.File
			f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
			if err == nil {
				_, err = f.WriteString(data)
				if closeErr := f.Close(); err == nil {
					err = closeErr
				}
			}
		}
	}
	l.mu.Lock()
	l.writeFailed = err != nil
	if err != nil {
		l.pending = append(batch, l.pending...)
		if len(l.pending) > appLogMaxLines {
			l.pending = l.pending[len(l.pending)-appLogMaxLines:]
		}
	}
	l.mu.Unlock()
}

func (l *appLogStore) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

func (l *appLogStore) status() (count int, failed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.lines), l.writeFailed
}

func (l *appLogStore) clear() error {
	l.disk.Lock()
	defer l.disk.Unlock()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	l.pending, l.writeFailed = nil, false
	l.lines = nil
	if l.path != "" {
		if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

type logViewer struct {
	open     bool
	clearErr string
}

func (v *logViewer) settings(c *ui.Context, store *appLogStore, title string) {
	count, failed := store.status()
	settingsRow(c.Key("log-settings")).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, title).FontSize(13).TextColor(c.Theme().Text)
			if v.clearErr != "" {
				ui.Text(c, v.clearErr).FontSize(11).TextColor(colorsFor(c.Theme().Dark).problem)
			} else if failed {
				ui.Text(c, "日志写入失败，请检查磁盘空间和目录权限").FontSize(11).TextColor(colorsFor(c.Theme().Dark).problem)
			}
		})
		action := "查看"
		if v.open {
			action = "收起"
		}
		if ui.Button(c.Key("toggle-logs"), action+"日志").Label(action + title).Height(settingsControlHeight).FontSize(12).Clicked() {
			v.open = !v.open
			v.clearErr = ""
		}
		if ui.Button(c.Key("clear-logs"), "清理日志").Label("清理" + title).Height(settingsControlHeight).FontSize(12).Disabled(count == 0).Clicked() {
			if err := store.clear(); err != nil {
				v.clearErr = "清理日志失败"
			} else {
				v.clearErr = ""
				c.Announce(title + "已清理")
			}
		}
		if store == performanceLogs {
			enabled := activePerformance.Load() != nil
			if ui.Switch(c.Key("performance-switch"), &enabled).Label("记录性能日志").Changed() {
				setPerformanceLogging(enabled)
			}
			if enabled && v.open {
				c.After(performanceInterval)
			}
		}
	})
	if v.open {
		settingsDivider(c)
		content := store.text()
		if content == "" {
			content = "暂无日志"
		}
		colors := colorsFor(c.Theme().Dark)
		ui.Column(c).FillWidth().Padding(10, settingsCardPadX, 12).Children(func() {
			ui.Scroll(c.Key("log-scroll")).FillWidth().Height(156).Radius(8).
				Background(colors.mediaPreview).Border(1, colors.hairline).Padding(10, 12).Children(func() {
				ui.Text(c, content).FillWidth().FontSize(11).TextColor(c.Theme().TextMuted)
			})
		})
	}
}
