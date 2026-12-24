package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const openMeteoEndpoint = "https://api.open-meteo.com/v1/forecast"

// WeatherProfileRule defines the ATS weather (0=dry, 1=rain) and skybox index for a weather category.
type WeatherProfileRule struct {
	WeatherIndex int `json:"weatherIndex"`
	SkyboxIndex  int `json:"skyboxIndex"`
}

// DefaultWeatherProfiles maps the 6 live weather profiles to ATS g_set_weather + g_set_skybox indices.
// Users can tweak these right from the web dashboard if they use third-party graphics mods.
func DefaultWeatherProfiles() map[string]WeatherProfileRule {
	return map[string]WeatherProfileRule{
		"clear":    {WeatherIndex: 0, SkyboxIndex: 1}, // Bright clear sky
		"cloudy":   {WeatherIndex: 0, SkyboxIndex: 0}, // Partly cloudy / natural cycle
		"overcast": {WeatherIndex: 0, SkyboxIndex: 2}, // Heavy overcast clouds
		"fog":      {WeatherIndex: 0, SkyboxIndex: 3}, // Fog / low visibility mist
		"rain":     {WeatherIndex: 1, SkyboxIndex: 1}, // Light to moderate rain
		"snow":     {WeatherIndex: 1, SkyboxIndex: 1}, // Snow / flurries (skybox 1 avoids PNG heavy-fog skybox 2)
		"storm":    {WeatherIndex: 1, SkyboxIndex: 3}, // Heavy storm / thunderstorm + low visibility
	}
}

type WeatherAlert struct {
	Event    string `json:"event"`
	Severity string `json:"severity"` // Extreme | Severe | Moderate | Minor
	Headline string `json:"headline,omitempty"`
}

type WeatherReport struct {
	Latitude         float64        `json:"latitude"`
	Longitude        float64        `json:"longitude"`
	LocationName     string         `json:"locationName,omitempty"`
	StateCode        string         `json:"stateCode,omitempty"`
	StationID        string         `json:"stationId,omitempty"`
	StationName      string         `json:"stationName,omitempty"`
	Source           string         `json:"source,omitempty"`
	WMOCode          int            `json:"wmoCode"`
	Description      string         `json:"description"`
	Category         string         `json:"category"` // clear | cloudy | overcast | fog | rain | snow | storm
	ProfileLabel     string         `json:"profileLabel"`
	Icon             string         `json:"icon"`
	ATSWeatherIndex  int            `json:"atsWeatherIndex"`
	ATSSkyboxIndex   int            `json:"atsSkyboxIndex"`
	TemperatureC     float64        `json:"temperatureC"`
	TemperatureF     float64        `json:"temperatureF"`
	WindSpeedKmh     float64        `json:"windSpeedKmh"`
	WindSpeedMph     float64        `json:"windSpeedMph"`
	CloudCoverPct    float64        `json:"cloudCoverPct"`
	PrecipitationMm  float64        `json:"precipitationMm"`
	IsDay            bool           `json:"isDay"`
	TimezoneName     string         `json:"timezoneName"`
	UTCOffsetSeconds int            `json:"utcOffsetSeconds"`
	LocalTimeStr     string         `json:"localTimeStr"`
	LocalTime        time.Time      `json:"-"`
	FetchedAt        string         `json:"fetchedAt"`
	Alerts           []WeatherAlert `json:"alerts,omitempty"`
	HighWindCaution  bool           `json:"highWindCaution"`
}

type wmoEntry struct {
	desc     string
	category string
	icon     string
}

var wmoLookup = map[int]wmoEntry{
	0:  {"Clear Sky", "clear", "☀️"},
	1:  {"Mainly Clear", "clear", "🌤️"},
	2:  {"Partly Cloudy", "cloudy", "⛅"},
	3:  {"Overcast", "overcast", "☁️"},
	45: {"Fog", "fog", "🌫️"},
	48: {"Rime Fog", "fog", "🌫️"},
	51: {"Light Drizzle", "rain", "🌦️"},
	53: {"Moderate Drizzle", "rain", "🌦️"},
	55: {"Dense Drizzle", "rain", "🌧️"},
	56: {"Light Freezing Drizzle", "snow", "🌨️"},
	57: {"Dense Freezing Drizzle", "snow", "🌨️"},
	61: {"Slight Rain", "rain", "🌧️"},
	63: {"Moderate Rain", "rain", "🌧️"},
	65: {"Heavy Rain", "storm", "⛈️"},
	66: {"Light Freezing Rain", "snow", "🌨️"},
	67: {"Heavy Freezing Rain", "snow", "❄️"},
	71: {"Slight Snowfall", "snow", "🌨️"},
	73: {"Moderate Snowfall", "snow", "🌨️"},
	75: {"Heavy Snowfall", "snow", "❄️"},
	77: {"Snow Grains", "snow", "❄️"},
	80: {"Slight Rain Showers", "rain", "🌦️"},
	81: {"Moderate Rain Showers", "rain", "🌧️"},
	82: {"Violent Rain Showers", "storm", "⛈️"},
	85: {"Slight Snow Showers", "snow", "🌨️"},
	86: {"Heavy Snow Showers", "snow", "❄️"},
	95: {"Thunderstorm", "storm", "⛈️"},
	96: {"Thunderstorm w/ Slight Hail", "storm", "⛈️"},
	99: {"Thunderstorm w/ Heavy Hail", "storm", "⛈️"},
}

