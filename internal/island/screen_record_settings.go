package island

import (
	"context"
	"dynamicisland/internal/screenrec"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *island) recordOutputDir() string {
	if dir := strings.TrimSpace(a.settings.RecordOutputDir); dir != "" {
		return dir
	}
	return screenrec.DefaultOutputDir()
}

func (a *island) ensureRecordAudioSources() []screenrec.AudioSource {
	if len(a.recording.audioSources) == 0 {
		a.recording.audioSources = screenrec.DefaultAudioSources()
	}
	return a.recording.audioSources
}

func (a *island) refreshRecordAudioSources() {
	if a.recording.audioLoading {
		return
	}
	a.recording.audioLoading = true
	listFn := a.recording.listAudioFn
	if listFn == nil {
		listFn = screenrec.ListAudioSources
	}
	a.runRecordAsync(func() func() {
		sources := listFn(context.Background())
		return func() {
			a.recording.audioLoading = false
			a.recording.audioLoaded = true
			if len(sources) > 0 {
				a.recording.audioSources = sources
			}
			if a.recording.overlayWin != nil {
				a.recording.overlayWin.Invalidate()
			}
			if a.recording.toolbarWin != nil {
				a.recording.toolbarWin.Invalidate()
			}
			if a.settingsWindow != nil {
				a.settingsWindow.Invalidate()
			}
		}
	})
}

func (a *island) registerRecordShortcut(keys string) error {
	err := mygo.GlobalShortcut.RegisterWith(keys, mygo.GlobalShortcutOptions{Description: "开始 / 停止录屏"}, func() {
		if a.settingsWindow != nil && a.settingsWindow.IsFocused() {
			if a.recording.editingShortcut {
				a.recording.editingShortcut, a.recording.shortcutProblem = false, ""
				a.settingsWindow.Invalidate()
				return
			}
			if a.editingHotkey {
				a.hotkeyProblem = "快捷键已被灵动岛使用"
				a.settingsWindow.Invalidate()
				return
			}
			if a.clipboard.editingShortcut {
				a.clipboard.shortcutProblem = "快捷键已被灵动岛使用"
				a.settingsWindow.Invalidate()
				return
			}
		}
		a.triggerScreenRecord()
	})
	if err != nil {
		log.Printf("register record shortcut: %v", err)
	}
	return err
}

func (a *island) changeRecordShortcut(keys string) bool {
	previous := a.settings.recordHotkey()
	bind := a.win != nil
	if keys == previous && (!bind || keys == a.recording.registeredShortcut) {
		a.recording.hotkeyFailed = false
		return true
	}
	if bind {
		if err := a.registerRecordShortcut(keys); err != nil {
			a.recording.shortcutProblem = "无法注册此快捷键"
			return false
		}
	}
	if keys != previous {
		next := a.settings
		next.RecordShortcut = keys
		if err := next.save(a.settingsPath()); err != nil {
			if bind {
				mygo.GlobalShortcut.Unregister(keys)
			}
			log.Printf("save record shortcut: %v", err)
			a.recording.shortcutProblem = "快捷键保存失败"
			return false
		}
		a.settings = next
		a.settingsSaveFailed = false
	}
	if bind {
		if a.recording.registeredShortcut != "" {
			mygo.GlobalShortcut.Unregister(a.recording.registeredShortcut)
		}
		a.recording.registeredShortcut = keys
	}
	a.recording.hotkeyFailed = false
	return true
}

func (a *island) recordSettings(c *ui.Context) bool {
	if !a.recording.audioLoaded && !a.recording.audioLoading {
		a.refreshRecordAudioSources()
	}
	changed := false
	settingsSection(c.Key("record-settings"), "录制", func() {
		fallback := ""
		if a.recording.hotkeyFailed {
			fallback = "快捷键被占用"
		}
		shortcutSettingsRow(c, "record-shortcut", "快捷键", "edit-record-shortcut", "修改录屏快捷键",
			a.settings.recordHotkey(), fallback, &a.recording.editingShortcut, &a.recording.shortcutProblem, a.changeRecordShortcut)
		settingsDivider(c)
		settingsRow(c.Key("record-audio-settings")).Children(func() {
			const label = "默认音频"
			ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
			sources := a.ensureRecordAudioSources()
			selected := screenrec.ResolveAudioSource(sources, a.settings.RecordAudioID).Name
			names := audioOptionNames(sources)
			if ui.Select(c.Key("record-audio-select"), &selected, names).
				Width(settingsControlWidth).Height(settingsControlHeight).FontSize(12).Label(label).Changed() {
				if src, ok := findAudioSourceByName(sources, selected); ok {
					a.settings.RecordAudioID = src.ID
					changed = true
				}
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("record-auto-copy-settings")).Children(func() {
			const label = "录制结束后自动复制视频"
			ui.Text(c, label).Grow(1).FontSize(13).TextColor(c.Theme().Text).AccessHidden(true)
			if ui.Switch(c.Key("record-auto-copy"), &a.settings.RecordAutoCopy).Label(label).Changed() {
				changed = true
			}
		})
		settingsDivider(c)
		settingsRow(c.Key("record-dir-settings")).Children(func() {
			dir := a.recordOutputDir()
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, "保存位置").FontSize(13).TextColor(c.Theme().Text)
				ui.Text(c, compactPath(dir)).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine().Ellipsis("…")
			})
			if ui.Button(c.Key("choose-record-dir"), "选择目录").Height(settingsControlHeight).FontSize(12).Clicked() {
				choose := a.recording.chooseDirFn
				if choose == nil {
					choose = func(current string) string {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title:       "选择录屏保存目录",
							DefaultPath: current,
							Directory:   true,
						})
						if err != nil || len(paths) == 0 {
							return ""
						}
						return paths[0]
					}
				}
				current := dir
				a.runRecordAsync(func() func() {
					picked := choose(current)
					if picked == "" {
						return nil
					}
					return func() {
						a.settings.RecordOutputDir = picked
						a.settingsSaveAt = time.Now()
						a.saveSettings()
						if a.settingsWindow != nil {
							a.settingsWindow.Invalidate()
						}
					}
				})
			}
		})
	})
	return changed
}

func (a *island) persistRecordSettings() {
	if a.statePath == "" {
		return
	}
	a.settingsSaveAt = time.Now()
	a.saveSettings()
}

func audioOptionNames(sources []screenrec.AudioSource) []string {
	names := make([]string, 0, len(sources))
	for _, s := range sources {
		names = append(names, s.Name)
	}
	return names
}

func findAudioSourceByName(sources []screenrec.AudioSource, name string) (screenrec.AudioSource, bool) {
	for _, s := range sources {
		if s.Name == name {
			return s, true
		}
	}
	return screenrec.AudioSource{}, false
}

func compactPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(path, home) {
		rest := strings.TrimPrefix(path, home)
		if rest == "" {
			return "~"
		}
		if strings.HasPrefix(rest, string(filepath.Separator)) {
			return "~" + rest
		}
	}
	return path
}
