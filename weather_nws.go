package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata" // Embed IANA timezones so Windows resolves America/* DST natively
)

var errNWSOutsideUS = errors.New("outside NOAA NWS US coverage")

const (
	nwsPointsURL      = "https://api.weather.gov/points/%.4f,%.4f"
	nwsActiveAlertURL = "https://api.weather.gov/alerts/active?point=%.4f,%.4f"
	nwsUserAgent      = "ATS-Live-Weather/" + AppVersion + " (https://github.com/n3rdyj/ats-live-weather)"
)

type nwsAlertsResp struct {
	Features []struct {
		Properties struct {
			Event    string `json:"event"`
			Severity string `json:"severity"`
			Headline string `json:"headline"`
		} `json:"properties"`
	} `json:"features"`
}

// FetchNWSActiveAlerts fetches official NOAA/NWS warnings & advisories for the truck's GPS point.
// Best-effort (4s timeout, never blocks weather sync if NWS alerts endpoint is slow).
func FetchNWSActiveAlerts(lat, lon float64) []WeatherAlert {
	alertClient := &http.Client{Timeout: 4 * time.Second}
	req, err := http.NewRequest("GET", fmt.Sprintf(nwsActiveAlertURL, lat, lon), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", nwsUserAgent)
	req.Header.Set("Accept", "application/geo+json")
	resp, err := alertClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var parsed nwsAlertsResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&parsed); err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []WeatherAlert
	for _, f := range parsed.Features {
		ev := strings.TrimSpace(f.Properties.Event)
		if ev == "" || seen[ev] {
			continue
		}
		seen[ev] = true
		out = append(out, WeatherAlert{
			Event:    ev,
			Severity: strings.TrimSpace(f.Properties.Severity),
			Headline: strings.TrimSpace(f.Properties.Headline),
		})
		if len(out) >= 3 {
			break
		}
	}
	return out
}

var usStateNames = map[string]string{
	"AL": "Alabama", "AK": "Alaska", "AZ": "Arizona", "AR": "Arkansas", "CA": "California",
	"CO": "Colorado", "CT": "Connecticut", "DE": "Delaware", "FL": "Florida", "GA": "Georgia",
	"HI": "Hawaii", "ID": "Idaho", "IL": "Illinois", "IN": "Indiana", "IA": "Iowa",
	"KS": "Kansas", "KY": "Kentucky", "LA": "Louisiana", "ME": "Maine", "MD": "Maryland",
	"MA": "Massachusetts", "MI": "Michigan", "MN": "Minnesota", "MS": "Mississippi", "MO": "Missouri",
	"MT": "Montana", "NE": "Nebraska", "NV": "Nevada", "NH": "New Hampshire", "NJ": "New Jersey",
	"NM": "New Mexico", "NY": "New York", "NC": "North Carolina", "ND": "North Dakota", "OH": "Ohio",
	"OK": "Oklahoma", "OR": "Oregon", "PA": "Pennsylvania", "RI": "Rhode Island", "SC": "South Carolina",
	"SD": "South Dakota", "TN": "Tennessee", "TX": "Texas", "UT": "Utah", "VT": "Vermont",
	"VA": "Virginia", "WA": "Washington", "WV": "West Virginia", "WI": "Wisconsin", "WY": "Wyoming",
	"DC": "Washington D C",
}

// USStateFullName expands a 2-letter US state abbreviation for natural CB radio state-line callouts.
func USStateFullName(abbr string) string {
	if full, ok := usStateNames[strings.ToUpper(strings.TrimSpace(abbr))]; ok {
		return full
	}
	return strings.TrimSpace(abbr)
}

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

type nwsStationFeature struct {
	Properties struct {
		StationIdentifier string `json:"stationIdentifier"`
		Name              string `json:"name"`
	} `json:"properties"`
}