var profileDisplayNames = map[string]string{
	"clear":    "Clear Sky",
	"cloudy":   "Partly Cloudy",
	"overcast": "Overcast",
	"fog":      "Fog / Mist",
	"rain":     "Rain",
	"snow":     "Snow",
	"storm":    "Heavy Storm",
}

func ProfileDisplayName(cat string) string {
	if name, ok := profileDisplayNames[cat]; ok {
		return name
	}
	return cat
}

// ClassifyWMO maps WMO weather codes + cloud cover + live precipitation into one of 6 ATS profiles.
func ClassifyWMO(
	code int,
	cloudCoverPct float64,
	precipMm float64,
	isDay bool,
	profiles map[string]WeatherProfileRule,
) (desc, category, icon string, atsWeatherIdx, atsSkyboxIdx int) {
	if len(profiles) == 0 {
		profiles = DefaultWeatherProfiles()
	}

	entry, ok := wmoLookup[code]
	if !ok {
		entry = wmoEntry{fmt.Sprintf("Weather Code %d", code), "clear", "🌤️"}
	}
	desc = entry.desc
	category = entry.category
	icon = entry.icon

	// Upgrade dry skies using live cloud cover % so overcast days actually look overcast.
	if category == "clear" && cloudCoverPct >= 80.0 {
		category = "overcast"
		desc = "Overcast"
		icon = "☁️"
	} else if category == "clear" && cloudCoverPct >= 35.0 {
		category = "cloudy"
		desc = "Partly Cloudy"
		icon = "⛅"
	} else if category == "cloudy" && cloudCoverPct >= 85.0 {
		category = "overcast"
		desc = "Heavy Overcast"
		icon = "☁️"
	}

	// Upgrade precipitation intensity cleanly (preserve snow as snow unless thunderstorm).
	if precipMm >= 5.0 && category != "snow" {
		category = "storm"
		if entry.category != "storm" {
			desc = desc + " (Heavy Downpour)"
		}
		icon = "⛈️"
	} else if (category == "clear" || category == "cloudy" || category == "overcast" || category == "fog") && precipMm >= 0.2 {
		category = "rain"
		desc = desc + " (Light Rain)"
		icon = "🌧️"
	}

	if !isDay && category == "clear" {
		icon = "🌙"
	}

	rule, exists := profiles[category]
	if !exists {
		rule = DefaultWeatherProfiles()[category]
	}
	return desc, category, icon, rule.WeatherIndex, rule.SkyboxIndex
}

type openMeteoResponse struct {
	Timezone         string `json:"timezone"`
	UTCOffsetSeconds int    `json:"utc_offset_seconds"`
	Current          struct {
		Temperature2m float64 `json:"temperature_2m"`
		Precipitation float64 `json:"precipitation"`
		WeatherCode   int     `json:"weather_code"`
		CloudCover    float64 `json:"cloud_cover"`
		WindSpeed10m  float64 `json:"wind_speed_10m"`
		IsDay         int     `json:"is_day"`
	} `json:"current"`
}

// Tuned low-memory HTTP client that closes idle sockets quickly instead of hoarding them.
var httpClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        2,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	},
}

