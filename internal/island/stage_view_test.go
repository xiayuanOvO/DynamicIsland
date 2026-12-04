package island

import (
	"testing"
	"time"

	"dynamicisland/internal/battery"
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

	// Clicking the weather region on the collapsed idle capsule opens weather detail directly.
	a.todos.items = nil
	a.shownFrame = islandFrame{width: float32(a.idleCapsuleWidth()), height: idleCapsuleHeight}
	weatherX := float32(idleCapsulePadding + idleFaceWidth + idleCapsuleGap + idleWeatherWidth/2)
	a.openFromCapsuleClick(weatherX)
	if !a.expanded || !a.idle.weatherOpen {
		t.Fatalf("clicking weather hotspot should expand directly into weather detail: expanded=%v weatherOpen=%v", a.expanded, a.idle.weatherOpen)
	}
	a.setExpanded(false)
	a.todos.items = []todoItem{{ID: "t1", Title: "方案 AC 融合验收", Due: time.Now().Add(time.Hour)}}

	// In playback mode, clicking the capsule opens Media stage at fixed overview height.
	a.media.track = nowplaying.Track{Title: "Midnight City", Artist: "M83", Playing: true, Toggle: true}
	a.openFromCapsuleClick(10)
	if !a.expanded || a.resolvedStage() != widgetMedia {
		t.Fatalf("expected media stage on playback click: expanded=%v stage=%q", a.expanded, a.resolvedStage())
	}
	baseHeight := a.overviewHeight()
	frame := islandFrame{width: panelWidth, height: float32(baseHeight), open: 1, content: 1}
	a.shownFrame = frame

	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(islandThemes[themeDark])
		ui.Column(c).Fill().Children(func() {
			a.header(c, 1)
			a.body(c, frame)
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
		if gotH := a.overviewHeight(); gotH != baseHeight {
			t.Fatalf("overview height changed to %d after switching to %s, want fixed %d", gotH, tc.button, baseHeight)
		}
		if !view.HasText(tc.want) {
			t.Fatalf("stage %s missing %q: %v", tc.button, tc.want, view.Texts())
		}
	}
}
