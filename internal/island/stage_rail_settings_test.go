package island

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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
		want := colorsFor(tc.mode == themeDark).mediaPreview
		if a.resolvedTheme() != tc.mode || pixel.R != want.R || pixel.G != want.G || pixel.B != want.B {
			t.Fatalf("%s preview color = %v, want %v", tc.label, pixel, want)
		}
		for _, pos := range []struct {
			label string
			value int
		}{{"底部", stageRailBottom}, {"顶部", stageRailTop}, {"底部", stageRailBottom}} {
			if err := settings.Click(pos.label); err != nil {
				t.Fatal(err)
			}
			rail := stageRailBounds(t, settings, "天气")
			content := stageRailBounds(t, settings, "主内容示意")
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
	settings.Scroll(settingsSidebarWidth+100, settingsHeight-30, 0, 300)
	settings.Advance(300 * time.Millisecond)
	preview := ui.NewTester(func(c *ui.Context) { a.stageRailPreview(c, a.settings.stageRailItems()) }, 320, 122)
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
	list := stageRailBounds(t, settings, "按钮顺序")
	x, firstY := list.X+settingsCardPadX+7, list.Y+settingsRowHeight/2
	lastY := firstY + float32(len(defaultStageRailOrder)-1)*settingsRowHeight
	settings.Press(x, lastY)
	settings.Move(x, firstY-3)
	settings.Release(x, firstY-3)
	want := stageRailOrder{widgetWeather, widgetMedia, widgetTodo, widgetTimer, widgetClipboard}
	checkOrder(want)
	if weather, todo := stageRailBounds(t, settings, "天气"), stageRailBounds(t, settings, "待办"); weather.X >= todo.X {
		t.Fatalf("the Theme page preview should immediately move weather before todos: %v, %v", weather, todo)
	}

	settings.Key(0, ui.KeyTab)
	for range 15 {
		if settings.Focused("天气") {
			break
		}
		settings.Key(0, ui.KeyTab)
	}
	if !settings.Focused("天气") {
		t.Fatal("the weather row is not reachable by Tab")
	}
	settings.Key(0, ui.KeyDown)
	want = stageRailOrder{widgetMedia, widgetWeather, widgetTodo, widgetTimer, widgetClipboard}
	checkOrder(want)
	if !settings.Focused("天气") {
		t.Fatal("the weather row lost focus after moving down")
	}
	settings.Key(0, ui.KeyUp)
	want = stageRailOrder{widgetWeather, widgetMedia, widgetTodo, widgetTimer, widgetClipboard}
	checkOrder(want)

	list = stageRailBounds(t, settings, "按钮顺序")
	settings.RightClickAt(x, list.Y+settingsRowHeight/2)
	if err := settings.ChooseMenuItem("下移"); err != nil {
		t.Fatal(err)
	}
	want = stageRailOrder{widgetMedia, widgetWeather, widgetTodo, widgetTimer, widgetClipboard}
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

func stageRailBounds(t *testing.T, view *ui.Tester, label string) ui.Rect {
	t.Helper()
	bounds, ok := view.Find(label)
	if !ok || bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("missing visible %q: %v", label, view.Texts())
	}
	return bounds
}
