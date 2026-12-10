package island

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func (l *appLogStore) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

func TestAppLogBatchAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	synctest.Test(t, func(t *testing.T) {
		store := &appLogStore{}
		store.init(path)
		line := []byte("示例日志\n")
		for range appLogBatch - 1 {
			store.Write(line)
		}
		time.Sleep(appLogDelay - time.Nanosecond)
		if _, err := os.Stat(path); !os.IsNotExist(err) || !strings.Contains(store.text(), "示例日志") {
			t.Fatal("a partial batch should only be visible in memory")
		}
		store.Write(line)
		synctest.Wait()
		data, err := os.ReadFile(path)
		if err != nil || string(data) != strings.Repeat(string(line), appLogBatch) {
			t.Fatalf("full batch not flushed: %q, %v", data, err)
		}
		store.Write([]byte("下一批\n"))
		time.Sleep(appLogDelay)
		synctest.Wait()
		data, err = os.ReadFile(path)
		if err != nil || string(data) != store.text()+"\n" {
			t.Fatalf("timer lost or duplicated entries: %q, %v", data, err)
		}
		store.Write(line)
		if err := store.clear(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * appLogDelay)
		synctest.Wait()
		if _, err := os.Stat(path); !os.IsNotExist(err) || store.text() != "" {
			t.Fatal("a pending batch restored cleared logs")
		}
	})
}

func TestAppLogConcurrentWriters(t *testing.T) {
	store := &appLogStore{}
	store.init(filepath.Join(t.TempDir(), "app.log"))
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			for j := range 100 {
				fmt.Fprintf(store, "%d/%d\n", i, j)
			}
		})
	}
	group.Wait()
	store.flush()
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, line := range strings.Fields(string(data)) {
		seen[line] = true
	}
	if len(seen) != 800 || strings.Count(string(data), "\n") != 800 {
		t.Fatal("batched writes dropped or duplicated records")
	}
	if count, _ := store.status(); count != appLogMaxLines {
		t.Fatal("log viewer should retain just the newest records")
	}
}

func TestAppLogRotationAndRetry(t *testing.T) {
	store := &appLogStore{}
	dir := filepath.Join(t.TempDir(), "logs")
	store.init(filepath.Join(dir, "app.log"))
	if err := os.WriteFile(dir, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	store.Write([]byte("first\n"))
	store.flush()
	if _, failed := store.status(); !failed {
		t.Fatal("write error not reported")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	store.Write([]byte("second\n"))
	store.flush()
	data, err := os.ReadFile(store.path)
	if err != nil || string(data) != "first\nsecond\n" {
		t.Fatalf("lost buffered logs after recovery: %q, %v", data, err)
	}
	store.Write([]byte(strings.Repeat(strings.Repeat("a", 1024)+"\n", 150) + "last\n"))
	store.flush()
	data, err = os.ReadFile(store.path)
	if err != nil || len(data) > appLogMaxBytes || !strings.HasSuffix(string(data), "last\n") {
		t.Fatalf("rotation: size=%d err=%v", len(data), err)
	}
}

func TestOpenLogDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "日志")
	store := &appLogStore{}
	store.init(filepath.Join(dir, "performance.log"))
	var selected, opened string
	reveal := func(path string) { selected = path }
	open := func(path string) error { opened = path; return nil }
	if err := store.openDirectory(reveal, open); err != nil || opened != dir || selected != "" {
		t.Fatalf("missing log: opened=%q selected=%q err=%v", opened, selected, err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("missing directory: %v", err)
	}
	opened = ""
	store.Write([]byte("待写入"))
	if err := store.openDirectory(reveal, open); err != nil || selected != store.path || opened != "" {
		t.Fatalf("pending log: opened=%q selected=%q err=%v", opened, selected, err)
	}
	if data, err := os.ReadFile(selected); err != nil || string(data) != "待写入\n" {
		t.Fatalf("pending batch not flushed: %q, %v", data, err)
	}
}

func TestAppLogConcurrentRotation(t *testing.T) {
	store := &appLogStore{}
	store.init(filepath.Join(t.TempDir(), "app.log"))
	padding := strings.Repeat("x", 400)
	var group sync.WaitGroup
	for i := range 4 {
		group.Go(func() {
			for j := range 120 {
				fmt.Fprintf(store, "%d/%d %s\n", i, j, padding)
				if j%20 == 0 {
					store.flush()
				}
			}
		})
	}
	group.Wait()
	store.flush()
	data, err := os.ReadFile(store.path)
	if err != nil || len(data) > appLogMaxBytes || !strings.HasSuffix(string(data), store.text()+"\n") {
		t.Fatalf("rotation lost the latest log entries: size=%d err=%v", len(data), err)
	}
}
