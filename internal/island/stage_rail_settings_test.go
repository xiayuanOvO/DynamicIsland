package island

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

func TestStageRailSettingsLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, tc := range []struct {
		name, data string
		position   int
		order      stageRailOrder
	}{
		{name: "legacy", data: `{"hideLyrics":true}`, position: stageRailBottom},
		{name: "zero order", data: `{"stageRailPosition":1,"stageRailOrder":["","","","",""]}`, position: stageRailTop},
		{
			name: "duplicates and unknowns", data: `{"stageRailPosition":99,"stageRailOrder":["weather","unknown","timer","weather"]}`,
			position: stageRailBottom,
			order:    stageRailOrder{widgetWeather, widgetTimer, widgetMedia, widgetTodo, widgetClipboard},
		},
		{
			name: "missing items", data: `{"stageRailPosition":1,"stageRailOrder":["clipboard"]}`,
			position: stageRailTop,
			order:    stageRailOrder{widgetClipboard, widgetMedia, widgetTodo, widgetTimer, widgetWeather},
		},
		{
			name: "all unknown", data: `{"stageRailPosition":-1,"stageRailOrder":["unknown"]}`,
			position: stageRailBottom,
			order:    defaultStageRailOrder,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			s, err := loadSettings(path)
			if err != nil || s.StageRailPosition != tc.position || s.StageRailOrder != tc.order {
				t.Fatalf("loaded position %d, order %v, error %v", s.StageRailPosition, s.StageRailOrder, err)
			}
			if tc.order == (stageRailOrder{}) && s.stageRailItems() != defaultStageRailOrder {
				t.Fatalf("an unset order should display the default order, got %v", s.stageRailItems())
			}
		})
	}
}

func TestStageRailPositionAndThemePreview(t *testing.T) {
	a := island{expanded: true, statePath: filepath.Join(t.TempDir(), "settings.json")}
	settings := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
	if err := settings.Click("主题"); err != nil {
		t.Fatal(err)
	}
	if !settings.HasText("导航栏") || !settings.HasText("导航栏预览") {
		t.Fatalf("the Theme page is missing the navigation section or preview: %v", settings.Texts())
	}
	for _, label := range []string{"媒体卡片", "专辑封面", "雾海来信", "北岸电台", "22°", "晴", "84%"} {
		stageRailBounds(t, settings, label)
	}
	frame := islandFrame{width: panelWidth, open: 1, content: 1}
	panel := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(islandThemes[a.resolvedTheme()])
		ui.Column(c).Fill().Children(func() {
			ui.Box(c).Height(panelHeaderHeight).Shrink(0)
			a.stageBody(c, frame)
		})
	}, panelWidth, weatherPanelHeight)
	for _, tc := range []struct {
		label string
		mode  int
	}{{"浅色", themeLight}, {"深色", themeDark}} {
		if err := settings.Click(tc.label); err != nil {
			t.Fatal(err)
		}
		settings.Advance(time.Second / 30)
		preview := stageRailBounds(t, settings, "导航栏预览")
		pixel := settings.Image().RGBAAt(int(preview.X+5), int(preview.Y+preview.H/2))
		if a.resolvedTheme() != tc.mode || (pixel.R < 128) != (tc.mode == themeDark) {
			t.Fatalf("%s preview background color = %v", tc.label, pixel)
		}
		for _, pos := range []struct {
			label string
			value int
		}{{"底部", stageRailBottom}, {"顶部", stageRailTop}, {"底部", stageRailBottom}} {
			if err := settings.Click(pos.label); err != nil {
				t.Fatal(err)
			}
			rail := stageRailBounds(t, settings, "天气")
			content := stageRailBounds(t, settings, "媒体卡片")
			if a.settings.StageRailPosition != pos.value || (rail.Y < content.Y) != (pos.value == stageRailTop) {
				t.Fatalf("%s preview rail at y=%v and content at y=%v", pos.label, rail.Y, content.Y)
			}
			for _, stage := range []struct {
				id      panelWidgetID
				content string
				height  int
			}{{widgetTodo, "暂无待办", panelHeaderHeight + stageMainHeight + stageFooterHeight}, {widgetWeather, "城市", weatherPanelHeight}} {
				a.activeStage = stage.id
				frame.height = float32(a.panelHeight())
				panel.Frame()
				rail := stageRailBounds(t, panel, "天气")
				content := stageRailBounds(t, panel, stage.content)
				if frame.height != float32(stage.height) || (rail.Y < content.Y) != (pos.value == stageRailTop) {
					t.Fatalf("%s %s panel at height %v: rail at y=%v and content at y=%v", pos.label, stage.id, frame.height, rail.Y, content.Y)
				}
			}
		}
	}
}

