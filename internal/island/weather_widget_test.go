package island

import (
	"context"
	"fmt"
	"math"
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

func TestWeatherWidgetExpandBackEscapeAndMutualExclusion(t *testing.T) {
	baseHour := time.Now().Truncate(time.Hour)
	a := newWeatherTestIsland(t, baseHour)
	a.todos.items = []todoItem{{ID: "t1", Title: "买菜"}}

	view := ui.NewTester(func(c *ui.Context) {
		a.shownFrame = a.targetFrame()
		ui.Column(c).Fill().Clip().Children(func() {
			ui.Box(c).Height(panelHeaderHeight).Shrink(0)
			a.stageBody(c, a.shownFrame)
		})
		a.shortcuts(c)
	}, panelWidth, 640)

	// Clicking the weather card expands it into the full-width detail view.
	if err := view.Click("查看天气详情"); err != nil {
		t.Fatal(err)
	}
	if !a.idle.weatherOpen || a.targetFrame().weather != 1 {
		t.Fatalf("clicking weather card should open weather detail: open=%v frame=%+v", a.idle.weatherOpen, a.targetFrame())
	}
	if wantH := panelHeaderHeight + panelBodyBottomPadding + weatherDetailHeight; a.panelHeight() != wantH {
		t.Fatalf("panelHeight = %d, want %d", a.panelHeight(), wantH)
	}

	cardRect, ok := view.Find("天气卡片")
	if !ok || math.Abs(float64(cardRect.W-(panelWidth-2))) > 0.5 || math.Abs(float64(cardRect.H-weatherDetailHeight)) > 0.5 {
		t.Fatalf("expanded weather card rect = %+v, want %dx%d", cardRect, panelWidth-2, weatherDetailHeight)
	}

	// Detail view shows header, metrics, sunrise/sunset, >6 hourly slots, and >4 daily rows with dates.
	day6 := baseHour.AddDate(0, 0, 5)
	for _, want := range []string{
		"杭州市", "16°", "多云", "最高18° 最低8°",
		"06:28", "17:42",
		"体感 15°", "湿度 62%", "风速 11 km/h",
		fmt.Sprintf("%d时", baseHour.Add(9*time.Hour).Hour()),
		day6.Format("01/02"),
	} {
		if !view.HasText(want) {
			t.Fatalf("expanded weather detail missing %q: %v", want, view.Texts())
		}
	}

	// Clicking the back button returns to overview while staying expanded.
	if err := view.Click("返回岛面板"); err != nil {
		t.Fatal(err)
	}
	if a.idle.weatherOpen || !a.expanded {
		t.Fatalf("back button should close weather detail while keeping island expanded: weatherOpen=%v expanded=%v", a.idle.weatherOpen, a.expanded)
	}

	// Re-open and close with Escape.
	if err := view.Click("查看天气详情"); err != nil {
		t.Fatal(err)
	}
	if !a.idle.weatherOpen {
		t.Fatal("re-clicking weather card should open weather detail")
	}
	view.Key(0, ui.KeyEscape)
	if a.idle.weatherOpen || !a.expanded {
		t.Fatalf("Escape should close weather detail while keeping island expanded: weatherOpen=%v expanded=%v", a.idle.weatherOpen, a.expanded)
	}

	// Collapsing the island resets weatherOpen.
	a.openWeather()
	a.setExpanded(false)
	if a.idle.weatherOpen {
		t.Fatal("collapsing the island should close weather detail")
	}

	// Mutual exclusion: opening todos closes weather detail, and vice versa.
	a.setExpanded(true)
	a.openWeather()
	a.openTodos()
	if a.idle.weatherOpen || !a.todos.open {
		t.Fatalf("opening todos should close weather detail: weatherOpen=%v todosOpen=%v", a.idle.weatherOpen, a.todos.open)
	}
	a.openWeather()
	if !a.idle.weatherOpen || a.todos.open {
		t.Fatalf("opening weather should close todos: weatherOpen=%v todosOpen=%v", a.idle.weatherOpen, a.todos.open)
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
	a.idle.weatherOpen = true
	if !a.weatherVisible() {
		t.Fatal("the weather detail should refresh when opened")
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
	slots := a.weatherHourlySlots(base, 6)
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
