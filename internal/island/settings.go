package island

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	waveDefault = iota
	waveCustom
	waveArtwork
)

const (
	waveEffectDefault = iota
	waveEffectPeak
	waveEffectFluid
)

const (
	rimGlowReactive = iota
	rimGlowFlow
	rimGlowLyricWave
	rimGlowGradientWave
	rimGlowOff
)

const (
	coverStyleSquare = iota
	coverStyleVinyl
)

const (
	mediaCardDefault = iota
	mediaCardLargeCover
)

const (
	compactMediaWave = iota
	compactMediaLyric
)

const (
	settingsWidth  = 660
	settingsHeight = 560
)

var waveFrameRates = []int{24, 30, 60, 90, 240, 0}
var waveFrameRateLabels = []string{"24 FPS", "30 FPS", "60 FPS", "90 FPS", "240 FPS", "无上限"}

// legacyPanelWidget preserves the old layout in settings for older versions.
type legacyPanelWidget struct {
	ID     string `json:"id"`
	Size   string `json:"size,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
}

type legacyPanelSettings [5]legacyPanelWidget

type appSettings struct {
	Theme                int                 `json:"theme,omitempty"`
	Mode                 int                 `json:"waveColorMode"`
	WaveEffect           int                 `json:"waveEffect,omitempty"`
	PlayerLayout         string              `json:"playerLayout,omitempty"`
	PlayerEffect         string              `json:"playerEffect,omitempty"`
	PlayerFocusEffect    string              `json:"playerFocusEffect,omitempty"`
	PlayerWordEffect     wordEffect          `json:"playerWordEffect,omitempty"`
	WaveFPS              int                 `json:"waveFPS"`
	RimGlow              int                 `json:"rimGlow,omitempty"`
	CoverStyle           int                 `json:"coverStyle,omitempty"`
	Color                ui.Color            `json:"waveColor"`
	HideLyricOverlay     bool                `json:"hideLyrics,omitempty"`
	ShowLyricTranslation bool                `json:"showLyricTranslation,omitempty"`
	LyricTransition      int                 `json:"lyricTransition,omitempty"`
	LyricLineCount       int                 `json:"lyricLineCount,omitempty"`
	LyricGap             *int                `json:"lyricGap,omitempty"`
	LyricStyle           lyricStyle          `json:"lyricStyle,omitzero"`
	WeatherCity          weatherCity         `json:"weatherCity,omitzero"`
	WeatherCities        []weatherCity       `json:"weatherCities,omitempty"`
	WeatherSource        int                 `json:"weatherSource,omitempty"`
	IdleItems            idleItemSettings    `json:"idleItems,omitzero"`
	StageRailPosition    int                 `json:"stageRailPosition,omitempty"`
	StageRailOrder       stageRailOrder      `json:"stageRailOrder,omitempty"`
	StageRailHidden      hiddenStages        `json:"stageRailHidden,omitempty"`
	LegacyPanelWidgets   legacyPanelSettings `json:"panelWidgets,omitzero"`
	MediaCardStyle       int                 `json:"mediaCardStyle,omitempty"`
	CompactMediaStyle    int                 `json:"compactMediaStyle,omitempty"`
	HideInFullscreen     bool                `json:"hideInFullscreen"`
	LowBatteryAlert      bool                `json:"lowBatteryAlert"`
	TomorrowRainAlert    bool                `json:"tomorrowRainAlert"`
	ToggleShortcut       string              `json:"toggleShortcut,omitempty"`
	RecordShortcut       string              `json:"recordShortcut,omitempty"`
	RecordAutoCopy       bool                `json:"recordAutoCopy,omitempty"`
	RecordOutputDir      string              `json:"recordOutputDir,omitempty"`
	RecordAudioID        string              `json:"recordAudioId,omitempty"`
	RecordScope          int                 `json:"recordScope,omitempty"`
	DisplayID            int64               `json:"displayId,omitempty"`
	Position             islandPosition      `json:"position,omitzero"`
}

func (s appSettings) lyricLines() int {
	if s.LyricLineCount < lyricMinLines || s.LyricLineCount > lyricMaxLines {
		return lyricDefaultLines
	}
	return s.LyricLineCount
}

func (s appSettings) lyricGap() int {
	if s.LyricGap == nil {
		return lyricDefaultGap
	}
	return min(lyricMaxGap, max(lyricMinGap, *s.LyricGap))
}

func (s appSettings) toggleHotkey() string {
	if s.ToggleShortcut != "" {
		return s.ToggleShortcut
	}
	return hotkey
}

func (s appSettings) recordHotkey() string {
	if s.RecordShortcut != "" {
		return s.RecordShortcut
	}
	return recordHotkey
}

func (s appSettings) waveColor(artwork ui.Color, dark bool) ui.Color {
	switch s.Mode {
	case waveCustom:
		return s.Color
	case waveArtwork:
		if artwork.A != 0 {
			lightness := 0.2126*float32(artwork.R) + 0.7152*float32(artwork.G) + 0.0722*float32(artwork.B)
			if dark {
				if lightness < 155 {
					return artwork.Mix(white, (155-lightness)/(255-lightness))
				}
			} else if lightness > 125 {
				return artwork.Mix(ui.RGB(0, 0, 0), 1-125/lightness)
			}
			return artwork
		}
	}
	if dark {
		return islandThemes[themeDark].Accent
	}
	return islandThemes[themeLight].Accent
}

func loadSettings(path string) (appSettings, error) {
	defaults := appSettings{Color: accent, WaveFPS: 24, HideInFullscreen: true, LowBatteryAlert: true, TomorrowRainAlert: true}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	settings := defaults
	if err := json.Unmarshal(data, &settings); err != nil {
		return defaults, err
	}
	if settings.Mode < waveDefault || settings.Mode > waveArtwork {
		return defaults, fmt.Errorf("未知的律动配色模式 %d", settings.Mode)
	}
	if settings.WaveEffect < waveEffectDefault || settings.WaveEffect > waveEffectFluid {
		settings.WaveEffect = waveEffectDefault
	}
	if settings.PlayerLayout != "" {
		settings.PlayerLayout = playerLayouts[playerLayoutIndex(settings.PlayerLayout)].id
	}
	// Older versions saved a separate background for the focus layout.
	// Import its explicit choice only if that was the last active layout.
	if settings.PlayerLayout == "focus" && settings.PlayerFocusEffect != "" {
		settings.PlayerEffect = settings.PlayerFocusEffect
	}
	settings.PlayerFocusEffect = ""
	if settings.PlayerEffect != "" {
		settings.PlayerEffect = playerEffects[playerEffectIndex(settings.PlayerEffect)].id
	}
	if !slices.ContainsFunc(playerWordEffects, func(e playerWordOption) bool { return e.id == settings.PlayerWordEffect }) {
		settings.PlayerWordEffect = wordDefault
	}
	if !slices.Contains(waveFrameRates, settings.WaveFPS) {
		settings.WaveFPS = defaults.WaveFPS
	}
	if settings.RimGlow < rimGlowReactive || settings.RimGlow > rimGlowOff {
		settings.RimGlow = rimGlowReactive
	}
	if settings.CoverStyle != coverStyleVinyl {
		settings.CoverStyle = coverStyleSquare
	}
	if settings.Theme < themeLight || settings.Theme > themeSystem {
		settings.Theme = themeLight
	}
	if !settings.WeatherCity.valid() {
		settings.WeatherCity = weatherCity{}
	}
	seenCities := map[int]bool{settings.WeatherCity.ID: true}
	var cities []weatherCity
	for _, city := range settings.WeatherCities {
		if !city.valid() || seenCities[city.ID] {
			continue
		}
		seenCities[city.ID] = true
		cities = append(cities, city)
		if len(cities) == maxWeatherCities {
			break
		}
	}
	settings.WeatherCities = cities
	if settings.WeatherSource < weatherSourceOpenMeteo || settings.WeatherSource > weatherSourceWttr {
		settings.WeatherSource = weatherSourceOpenMeteo
	}
	settings.IdleItems = settings.IdleItems.normalized()
	if settings.StageRailPosition != stageRailBottom && settings.StageRailPosition != stageRailTop {
		settings.StageRailPosition = stageRailBottom
	}
	settings.StageRailOrder = settings.StageRailOrder.normalized()
	for id, hidden := range settings.StageRailHidden {
		if _, known := stageRailSpecs[id]; !known || !hidden {
			delete(settings.StageRailHidden, id)
		}
	}
	if len(settings.StageRailHidden) == len(stageRailSpecs) {
		delete(settings.StageRailHidden, settings.stageRailItems()[0])
	}
	if settings.MediaCardStyle != mediaCardLargeCover {
		settings.MediaCardStyle = mediaCardDefault
	}
	if settings.CompactMediaStyle != compactMediaLyric {
		settings.CompactMediaStyle = compactMediaWave
	}
	if settings.LyricTransition < lyricTransitionSlide || settings.LyricTransition > lyricTransitionNone {
		settings.LyricTransition = lyricTransitionSlide
	}
	if settings.LyricLineCount != 0 && (settings.LyricLineCount < lyricMinLines || settings.LyricLineCount > lyricMaxLines) {
		settings.LyricLineCount = lyricDefaultLines
	}
	if settings.LyricGap != nil {
		clamped := min(lyricMaxGap, max(lyricMinGap, *settings.LyricGap))
		settings.LyricGap = &clamped
	}
	if settings.LyricStyle.FontSize < lyricMinFontSize || settings.LyricStyle.FontSize > lyricMaxFontSize {
		settings.LyricStyle.FontSize = 0
	}
	if settings.RecordScope != recordScopeArea {
		settings.RecordScope = recordScopeFull
	}
	return settings, nil
}

func (a *island) settingsPath() string {
	return filepath.Join(filepath.Dir(a.statePath), "settings.json")
}

func (a *island) saveSettings() {
	if a.settingsSaveAt.IsZero() {
		return
	}
	a.settingsSaveAt = time.Time{}
	err := a.settings.save(a.settingsPath())
	a.settingsSaveFailed = err != nil
	if err != nil {
		log.Printf("save settings: %v", err)
	}
}

func (s appSettings) save(path string) error {
	defer measurePerformance().finish("操作/保存设置")
	return saveJSON(path, s)
}

func saveJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return saveStateFile(path, data)
}

func saveStateFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temp := path + ".tmp"
	defer os.Remove(temp)
	if err := os.WriteFile(temp, data, 0600); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

func (a *island) openSettings() {
	defer measurePerformance().finish("操作/打开设置")
	a.refreshLyricCacheSize()
	a.refreshOpenAtLogin()
	if a.settingsWindow == nil {
		area := mygo.Screen.PrimaryDisplay().WorkArea
		a.settingsWindow = mygo.NewWindow(mygo.WindowOptions{
			Title: "灵动岛设置", Content: ui.View(a.settingsView),
			Width: settingsWidth, Height: min(settingsHeight, area.Height-48), UseContentSize: true,
			TitleBarStyle: mygo.TitleBarHiddenInset,
			DisableResize: true, DisableMaximize: true, DisableFullScreen: true,
			Transparent: true, Vibrancy: mygo.VibrancySidebar, BackgroundColor: "#00000000",
		})
		a.settingsWindow.OnClose(func(*mygo.CloseEvent) { a.saveSettings() })
		a.settingsWindow.OnClosed(func() {
			a.settingsWindow = nil
			a.citySearch = weatherCitySearch{}
			a.idleSettingsList = ui.ListState{}
			a.clipboard.editingShortcut, a.clipboard.shortcutProblem = false, ""
			a.recording.editingShortcut, a.recording.shortcutProblem = false, ""
			a.editingHotkey, a.hotkeyProblem = false, ""
			a.openAtLoginErr = ""
			a.appLogErr, a.performanceLogErr = "", ""
			if a.updates.phase == updateLatest {
				a.updates.phase = updateIdle
			}
		})
	} else {
		a.settingsWindow.Show()
	}
	a.settingsWindow.Focus()
}

func (a *island) refreshLyricCacheSize() {
	a.lyrics.cacheBytes, a.lyrics.cacheSizeErr = a.lyrics.diskCache.Size()
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
}

func (a *island) refreshOpenAtLogin() {
	get := a.getOpenAtLogin
	if get == nil {
		get = mygo.App.OpenAtLogin
	}
	a.openAtLogin = get()
	a.openAtLoginErr = ""
}

func (a *island) applyOpenAtLogin(enabled bool) {
	set := a.setOpenAtLogin
	if set == nil {
		set = mygo.App.SetOpenAtLogin
	}
	if err := set(enabled); err != nil {
		log.Printf("open at login: %v", err)
		a.openAtLoginErr = "设置开机启动失败"
		get := a.getOpenAtLogin
		if get == nil {
			get = mygo.App.OpenAtLogin
		}
		a.openAtLogin = get()
		return
	}
	a.openAtLogin = enabled
	a.openAtLoginErr = ""
}
