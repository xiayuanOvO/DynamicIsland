package island

import (
	"path/filepath"
	"testing"
	"time"

	"dynamicisland/internal/battery"
	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

func TestStageFixedHeightIconRailAndHotspot(t *testing.T) {
	a := &island{
		battery: islandBattery{
			readings: []battery.Reading{
				{ID: "mac", Name: "MacBook Pro", Kind: battery.Computer, Percent: 84, Charging: true},
				{ID: "mouse", Name: "Keris", Kind: battery.Mouse, Percent: 31},
			},
		},
		idle: idleInfo{
			weather: idleWeather{condition: "晴", temperature: 22, icon: weatherSunIcon},
			cache:   weatherCache{CityName: "上海"},
		},
		todos: todoComponent{
			items: []todoItem{{ID: "t1", Title: "方案 AC 融合验收", Due: time.Now().Add(time.Hour)}},
		},
		clipboard: clipboardComponent{
			clipboardState: clipboardState{Recording: true},
			previewLoaded:  true,
			preview:        []clipboardEntry{{ID: 1, Preview: "剪贴板记录 A+C"}},
		},
	}

	// Clicking the weather region on the collapsed idle capsule opens the weather stage directly.
	a.todos.items = nil
	a.shownFrame = islandFrame{width: float32(a.idleCapsuleWidth()), height: idleCapsuleHeight}
	weatherX := float32(idleCapsulePadding + idleFaceWidth + idleCapsuleGap + idleWeatherWidth/2)
	a.openFromCapsuleClick(weatherX)
	if !a.expanded || a.resolvedStage() != widgetWeather {
		t.Fatalf("clicking weather hotspot should expand directly into the weather stage: expanded=%v stage=%q", a.expanded, a.resolvedStage())
	}
	a.setExpanded(false)
	a.todos.items = []todoItem{{ID: "t1", Title: "方案 AC 融合验收", Due: time.Now().Add(time.Hour)}}

	// In playback mode, clicking the capsule opens Media stage at fixed overview height.
	a.media.track = nowplaying.Track{Title: "Midnight City", Artist: "M83", Playing: true, Toggle: true}
	a.openFromCapsuleClick(10)
	if !a.expanded || a.resolvedStage() != widgetMedia {
		t.Fatalf("expected media stage on playback click: expanded=%v stage=%q", a.expanded, a.resolvedStage())
	}
	baseHeight := a.stageOverviewHeight()
	frame := islandFrame{width: panelWidth, height: float32(baseHeight), open: 1, content: 1}
	a.shownFrame = frame

	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(islandThemes[themeDark])
		ui.Column(c).Fill().Children(func() {
			a.header(c, 1)
			a.stageBody(c, frame)
		})
	}, panelWidth, baseHeight)

	// Top status strip shows battery & weather; main stage shows only media.
	if !view.HasText("84%") || !view.HasText("31%") || !view.HasText("22°") || !view.HasText("Midnight City") {
		t.Fatalf("expected status strip + media stage, got %v", view.Texts())
	}
	if view.HasText("方案 AC 融合验收") {
		t.Fatalf("only one main stage should be visible at a time: %v", view.Texts())
	}

	// Switching stages via bottom icon rail keeps overview height strictly fixed.
	for _, tc := range []struct {
		button string
		stage  panelWidgetID
		want   string
	}{
		{"待办", widgetTodo, "方案 AC 融合验收"},
		{"剪贴板", widgetClipboard, "剪贴板记录 A+C"},
		{"媒体", widgetMedia, "Midnight City"},
	} {
		if err := view.Click(tc.button); err != nil {
			t.Fatalf("click %s: %v", tc.button, err)
		}
		if a.resolvedStage() != tc.stage {
			t.Fatalf("stage after clicking %s = %q, want %q", tc.button, a.resolvedStage(), tc.stage)
		}
		if gotH := a.panelHeight(); gotH != baseHeight {
			t.Fatalf("overview height changed to %d after switching to %s, want fixed %d", gotH, tc.button, baseHeight)
		}
		if !view.HasText(tc.want) {
			t.Fatalf("stage %s missing %q: %v", tc.button, tc.want, view.Texts())
		}
	}
}

func TestWaveEffectSettingPersistsAndRendersAllModes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, cover := range []int{coverStyleSquare, coverStyleVinyl} {
		for _, effect := range []int{waveEffectDefault, waveEffectPeak, waveEffectFluid} {
			s := appSettings{CoverStyle: cover, WaveEffect: effect}
			if err := s.save(path); err != nil {
				t.Fatalf("save cover=%d waveEffect=%d: %v", cover, effect, err)
			}
			loaded, err := loadSettings(path)
			if err != nil {
				t.Fatalf("load cover=%d waveEffect=%d: %v", cover, effect, err)
			}
			if loaded.CoverStyle != cover || loaded.WaveEffect != effect {
				t.Fatalf("loaded = (cover=%d, effect=%d), want (%d, %d)", loaded.CoverStyle, loaded.WaveEffect, cover, effect)
			}
			a := &island{
				expanded: true,
				settings: loaded,
				media: islandMedia{
					track:        nowplaying.Track{Title: "测试曲目", Artist: "测试艺人", Position: 60, Duration: 200, Playing: true, Toggle: true},
					artworkColor: ui.RGB(255, 92, 57),
				},
			}
			a.lyrics.cache = map[lyrics.Song]lyricCacheEntry{songForTrack(a.media.track): {}}
			frame := islandFrame{width: panelWidth, height: float32(a.stageOverviewHeight()), open: 1, content: 1}
			a.shownFrame = frame
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(islandThemes[themeDark])
				ui.Column(c).Fill().Children(func() {
					a.header(c, 1)
					a.stageBody(c, frame)
				})
			}, panelWidth, int(frame.height))
			if !view.HasText("测试曲目") {
				t.Fatalf("cover=%d waveEffect=%d did not render media stage: %v", cover, effect, view.Texts())
			}
		}
	}
}
