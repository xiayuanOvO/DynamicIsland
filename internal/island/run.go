package island

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"dynamicisland/internal/lyrics"
	"github.com/egoist/mygo"
)

func Run(appIcon []byte) {
	mygo.App.SetName("DynamicIsland")
	if mygo.App.Version() == "" {
		mygo.App.SetVersion("0.1.0")
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
	config, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	statePath := filepath.Join(config, "DynamicIsland", "settings.json")
	a := &island{statePath: statePath}
	if err := a.migrateStorage(); err != nil {
		log.Fatalf("migrate application data: %v", err)
	}
	initAppLogging(statePath)
	if cache, err := os.UserCacheDir(); err == nil {
		a.media.artworkCacheDir = filepath.Join(cache, "DynamicIsland", "artwork")
	}
	a.lyrics.diskCache = lyrics.NewCache(filepath.Dir(statePath))
	go func(cache lyrics.Cache) {
		if _, err := cache.CleanupExpired(time.Now()); err != nil {
			log.Printf("cleanup lyrics cache: %v", err)
		}
	}(a.lyrics.diskCache)
	a.loadLyricOffsets()
	a.loadTodos()
	a.loadClipboard()
	a.loadAlertState()
	a.settings, err = loadSettings(a.settingsPath())
	if err != nil {
		log.Printf("load settings: %v", err)
	}

	mygo.App.OnNotificationClick(func(id string) {
		mygo.App.WhenReady(func() { a.handleNotificationClick(id) })
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		mygo.App.WhenReady(a.show)
	})
	mygo.App.WhenReady(func() {
		if runtime.GOOS != "darwin" && !mygo.App.IsPackaged() {
			if err := mygo.App.Dock.SetIcon(appIcon); err != nil {
				log.Printf("app icon: %v", err)
			}
		}
		a.start()
		a.startUpdates()
	})
	if err := mygo.App.Run(); err != nil {
		log.Print(err)
		flushLogs()
		os.Exit(1)
	}
	flushLogs()
}

func (a *island) handleNotificationClick(id string) {
	if todoID, ok := strings.CutPrefix(id, todoNotificationPrefix); ok {
		a.openTodoReminder(todoID)
	} else if strings.HasPrefix(id, "screenrec-") {
		a.revealLastRecording()
	} else if strings.HasPrefix(id, "timer-") {
		a.openTimer()
	} else if strings.HasPrefix(id, "battery-") {
		a.openBattery()
	}
}