type nwsStationsResp struct {
	Features []nwsStationFeature `json:"features"`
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
		Timestamp       string              `json:"timestamp"`
		RawMessage      string              `json:"rawMessage"`
		TextDescription string              `json:"textDescription"`
		PresentWeather  []nwsPresentWeather `json:"presentWeather"`
		Temperature     nwsQuantity         `json:"temperature"`
		WindSpeed       nwsQuantity         `json:"windSpeed"`
		Visibility      nwsQuantity         `json:"visibility"`
		PrecipLastHour  nwsQuantity         `json:"precipitationLastHour"`
		CloudLayers     []nwsCloudLayer     `json:"cloudLayers"`
	} `json:"properties"`
}

type metarSignals struct {
	HasSkyOrWeather bool
	HasThunder      bool
	HasHeavy        bool
	HasSnow         bool
	HasRain         bool
	HasFog          bool
	CloudCoverPct   float64
	HasCloudReport  bool
	FallbackDesc    string
}

func nwsGetJSON(url string, dst any) error {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(450 * time.Millisecond)
		}
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", nwsUserAgent)
		req.Header.Set("Accept", "application/geo+json")

		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		status := resp.StatusCode
		if status == http.StatusNotFound {
			resp.Body.Close()
			return errNWSOutsideUS
		}
		if status == http.StatusOK {
			decErr := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(dst)
			resp.Body.Close()
			return decErr
		}
		resp.Body.Close()
		lastErr = fmt.Errorf("NWS HTTP %d", status)
		// Only retry transient 5xx / 429 rate-limit blips
		if status < 500 && status != http.StatusTooManyRequests {
			return lastErr
		}
	}
	return lastErr
}

// isUSICAOAirport returns true for standard 4-character US FAA/NWS ICAO airport METAR stations
// (Kxxx continental US, PAxx Alaska, PHxx Hawaii), filtering out 5-character mountaintop RAWS,
// SNOTEL, hydro gauges, and CWOP backyard sensors that lack sky/precipitation instruments.
func isUSICAOAirport(id string) bool {
	id = strings.ToUpper(strings.TrimSpace(id))
	if len(id) != 4 {
		return false
	}
	if id[0] != 'K' && !strings.HasPrefix(id, "PA") && !strings.HasPrefix(id, "PH") {
		return false
	}
	letters := 0
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'A' && c <= 'Z' {
			letters++
		} else if c < '0' || c > '9' {
			return false
		}
	}
	return letters >= 2
}

