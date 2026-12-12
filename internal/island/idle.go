package island

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	idleWeatherBase     = "https://wttr.in/"
	idleWeatherQuery    = "?format=j1&lang=zh-cn&m"
	idleWeatherEndpoint = idleWeatherBase + idleWeatherQuery

	idleCapsulePadding         = 10
	idleCapsuleGap             = 2
	idleCapsuleHeight          = 40
	idleFaceWidth              = 30
	idleWeatherWidth           = 68
	idleRainReminderWidth      = 60
	idleClockWidth             = 42
	idleBatteryItemWidth       = 26
	idleBatteryStep            = idleBatteryItemWidth + idleCapsuleGap
	tomorrowRainAlertStartHour = 17
)

type idleInfo struct {
	weather         idleWeather
	cache           weatherCache
	cacheLoaded     bool
	failed          bool
	cityCaches      map[string]weatherCache
	cityLoading     map[string]bool
	cityFailed      map[string]bool
	citySearch      *weatherCitySearch
	selectedCityKey string
	forecastUntil   time.Time
	refresh         refreshTimer
	reading         bool
}

type idleWeather struct {
	condition   string
	temperature int
	icon        *ui.SVG
	rainDates   []string
}

func (i idleInfo) showsTomorrowRain(now time.Time) bool {
	return now.Before(i.forecastUntil) && len(i.weather.rainDates) > 0 &&
		slices.Contains(i.weather.rainDates, now.AddDate(0, 0, 1).Format(time.DateOnly))
}

func (a *island) showsIdleCapsule() bool {
	return !a.expanded && !a.dock.side.isSide() && a.mode() == islandModeIdle
}

func (a *island) idleCapsuleWidth() int {
	base, batteries := a.idleCapsuleMetrics(a.settings.idleItems())
	return max(compactHeight, base+batteries*idleBatteryStep)
}

func (a *island) idleCapsuleMetrics(items idleItemSettings) (baseWidth, batteries int) {
	baseWidth = 2*idleCapsulePadding - idleCapsuleGap
	hasWeather := a.idle.weather.condition != ""
	for _, item := range items {
		if item.Hidden {
			continue
		}
		if item.ID == idleItemBattery {
			batteries = len(a.battery.readings)
		} else if item.ID == idleItemWeather {
			if !hasWeather {
				continue
			}
			baseWidth += idleItemSpecs[item.ID].width + idleCapsuleGap
		} else {
			baseWidth += idleItemSpecs[item.ID].width + idleCapsuleGap
		}
	}
	return baseWidth, min(batteries, (panelWidth-baseWidth)/idleBatteryStep)
}

func nextRainAlertDelay(now time.Time) time.Duration {
	local := now.Local()
	if local.Hour() >= tomorrowRainAlertStartHour {
		return 0
	}
	target := time.Date(local.Year(), local.Month(), local.Day(), tomorrowRainAlertStartHour, 0, 0, 0, local.Location())
	return target.Sub(local)
}

func (a *island) weatherNextDelay(now time.Time, base time.Duration) time.Duration {
	if !a.settings.TomorrowRainAlert || !a.idle.showsTomorrowRain(now) {
		return base
	}
	if wait := nextRainAlertDelay(now); wait > 0 && wait < base {
		return wait
	}
	return base
}

func (a *island) maybeTriggerRainAlert(now time.Time) {
	if !a.settings.TomorrowRainAlert || !a.settings.showsIdleItem(idleItemWeather) || !a.idle.showsTomorrowRain(now) {
		return
	}
	local := now.Local()
	if local.Hour() < tomorrowRainAlertStartHour {
		return
	}
	tomorrow := local.AddDate(0, 0, 1).Format(time.DateOnly)
	cityKey := a.settings.WeatherCity.cacheKey()
	if a.alertState.RainAlertDate == tomorrow && a.alertState.RainCityKey == cityKey {
		return
	}
	a.alertState.RainAlertDate = tomorrow
	a.alertState.RainCityKey = cityKey
	a.saveAlertState()
	a.enqueueCapsuleAlert(capsuleAlert{kind: capsuleAlertTomorrowRain}, now)
}

func (a *island) weatherVisible() bool {
	showIdle := a.showsIdleCapsule() && a.settings.showsIdleItem(idleItemWeather)
	if showIdle || (a.expanded && a.resolvedStage() == widgetWeather) {
		return true
	}
	if !a.expanded || a.todos.open || a.clipboard.open || a.settings.StageRailHidden[widgetWeather] {
		return false
	}
	for _, item := range a.settings.LegacyPanelWidgets {
		if item.ID == "weather" {
			return !item.Hidden
		}
	}
	return true
}