func TestStageRailReorderUpdatesPreviewAndPanel(t *testing.T) {
	a := island{settingsPage: settingsPageTheme, statePath: filepath.Join(t.TempDir(), "settings.json")}
	a.media.track.Title = "测试曲目"
	a.clipboard.Recording = true
	settings := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
	preview := ui.NewTester(func(c *ui.Context) { a.stageRailPreview(c, a.settings.stageRailItems()) }, 389, 176)
	panel := ui.NewTester(a.stageIconRail, panelWidth, stageFooterHeight)
	checkOrder := func(want stageRailOrder) {
		t.Helper()
		if got := a.settings.stageRailItems(); got != want {
			t.Fatalf("rail order = %v, want %v", got, want)
		}
		for _, view := range []*ui.Tester{preview, panel} {
			view.Frame()
			var last ui.Rect
			for _, id := range want {
				label := stageRailSpecs[id].label
				button := stageRailBounds(t, view, label)
				if button.X <= last.X+last.W {
					t.Fatalf("%s at x=%v should follow the previous button at x=%v", label, button.X, last.X)
				}
				last = button
			}
			if button := stageRailBounds(t, view, "设置"); button.X <= last.X+last.W {
				t.Fatalf("settings button at x=%v should follow all stage buttons", button.X)
			}
		}
	}
	checkOrder(defaultStageRailOrder)
	row := stageRailBounds(t, settings, "按钮顺序")
	const chipStep = 77
	middle, y := row.X+row.W/2, row.Y+row.H/2
	left, right := middle-2*chipStep, middle+2*chipStep
	settings.Press(right, y)
	settings.Move(right-chipStep+3, y)
	weather := stageRailBounds(t, settings, "天气")
	settings.Move(right-chipStep-3, y)
	if moved, timer := stageRailBounds(t, settings, "天气"), stageRailBounds(t, settings, "倒计时"); moved.X >= weather.X || moved.X <= timer.X {
		t.Fatalf("weather should swap one slot at the neighbor's midpoint: before=%v after=%v timer=%v", weather, moved, timer)
	}
	settings.Move(left-3, y)
	want := stageRailOrder{widgetWeather, widgetMedia, widgetTodo, widgetTimer, widgetClipboard}
	if weather, todo := stageRailBounds(t, settings, "天气"), stageRailBounds(t, settings, "待办"); weather.X >= todo.X {
		t.Fatalf("the Theme page preview should update before release: %v, %v", weather, todo)
	}
	if a.settings.stageRailItems() != defaultStageRailOrder {
		t.Fatal("dragging should only commit the order on release")
	}
	settings.CancelPress()
	checkOrder(defaultStageRailOrder)
	if weather, todo := stageRailBounds(t, settings, "天气"), stageRailBounds(t, settings, "待办"); weather.X <= todo.X {
		t.Fatalf("canceling the drag should restore the preview order: %v, %v", weather, todo)
	}
	settings.Press(right, y)
	settings.Move(left-3, y)
	settings.Release(left-3, y)
	checkOrder(want)

	settings.Key(0, ui.KeyTab)
	for range 15 {
		if settings.Focused("天气") {
			break
		}
		settings.Key(0, ui.KeyTab)
	}
	if !settings.Focused("天气") {
		t.Fatal("the weather chip is not reachable by Tab")
	}
	settings.Key(0, ui.KeyRight)
	want = stageRailOrder{widgetMedia, widgetWeather, widgetTodo, widgetTimer, widgetClipboard}
	checkOrder(want)
	if !settings.Focused("天气") {
		t.Fatal("the weather chip lost focus after moving right")
	}
	settings.Key(0, ui.KeyLeft)
	want = stageRailOrder{widgetWeather, widgetMedia, widgetTodo, widgetTimer, widgetClipboard}
	checkOrder(want)

	settings.RightClickAt(left, y)
	if err := settings.ChooseMenuItem("右移"); err != nil {
		t.Fatal(err)
	}
	want = stageRailOrder{widgetMedia, widgetWeather, widgetTodo, widgetTimer, widgetClipboard}
	checkOrder(want)
	settings.RightClickAt(left+chipStep, y)
	if err := settings.ChooseMenuItem("左移"); err != nil {
		t.Fatal(err)
	}
	want = stageRailOrder{widgetWeather, widgetMedia, widgetTodo, widgetTimer, widgetClipboard}
	checkOrder(want)
	if err := settings.Click("顶部"); err != nil {
		t.Fatal(err)
	}
	settings.Advance(time.Second)
	saved, err := loadSettings(a.settingsPath())
	if err != nil || saved.StageRailPosition != stageRailTop || saved.StageRailOrder != want {
		t.Fatalf("saved position %d, order %v, error %v", saved.StageRailPosition, saved.StageRailOrder, err)
	}

	a.media.track.Title = ""
	a.clipboard.Recording = false
	panel.Frame()
	if panel.HasText("媒体") || panel.HasText("剪贴板") {
		t.Fatalf("unavailable stages should be hidden: %v", panel.Texts())
	}
}