// parseMETARSignals extracts live precipitation, fog, and sky-cover tokens from a raw METAR
// string (ignoring remarks after "RMK" so historical/sensor flags never cause false positives).
func parseMETARSignals(raw string) metarSignals {
	var sig metarSignals
	raw = strings.ToUpper(strings.TrimSpace(raw))
	if raw == "" {
		return sig
	}
	if idx := strings.Index(raw, " RMK"); idx >= 0 {
		raw = raw[:idx]
	}

	fields := strings.Fields(raw)
	for i, tok := range fields {
		// Skip header tokens: METAR/SPECI, station ID, timestamp (DDHHMMZ), AUTO/COR, wind (KT/MPS), visibility (SM), temp/dew, altimeter
		if i == 0 && (tok == "METAR" || tok == "SPECI") {
			continue
		}
		if strings.HasSuffix(tok, "Z") || strings.HasSuffix(tok, "KT") || strings.HasSuffix(tok, "MPS") ||
			strings.HasSuffix(tok, "SM") || strings.HasPrefix(tok, "A2") || strings.HasPrefix(tok, "A3") ||
			strings.HasPrefix(tok, "Q") || strings.Contains(tok, "/") || tok == "AUTO" || tok == "COR" {
			continue
		}
		// Skip the 4-char station identifier at start of METAR
		if i <= 1 && len(tok) == 4 && isUSICAOAirport(tok) {
			continue
		}

		// Sky cover tokens
		switch {
		case strings.HasPrefix(tok, "OVC") || strings.HasPrefix(tok, "VV"):
			sig.HasSkyOrWeather = true
			sig.HasCloudReport = true
			if 100 > sig.CloudCoverPct {
				sig.CloudCoverPct = 100
			}
			continue
		case strings.HasPrefix(tok, "BKN"):
			sig.HasSkyOrWeather = true
			sig.HasCloudReport = true
			if 80 > sig.CloudCoverPct {
				sig.CloudCoverPct = 80
			}
			continue
		case strings.HasPrefix(tok, "SCT"):
			sig.HasSkyOrWeather = true
			sig.HasCloudReport = true
			if 50 > sig.CloudCoverPct {
				sig.CloudCoverPct = 50
			}
			continue
		case strings.HasPrefix(tok, "FEW"):
			sig.HasSkyOrWeather = true
			sig.HasCloudReport = true
			if 20 > sig.CloudCoverPct {
				sig.CloudCoverPct = 20
			}
			continue
		case tok == "CLR" || tok == "SKC" || tok == "NCD" || tok == "CAVOK":
			sig.HasSkyOrWeather = true
			sig.HasCloudReport = true
			if 5 > sig.CloudCoverPct {
				sig.CloudCoverPct = 5
			}
			continue
		}

		// Present weather tokens (e.g. -SN, +RA, TSRA, VCTS, FZRA, BR, FG, HZ, SHSN)
		w := tok
		isHeavy := false
		isLight := false
		if strings.HasPrefix(w, "+") {
			isHeavy = true
			w = w[1:]
		} else if strings.HasPrefix(w, "-") {
			isLight = true
			w = w[1:]
		} else if strings.HasPrefix(w, "VC") {
			w = w[2:]
		}

		if w == "" || len(w) > 8 {
			continue
		}
		// Strip valid METAR descriptors
		hasTS := false
		hasFZ := false
		for len(w) >= 2 {
			prefix := w[:2]
			switch prefix {
			case "TS":
				hasTS = true
				w = w[2:]
			case "FZ":
				hasFZ = true
				w = w[2:]
			case "MI", "PR", "BC", "DR", "BL", "SH":
				w = w[2:]
			default:
				goto checkPhenomena
			}
		}

	checkPhenomena:
		if hasTS {
			sig.HasThunder = true
			sig.HasSkyOrWeather = true
			if sig.FallbackDesc == "" {
				sig.FallbackDesc = "Thunderstorm"
			}
		}
		// Remaining weather phenomena are 2-letter METAR codes concatenated (e.g. SN, RA, RASN, BR, FG)
		if len(w) == 0 || len(w)%2 != 0 {
			continue
		}
		matched := false
		for j := 0; j < len(w); j += 2 {
			code := w[j : j+2]
			switch code {
			case "SN", "SG", "PL", "IC":
				sig.HasSnow = true
				matched = true
				if isHeavy {
					sig.HasHeavy = true
					sig.FallbackDesc = "Heavy Snow"
				} else if isLight && sig.FallbackDesc == "" {
					sig.FallbackDesc = "Light Snow"
				} else if sig.FallbackDesc == "" {
					sig.FallbackDesc = "Snow"
				}
			case "GR", "GS":
				sig.HasHeavy = true
				sig.HasRain = true
				matched = true
				sig.FallbackDesc = "Hail"
			case "RA", "DZ":
				if hasFZ {
					sig.HasSnow = true
					sig.FallbackDesc = "Freezing Rain"
				} else {
					sig.HasRain = true
					if isHeavy {
						sig.HasHeavy = true
						sig.FallbackDesc = "Heavy Rain"
					} else if isLight && sig.FallbackDesc == "" {
						sig.FallbackDesc = "Light Rain"
					} else if sig.FallbackDesc == "" {
						sig.FallbackDesc = "Rain"
					}
				}
				matched = true
			case "SQ":
				sig.HasHeavy = true
				matched = true
			case "FG", "BR", "HZ", "FU", "DU", "SA":
				sig.HasFog = true
				matched = true
				if sig.FallbackDesc == "" {
					if code == "FG" {
						sig.FallbackDesc = "Fog"
					} else if code == "BR" {
						sig.FallbackDesc = "Mist"
					} else {
						sig.FallbackDesc = "Haze"
					}
				}
			case "UP":
				// Automated station detected unknown precipitation
				sig.HasRain = true
				matched = true
				if sig.FallbackDesc == "" {
					sig.FallbackDesc = "Precipitation"
				}
			}
		}
		if matched {
			sig.HasSkyOrWeather = true
		}
	}

	return sig
}

