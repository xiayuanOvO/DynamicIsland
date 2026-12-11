package island

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func newWeatherTestIsland(t *testing.T, baseHour time.Time) *island {
	t.Helper()
	today := baseHour.Format(time.DateOnly)
	days := make([]weatherCacheDay, 0, 7)
	for i := range 7 {
		d := baseHour.AddDate(0, 0, i)
		day := weatherCacheDay{
			Date:        d.Format(time.DateOnly),
			Code:        0,
			Condition:   "晴",
			Temperature: 18 + i,
			MinTemp:     8 + i,
			HasMin:      true,
		}
		if i == 0 {
			day.Code = 2
			day.Condition = "多云"
			day.Sunrise = today + "T06:28"
			day.Sunset = today + "T17:42"
		}
		days = append(days, day)
	}
	hourly := make([]weatherCacheHour, 0, 12)
	for i := range 12 {
		h := baseHour.Add(time.Duration(i) * time.Hour)
		hourly = append(hourly, weatherCacheHour{
			Time:        h.Format("2006-01-02T15:04"),
			Code:        2,
			Temperature: 15 + i%4,
		})
	}
	a := &island{
		statePath: filepath.Join(t.TempDir(), "state.json"),
		expanded:  true,
	}
	a.idle.weather = idleWeather{
		condition:   "多云",
		temperature: 16,
		icon:        weatherPartlyCloudyIcon,
	}
	a.idle.cache = weatherCache{
		CityKey:   "auto",
		CityName:  "杭州市",
		Source:    "open-meteo",
		UpdatedAt: baseHour,
		Current: weatherCacheDay{
			Date:         today,
			Code:         2,
			Condition:    "多云",
			Temperature:  16,
			FeelsLike:    15,
			HasFeelsLike: true,
			Humidity:     62,
			HasHumidity:  true,
			WindSpeed:    11,
			HasWindSpeed: true,
		},
		Days:   days,
		Hourly: hourly,
	}
	a.shownFrame = a.targetFrame()
	return a
}

func TestWeatherStageNavigationAndForecast(t *testing.T) {
	baseHour := time.Now().Truncate(time.Hour)
	a := newWeatherTestIsland(t, baseHour)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Clip().Children(func() {
			ui.Box(c).Height(panelHeaderHeight).Shrink(0)
			a.stageBody(c, a.targetFrame())
		})
		a.shortcuts(c)
	}, panelWidth, weatherPanelHeight)

	if err := view.Click("天气"); err != nil {
		t.Fatal(err)
	}
	if a.resolvedStage() != widgetWeather || a.panelHeight() != weatherPanelHeight {
		t.Fatalf("weather stage = %q, height = %d", a.resolvedStage(), a.panelHeight())
	}
	for _, label := range []string{"返回岛面板", "查看天气"} {
		if _, ok := view.Find(label); ok {
			t.Fatalf("unexpected weather-stage control %q", label)
		}
	}
	footer, ok := view.Find("天气")
	if !ok || footer.Y+footer.H > weatherPanelHeight || footer.Y < weatherPanelHeight-stageFooterHeight {
		t.Fatalf("weather rail button is outside the footer: %+v", footer)
	}
	for _, label := range []string{"待办", "倒计时", "设置"} {
		if rect, ok := view.Find(label); !ok || rect.Y != footer.Y {
			t.Fatalf("rail button %q is missing or misaligned: %+v", label, rect)
		}
	}

	for _, want := range []string{
		"杭州市", "我的位置", "16°", "多云", "最高18° 最低8°",
		"06:28", "17:42", "体感 15°", "湿度 62%", "风速 11 km/h",
		fmt.Sprintf("%d时", baseHour.Add(9*time.Hour).Hour()), baseHour.AddDate(0, 0, 5).Format("01/02"),
	} {
		if !view.HasText(want) {
			t.Fatalf("weather stage missing %q: %v", want, view.Texts())
		}
	}

	if err := view.Click("待办"); err != nil {
		t.Fatal(err)
	}
	if a.resolvedStage() != widgetTodo || a.panelHeight() != a.stageOverviewHeight() {
		t.Fatalf("todo stage = %q, height = %d", a.resolvedStage(), a.panelHeight())
	}
	if err := view.Click("查看天气"); err != nil {
		t.Fatal(err)
	}
	if a.resolvedStage() != widgetWeather {
		t.Fatalf("summary opened stage %q", a.resolvedStage())
	}

	a.todos.open, a.clipboard.open = true, true
	a.openWeather()
	if a.todos.open || a.clipboard.open || !a.expanded || a.resolvedStage() != widgetWeather {
		t.Fatalf("weather should replace open details: todo=%v clipboard=%v expanded=%v stage=%q",
			a.todos.open, a.clipboard.open, a.expanded, a.resolvedStage())
	}
	view.Frame()
	view.Key(0, ui.KeyEscape)
	if a.expanded {
		t.Fatal("Escape should collapse the weather stage")
	}
}

