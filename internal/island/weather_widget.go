package island

import (
	"fmt"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
)

const weatherDetailHeight = 360

type weatherSlotItem struct {
	at    time.Time
	label string
	icon  *ui.SVG
	temp  string
}

func (a *island) openWeather() {
	if a.idle.weather.condition == "" {
		return
	}
	a.todos.open = false
	a.todos.draft, a.todos.leaving = nil, nil
	a.clipboard.open, a.clipboard.confirmClear = false, false
	a.idle.weatherOpen = true
	a.showPanel()
}

func weatherSurfaceIcon(c *ui.Context, icon *ui.SVG) *ui.SVG {
	if c.Theme().Dark {
		return weatherCardIcon(icon)
	}
	return icon
}

func (a *island) weatherLocationLabel() (name string, located bool) {
	if a.settings.WeatherCity.Name != "" {
		return a.settings.WeatherCity.Name, false
	}
	if a.idle.cache.CityName != "" {
		return a.idle.cache.CityName, true
	}
	return "当前位置", true
}

func (a *island) weatherTodayRange(now time.Time) (high, low int, ok bool) {
	today := now.Format(time.DateOnly)
	for _, day := range a.idle.cache.Days {
		if day.Date == today {
			if day.HasMin {
				return day.Temperature, day.MinTemp, true
			}
			return day.Temperature, a.idle.weather.temperature, true
		}
	}
	if len(a.idle.cache.Days) > 0 {
		day := a.idle.cache.Days[0]
		if day.HasMin {
			return day.Temperature, day.MinTemp, true
		}
	}
	return 0, 0, false
}

func parseWeatherLocalTime(raw string, loc *time.Location) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02T15:04", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (a *island) weatherHourlySlots(now time.Time, maxSlots int) []weatherSlotItem {
	loc := now.Location()
	currentHour := now.Truncate(time.Hour)
	var hours []weatherSlotItem
	for _, h := range a.idle.cache.Hourly {
		t, ok := parseWeatherLocalTime(h.Time, loc)
		if !ok || t.Before(currentHour) {
			continue
		}
		hours = append(hours, weatherSlotItem{
			at:    t,
			label: fmt.Sprintf("%d时", t.Hour()),
			icon:  weatherIconForSource(a.idle.cache.Source, h.Code, ""),
			temp:  fmt.Sprintf("%d°", h.Temperature),
		})
		if len(hours) >= maxSlots {
			break
		}
	}
	if len(hours) == 0 {
		return nil
	}
	windowStart := hours[0].at
	windowEnd := hours[len(hours)-1].at.Add(time.Hour)
	var sunEvents []weatherSlotItem
	for _, day := range a.idle.cache.Days {
		for _, pair := range []struct {
			raw  string
			icon *ui.SVG
		}{
			{day.Sunrise, sunriseIcon},
			{day.Sunset, sunsetIcon},
		} {
			if pair.raw == "" {
				continue
			}
			t, ok := parseWeatherLocalTime(pair.raw, loc)
			if !ok || !t.After(windowStart) || !t.Before(windowEnd) {
				continue
			}
			temp := fmt.Sprintf("%d°", a.idle.weather.temperature)
			for _, h := range hours {
				if !h.at.After(t) {
					temp = h.temp
				}
			}
			sunEvents = append(sunEvents, weatherSlotItem{
				at:    t,
				label: t.Format("15:04"),
				icon:  pair.icon,
				temp:  temp,
			})
		}
	}
	if len(sunEvents) == 0 {
		return hours
	}
	combined := make([]weatherSlotItem, 0, len(hours)+len(sunEvents))
	combined = append(combined, hours...)
	combined = append(combined, sunEvents...)
	sort.SliceStable(combined, func(i, j int) bool {
		return combined[i].at.Before(combined[j].at)
	})
	if len(combined) > maxSlots {
		combined = combined[:maxSlots]
	}
	return combined
}