func hasSkyOrWeatherData(obs *nwsObservationResp) bool {
	if strings.TrimSpace(obs.Properties.TextDescription) != "" {
		return true
	}
	if len(obs.Properties.CloudLayers) > 0 || len(obs.Properties.PresentWeather) > 0 {
		return true
	}
	return parseMETARSignals(obs.Properties.RawMessage).HasSkyOrWeather
}

func isFreshObservation(ts string, now time.Time, maxAge time.Duration) bool {
	ts = strings.TrimSpace(ts)
	if ts == "" {
		return true
	}
	parsed, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			return true
		}
	}
	age := now.Sub(parsed)
	return age <= maxAge && age >= -30*time.Minute
}

func tempToCelsius(q nwsQuantity) (float64, bool) {
	if q.Value == nil {
		return 0, false
	}
	v := *q.Value
	u := strings.ToLower(q.UnitCode)
	switch {
	case strings.Contains(u, "degf"):
		return (v - 32.0) * 5.0 / 9.0, true
	case strings.HasSuffix(u, ":k") || strings.Contains(u, "kelvin"):
		return v - 273.15, true
	default:
		return v, true
	}
}

func cloudCoverFromNWSLayers(layers []nwsCloudLayer, textDesc string, rawMETAR string) float64 {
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
	sig := parseMETARSignals(rawMETAR)
	if sig.HasCloudReport {
		return sig.CloudCoverPct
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
// raw METAR fallback, visibility, and cloud layers into one of our 6 ATS weather profiles.
func ClassifyNWSCondition(
	textDesc string,
	present []nwsPresentWeather,
	cloudLayers []nwsCloudLayer,
	visibilityM *float64,
	rawMETAR string,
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
		if strings.Contains(w, "thunder") || strings.Contains(strings.ToLower(pw.Modifier), "thunder") {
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

	// Also merge raw METAR signals so MADIS JSON lag never hides real snow/rain/overcast.
	metar := parseMETARSignals(rawMETAR)
	if metar.HasThunder {
		hasThunder = true
	}
	if metar.HasHeavy {
		hasHeavy = true
	}
	if metar.HasSnow {
		hasSnow = true
	}
	if metar.HasRain {
		hasRain = true
	}
	if metar.HasFog {
		hasFog = true
	}

	lowVis := visibilityM != nil && *visibilityM > 0 && *visibilityM <= 2400

	switch {
	case hasThunder || (hasHeavy && hasRain && !hasSnow):
		category = "storm"
		icon = "⛈️"
	case hasSnow:
		// Dedicated Snow profile (triggers ATS precipitation weather 1 -> native snow with SCS Snow Add-On or Frosty Winter)
		category = "snow"
		if hasHeavy {
			icon = "❄️"
		} else {
			icon = "🌨️"
		}
	case hasRain:
		category = "rain"
		icon = "🌧️"
	case hasFog || lowVis:
		category = "fog"
		icon = "🌫️"
	default:
		clouds := cloudCoverFromNWSLayers(cloudLayers, textDesc, rawMETAR)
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
		if metar.FallbackDesc != "" {
			desc = metar.FallbackDesc
		} else if hasSnow {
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

func formatNWSLocationName(relCity, relState, stationID, stationName string) string {
	relCity = strings.TrimSpace(relCity)
	relState = strings.TrimSpace(relState)
	stationID = strings.TrimSpace(stationID)
	stationName = strings.TrimSpace(stationName)

	// Prefer the reporting FAA airport's city name (e.g. "Sandpoint, Sandpoint Airport" -> "Sandpoint (KSZT)")
	// so ATS's 1:20 map shift never displays an unrelated tiny town while pulling from the real city airport.
	if idx := strings.Index(stationName, ","); idx > 0 {
		airportCity := strings.TrimSpace(stationName[:idx])
		if airportCity != "" && len(airportCity) <= 28 {
			if strings.EqualFold(airportCity, relCity) && relState != "" {
				return fmt.Sprintf("%s, %s (%s)", airportCity, relState, stationID)
			}
			return fmt.Sprintf("%s (%s)", airportCity, stationID)
		}
	}
	if relCity != "" && relState != "" {
		return fmt.Sprintf("%s, %s (%s)", relCity, relState, stationID)
	}
	if relCity != "" {
		return fmt.Sprintf("%s (%s)", relCity, stationID)
	}
	return stationID
}

// UpgradeFreezingPrecip promotes rain / unknown automated precipitation ("UP") at or below 32°F
// to the dedicated Snow profile so freezing stations (e.g. 18°F UP in Iowa) classify as [Snow • ICY].
func UpgradeFreezingPrecip(
	cat, icon string,
	atsWeather, atsSkybox int,
	tempF float64,
	profiles map[string]WeatherProfileRule,
) (string, string, int, int) {
	if cat == "rain" && tempF <= 32.0 {
		if len(profiles) == 0 {
			profiles = DefaultWeatherProfiles()
		}
		rule, ok := profiles["snow"]
		if !ok {
			rule = DefaultWeatherProfiles()["snow"]
		}
		return "snow", "🌨️", rule.WeatherIndex, rule.SkyboxIndex
	}
	return cat, icon, atsWeather, atsSkybox
}

// FetchNWSWeather pulls real-time observed US FAA/NWS airport (METAR/ASOS) weather from api.weather.gov.
// It prioritizes real 4-letter US ICAO airport stations with fresh timestamps and complete sky/weather
// instrumentation, skipping high-elevation RAWS/backcountry thermometers that lack sky sensors.
func FetchNWSWeather(lat, lon float64, profiles map[string]WeatherProfileRule) (*WeatherReport, error) {
	var pts nwsPointsResp
	if err := nwsGetJSON(fmt.Sprintf(nwsPointsURL, lat, lon), &pts); err != nil {
		return nil, err
	}
	if pts.Properties.ObservationStations == "" {
		return nil, fmt.Errorf("no NWS observation stations for (%.3f, %.3f)", lat, lon)
	}

	if !strings.HasPrefix(pts.Properties.ObservationStations, "https://api.weather.gov/") {
		return nil, fmt.Errorf("unexpected NWS stations URL host")
	}

	var stations nwsStationsResp
	if err := nwsGetJSON(pts.Properties.ObservationStations+"?limit=25", &stations); err != nil {
		return nil, err
	}
	if len(stations.Features) == 0 {
		return nil, fmt.Errorf("empty NWS station list")
	}

	// Split candidates into Tier 1 (real 4-letter US ICAO FAA airports like KSZT, KCOE, KGEG)
	// and Tier 2 (other NWS stations), preserving nearest-first distance order in each tier.
	var tier1, tier2 []nwsStationFeature
	for _, feat := range stations.Features {
		id := strings.TrimSpace(feat.Properties.StationIdentifier)
		if id == "" {
			continue
		}
		if isUSICAOAirport(id) {
			if len(tier1) < 6 {
				tier1 = append(tier1, feat)
			}
		} else {
			if len(tier2) < 3 {
				tier2 = append(tier2, feat)
			}
		}
	}

	nowUTC := time.Now().UTC()
	var obs nwsObservationResp
	var chosenID string
	var chosenName string
	var chosenTempC float64
	gotObs := false

	tryList := func(list []nwsStationFeature, maxAge time.Duration) bool {
		for _, feat := range list {
			id := strings.TrimSpace(feat.Properties.StationIdentifier)
			var candidate nwsObservationResp
			obsURL := fmt.Sprintf("https://api.weather.gov/stations/%s/observations/latest", url.PathEscape(id))
			if err := nwsGetJSON(obsURL, &candidate); err != nil {
				continue
			}
			tempC, hasTemp := tempToCelsius(candidate.Properties.Temperature)
			if !hasTemp {
				continue
			}
			if !isFreshObservation(candidate.Properties.Timestamp, nowUTC, maxAge) {
				continue
			}
			if !hasSkyOrWeatherData(&candidate) {
				// Reject temperature-only mountaintop RAWS/CWOP sensors that have no sky/rain sensor!
				continue
			}
			obs = candidate
			chosenID = id
			chosenName = strings.TrimSpace(feat.Properties.Name)
			chosenTempC = tempC
			return true
		}
		return false
	}

	if tryList(tier1, 3*time.Hour) {
		gotObs = true
	} else if tryList(tier2, 4*time.Hour) {
		gotObs = true
	}

	if !gotObs {
		return nil, fmt.Errorf("no fresh NWS airport station with live sky/weather data nearby")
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
		obs.Properties.RawMessage,
		isDay,
		profiles,
	)

	tempF := chosenTempC*9.0/5.0 + 32.0
	cat, icon, atsWeather, atsSkybox = UpgradeFreezingPrecip(cat, icon, atsWeather, atsSkybox, tempF, profiles)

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

	locName := formatNWSLocationName(
		pts.Properties.RelativeLocation.Properties.City,
		pts.Properties.RelativeLocation.Properties.State,
		chosenID,
		chosenName,
	)

	clouds := cloudCoverFromNWSLayers(obs.Properties.CloudLayers, desc, obs.Properties.RawMessage)
	windMph := windKmh * 0.621371
	stateCode := strings.ToUpper(strings.TrimSpace(pts.Properties.RelativeLocation.Properties.State))

	alerts := FetchNWSActiveAlerts(lat, lon)
	highWind := windMph >= 30.0
	if highWind {
		hasWindAlert := false
		for _, a := range alerts {
			if strings.Contains(strings.ToLower(a.Event), "wind") {
				hasWindAlert = true
				break
			}
		}
		if !hasWindAlert {
			alerts = append(alerts, WeatherAlert{
				Event:    fmt.Sprintf("High-Profile Crosswind Advisory (%.0f mph)", windMph),
				Severity: "Moderate",
				Headline: fmt.Sprintf("Strong %.0f mph winds — high-profile trailer caution!", windMph),
			})
		}
	}

	return &WeatherReport{
		Latitude:         lat,
		Longitude:        lon,
		LocationName:     locName,
		StateCode:        stateCode,
		StationID:        chosenID,
		StationName:      chosenName,
		Source:           "NOAA NWS",
		Description:      desc,
		Category:         cat,
		ProfileLabel:     ProfileDisplayName(cat),
		Icon:             icon,
		ATSWeatherIndex:  atsWeather,
		ATSSkyboxIndex:   atsSkybox,
		TemperatureC:     chosenTempC,
		TemperatureF:     tempF,
		WindSpeedKmh:     windKmh,
		WindSpeedMph:     windMph,
		CloudCoverPct:    clouds,
		PrecipitationMm:  precipMm,
		IsDay:            isDay,
		TimezoneName:     tzName,
		UTCOffsetSeconds: utcOffset,
		LocalTimeStr:     nowLocal.Format("3:04 PM (15:04)"),
		LocalTime:        nowLocal,
		FetchedAt:        time.Now().Format("15:04:05"),
		Alerts:           alerts,
		HighWindCaution:  highWind,
	}, nil
}

// FetchLiveWeather uses official US NOAA/NWS airport observations first.
// It falls back immediately to Open-Meteo outside US coverage (Canada/Mexico HTTP 404),
// while preserving valid nearby NOAA airport readings across brief 5xx NOAA blips instead
// of snapping to raw-coordinate Open-Meteo forecasts mid-drive.
func FetchLiveWeather(lat, lon float64, profiles map[string]WeatherProfileRule, prev *WeatherReport) (*WeatherReport, error) {
	rep, err := FetchNWSWeather(lat, lon, profiles)
	if err == nil {
		return rep, nil
	}
	if errors.Is(err, errNWSOutsideUS) {
		return FetchOpenMeteo(lat, lon, profiles)
	}
	// Transient NOAA blip inside the US: keep existing nearby NOAA airport weather instead of
	// overwriting the city/snow state with a raw-coordinate Open-Meteo fallback!
	if prev != nil && prev.Source == "NOAA NWS" && HaversineKm(prev.Latitude, prev.Longitude, lat, lon) < 120.0 {
		return nil, fmt.Errorf("temporary NOAA NWS blip (%w) — keeping %s", err, prev.LocationName)
	}
	return FetchOpenMeteo(lat, lon, profiles)
}
