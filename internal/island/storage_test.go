package island

import (
	"os"
	"path/filepath"
	"testing"

	"dynamicisland/internal/lyrics"
)

func TestMigrateStorage(t *testing.T) {
	root := t.TempDir()
	a := island{statePath: filepath.Join(root, "settings.json")}
	db, err := openClipboardStore(filepath.Join(root, "clipboard.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.saveSettings(clipboardState{Recording: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.record(clipboardRecord{text: "迁移测试"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		"settings.json":              "settings.json",
		"todos.json":                 "data/todos.json",
		"lyric-offsets.json":         "data/lyric-offsets.json",
		"shelf.json":                 "data/shelf.json",
		"updater.json":               "data/updater.json",
		"app.log":                    "logs/app.log",
		"performance.log":            "logs/performance.log",
		"weather-cache.json":         "cache/weather.json",
		"lyrics-cache/demo.json":     "cache/lyrics/demo.json",
		"lyrics-cache/.last-cleanup": "cache/lyrics/.last-cleanup",
		"lyrics/manual.lrc":          "lyrics/manual.lrc",
		"update-keys/test":           "update-keys/test",
		"other.txt":                  "other.txt",
	}
	for name := range files {
		if err := saveStateFile(filepath.Join(root, name), []byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := a.migrateStorage(); err != nil {
			t.Fatal(err)
		}
	}
	for old, dst := range files {
		if data, err := os.ReadFile(filepath.Join(root, dst)); err != nil || string(data) != old {
			t.Fatalf("%s: %q, %v", dst, data, err)
		}
		if _, err := os.Stat(filepath.Join(root, old)); old != dst && !os.IsNotExist(err) {
			t.Errorf("old entry still present: %s", old)
		}
	}
	if size, err := lyrics.NewCache(root).Size(); err != nil || size != int64(len("lyrics-cache/demo.json")) {
		t.Fatalf("migrated cache size = %d, %v", size, err)
	}
	a.loadClipboard()
	if a.clipboard.loadFailed {
		t.Fatal("cannot reopen migrated database")
	}
	defer a.clipboard.store.Close()
	if !a.clipboard.Recording || len(a.clipboard.preview) != 1 || a.clipboard.preview[0].Preview != "迁移测试" {
		t.Fatal("clipboard settings or history missing")
	}
}

func TestMigrateStoragePreservesExistingFiles(t *testing.T) {
	root := t.TempDir()
	a := island{statePath: filepath.Join(root, "settings.json")}
	for _, name := range []string{"todos.json", "clipboard.db", "clipboard.db-journal"} {
		if err := saveStateFile(filepath.Join(root, name), []byte("old")); err != nil {
			t.Fatal(err)
		}
		if name != "clipboard.db-journal" {
			if err := saveStateFile(a.dataPath(name), []byte("new")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := a.migrateStorage(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"todos.json", "clipboard.db"} {
		if data, err := os.ReadFile(a.dataPath(name)); err != nil || string(data) != "new" {
			t.Fatalf("overwrote %s", name)
		}
		if data, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(data) != "old" {
			t.Fatalf("lost old %s", name)
		}
	}
	if _, err := os.Stat(a.clipboardPath() + "-journal"); !os.IsNotExist(err) {
		t.Fatal("attached an unrelated journal to the new database")
	}
}