func weatherWeekdayLabel(dateStr string, now time.Time) string {
	t, err := time.ParseInLocation(time.DateOnly, dateStr, now.Location())
	if err != nil {
		return dateStr
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if t.Equal(today) {
		return "今天"
	}
	names := [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	return names[t.Weekday()]
}

func weatherShortDate(dateStr string, loc *time.Location) string {
	t, err := time.ParseInLocation(time.DateOnly, dateStr, loc)
	if err != nil {
		return ""
	}
	return t.Format("01/02")
}

func (a *island) weatherUpcomingDays(now time.Time, maxDays int) []weatherCacheDay {
	today := now.Format(time.DateOnly)
	var days []weatherCacheDay
	for _, day := range a.idle.cache.Days {
		if day.Date >= today {
			days = append(days, day)
			if maxDays > 0 && len(days) == maxDays {
				break
			}
		}
	}
	if len(days) == 0 && len(a.idle.cache.Days) > 0 {
		limit := len(a.idle.cache.Days)
		if maxDays > 0 {
			limit = min(maxDays, limit)
		}
		days = a.idle.cache.Days[:limit]
	}
	return days
}

func weatherDaysTempBounds(days []weatherCacheDay) (minAll, tempSpan int) {
	maxAll := 0
	for i, d := range days {
		lo := d.Temperature
		if d.HasMin {
			lo = d.MinTemp
		}
		if i == 0 || lo < minAll {
			minAll = lo
		}
		if i == 0 || d.Temperature > maxAll {
			maxAll = d.Temperature
		}
	}
	return minAll, max(1, maxAll-minAll)
}

func (a *island) weatherTodaySunTimes(now time.Time) (sunrise, sunset string) {
	today := now.Format(time.DateOnly)
	loc := now.Location()
	for _, day := range a.idle.cache.Days {
		if day.Date != today {
			continue
		}
		if t, ok := parseWeatherLocalTime(day.Sunrise, loc); ok {
			sunrise = t.Format("15:04")
		}
		if t, ok := parseWeatherLocalTime(day.Sunset, loc); ok {
			sunset = t.Format("15:04")
		}
		return sunrise, sunset
	}
	return "", ""
}

func (a *island) weatherHourlyRow(c *ui.Context, slots []weatherSlotItem) {
	if len(slots) == 0 {
		return
	}
	text := c.Theme().Text
	mutedText := c.Theme().TextMuted
	ui.Row(c.Key("weather-hourly")).FillWidth().Height(46).Shrink(0).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		for i, slot := range slots {
			ui.Column(c.Key(i)).Width(54).Shrink(0).Gap(3).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, slot.label).SingleLine().FontSize(10.5).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
				if slot.icon != nil {
					ui.Image(c, weatherSurfaceIcon(c, slot.icon)).Size(16, 16).Shrink(0).Fit(ui.Contain)
				}
				ui.Text(c, slot.temp).SingleLine().FontSize(11.5).FontWeight(650).FontFeatures("tnum").TextColor(text)
			})
		}
	})
}

func (a *island) weatherDailyRow(c *ui.Context, day weatherCacheDay, now time.Time, minAll, tempSpan int) {
	lo := day.Temperature
	if day.HasMin {
		lo = day.MinTemp
	}
	hi := day.Temperature
	startFrac := float32(lo-minAll) / float32(tempSpan)
	endFrac := float32(hi-minAll) / float32(tempSpan)
	icon := weatherIconForSource(a.idle.cache.Source, day.Code, day.Condition)
	text := c.Theme().Text
	mutedText := c.Theme().TextMuted
	ui.Row(c.Key(day.Date)).FillWidth().Height(28).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, weatherWeekdayLabel(day.Date, now)).Width(34).Shrink(0).SingleLine().
			FontSize(12).FontWeight(600).TextColor(text)
		ui.Text(c, weatherShortDate(day.Date, now.Location())).Width(36).Shrink(0).SingleLine().
			FontSize(10.5).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
		if icon != nil {
			ui.Image(c, weatherSurfaceIcon(c, icon)).Size(16, 16).Shrink(0).Fit(ui.Contain)
		}
		ui.Text(c, fmt.Sprintf("%d°", lo)).Width(28).Shrink(0).TextAlign(ui.End).SingleLine().
			FontSize(11.5).FontWeight(550).FontFeatures("tnum").TextColor(mutedText)
		ui.Box(c).Grow(1).Height(4).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, text.Alpha(0.12), 2)
			bx := r.X + r.W*startFrac
			bw := max(7, r.W*(endFrac-startFrac))
			if bx+bw > r.X+r.W {
				bx = r.X + r.W - bw
			}
			barRect := ui.Rect{X: bx, Y: r.Y, W: bw, H: r.H}
			p.FillGradient(barRect, ui.LinearGradient{
				Angle: 90,
				Stops: []ui.GradientStop{
					{Color: ui.RGB(90, 182, 245), At: 0},
					{Color: ui.RGB(245, 196, 78), At: 0.55},
					{Color: ui.RGB(240, 114, 72), At: 1},
				},
			}, 2)
		})
		ui.Text(c, fmt.Sprintf("%d°", hi)).Width(28).Shrink(0).TextAlign(ui.End).SingleLine().
			FontSize(11.5).FontWeight(650).FontFeatures("tnum").TextColor(text)
	})
}