func TestLegacyPanelWidgetsPreserveWeatherRefreshSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	data := []byte(`{"panelWidgets":[{"id":"media","size":"large"},{"id":"weather","hidden":true}]}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	a := island{expanded: true, settings: settings}
	if a.weatherVisible() {
		t.Fatal("the old hidden weather setting should suppress overview refreshes")
	}
	a.activeStage = widgetWeather
	if !a.weatherVisible() {
		t.Fatal("the weather stage should refresh when opened")
	}

	if err := settings.save(path); err != nil {
		t.Fatal(err)
	}
	saved, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	want := legacyPanelSettings{{ID: "media", Size: "large"}, {ID: "weather", Hidden: true}}
	if saved.LegacyPanelWidgets != want {
		t.Fatalf("saved legacy layout = %+v, want %+v", saved.LegacyPanelWidgets, want)
	}
}

func TestWeatherHourlyForecastInsertsSunsetInOrder(t *testing.T) {
	base := time.Date(2026, time.December, 10, 14, 0, 0, 0, time.Local)
	a := newWeatherTestIsland(t, base)
	slots := weatherHourlySlots(a.idle.cache, base, 6)
	if len(slots) != 6 || slots[0].label != "14时" || slots[3].label != "17时" ||
		slots[4].label != "17:42" || slots[4].icon != sunsetIcon || slots[5].label != "18时" {
		t.Fatalf("unexpected hourly slots with sunset: %+v", slots)
	}
}

func TestWeatherFetchersParseCurrentMetrics(t *testing.T) {
	t.Run("open-meteo", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{
				"current": {
					"temperature_2m": 21.4,
					"weather_code": 0,
					"apparent_temperature": 19.6,
					"relative_humidity_2m": 54.2,
					"wind_speed_10m": 13.7
				},
				"daily": {
					"time": ["2026-12-03"],
					"weather_code": [0],
					"temperature_2m_max": [23.1],
					"temperature_2m_min": [12.4],
					"sunrise": ["2026-12-03T06:30"],
					"sunset": ["2026-12-03T17:15"]
				}
			}`))
		}))
		defer srv.Close()

		cache, err := fetchOpenMeteoWeather(context.Background(), srv.URL, 30.25, 120.16, "auto")
		if err != nil {
			t.Fatalf("fetchOpenMeteoWeather: %v", err)
		}
		cur := cache.Current
		if !cur.HasFeelsLike || cur.FeelsLike != 20 || !cur.HasHumidity || cur.Humidity != 54 || !cur.HasWindSpeed || cur.WindSpeed != 14 {
			t.Fatalf("unexpected open-meteo metrics: %+v", cur)
		}
	})

	t.Run("wttr", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{
				"current_condition": [{
					"temp_C": "18",
					"FeelsLikeC": "17",
					"humidity": "68",
					"windspeedKmph": "9",
					"weatherCode": "116",
					"lang_zh-cn": [{"value": "多云"}]
				}]
			}`))
		}))
		defer srv.Close()

		cache, err := fetchWttrWeatherCache(context.Background(), srv.URL, "auto")
		if err != nil {
			t.Fatalf("fetchWttrWeatherCache: %v", err)
		}
		cur := cache.Current
		if !cur.HasFeelsLike || cur.FeelsLike != 17 || !cur.HasHumidity || cur.Humidity != 68 || !cur.HasWindSpeed || cur.WindSpeed != 9 {
			t.Fatalf("unexpected wttr metrics: %+v", cur)
		}
	})
}
