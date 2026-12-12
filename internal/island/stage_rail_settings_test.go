package island

import (
	"maps"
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

func TestStageRailToggleKeepsLastItemAndOrder(t *testing.T) {
	a := island{settingsPage: settingsPageTheme, statePath: filepath.Join(t.TempDir(), "settings.json"), activeStage: widgetMedia}
	a.media.track = nowplaying.Track{Title: "测试曲目", Playing: true}
	a.clipboard.Recording = true
	a.settings.StageRailOrder = stageRailOrder{widgetWeather, widgetTimer, widgetTodo, widgetMedia, widgetClipboard}
	order := a.settings.StageRailOrder
	settings := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
	panel := ui.NewTester(a.stageIconRail, panelWidth, stageFooterHeight)
	for _, id := range []panelWidgetID{widgetMedia, widgetClipboard, widgetTodo, widgetTimer} {
		label := stageRailSpecs[id].label
		if err := settings.Click("关闭" + label); err != nil {
			t.Fatal(err)
		}
		settings.Frame()
		panel.Frame()
		if panel.HasText(label) || !settings.HasText("开启"+label) || a.resolvedStage() == id {
			t.Fatalf("closing %s left stage %q and rail %v", label, a.resolvedStage(), panel.Texts())
		}
	}
	if settings.HasText("关闭天气") || !settings.HasText("城市") || settings.HasText("媒体卡片") || !panel.HasText("天气") {
		t.Fatalf("expected only weather in the preview and panel: %v, %v", settings.Texts(), panel.Texts())
	}
	a.openFromCapsuleClick(0)
	if a.resolvedStage() != widgetWeather || !a.clipboard.Recording {
		t.Fatal("opening the panel should skip hidden media and preserve clipboard recording")
	}
	settings.Advance(time.Second)
	saved, err := loadSettings(a.settingsPath())
	if err != nil || saved.StageRailOrder != order || !maps.Equal(saved.StageRailHidden, a.settings.StageRailHidden) {
		t.Fatalf("saved order=%v hidden=%v err=%v", saved.StageRailOrder, saved.StageRailHidden, err)
	}
	if err := settings.Click("开启媒体"); err != nil {
		t.Fatal(err)
	}
	settings.Frame()
	panel.Frame()
	if !settings.HasText("关闭天气") || !settings.HasText("媒体卡片") || !panel.HasText("媒体") || a.settings.StageRailOrder != order {
		t.Fatalf("restoring media did not restore the rail: %v, %v", settings.Texts(), panel.Texts())
	}
}

func TestStageRailOnlyUnavailableItem(t *testing.T) {
	for _, tc := range []struct {
		id     panelWidgetID
		status string
	}{{widgetMedia, "暂无媒体播放"}, {widgetClipboard, "未开启剪贴板记录"}} {
		path := filepath.Join(t.TempDir(), "settings.json")
		s := appSettings{StageRailOrder: stageRailOrder{tc.id}, StageRailHidden: hiddenStages{"unknown": true}}
		for _, id := range defaultStageRailOrder {
			s.StageRailHidden[id] = true
		}
		if err := s.save(path); err != nil {
			t.Fatal(err)
		}
		settings, err := loadSettings(path)
		if err != nil || len(settings.StageRailHidden) != 4 || settings.StageRailHidden[tc.id] {
			t.Fatalf("loading an all-hidden rail should restore the first item: %v, %v", settings.StageRailHidden, err)
		}
		a := island{settings: settings, expanded: true}
		panel := ui.NewTester(func(c *ui.Context) {
			a.stageBody(c, islandFrame{width: panelWidth, height: float32(a.panelHeight()), open: 1, content: 1})
		}, panelWidth, a.panelHeight())
		if !panel.HasText(stageRailSpecs[tc.id].label) || !panel.HasText(tc.status) || panel.HasText("查看待办事项") {
			t.Fatalf("unexpected empty stage %s: %v", tc.id, panel.Texts())
		}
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
	}, panelWidth, weatherPanelHeight+detailPadBottom-stageMainPadBottom)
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
			wantInset := 0
			if pos.value == stageRailTop {
				wantInset = detailPadBottom - stageMainPadBottom
			}
			for _, stage := range []struct {
				id      panelWidgetID
				content string
				height  int
			}{
				{widgetTodo, "查看待办事项", panelHeaderHeight + stageMainHeight + stageFooterHeight + wantInset},
				{widgetWeather, "城市", weatherPanelHeight + wantInset},
			} {
				a.activeStage = stage.id
				frame.height = float32(a.panelHeight())
				panel.Frame()
				rail := stageRailBounds(t, panel, "天气")
				content := stageRailBounds(t, panel, stage.content)
				if frame.height != float32(stage.height) || (rail.Y < content.Y) != (pos.value == stageRailTop) {
					t.Fatalf("%s %s panel at height %v: rail at y=%v and content at y=%v", pos.label, stage.id, frame.height, rail.Y, content.Y)
				}
				if pos.value == stageRailTop && stage.id == widgetTodo {
					if gap := frame.height - (content.Y + content.H); gap != detailPadBottom {
						t.Fatalf("top-rail %s bottom padding = %v, want %v", stage.id, gap, detailPadBottom)
					}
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

func TestStageRailPreviewFreezesSnapshotUntilSongOrPageChange(t *testing.T) {
	a := island{settingsPage: settingsPageTheme, statePath: filepath.Join(t.TempDir(), "settings.json")}
	songA := nowplaying.Track{
		Source: "Music", ID: "song-a", Title: "第一首歌", Artist: "歌手甲",
		Position: 26, Duration: 220, Rate: 1, Playing: true, Toggle: true,
	}
	songB := nowplaying.Track{
		Source: "Music", ID: "song-b", Title: "第二首歌", Artist: "歌手乙",
		Position: 10, Duration: 180, Rate: 1, Playing: true, Toggle: true,
	}
	a.lyrics.cache = map[lyrics.Song]lyricCacheEntry{
		songForTrack(songA): {lines: lyrics.Lines{
			{At: 20, Text: "第一句歌词"},
			{At: 40, Text: "第二句歌词"},
			{At: 60, Text: "第三句歌词"},
		}},
		songForTrack(songB): {lines: lyrics.Lines{
			{At: 5, Text: "新歌第一句"},
			{At: 30, Text: "新歌第二句"},
		}},
	}
	initialized := false
	settings := ui.NewTester(func(c *ui.Context) {
		if !initialized {
			songA.Sampled = c.Now()
			a.media.track = songA
			initialized = true
		}
		a.settingsView(c)
	}, settingsWidth, settingsHeight)

	stageRailBounds(t, settings, "第一首歌")
	stageRailBounds(t, settings, "0:26")
	lyricBefore := stageRailBounds(t, settings, "第一句歌词")

	// Time passing and live media updates for the same song must not jump the frozen preview.
	settings.Advance(20 * time.Second)
	a.media.track.Position = 46
	a.media.track.Sampled = settings.Now()
	a.media.vinylAngle = 140
	settings.Frame()
	if !settings.HasText("0:26") || settings.HasText("0:46") {
		t.Fatalf("preview progress jumped on repaint: %v", settings.Texts())
	}
	if lyricAfter := stageRailBounds(t, settings, "第一句歌词"); lyricAfter.Y != lyricBefore.Y {
		t.Fatalf("preview lyric position jumped from y=%v to y=%v", lyricBefore.Y, lyricAfter.Y)
	}

	// Pausing the same song updates the play/pause button without jumping progress.
	a.media.track.Playing = false
	settings.Frame()
	stageRailBounds(t, settings, "播放")
	if !settings.HasText("0:26") {
		t.Fatalf("pausing jumped frozen preview progress: %v", settings.Texts())
	}

	// Switching to a different song refreshes the frozen snapshot once.
	songB.Sampled = settings.Now()
	a.media.track = songB
	settings.Frame()
	stageRailBounds(t, settings, "第二首歌")
	stageRailBounds(t, settings, "0:10")
	stageRailBounds(t, settings, "新歌第一句")

	settings.Advance(25 * time.Second)
	settings.Frame()
	if !settings.HasText("0:10") || settings.HasText("0:35") {
		t.Fatalf("new song preview did not stay frozen: %v", settings.Texts())
	}

	// Leaving and re-entering the Theme page captures a fresh frozen snapshot.
	if err := settings.Click("空闲"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Click("主题"); err != nil {
		t.Fatal(err)
	}
	if !settings.HasText("0:35") {
		t.Fatalf("re-entering Theme page should capture fresh progress 0:35, got: %v", settings.Texts())
	}
	settings.Advance(15 * time.Second)
	settings.Frame()
	if !settings.HasText("0:35") || settings.HasText("0:50") {
		t.Fatalf("fresh snapshot after re-entering Theme page did not stay frozen: %v", settings.Texts())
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