func (a *island) updateIdleWeather() {
	info := &a.idle
	if info.reading || info.refresh.timer != nil || !a.weatherVisible() || a.win == nil || !a.win.IsVisible() {
		return
	}
	if !info.cacheLoaded {
		info.cacheLoaded = true
		if cached, err := loadWeatherCache(a.weatherCachePath()); err == nil && cached.CityKey == a.settings.WeatherCity.cacheKey() {
			info.cache = cached
			now := time.Now()
			if w, until, ok := weatherFromCache(cached, now); ok {
				info.weather, info.forecastUntil = w, until
				a.maybeTriggerRainAlert(now)
				if delay := cached.UpdatedAt.Add(weatherRefreshInterval).Sub(now); delay > 0 {
					info.refresh.schedule(a.weatherNextDelay(now, delay), a.updateIdleWeather)
					return
				}
			}
		}
	} else if info.weather.condition != "" && info.cache.CityKey == a.settings.WeatherCity.cacheKey() {
		now := time.Now()
		if delay := info.cache.UpdatedAt.Add(weatherRefreshInterval).Sub(now); delay > 0 {
			a.maybeTriggerRainAlert(now)
			info.refresh.schedule(a.weatherNextDelay(now, delay), a.updateIdleWeather)
			return
		}
	}
	info.reading, info.failed = true, false
	city := a.settings.WeatherCity
	source := a.settings.WeatherSource
	cachePath := a.weatherCachePath()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), weatherFetchTimeout)
		defer cancel()
		remote, err := fetchWeatherWithFallback(ctx, source, city)
		mygo.RunOnMain(func() {
			info.reading = false
			if city != a.settings.WeatherCity || source != a.settings.WeatherSource {
				a.updateIdleWeather()
				return
			}
			now := time.Now()
			delay := weatherRefreshInterval
			if err == nil {
				changed := !weatherDataEqual(info.cache, remote)
				info.cache = remote
				if saveErr := saveWeatherCache(cachePath, remote); saveErr != nil {
					log.Printf("save weather cache: %v", saveErr)
				}
				if w, until, ok := weatherFromCache(info.cache, now); ok {
					changed = changed || w.condition != info.weather.condition || w.temperature != info.weather.temperature || w.icon != info.weather.icon
					info.weather, info.forecastUntil = w, until
					a.maybeTriggerRainAlert(now)
				}
				if changed && a.weatherVisible() && a.win.IsVisible() {
					a.win.Invalidate()
				}
			} else {
				info.failed = true
				if info.weather.condition == "" {
					delay = 30 * time.Second
				} else {
					delay = 5 * time.Minute
				}
				if a.expanded && a.resolvedStage() == widgetWeather && a.win.IsVisible() {
					a.win.Invalidate()
				}
			}
			info.refresh.schedule(a.weatherNextDelay(now, delay), a.updateIdleWeather)
		})
	}()
}

func (a *island) idleCapsule(c *ui.Context, opacity, translateY float32) {
	items := a.settings.idleItems()
	now := c.Now()
	base, batteries := a.idleCapsuleMetrics(items)
	targetWidth := max(compactHeight, base+batteries*idleBatteryStep)
	minimumWidth := max(compactHeight, base)
	innerWidth := max(float32(compactHeight), a.shownFrame.width-2*a.notchEarWidth())
	available := min(float32(targetWidth), max(float32(minimumWidth), innerWidth))
	batteries = min(batteries, int((available-float32(base))/idleBatteryStep))
	contentWidth := float32(base + batteries*idleBatteryStep)
	width := max(compactHeight, contentWidth)
	// Keep the trailing item aligned while more battery indicators come into view.
	left := max(0, (innerWidth-available)/2) + available - width
	x := left + (width-contentWidth)/2 + idleCapsulePadding
	ui.Row(c.Key("idle-status")).Absolute().Left(left).Top(0).Size(width, idleCapsuleHeight).
		Opacity(opacity).Translate(0, translateY).IgnoreInput(true).AlignItems(ui.Center).Justify(ui.Center).Gap(idleCapsuleGap).
		FontSize(13).FontWeight(600).FontFeatures("tnum").TextColor(c.Theme().Text).Padding(0, idleCapsulePadding).
		Children(func() {
			for _, item := range items {
				if item.Hidden {
					continue
				}
				itemWidth := idleItemSpecs[item.ID].width
				switch item.ID {
				case idleItemFace:
					slot := ui.Box(c.Key(item.ID)).Size(idleFaceWidth, idleCapsuleHeight).Shrink(0)
					a.drawIdleFace(c, slot, opacity, x+idleFaceWidth/2-innerWidth/2)
				case idleItemWeather:
					weather := a.idle.weather
					if weather.condition == "" {
						continue
					}
					ui.Row(c.Key(item.ID)).Width(float32(itemWidth)).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).Gap(3).Children(func() {
						ui.Image(c.Key("condition"), weather.icon).Size(16, 16).Shrink(0).Fit(ui.Contain).
							Role(ui.RoleImage).Label(weather.condition)
						ui.Text(c.Key("temperature"), fmt.Sprintf("%d°C", weather.temperature)).Shrink(0).SingleLine()
					})
				case idleItemBattery:
					if batteries > 0 {
						ui.Row(c.Key(item.ID)).AlignItems(ui.Center).Gap(idleCapsuleGap).Shrink(0).Children(func() {
							for _, reading := range a.battery.readings[:batteries] {
								batteryIndicator(c, reading, true)
							}
						})
					}
					x += float32(batteries * idleBatteryStep)
					continue
				case idleItemClock:
					c.After(now.Truncate(time.Minute).Add(time.Minute).Sub(now))
					ui.Text(c.Key(item.ID), now.Format("15:04")).Width(idleClockWidth).Shrink(0).TextAlign(ui.End).SingleLine()
				}
				x += float32(itemWidth + idleCapsuleGap)
			}
		})
}

