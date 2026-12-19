package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata" // Embed IANA timezones so Windows resolves America/* DST natively
)

const (
	nwsPointsURL = "https://api.weather.gov/points/%.4f,%.4f"
	nwsUserAgent = "ATS-Live-Weather/" + AppVersion + " (https://github.com/n3rdyj/ats-live-weather)"
)

type nwsPointsResp struct {
	Properties struct {
		ObservationStations string `json:"observationStations"`
		TimeZone            string `json:"timeZone"`
		RelativeLocation    struct {
			Properties struct {
				City  string `json:"city"`
				State string `json:"state"`
			} `json:"properties"`
		} `json:"relativeLocation"`
	} `json:"properties"`
}

type nwsStationsResp struct {
	Features []struct {
		Properties struct {
			StationIdentifier string `json:"stationIdentifier"`
			Name              string `json:"name"`
		} `json:"properties"`
	} `json:"features"`
}

type nwsQuantity struct {
	UnitCode string   `json:"unitCode"`
	Value    *float64 `json:"value"`
}

type nwsPresentWeather struct {
	Intensity string `json:"intensity"`
	Modifier  string `json:"modifier"`
	Weather   string `json:"weather"`
}

type nwsCloudLayer struct {
	Amount string `json:"amount"`
}

type nwsObservationResp struct {
	Properties struct {
		TextDescription  string              `json:"textDescription"`
		PresentWeather   []nwsPresentWeather `json:"presentWeather"`
		Temperature      nwsQuantity         `json:"temperature"`
		WindSpeed        nwsQuantity         `json:"windSpeed"`
		Visibility       nwsQuantity         `json:"visibility"`
		PrecipLastHour   nwsQuantity         `json:"precipitationLastHour"`
		CloudLayers      []nwsCloudLayer     `json:"cloudLayers"`
	} `json:"properties"`
}