func TestStageRailPreviewUsesCachedMediaWithoutSchedulingFrames(t *testing.T) {
	a := island{expanded: true}
	a.media.track = nowplaying.Track{Title: "当前媒体", Artist: "当前艺人", Position: 26, Duration: 220, Playing: true, Toggle: true, Seek: true}
	a.media.wave[0] = 0.4
	a.media.wavePeaks[0] = 0.8
	a.media.vinylAngle = 55
	a.settings.CoverStyle = coverStyleVinyl
	a.lyrics.cache = map[lyrics.Song]lyricCacheEntry{
		songForTrack(a.media.track): {lines: lyrics.Lines{{At: 24, Text: "已经缓存的歌词"}}},
	}
	for _, effect := range []int{waveEffectDefault, waveEffectPeak, waveEffectFluid} {
		a.settings.WaveEffect = effect
		builds := 0
		preview := ui.NewTester(func(c *ui.Context) {
			builds++
			a.stageRailPreview(c, a.settings.stageRailItems())
		}, 389, 176)
		stageRailBounds(t, preview, "当前媒体")
		stageRailBounds(t, preview, "已经缓存的歌词")
		pause := stageRailBounds(t, preview, "暂停")
		preview.ClickAt(pause.X+pause.W/2, pause.Y+pause.H/2)
		before := builds
		preview.Advance(time.Second)
		if builds != before || preview.FramePending() || a.media.action != "" || a.media.wavePeaks[0] != 0.8 || a.media.vinylAngle != 55 {
			t.Fatalf("preview effect %d scheduled a frame or changed live media state", effect)
		}
	}
}

func stageRailBounds(t *testing.T, view *ui.Tester, label string) ui.Rect {
	t.Helper()
	bounds, ok := view.Find(label)
	if !ok || bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("missing visible %q: %v", label, view.Texts())
	}
	return bounds
}