func fetchIdleWeather(ctx context.Context, endpoint string) (idleWeather, error) {
	cache, err := fetchWttrWeatherCache(ctx, endpoint, "")
	if err != nil {
		return idleWeather{}, err
	}
	weather, _, _ := weatherFromCache(cache, time.Now())
	return weather, nil
}

func fetchWttrWeatherCache(ctx context.Context, endpoint, cityKey string) (weatherCache, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return weatherCache{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return weatherCache{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return weatherCache{}, fmt.Errorf("weather HTTP %d", resp.StatusCode)
	}
	type description struct{ Value string }
	var payload struct {
		Current []struct {
			Temperature string        `json:"temp_C"`
			FeelsLike   string        `json:"FeelsLikeC"`
			Humidity    string        `json:"humidity"`
			WindSpeed   string        `json:"windspeedKmph"`
			Code        string        `json:"weatherCode"`
			Chinese     []description `json:"lang_zh-cn"`
			Localized   []description `json:"lang_xx"`
			Description []description `json:"weatherDesc"`
		} `json:"current_condition"`
		Forecast []struct {
			Date    string `json:"date"`
			AvgTemp string `json:"avgtempC"`
			MaxTemp string `json:"maxtempC"`
			MinTemp string `json:"mintempC"`
			Hourly  []struct {
				Time string `json:"time"`
				Temp string `json:"tempC"`
				Code string `json:"weatherCode"`
			} `json:"hourly"`
		} `json:"weather"`
		NearestArea []struct {
			AreaName []description `json:"areaName"`
		} `json:"nearest_area"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&payload); err != nil {
		return weatherCache{}, err
	}
	if len(payload.Current) == 0 {
		return weatherCache{}, errors.New("invalid weather response")
	}
	current := payload.Current[0]
	var condition string
	for _, descriptions := range [][]description{current.Chinese, current.Localized, current.Description} {
		if len(descriptions) > 0 {
			condition = strings.TrimSpace(descriptions[0].Value)
			if condition != "" {
				break
			}
		}
	}
	temperature, err := strconv.Atoi(strings.TrimSpace(current.Temperature))
	if condition == "" || len(condition) > 96 || strings.ContainsAny(condition, "\n\r\t") ||
		err != nil || temperature < -100 || temperature > 80 {
		return weatherCache{}, errors.New("invalid weather response")
	}
	code, _ := strconv.Atoi(strings.TrimSpace(current.Code))
	now := time.Now()
	var cityName string
	if len(payload.NearestArea) > 0 && len(payload.NearestArea[0].AreaName) > 0 {
		cityName = strings.TrimSpace(payload.NearestArea[0].AreaName[0].Value)
	}
	currentDay := weatherCacheDay{
		Date:        now.Format(time.DateOnly),
		Code:        code,
		Condition:   condition,
		Temperature: temperature,
		Rain:        idleWeatherIcon(code, condition) == weatherRainIcon || code == 386 || code == 389,
	}
	if feelsLike, err := strconv.Atoi(strings.TrimSpace(current.FeelsLike)); err == nil && feelsLike >= -100 && feelsLike <= 80 {
		currentDay.FeelsLike = feelsLike
		currentDay.HasFeelsLike = true
	}
	if humidity, err := strconv.Atoi(strings.TrimSpace(current.Humidity)); err == nil && humidity >= 0 && humidity <= 100 {
		currentDay.Humidity = humidity
		currentDay.HasHumidity = true
	}
	if windSpeed, err := strconv.Atoi(strings.TrimSpace(current.WindSpeed)); err == nil && windSpeed >= 0 && windSpeed <= 500 {
		currentDay.WindSpeed = windSpeed
		currentDay.HasWindSpeed = true
	}
	cache := weatherCache{
		CityKey:   cityKey,
		CityName:  cityName,
		Source:    "wttr.in",
		UpdatedAt: now,
		Current:   currentDay,
	}
	for dayIdx, day := range payload.Forecast {
		dayRain := false
		dayCode := code
		for _, hour := range day.Hourly {
			hCode, _ := strconv.Atoi(hour.Code)
			if dayCode == code && hCode != 0 {
				dayCode = hCode
			}
			if idleWeatherIcon(hCode, "") == weatherRainIcon || hCode == 386 || hCode == 389 {
				dayRain = true
			}
			if dayIdx < 2 && day.Date != "" {
				if hVal, err := strconv.Atoi(strings.TrimSpace(hour.Time)); err == nil {
					if hTemp, tErr := strconv.Atoi(strings.TrimSpace(hour.Temp)); tErr == nil {
						cache.Hourly = append(cache.Hourly, weatherCacheHour{
							Time:        fmt.Sprintf("%sT%02d:00", day.Date, hVal/100),
							Code:        hCode,
							Temperature: hTemp,
						})
					}
				}
			}
		}
		dayTemp, tErr := strconv.Atoi(strings.TrimSpace(day.MaxTemp))
		if tErr != nil {
			dayTemp, tErr = strconv.Atoi(strings.TrimSpace(day.AvgTemp))
		}
		if tErr != nil {
			dayTemp = temperature
		}
		d := weatherCacheDay{
			Date:        day.Date,
			Code:        dayCode,
			Condition:   condition,
			Temperature: dayTemp,
			Rain:        dayRain,
		}
		if minTemp, err := strconv.Atoi(strings.TrimSpace(day.MinTemp)); err == nil {
			d.MinTemp = minTemp
			d.HasMin = true
		}
		cache.Days = append(cache.Days, d)
	}
	return cache, nil
}

func idleWeatherIcon(code int, condition string) *ui.SVG {
	switch code {
	case 113:
		return weatherSunIcon
	case 116, 119:
		return weatherPartlyCloudyIcon
	case 122:
		return weatherCloudIcon
	case 143, 248, 260:
		return weatherFogIcon
	case 176, 185, 263, 266, 281, 284, 293, 296, 299, 302, 305, 308, 311, 314, 353, 356, 359:
		return weatherRainIcon
	case 179, 182, 227, 230, 317, 320, 323, 326, 329, 332, 335, 338, 350, 362, 365, 368, 371, 374, 377, 395:
		return weatherSnowIcon
	case 200, 386, 389, 392:
		return weatherThunderIcon
	}
	// New conditions can appear before the service assigns them a documented code.
	name := strings.ToLower(condition)
	switch {
	case strings.Contains(name, "雷"), strings.Contains(name, "thunder"):
		return weatherThunderIcon
	case strings.ContainsAny(name, "雪霰雹"), strings.Contains(name, "snow"), strings.Contains(name, "sleet"), strings.Contains(name, "hail"):
		return weatherSnowIcon
	case strings.Contains(name, "雨"), strings.Contains(name, "rain"), strings.Contains(name, "drizzle"), strings.Contains(name, "shower"):
		return weatherRainIcon
	case strings.ContainsAny(name, "雾霧霾尘塵沙"), strings.Contains(name, "fog"), strings.Contains(name, "mist"), strings.Contains(name, "haze"), strings.Contains(name, "dust"), strings.Contains(name, "smoke"):
		return weatherFogIcon
	case strings.ContainsAny(name, "阴陰"), strings.Contains(name, "overcast"):
		return weatherCloudIcon
	case strings.ContainsAny(name, "云雲"), strings.Contains(name, "cloud"):
		return weatherPartlyCloudyIcon
	case strings.Contains(name, "晴"), name == "clear", name == "sunny":
		return weatherSunIcon
	default:
		return weatherUnknownIcon
	}
}
