package island

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestWeatherStageSavedCitiesAndSelectionInBothThemes(t *testing.T) {
	for _, theme := range []struct {
		name string
		id   int
	}{
		{"浅色", themeLight},
		{"深色", themeDark},
	} {
		t.Run(theme.name, func(t *testing.T) {
			now := time.Now()
			a := newWeatherTestIsland(t, now)
			beijing := weatherCity{ID: 1, Name: "北京", Region: "北京市"}
			pingyi := weatherCity{ID: 2, Name: "平邑县", Region: "山东省 · 临沂市"}
			a.settings.WeatherCities = []weatherCity{beijing, pingyi}
			caches := map[string]weatherCache{}
			for i, city := range a.settings.WeatherCities {
				temp := -3 + 6*i
				caches[city.cacheKey()] = weatherCache{
					CityKey: city.cacheKey(), Source: "open-meteo", UpdatedAt: now,
					Current: weatherCacheDay{Code: 0, Condition: "晴", Temperature: temp, HasHumidity: true, Humidity: 41 + i},
					Days: []weatherCacheDay{{
						Date: now.Format(time.DateOnly), Code: 0, Condition: "晴",
						Temperature: temp + 2, MinTemp: temp - 3, HasMin: true,
					}},
				}
			}
			if err := saveJSON(a.weatherCitiesCachePath(), caches); err != nil {
				t.Fatal(err)
			}
			a.openWeather()
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(islandThemes[theme.id])
				a.stageBody(c, a.targetFrame())
			}, panelWidth, weatherPanelHeight)
			for _, text := range []string{
				"杭州市", "北京", "平邑县", "山东省", "-3°", "3°", "晴", "最高-1° 最低-6°", "最高5° 最低0°", "湿度 62%",
			} {
				if _, ok := view.Find(text); !ok {
					t.Fatalf("weather stage missing %q: %v", text, view.Texts())
				}
			}
			card, _ := view.Find("杭州市")
			pixel := view.Image().RGBAAt(int(card.X+3), int(card.Y+card.H/2))
			accent := islandThemes[theme.id].Accent
			if pixel.R == accent.R && pixel.G == accent.G && pixel.B == accent.B {
				t.Fatal("selected city should use a subtle glass highlight")
			}
			for _, city := range []struct {
				name, metric string
			}{
				{"北京", "湿度 41%"},
				{"平邑县", "湿度 42%"},
				{"杭州市", "湿度 62%"},
			} {
				if err := view.Click(city.name); err != nil {
					t.Fatal(err)
				}
				metric, ok := view.Find(city.metric)
				if !ok || metric.X < 218 {
					t.Fatalf("forecast did not change to %s: %v", city.name, view.Texts())
				}
			}
		})
	}
}

