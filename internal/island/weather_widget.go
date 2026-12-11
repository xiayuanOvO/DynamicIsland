package island

import (
	"fmt"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
)

type weatherSlotItem struct {
	at    time.Time
	label string
	icon  *ui.SVG
	temp  string
}

func weatherSurfaceIcon(c *ui.Context, icon *ui.SVG) *ui.SVG {
	if c.Theme().Dark {
		return weatherCardIcon(icon)
	}
	return icon
}

func weatherLocationLabel(city weatherCity, cache weatherCache) (name string, located bool) {
	if city.Name != "" {
		return city.Name, false
	}
	if cache.CityName != "" {
		return cache.CityName, true
	}
	return "当前位置", true
}

func weatherTodayRange(cache weatherCache, now time.Time) (high, low int, ok bool) {
	today := now.Format(time.DateOnly)
	for _, day := range cache.Days {
		if day.Date == today {
			if day.HasMin {
				return day.Temperature, day.MinTemp, true
			}
			return day.Temperature, cache.Current.Temperature, true
		}
	}
	if len(cache.Days) > 0 {
		day := cache.Days[0]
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

func weatherHourlySlots(cache weatherCache, now time.Time, maxSlots int) []weatherSlotItem {
	loc := now.Location()
	currentHour := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, loc)
	var hours []weatherSlotItem
	for _, h := range cache.Hourly {
		t, ok := parseWeatherLocalTime(h.Time, loc)
		if !ok || t.Before(currentHour) {
			continue
		}
		hours = append(hours, weatherSlotItem{
			at:    t,
			label: fmt.Sprintf("%d时", t.Hour()),
			icon:  weatherIconForSource(cache.Source, h.Code, ""),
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
	for _, day := range cache.Days {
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
			temp := fmt.Sprintf("%d°", cache.Current.Temperature)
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

func weatherUpcomingDays(cache weatherCache, now time.Time, maxDays int) []weatherCacheDay {
	today := now.Format(time.DateOnly)
	var days []weatherCacheDay
	for _, day := range cache.Days {
		if day.Date >= today {
			days = append(days, day)
			if maxDays > 0 && len(days) == maxDays {
				break
			}
		}
	}
	if len(days) == 0 && len(cache.Days) > 0 {
		limit := len(cache.Days)
		if maxDays > 0 {
			limit = min(maxDays, limit)
		}
		days = cache.Days[:limit]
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

func weatherTodaySunTimes(cache weatherCache, now time.Time) (sunrise, sunset string) {
	today := now.Format(time.DateOnly)
	loc := now.Location()
	for _, day := range cache.Days {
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

func weatherDailyRow(c *ui.Context, source string, day weatherCacheDay, now time.Time, minAll, tempSpan int) {
	lo := day.Temperature
	if day.HasMin {
		lo = day.MinTemp
	}
	hi := day.Temperature
	startFrac := float32(lo-minAll) / float32(tempSpan)
	endFrac := float32(hi-minAll) / float32(tempSpan)
	icon := weatherIconForSource(source, day.Code, day.Condition)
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

func formatWeatherRange(high, low int) string {
	return fmt.Sprintf("最高%d° 最低%d°", high, low)
}

func weatherForecastView(c *ui.Context, city weatherCity, cache weatherCache) {
	cur := cache.Current
	now := cache.localTime(c.Now())
	name, located := weatherLocationLabel(city, cache)
	high, low, hasRange := weatherTodayRange(cache, now)
	sunrise, sunset := weatherTodaySunTimes(cache, now)
	slots := weatherHourlySlots(cache, now, 26)
	days := weatherUpcomingDays(cache, now, 14)
	theme := c.Theme()
	colors := colorsFor(theme.Dark)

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

	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c.Key("weather-hero")).FillWidth().Height(51).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("%d°", cur.Temperature)).Shrink(0).SingleLine().
				FontSize(36).FontWeight(300).FontFeatures("tnum").TextColor(theme.Text)
			if icon := weatherIconForSource(cache.Source, cur.Code, cur.Condition); icon != nil {
				ui.Image(c, weatherSurfaceIcon(c, icon)).Size(22, 22).Shrink(0).Fit(ui.Contain)
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Text(c, name).MinWidth(0).SingleLine().Ellipsis("…").FontSize(15).FontWeight(650).TextColor(theme.Text)
					if located {
						ui.Icon(c, locationArrowIcon).Size(9, 9).Shrink(0).TextColor(theme.Accent)
					}
				})
				ui.Text(c, cur.Condition).SingleLine().Ellipsis("…").FontSize(12).TextColor(theme.TextMuted)
			})
			if hasRange || sunrise != "" || sunset != "" {
				ui.Column(c.Key("weather-today")).Shrink(0).AlignItems(ui.End).Gap(4).Children(func() {
					if hasRange {
						ui.Text(c, formatWeatherRange(high, low)).SingleLine().
							FontSize(11).FontFeatures("tnum").TextColor(theme.Text)
					}
					if sunrise != "" || sunset != "" {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							for _, sun := range []struct {
								label, time string
								icon        *ui.SVG
							}{
								{"日出", sunrise, sunriseIcon},
								{"日落", sunset, sunsetIcon},
							} {
								if sun.time != "" {
									ui.Row(c.Key(sun.label)).Gap(2).AlignItems(ui.Center).Label(sun.label).Children(func() {
										ui.Image(c, weatherSurfaceIcon(c, sun.icon)).Size(12, 12).Shrink(0).Fit(ui.Contain)
										ui.Text(c, sun.time).SingleLine().FontSize(10).FontFeatures("tnum").TextColor(theme.TextMuted)
									})
								}
							}
						})
					}
				})
			}
		})

		if len(metrics) > 0 {
			ui.Row(c.Key("weather-metrics")).FillWidth().Height(16).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
				for i, metric := range metrics {
					ui.Text(c.Key(i), metric).SingleLine().FontSize(11).FontFeatures("tnum").TextColor(theme.TextMuted)
				}
			})
		}

		if len(slots) > 0 {
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)
			ui.ScrollHorizontal(c.Key("weather-hourly")).FillWidth().Height(48).Shrink(0).
				Scrollbars(false).AlignItems(ui.Center).Children(func() {
				for i, slot := range slots {
					ui.Column(c.Key(i)).Width(45).Shrink(0).Gap(2).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Text(c, slot.label).SingleLine().FontSize(10).FontFeatures("tnum").TextColor(theme.TextMuted)
						if slot.icon != nil {
							ui.Image(c, weatherSurfaceIcon(c, slot.icon)).Size(16, 16).Shrink(0).Fit(ui.Contain)
						}
						ui.Text(c, slot.temp).SingleLine().FontSize(11).FontWeight(650).FontFeatures("tnum").TextColor(theme.Text)
					})
				}
			})
		}

		if len(days) > 0 {
			minAll, tempSpan := weatherDaysTempBounds(days)
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)
			ui.Scroll(c.Key("weather-daily")).FillWidth().Grow(1).MinHeight(0).
				Scrollbars(false).Gap(2).Children(func() {
				for _, day := range days {
					weatherDailyRow(c, cache.Source, day, now, minAll, tempSpan)
				}
			})
		}
	})
}
