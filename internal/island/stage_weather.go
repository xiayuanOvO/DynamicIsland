package island

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var closeWeatherSearchIcon = svg(`<path d="m6 6 12 12M18 6 6 18"/>`)

func (a *island) openWeather() {
	a.todos.open = false
	a.todos.draft, a.todos.leaving = nil, nil
	a.clipboard.open, a.clipboard.confirmClear = false, false
	a.activeStage = widgetWeather
	a.idle.selectedCityKey = ""
	a.showPanel()

	info := &a.idle
	if info.cityCaches == nil {
		info.cityCaches = loadWeatherCityCaches(a.weatherCitiesCachePath(), a.settings.WeatherCities)
	}
	for _, city := range a.settings.WeatherCities {
		a.refreshWeatherCity(city)
	}
}

func (a *island) stageWeatherPanel(c *ui.Context) {
	info := &a.idle
	colors := colorsFor(c.Theme().Dark)
	ui.Row(c.Key("stage-weather-panel")).Fill().Padding(6, 18, float32(stageMainPadBottom+a.stageBottomInset())).Gap(12).Children(func() {
		ui.Column(c.Key("weather-cities")).Width(184).Shrink(0).FillHeight().Gap(4).Children(func() {
			if info.citySearch != nil {
				a.weatherCitySearchView(c, info.citySearch)
				return
			}
			ui.Row(c.Key("weather-cities-header")).FillWidth().Height(24).Shrink(0).Padding(0, 6).
				AlignItems(ui.Center).Children(func() {
				ui.Text(c, "城市").Grow(1).FontSize(12).FontWeight(650).TextColor(c.Theme().Text)
				if len(a.settings.WeatherCities) < maxWeatherCities &&
					iconButton(c.Key("add-city"), plusIcon, "添加城市").Size(22, 22).Clicked() {
					info.citySearch = &weatherCitySearch{}
				}
			})
			removeIndex := -1
			ui.Scroll(c.Key("weather-city-list")).FillWidth().Grow(1).MinHeight(0).Scrollbars(false).Children(func() {
				a.weatherCityCard(c, a.settings.WeatherCity, info.cache, true)
				previousSelected := info.selectedCityKey == ""
				for i, city := range a.settings.WeatherCities {
					key := city.cacheKey()
					selected := info.selectedCityKey == key
					line := ui.Box(c.Key(key+"-separator")).FillWidth().Height(1).Margin(0, 8).Shrink(0)
					if !previousSelected && !selected {
						line.Background(colors.hairline)
					}
					if a.weatherCityCard(c, city, info.cityCaches[key], false) {
						removeIndex = i
					}
					previousSelected = selected
				}
			})
			if removeIndex >= 0 {
				a.removeWeatherCity(removeIndex)
				a.settingsSaveAt = time.Now()
				a.saveSettings()
			}
		})
		ui.Box(c.Key("weather-divider")).Width(1).FillHeight().Margin(12, 0).Shrink(0).IgnoreInput(true).
			LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{At: 0, Color: ui.Transparent}, {At: 0.22, Color: colors.hairline},
				{At: 0.78, Color: colors.hairline}, {At: 1, Color: ui.Transparent},
			}})
		city, cache, failed := a.settings.WeatherCity, info.cache, info.failed
		for _, saved := range a.settings.WeatherCities {
			if key := saved.cacheKey(); key == info.selectedCityKey {
				city, cache, failed = saved, info.cityCaches[key], info.cityFailed[key]
				break
			}
		}
		ui.Box(c.Key("weather-forecast")).Grow(1).MinWidth(0).FillHeight().Clip().Children(func() {
			if cache.Current.Condition != "" {
				weatherForecastView(c.Key(city.cacheKey()), city, cache)
				return
			}
			ui.Column(c.Key("weather-status")).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
				status := "正在获取天气…"
				if failed {
					status = "天气获取失败"
				}
				ui.Text(c, status).FontSize(12).TextColor(c.Theme().TextMuted)
				if failed && ui.Button(c.Key("weather-retry"), "重试").Height(24).FontSize(11).Clicked() {
					if info.selectedCityKey == "" {
						info.refresh.stop()
						a.updateIdleWeather()
					} else {
						a.refreshWeatherCity(city)
					}
				}
			})
		})
	})
}

