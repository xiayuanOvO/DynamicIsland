package island

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
)

const maxWeatherCities = 10

func (a *island) weatherCitiesCachePath() string {
	return filepath.Join(filepath.Dir(a.statePath), "cache", "weather-cities.json")
}

func loadWeatherCityCaches(path string, cities []weatherCity) map[string]weatherCache {
	caches := make(map[string]weatherCache)
	data, err := os.ReadFile(path)
	if err != nil {
		return caches
	}
	var saved map[string]weatherCache
	if err := json.Unmarshal(data, &saved); err != nil {
		return caches
	}
	for _, city := range cities {
		key := city.cacheKey()
		if cache := saved[key]; cache.CityKey == key && cache.Current.Condition != "" {
			caches[key] = cache
		}
	}
	return caches
}

func (a *island) saveWeatherCityCaches() {
	if err := saveJSON(a.weatherCitiesCachePath(), a.idle.cityCaches); err != nil {
		log.Printf("save weather cities cache: %v", err)
	}
}

func (a *island) refreshWeatherCity(city weatherCity) {
	info := &a.idle
	key := city.cacheKey()
	if a.win == nil || info.cityLoading[key] || time.Since(info.cityCaches[key].UpdatedAt) < weatherRefreshInterval {
		return
	}
	if info.cityLoading == nil {
		info.cityLoading = make(map[string]bool)
		info.cityFailed = make(map[string]bool)
	}
	info.cityLoading[key] = true
	delete(info.cityFailed, key)
	source := a.settings.WeatherSource
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), weatherFetchTimeout)
		defer cancel()
		cache, err := fetchWeatherWithFallback(ctx, source, city)
		mygo.RunOnMain(func() {
			delete(info.cityLoading, key)
			if !slices.Contains(a.settings.WeatherCities, city) {
				return
			}
			if err != nil {
				info.cityFailed[key] = true
			} else {
				info.cityCaches[key] = cache
				a.saveWeatherCityCaches()
			}
			a.win.Invalidate()
		})
	}()
}

func (a *island) selectWeatherCity(city weatherCity) {
	if city.ID == a.settings.WeatherCity.ID {
		a.idle.selectedCityKey = ""
		return
	}
	for _, saved := range a.settings.WeatherCities {
		if saved.ID == city.ID {
			a.idle.selectedCityKey = saved.cacheKey()
			return
		}
	}
	if len(a.settings.WeatherCities) < maxWeatherCities {
		a.settings.WeatherCities = append(a.settings.WeatherCities, city)
		a.idle.selectedCityKey = city.cacheKey()
		a.settingsSaveAt = time.Now()
		a.saveSettings()
		a.refreshWeatherCity(city)
	}
}

func (a *island) removeWeatherCity(index int) {
	info := &a.idle
	key := a.settings.WeatherCities[index].cacheKey()
	if info.cityCaches == nil {
		info.cityCaches = loadWeatherCityCaches(a.weatherCitiesCachePath(), a.settings.WeatherCities)
	}
	a.settings.WeatherCities = slices.Delete(a.settings.WeatherCities, index, index+1)
	if info.selectedCityKey == key {
		info.selectedCityKey = ""
	}
	delete(info.cityFailed, key)
	if _, ok := info.cityCaches[key]; ok {
		delete(info.cityCaches, key)
		a.saveWeatherCityCaches()
	}
}