func FetchOpenMeteo(lat, lon float64, profiles map[string]WeatherProfileRule) (*WeatherReport, error) {
	url := fmt.Sprintf(
		"%s?latitude=%.4f&longitude=%.4f&current=temperature_2m,precipitation,weather_code,cloud_cover,wind_speed_10m,is_day&timezone=auto",
		openMeteoEndpoint, lat, lon,
	)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ATS-Live-Weather/1.1")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Open-Meteo returned HTTP %d", resp.StatusCode)
	}

	var data openMeteoResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&data); err != nil {
		return nil, err
	}

	isDay := data.Current.IsDay != 0
	desc, cat, icon, atsWeather, atsSkybox := ClassifyWMO(
		data.Current.WeatherCode,
		data.Current.CloudCover,
		data.Current.Precipitation,
		isDay,
		profiles,
	)

	loc := time.FixedZone(data.Timezone, data.UTCOffsetSeconds)
	nowLocal := time.Now().UTC().In(loc)

	return &WeatherReport{
		Latitude:         lat,
		Longitude:        lon,
		Source:           "Open-Meteo",
		WMOCode:          data.Current.WeatherCode,
		Description:      desc,
		Category:         cat,
		ProfileLabel:     ProfileDisplayName(cat),
		Icon:             icon,
		ATSWeatherIndex:  atsWeather,
		ATSSkyboxIndex:   atsSkybox,
		TemperatureC:     data.Current.Temperature2m,
		TemperatureF:     data.Current.Temperature2m*9.0/5.0 + 32.0,
		WindSpeedKmh:     data.Current.WindSpeed10m,
		WindSpeedMph:     data.Current.WindSpeed10m * 0.621371,
		CloudCoverPct:    data.Current.CloudCover,
		PrecipitationMm:  data.Current.Precipitation,
		IsDay:            isDay,
		TimezoneName:     data.Timezone,
		UTCOffsetSeconds: data.UTCOffsetSeconds,
		LocalTimeStr:     nowLocal.Format("3:04 PM (15:04)"),
		LocalTime:        nowLocal,
		FetchedAt:        time.Now().Format("15:04:05"),
	}, nil
}

// OfflineSampleWeather provides realistic regional fallback data demonstrating all 6 profiles.
func OfflineSampleWeather(lat, lon float64, profiles map[string]WeatherProfileRule) *WeatherReport {
	var wmo int
	var tempC, windKmh, clouds, precip float64
	var tzName string
	var offsetSec int

	switch {
	case lat >= 46.5 && lon <= -120.0:
		// Seattle -> Rain
		wmo, tempC, windKmh, clouds, precip, tzName, offsetSec = 63, 10.5, 18.0, 95, 2.4, "America/Los_Angeles", -8*3600
	case lat >= 44.0 && lon <= -120.0:
		// Portland -> Fog / Mist
		wmo, tempC, windKmh, clouds, precip, tzName, offsetSec = 45, 9.0, 7.0, 90, 0.0, "America/Los_Angeles", -8*3600
	case lat >= 37.5 && lon <= -120.0:
		// Sacramento -> Overcast
		wmo, tempC, windKmh, clouds, precip, tzName, offsetSec = 3, 16.0, 14.0, 88, 0.0, "America/Los_Angeles", -8*3600
	case lat < 37.0 && lon < -110.0:
		// Las Vegas / Phoenix -> Clear Sky
		wmo, tempC, windKmh, clouds, precip = 0, 26.0, 12.0, 8, 0.0
		if lon > -114.5 {
			tzName, offsetSec = "America/Phoenix", -7*3600
		} else {
			tzName, offsetSec = "America/Los_Angeles", -8*3600
		}
	case lon > -106.0:
		// Denver / Dallas -> Heavy Storm
		wmo, tempC, windKmh, clouds, precip = 95, 14.0, 38.0, 98, 8.2
		if lon > -101.0 {
			tzName, offsetSec = "America/Chicago", -6*3600
		} else {
			tzName, offsetSec = "America/Denver", -7*3600
		}
	default:
		// Great Basin -> Partly Cloudy
		wmo, tempC, windKmh, clouds, precip, tzName, offsetSec = 2, 18.0, 14.0, 50, 0.0, "America/Los_Angeles", -8*3600
	}

	loc := time.FixedZone(tzName, offsetSec)
	nowLocal := time.Now().UTC().In(loc)
	isDay := nowLocal.Hour() >= 6 && nowLocal.Hour() < 19
	desc, cat, icon, atsWeather, atsSkybox := ClassifyWMO(wmo, clouds, precip, isDay, profiles)

	return &WeatherReport{
		Latitude:         lat,
		Longitude:        lon,
		Source:           "Offline Sample",
		WMOCode:          wmo,
		Description:      desc + " (Offline Sample)",
		Category:         cat,
		ProfileLabel:     ProfileDisplayName(cat),
		Icon:             icon,
		ATSWeatherIndex:  atsWeather,
		ATSSkyboxIndex:   atsSkybox,
		TemperatureC:     tempC,
		TemperatureF:     tempC*9.0/5.0 + 32.0,
		WindSpeedKmh:     windKmh,
		WindSpeedMph:     windKmh * 0.621371,
		CloudCoverPct:    clouds,
		PrecipitationMm:  precip,
		IsDay:            isDay,
		TimezoneName:     tzName,
		UTCOffsetSeconds: offsetSec,
		LocalTimeStr:     nowLocal.Format("3:04 PM (15:04)"),
		LocalTime:        nowLocal,
		FetchedAt:        time.Now().Format("15:04:05"),
	}
}
