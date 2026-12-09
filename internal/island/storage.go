package island

import (
	"log"
	"os"
	"path/filepath"
)

func (a *island) dataPath(name string) string {
	return filepath.Join(filepath.Dir(a.statePath), "data", name)
}

// Run under the single-instance lock, before opening logs or SQLite.
// Rename in place so the database and cached lyrics are never copied.
func (a *island) migrateStorage() error {
	root := filepath.Dir(a.statePath)
	move := func(name, dst string) error {
		src := filepath.Join(root, name)
		if _, err := os.Lstat(src); err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if _, err := os.Lstat(dst); err == nil {
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		return os.Rename(src, dst)
	}

	// Never attach old journals to an existing database. Move the database
	// last so an interrupted migration can resume before the first open.
	if _, err := os.Stat(a.clipboardPath()); os.IsNotExist(err) {
		for _, suffix := range []string{"-journal", "-wal", "-shm", ""} {
			if err := move("clipboard.db"+suffix, a.clipboardPath()+suffix); err != nil {
				return err
			}
		}
	} else if err != nil {
		return err
	}
	for _, name := range []string{"todos.json", "lyric-offsets.json", "updater.json"} {
		if err := move(name, a.dataPath(name)); err != nil {
			return err
		}
	}
	// Old logs, caches and the retired shelf must not block startup.
	for _, item := range []struct{ name, dst string }{
		{"shelf.json", a.dataPath("shelf.json")},
		{"app.log", filepath.Join(root, "logs", "app.log")},
		{"performance.log", filepath.Join(root, "logs", "performance.log")},
		{"weather-cache.json", a.weatherCachePath()},
		{"lyrics-cache", filepath.Join(root, "cache", "lyrics")},
	} {
		if err := move(item.name, item.dst); err != nil {
			log.Printf("migrate %s: %v", item.name, err)
		}
	}
	return nil
}