func nwsGetJSON(url string, dst any) error {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", nwsUserAgent)
	req.Header.Set("Accept", "application/geo+json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("NWS HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(dst)
}

func cloudCoverFromNWSLayers(layers []nwsCloudLayer, textDesc string) float64 {
	best := 0.0
	for _, l := range layers {
		var pct float64
		switch strings.ToUpper(l.Amount) {
		case "OVC", "VV":
			pct = 100
		case "BKN":
			pct = 80
		case "SCT":
			pct = 50
		case "FEW":
			pct = 20
		case "CLR", "SKC":
			pct = 5
		}
		if pct > best {
			best = pct
		}
	}
	if best > 0 {
		return best
	}
	lower := strings.ToLower(textDesc)
	switch {
	case strings.Contains(lower, "overcast"), strings.Contains(lower, "storm"), strings.Contains(lower, "rain"), strings.Contains(lower, "snow"):
		return 95
	case strings.Contains(lower, "mostly cloudy"):
		return 80
	case strings.Contains(lower, "partly cloudy"), strings.Contains(lower, "scattered"):
		return 45
	case strings.Contains(lower, "few"):
		return 20
	default:
		return 10
	}
}

// ClassifyNWSCondition maps live NOAA airport observation text, presentWeather METAR tags,
// visibility, and cloud layers into one of our 6 ATS weather profiles.
func ClassifyNWSCondition(
	textDesc string,
	present []nwsPresentWeather,
	cloudLayers []nwsCloudLayer,
	visibilityM *float64,
	isDay bool,
	profiles map[string]WeatherProfileRule,
) (desc, category, icon string, atsWeatherIdx, atsSkyboxIdx int) {
	if len(profiles) == 0 {
		profiles = DefaultWeatherProfiles()
	}

	lower := strings.ToLower(strings.TrimSpace(textDesc))
	hasThunder := strings.Contains(lower, "thunder") || strings.Contains(lower, "t-storm")
	hasHeavy := strings.Contains(lower, "heavy") || strings.Contains(lower, "squall") || strings.Contains(lower, "hail")
	hasSnow := strings.Contains(lower, "snow") || strings.Contains(lower, "flurr") ||
		strings.Contains(lower, "sleet") || strings.Contains(lower, "ice pellet") ||
		strings.Contains(lower, "freezing") || strings.Contains(lower, "wintry")
	hasRain := strings.Contains(lower, "rain") || strings.Contains(lower, "drizzle") || strings.Contains(lower, "shower")
	hasFog := strings.Contains(lower, "fog") || strings.Contains(lower, "mist") ||
		strings.Contains(lower, "haze") || strings.Contains(lower, "smoke")

	for _, pw := range present {
		w := strings.ToLower(pw.Weather)
		inten := strings.ToLower(pw.Intensity)
		if strings.Contains(w, "thunder") || strings.Contains(pw.Modifier, "thunder") {
			hasThunder = true
		}
		if inten == "heavy" || strings.Contains(w, "hail") || strings.Contains(w, "squall") {
			hasHeavy = true
		}
		if strings.Contains(w, "snow") || strings.Contains(w, "ice") || strings.Contains(w, "sleet") || strings.Contains(w, "freezing") {
			hasSnow = true
		}
		if strings.Contains(w, "rain") || strings.Contains(w, "drizzle") || strings.Contains(w, "shower") {
			hasRain = true
		}
		if strings.Contains(w, "fog") || strings.Contains(w, "mist") || strings.Contains(w, "haze") || strings.Contains(w, "smoke") {
			hasFog = true
		}
	}

	lowVis := visibilityM != nil && *visibilityM > 0 && *visibilityM <= 2400

	switch {
	case hasThunder || (hasHeavy && (hasRain || hasSnow)):
		category = "storm"
		if hasSnow && !hasThunder {
			icon = "❄️"
		} else {
			icon = "⛈️"
		}
	case hasSnow:
		// Maps snow/flurries to ATS precipitation (triggers snow with Frosty Winter, or precip in vanilla)
		category = "rain"
		icon = "🌨️"
	case hasRain:
		category = "rain"
		icon = "🌧️"
	case hasFog || lowVis:
		category = "fog"
		icon = "🌫️"
	default:
		clouds := cloudCoverFromNWSLayers(cloudLayers, textDesc)
		switch {
		case strings.Contains(lower, "overcast") || strings.Contains(lower, "mostly cloudy") || clouds >= 80:
			category = "overcast"
			icon = "☁️"
		case strings.Contains(lower, "partly") || strings.Contains(lower, "few") || clouds >= 35:
			category = "cloudy"
			icon = "⛅"
		default:
			category = "clear"
			if isDay {
				icon = "☀️"
			} else {
				icon = "🌙"
			}
		}
	}

	desc = strings.TrimSpace(textDesc)
	if desc == "" {
		if hasSnow {
			desc = "Light Snow"
		} else if hasRain {
			desc = "Rain"
		} else if hasFog {
			desc = "Fog"
		} else {
			desc = ProfileDisplayName(category)
		}
	}

	rule, exists := profiles[category]
	if !exists {
		rule = DefaultWeatherProfiles()[category]
	}
	return desc, category, icon, rule.WeatherIndex, rule.SkyboxIndex
}

// FetchNWSWeather pulls real-time observed US airport (METAR/ASOS) weather from NOAA api.weather.gov.
func FetchNWSWeather(lat, lon float64, profiles map[string]WeatherProfileRule) (*WeatherReport, error) {
	var pts nwsPointsResp
	if err := nwsGetJSON(fmt.Sprintf(nwsPointsURL, lat, lon), &pts); err != nil {
		return nil, err
	}
	if pts.Properties.ObservationStations == "" {
		return nil, fmt.Errorf("no NWS observation stations for (%.3f, %.3f)", lat, lon)
	}

	var stations nwsStationsResp
	if err := nwsGetJSON(pts.Properties.ObservationStations+"?limit=4", &stations); err != nil {
		return nil, err
	}
	if len(stations.Features) == 0 {
		return nil, fmt.Errorf("empty NWS station list")
	}

	// Try the top 3 nearest airport stations until we get a valid live temperature reading.
	var obs nwsObservationResp
	var chosenID string
	var chosenTempC float64
	gotObs := false

	maxTry := len(stations.Features)
	if maxTry > 3 {
		maxTry = 3
	}
	for i := 0; i < maxTry; i++ {
		id := stations.Features[i].Properties.StationIdentifier
		if id == "" {
			continue
		}
		var candidate nwsObservationResp
		obsURL := fmt.Sprintf("https://api.weather.gov/stations/%s/observations/latest", id)
		if err := nwsGetJSON(obsURL, &candidate); err != nil {
			continue
		}
		if candidate.Properties.Temperature.Value == nil {
			continue
		}
		obs = candidate
		chosenID = id
		chosenTempC = *candidate.Properties.Temperature.Value
		gotObs = true
		break
	}
	if !gotObs {
		return nil, fmt.Errorf("nearby NWS stations had no current temperature reading")
	}

	// Resolve exact real-world local timezone & DST using embedded IANA tzdata.
	tzName := pts.Properties.TimeZone
	if tzName == "" {
		tzName = "UTC"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.UTC
	}
	nowLocal := time.Now().UTC().In(loc)
	_, utcOffset := nowLocal.Zone()
	isDay := nowLocal.Hour() >= 6 && nowLocal.Hour() < 19

	desc, cat, icon, atsWeather, atsSkybox := ClassifyNWSCondition(
		obs.Properties.TextDescription,
		obs.Properties.PresentWeather,
		obs.Properties.CloudLayers,
		obs.Properties.Visibility.Value,
		isDay,
		profiles,
	)

	// Convert wind speed properly regardless of whether NWS returns km/h or m/s.
	windKmh := 0.0
	if obs.Properties.WindSpeed.Value != nil {
		v := *obs.Properties.WindSpeed.Value
		if strings.Contains(obs.Properties.WindSpeed.UnitCode, "m_s") {
			windKmh = v * 3.6
		} else {
			windKmh = v
		}
	}

	precipMm := 0.0
	if obs.Properties.PrecipLastHour.Value != nil {
		v := *obs.Properties.PrecipLastHour.Value
		if strings.Contains(obs.Properties.PrecipLastHour.UnitCode, ":m") &&
			!strings.Contains(obs.Properties.PrecipLastHour.UnitCode, ":mm") {
			precipMm = v * 1000.0
		} else {
			precipMm = v
		}
	}

	city := strings.TrimSpace(pts.Properties.RelativeLocation.Properties.City)
	state := strings.TrimSpace(pts.Properties.RelativeLocation.Properties.State)
	locName := chosenID
	if city != "" && state != "" {
		locName = fmt.Sprintf("%s, %s (%s)", city, state, chosenID)
	} else if city != "" {
		locName = fmt.Sprintf("%s (%s)", city, chosenID)
	}

	clouds := cloudCoverFromNWSLayers(obs.Properties.CloudLayers, desc)

	return &WeatherReport{
		Latitude:         lat,
		Longitude:        lon,
		LocationName:     locName,
		StationID:        chosenID,
		Source:           "NOAA NWS",
		Description:      desc,
		Category:         cat,
		ProfileLabel:     ProfileDisplayName(cat),
		Icon:             icon,
		ATSWeatherIndex:  atsWeather,
		ATSSkyboxIndex:   atsSkybox,
		TemperatureC:     chosenTempC,
		TemperatureF:     chosenTempC*9.0/5.0 + 32.0,
		WindSpeedKmh:     windKmh,
		WindSpeedMph:     windKmh * 0.621371,
		CloudCoverPct:    clouds,
		PrecipitationMm:  precipMm,
		IsDay:            isDay,
		TimezoneName:     tzName,
		UTCOffsetSeconds: utcOffset,
		LocalTimeStr:     nowLocal.Format("3:04 PM (15:04)"),
		LocalTime:        nowLocal,
		FetchedAt:        time.Now().Format("15:04:05"),
	}, nil
}

// FetchLiveWeather uses official US NOAA/NWS airport observations first,
// automatically falling back to Open-Meteo for non-US regions (e.g. Canada/Mexico) or outages.
func FetchLiveWeather(lat, lon float64, profiles map[string]WeatherProfileRule) (*WeatherReport, error) {
	if rep, err := FetchNWSWeather(lat, lon, profiles); err == nil {
		return rep, nil
	}
	return FetchOpenMeteo(lat, lon, profiles)
}