func (a *island) weatherDetailView(c *ui.Context) {
	w := a.idle.weather
	cur := a.idle.cache.Current
	now := c.Now()
	cityName, located := a.weatherLocationLabel()
	high, low, hasRange := a.weatherTodayRange(now)
	sunrise, sunset := a.weatherTodaySunTimes(now)
	slots := a.weatherHourlySlots(now, 26)
	days := a.weatherUpcomingDays(now, 14)
	minAll, tempSpan := weatherDaysTempBounds(days)
	text := c.Theme().Text
	mutedText := c.Theme().TextMuted
	colors := colorsFor(c.Theme().Dark)

	var metrics []string
	if cur.HasFeelsLike {
		metrics = append(metrics, fmt.Sprintf("体感 %d°", cur.FeelsLike))
	}
	if cur.HasHumidity {
		metrics = append(metrics, fmt.Sprintf("湿度 %d%%", cur.Humidity))
	}
	if cur.HasWindSpeed {
		metrics = append(metrics, fmt.Sprintf("风速 %d km/h", cur.WindSpeed))
	}

	ui.Column(c.Key("weather-detail-body")).Fill().Padding(detailPadTop, detailPadX, detailPadBottom).Gap(detailHeaderBodyGap).Children(func() {
		detailHeaderRow(c, "weather-detail-bar", func() {
			detailBackButton(c, func() {
				a.idle.weatherOpen = false
				a.extendHoverGrace()
			})
			ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
				ui.Text(c, cityName).SingleLine().Ellipsis("…").FontSize(detailTitleFontSize).FontWeight(650).TextColor(text)
				if located {
					ui.Icon(c, locationArrowIcon).Size(10.5, 10.5).Shrink(0).TextColor(c.Theme().Accent)
				}
			})
			ui.Box(c).Grow(1)
			if hasRange {
				ui.Text(c, fmt.Sprintf("最高%d° 最低%d°", high, low)).SingleLine().
					FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
			}
		})

		ui.Row(c.Key("weather-detail-hero")).FillWidth().Height(44).Shrink(0).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, fmt.Sprintf("%d°", w.temperature)).FontSize(38).FontWeight(300).FontFeatures("tnum").
				SingleLine().TextColor(text)
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				if w.icon != nil {
					ui.Image(c, weatherSurfaceIcon(c, w.icon)).Size(22, 22).Shrink(0).Fit(ui.Contain)
				}
				ui.Text(c, w.condition).SingleLine().FontSize(13.5).FontWeight(600).TextColor(text)
			})
			ui.Box(c).Grow(1)
			if sunrise != "" || sunset != "" {
				ui.Column(c.Key("weather-sun-times")).AlignItems(ui.End).Gap(2).Children(func() {
					if sunrise != "" {
						ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
							ui.Image(c, weatherSurfaceIcon(c, sunriseIcon)).Size(13, 13).Shrink(0).Fit(ui.Contain)
							ui.Text(c, sunrise).SingleLine().FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
						})
					}
					if sunset != "" {
						ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
							ui.Image(c, weatherSurfaceIcon(c, sunsetIcon)).Size(13, 13).Shrink(0).Fit(ui.Contain)
							ui.Text(c, sunset).SingleLine().FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
						})
					}
				})
			}
		})

		if len(metrics) > 0 {
			ui.Row(c.Key("weather-metrics")).FillWidth().Height(20).Shrink(0).Gap(14).AlignItems(ui.Center).Children(func() {
				for i, metric := range metrics {
					ui.Text(c.Key(i), metric).SingleLine().FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
				}
			})
		}

		if len(slots) > 0 {
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)
			ui.ScrollHorizontal(c.Key("weather-detail-hourly")).FillWidth().Height(54).Shrink(0).
				Scrollbars(false).AlignItems(ui.Center).Gap(6).Children(func() {
				for i, slot := range slots {
					ui.Column(c.Key(i)).Width(50).Shrink(0).Gap(3).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Text(c, slot.label).SingleLine().FontSize(10.5).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
						if slot.icon != nil {
							ui.Image(c, weatherSurfaceIcon(c, slot.icon)).Size(17, 17).Shrink(0).Fit(ui.Contain)
						}
						ui.Text(c, slot.temp).SingleLine().FontSize(11.5).FontWeight(650).FontFeatures("tnum").TextColor(text)
					})
				}
			})
		}

		if len(days) > 0 {
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)
			ui.Scroll(c.Key("weather-detail-daily")).FillWidth().Grow(1).MinHeight(0).
				Scrollbars(false).Gap(2).Children(func() {
				for _, day := range days {
					a.weatherDailyRow(c, day, now, minAll, tempSpan)
				}
			})
		}
	})
}