func TestWeatherStageSearchAddEscapeAndRemove(t *testing.T) {
	a := newWeatherTestIsland(t, time.Now())
	a.openWeather()
	checkHover := false
	view := ui.NewTester(func(c *ui.Context) {
		if checkHover {
			a.hover(c, false)
		}
		a.stageBody(c, a.targetFrame())
		a.shortcuts(c)
	}, panelWidth, weatherPanelHeight)

	const query = "平邑县"
	matches := searchChinaCities(query, 10)
	if len(matches) == 0 {
		t.Fatalf("local fixture missing %q", query)
	}
	city := matches[0]
	search := func() {
		t.Helper()
		if err := view.Click("添加城市"); err != nil {
			t.Fatal(err)
		}
		if !view.Focused("搜索城市") {
			t.Fatal("the inline search field should receive focus")
		}
		view.Type(query)
		if _, ok := view.Find(city.label()); !ok {
			t.Fatalf("local result for %q is missing: %v", query, view.Texts())
		}
	}
	search()
	checkHover = true
	a.leaveSince = view.Now().Add(-time.Second)
	view.Frame()
	if !a.expanded {
		t.Fatal("hover exit collapsed the island while searching")
	}
	view.Key(0, ui.KeyEscape)
	checkHover = false
	if a.idle.citySearch != nil || !a.expanded || a.resolvedStage() != widgetWeather {
		t.Fatal("Escape should close the search and keep the weather stage expanded")
	}

	for range 2 {
		search()
		if err := view.Click(city.label()); err != nil {
			t.Fatal(err)
		}
		if a.idle.citySearch != nil || a.idle.selectedCityKey != city.cacheKey() {
			t.Fatal("choosing a search result should select the city and close search")
		}
		settings, err := loadSettings(a.settingsPath())
		if err != nil || !slices.Equal(settings.WeatherCities, []weatherCity{city}) {
			t.Fatalf("saved cities after search = %+v, err = %v", settings.WeatherCities, err)
		}
	}
	if !view.HasText("正在获取天气") {
		t.Fatalf("expected loading state for the new city: %v", view.Texts())
	}
	a.idle.cityFailed = map[string]bool{city.cacheKey(): true}
	view.Frame()
	if !view.HasText("天气获取失败") {
		t.Fatalf("expected failure state for the new city: %v", view.Texts())
	}
	if _, ok := view.Find("重试"); !ok {
		t.Fatal("failed city is missing a retry button")
	}

	label := "移除" + city.Name
	view.Move(4, 4)
	if _, ok := view.Find(label); ok {
		t.Fatal("city removal button should be hidden when the pointer leaves")
	}
	row, ok := view.Find(city.Name)
	if !ok {
		t.Fatalf("saved city is missing: %v", view.Texts())
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	if err := view.Click(label); err != nil {
		t.Fatal(err)
	}
	if a.idle.selectedCityKey != "" || !view.HasText("湿度 62%") {
		t.Fatal("removing the selected city should restore the main city")
	}
	settings, err := loadSettings(a.settingsPath())
	if err != nil || len(settings.WeatherCities) != 0 {
		t.Fatalf("saved cities after removal = %+v, err = %v", settings.WeatherCities, err)
	}
}

func TestWeatherCitySettingsAndCacheFilterSavedEntries(t *testing.T) {
	a := newWeatherTestIsland(t, time.Now())
	main := weatherCity{ID: 1, Name: "主城市"}
	a.settings.WeatherCity = main
	a.settings.WeatherCities = []weatherCity{
		main, {}, {ID: 2, Name: " "}, {ID: 3, Name: "无效", Latitude: 91},
	}
	for i := range maxWeatherCities + 2 {
		city := weatherCity{ID: 10 + i, Name: fmt.Sprintf("城市%d", i)}
		a.settings.WeatherCities = append(a.settings.WeatherCities, city, city)
	}
	if err := a.settings.save(a.settingsPath()); err != nil {
		t.Fatal(err)
	}
	settings, err := loadSettings(a.settingsPath())
	if err != nil || len(settings.WeatherCities) != maxWeatherCities || settings.WeatherCity != main {
		t.Fatalf("loaded settings: main=%+v cities=%+v err=%v", settings.WeatherCity, settings.WeatherCities, err)
	}
	for i, city := range settings.WeatherCities {
		if city.ID != 10+i {
			t.Fatalf("unexpected city at %d: %+v", i, city)
		}
	}

	a.settings = settings
	first, second := settings.WeatherCities[0].cacheKey(), settings.WeatherCities[1].cacheKey()
	cache := a.idle.cache
	cache.CityKey = first
	a.idle.cityCaches = map[string]weatherCache{first: cache, second: cache, main.cacheKey(): cache}
	a.saveWeatherCityCaches()
	a.idle.cityCaches = nil
	a.openWeather()
	if len(a.idle.cityCaches) != 1 || !weatherDataEqual(a.idle.cityCaches[first], cache) {
		t.Fatalf("loaded city cache = %+v", a.idle.cityCaches)
	}
	a.removeWeatherCity(0)
	if caches := loadWeatherCityCaches(a.weatherCitiesCachePath(), settings.WeatherCities); len(caches) != 0 {
		t.Fatalf("deleted city should be removed from disk cache: %+v", caches)
	}
}

func TestWeatherStageRailFollowsAnimatedHeight(t *testing.T) {
	a := newWeatherTestIsland(t, time.Now())
	frame := a.targetFrame()
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Box(c).Height(panelHeaderHeight).Shrink(0)
			a.stageBody(c, frame)
		})
	}, panelWidth, weatherPanelHeight)
	for _, stage := range []panelWidgetID{widgetWeather, widgetTodo} {
		a.activeStage = stage
		for _, h := range []int{a.stageOverviewHeight(), (a.stageOverviewHeight() + weatherPanelHeight) / 2, weatherPanelHeight} {
			frame.height = float32(h)
			view.Frame()
			button, ok := view.Find("天气")
			wantY := frame.height - (stageFooterHeight+24)/2
			if !ok || button.Y != wantY {
				t.Fatalf("stage %q at height %d: rail button at %+v, want y=%v", stage, h, button, wantY)
			}
		}
	}
}