func (a *island) weatherCityCard(c *ui.Context, city weatherCity, cache weatherCache, main bool) bool {
	info := &a.idle
	theme := c.Theme()
	colors := colorsFor(theme.Dark)
	key := city.cacheKey()
	selectionKey, failed := key, info.cityFailed[key]
	if main {
		selectionKey, failed = "", info.failed
	}
	selected := info.selectedCityKey == selectionKey
	name, located := weatherLocationLabel(city, cache)
	region, _, _ := strings.Cut(city.Region, " · ")
	if located {
		region = "我的位置"
	}
	temperature, condition := "—", "加载中…"
	if cur := cache.Current; cur.Condition != "" {
		temperature, condition = fmt.Sprintf("%d°", cur.Temperature), cur.Condition
	} else if failed {
		condition = "获取失败"
	}
	high, low, hasRange := weatherTodayRange(cache, cache.localTime(c.Now()))

	row := ui.Box(c.Key(key)).FillWidth().Height(62).Shrink(0).Radius(10)
	hovered := row.Hovered()
	if selected {
		row.Background(theme.Text.Alpha(0.09))
	} else if hovered {
		row.Background(colors.cardHover)
	}
	removed := false
	row.Children(func() {
		card := ui.ButtonBase(c.Key("select")).Column().Fill().Padding(6, 8).Gap(3).Justify(ui.Center).
			AccessSelected(selected).Cursor(ui.CursorPointer).Label(name)
		card.Children(func() {
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, name).SingleLine().Ellipsis("…").FontSize(13).FontWeight(650).TextColor(theme.Text)
					if region != "" {
						ui.Row(c).FillWidth().MinWidth(0).Gap(3).AlignItems(ui.Center).Children(func() {
							if located {
								ui.Icon(c, locationArrowIcon).Size(8, 8).Shrink(0).TextColor(theme.Accent)
							}
							ui.Text(c, region).MinWidth(0).SingleLine().Ellipsis("…").FontSize(10).TextColor(theme.TextMuted)
						})
					}
				})
				if !main {
					ui.Box(c).Width(18).Shrink(0)
				}
				ui.Text(c, temperature).Width(50).Shrink(0).TextAlign(ui.End).SingleLine().
					FontSize(23).FontWeight(350).FontFeatures("tnum").TextColor(theme.Text)
			})
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, condition).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").
					FontSize(10.5).TextColor(theme.TextMuted)
				if hasRange {
					ui.Text(c, formatWeatherRange(high, low)).Shrink(0).SingleLine().
						FontSize(10).FontFeatures("tnum").TextColor(theme.TextMuted)
				}
			})
		})
		if card.Clicked() {
			info.selectedCityKey = selectionKey
		}
		if !main {
			button := iconButton(c.Key("remove"), trashIcon, "移除"+name).Absolute().Top(8).Right(59).Size(19, 19).Radius(5)
			button.Hidden(!hovered && !card.FocusVisible() && !button.FocusVisible())
			removed = button.Clicked()
		}
	})
	return removed
}

func (a *island) weatherCitySearchView(c *ui.Context, search *weatherCitySearch) {
	theme := c.Theme()
	colors := colorsFor(theme.Dark)
	var query string
	ui.Row(c.Key("weather-city-search-header")).FillWidth().Height(24).Shrink(0).AlignItems(ui.Center).Gap(4).Children(func() {
		field := ui.SearchField(c.Key("search"), &search.query).Grow(1).MinWidth(0).Height(24).
			FontSize(11).Label("搜索城市").Placeholder("搜索城市").AutoFocus().
			ObserveInput(func(ev ui.InputEvent) {
				// SearchField consumes Escape to clear a nonempty query.
				if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
					search.escaped = true
				}
			})
		if iconButton(c.Key("close-search"), closeWeatherSearchIcon, "关闭城市搜索").Size(22, 22).Clicked() {
			a.idle.citySearch = nil
			a.extendHoverGrace()
			return
		}
		query = strings.TrimSpace(search.query)
		if query != search.searched {
			search.searched, search.failed = query, false
			search.results = searchChinaCities(query, 10)
			search.loading = query != "" && len(search.results) == 0 && a.win != nil
			search.remoteAt = c.Now().Add(300 * time.Millisecond)
		}
		if search.loading && !search.remoteAt.IsZero() {
			if remaining := search.remoteAt.Sub(c.Now()); remaining > 0 && !field.Submitted() {
				c.After(remaining)
				return
			}
			search.remoteAt = time.Time{}
			go func(query string) {
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				cities, err := searchWeatherCities(ctx, weatherCitySearchEndpoint, query)
				mygo.RunOnMain(func() {
					if a.idle.citySearch == search && search.searched == query {
						search.results, search.loading, search.failed = cities, false, err != nil
						a.win.Invalidate()
					}
				})
			}(query)
		}
	})
	if query == "" {
		return
	}
	switch {
	case search.loading:
		ui.Text(c, "搜索中…").Padding(4, 6).FontSize(11).TextColor(theme.TextMuted)
	case search.failed:
		ui.Text(c, "城市搜索失败").Padding(4, 6).FontSize(11).TextColor(theme.TextMuted)
	case len(search.results) == 0:
		ui.Text(c, "未找到城市").Padding(4, 6).FontSize(11).TextColor(theme.TextMuted)
	default:
		ui.Scroll(c.Key("weather-city-results")).FillWidth().Grow(1).MinHeight(0).Scrollbars(false).Gap(2).Children(func() {
			for _, city := range search.results {
				button := ui.ButtonBase(c.Key(city.ID)).Column().FillWidth().Height(36).Shrink(0).Padding(2, 8).
					Justify(ui.Center).Radius(7).Label(city.label()).Cursor(ui.CursorPointer)
				if button.Hovered() {
					button.Background(colors.cardHover)
				}
				button.Children(func() {
					ui.Text(c, city.Name).SingleLine().Ellipsis("…").FontSize(12).FontWeight(600).TextColor(theme.Text)
					if city.Region != "" {
						ui.Text(c, city.Region).SingleLine().Ellipsis("…").FontSize(10).TextColor(theme.TextMuted)
					}
				})
				if button.Clicked() {
					a.selectWeatherCity(city)
					a.idle.citySearch = nil
					a.extendHoverGrace()
				}
			}
		})
	}
}
