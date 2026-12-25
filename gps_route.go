package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GPSRouteInfo holds the live delivery destination, cargo details, and highway route polyline
// displayed on the Phone / Tablet GPS + Radar map.
type GPSRouteInfo struct {
	Active       bool         `json:"active"`
	DestCity     string       `json:"destCity,omitempty"`
	DestState    string       `json:"destState,omitempty"`
	DestCompany  string       `json:"destCompany,omitempty"`
	SourceCity   string       `json:"sourceCity,omitempty"`
	CargoName    string       `json:"cargoName,omitempty"`
	CargoLbs     int          `json:"cargoLbs"`
	RouteMiles   float64      `json:"routeMiles"`
	RouteSec     float64      `json:"routeSec"`
	DestLat      float64      `json:"destLat"`
	DestLon      float64      `json:"destLon"`
	DestTempF    float64      `json:"destTempF"`
	DestIcon     string       `json:"destIcon,omitempty"`
	DestDesc     string       `json:"destDesc,omitempty"`
	HasDestWx    bool         `json:"hasDestWx"`
	IsHighway    bool         `json:"isHighway"`
	Points       [][2]float64 `json:"points,omitempty"`
}

type geoCandidate struct {
	Lat        float64
	Lon        float64
	StateCode  string
	Importance float64
}

type nominatimPlace struct {
	Lat        string  `json:"lat"`
	Lon        string  `json:"lon"`
	Importance float64 `json:"importance"`
	Address    struct {
		State   string `json:"state"`
		ISO3166 string `json:"ISO3166-2-lvl4"`
	} `json:"address"`
}

// SelectBestDestinationCandidate disambiguates multi-state US city names (e.g. Springfield, MO vs OR vs IL)
// by matching each candidate's straight-line distance from the truck against ATS's live route distance.
func SelectBestDestinationCandidate(candidates []geoCandidate, truckLat, truckLon, routeDistKm float64) (geoCandidate, bool) {
	if len(candidates) == 0 {
		return geoCandidate{}, false
	}
	best := candidates[0]
	bestScore := math.MaxFloat64

	// US interstate driving distance is typically ~1.18x straight-line Haversine distance.
	expectedAirKm := routeDistKm / 1.18
	for _, c := range candidates {
		airKm := HaversineKm(truckLat, truckLon, c.Lat, c.Lon)
		var score float64
		if expectedAirKm > 5.0 {
			diff := math.Abs(airKm - expectedAirKm)
			// Penalize candidates impossibly further straight-line than the total road route itself.
			if airKm > routeDistKm*1.15 {
				diff += (airKm - routeDistKm) * 2.5
			}
			score = diff
		} else {
			score = airKm
		}
		if score < bestScore {
			bestScore = score
			best = c
		}
	}
	return best, true
}

// DownsampleRoutePoints keeps start/end exact and caps polyline length for crisp, lightweight mobile transfer.
func DownsampleRoutePoints(pts [][2]float64, maxPts int) [][2]float64 {
	if len(pts) <= maxPts || maxPts < 2 {
		return pts
	}
	out := make([][2]float64, 0, maxPts)
	step := float64(len(pts)-1) / float64(maxPts-1)
	for i := 0; i < maxPts-1; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(pts) {
			idx = len(pts) - 1
		}
		out = append(out, pts[idx])
	}
	out = append(out, pts[len(pts)-1])
	return out
}

func extractStateAbbr(iso, stateName string) string {
	// Nominatim ISO3166-2-lvl4 looks like "US-CO", "CA-BC", "MX-SON"
	if parts := strings.Split(strings.TrimSpace(iso), "-"); len(parts) == 2 && len(parts[1]) == 2 {
		return strings.ToUpper(parts[1])
	}
	return strings.TrimSpace(stateName)
}

// RouteManager asynchronously resolves ATS destination cities to real GPS coordinates
// and fetches free OSRM highway polylines so the phone/tablet displays a live GPS route.
type RouteManager struct {
	mu           sync.Mutex
	client       *http.Client
	route        GPSRouteInfo
	destKey      string
	destLat      float64
	destLon      float64
	destState    string
	hasDestCoord bool
	lastRouteLat float64
	lastRouteLon float64
	lastFetchAt  time.Time
	lastDestWxAt time.Time
	fetching     bool
}

func NewRouteManager() *RouteManager {
	return &RouteManager{
		client: &http.Client{Timeout: 8 * time.Second},
	}
}

func (rm *RouteManager) Snapshot() GPSRouteInfo {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	cp := rm.route
	if len(rm.route.Points) > 0 {
		cp.Points = append([][2]float64(nil), rm.route.Points...)
	}
	return cp
}

// Update refreshes live cargo/distance fields immediately and triggers background GPS route solving
// whenever a new delivery starts or the truck progresses >= 25 km along the route.
func (rm *RouteManager) Update(frame TelemetryFrame, truckLat, truckLon float64, offline bool) {
	rm.mu.Lock()
	if !frame.Connected || !frame.OnJob || strings.TrimSpace(frame.CityDst) == "" {
		rm.route = GPSRouteInfo{}
		rm.destKey = ""
		rm.hasDestCoord = false
		rm.mu.Unlock()
		return
	}

	destCity := strings.TrimSpace(frame.CityDst)
	key := strings.ToLower(destCity) + "|" + strings.ToLower(strings.TrimSpace(frame.CompDst))
	jobChanged := key != rm.destKey

	if jobChanged {
		rm.destKey = key
		rm.hasDestCoord = false
		rm.destLat = 0
		rm.destLon = 0
		rm.destState = ""
		rm.lastFetchAt = time.Time{}
		rm.lastDestWxAt = time.Time{}
		rm.route = GPSRouteInfo{
			Active:      true,
			DestCity:    destCity,
			DestCompany: frame.CompDst,
			SourceCity:  frame.CitySrc,
			CargoName:   frame.CargoName,
			CargoLbs:    frame.CargoWeightLbs,
			RouteMiles:  frame.RouteDistMiles,
			RouteSec:    frame.RouteTimeSec,
		}
	} else {
		rm.route.Active = true
		rm.route.DestCity = destCity
		rm.route.DestCompany = frame.CompDst
		rm.route.SourceCity = frame.CitySrc
		rm.route.CargoName = frame.CargoName
		rm.route.CargoLbs = frame.CargoWeightLbs
		rm.route.RouteMiles = frame.RouteDistMiles
		rm.route.RouteSec = frame.RouteTimeSec
	}

	if offline || (truckLat == 0 && truckLon == 0) {
		rm.mu.Unlock()
		return
	}

	now := time.Now()
	needGeocode := !rm.hasDestCoord && (rm.lastFetchAt.IsZero() || now.Sub(rm.lastFetchAt) >= 45*time.Second)
	movedEnough := rm.hasDestCoord && HaversineKm(rm.lastRouteLat, rm.lastRouteLon, truckLat, truckLon) >= 25.0 && now.Sub(rm.lastFetchAt) >= 45*time.Second
	expired := rm.hasDestCoord && (len(rm.route.Points) == 0 || now.Sub(rm.lastFetchAt) >= 4*time.Minute)

	if rm.fetching || (!needGeocode && !movedEnough && !expired) {
		rm.mu.Unlock()
		return
	}

	rm.fetching = true
	routeDistKm := frame.RouteDistM / 1000.0
	haveCoord := rm.hasDestCoord
	cachedLat, cachedLon, cachedState := rm.destLat, rm.destLon, rm.destState
	needDestWx := rm.lastDestWxAt.IsZero() || now.Sub(rm.lastDestWxAt) >= 12*time.Minute
	rm.mu.Unlock()

	go func() {
		dLat, dLon, dState := cachedLat, cachedLon, cachedState
		if !haveCoord {
			if c, ok := rm.geocodeCity(destCity, truckLat, truckLon, routeDistKm); ok {
				dLat, dLon, dState = c.Lat, c.Lon, c.StateCode
				haveCoord = true
			}
		}

		var pts [][2]float64
		isHighway := false
		var destRep *WeatherReport
		if haveCoord {
			if hPts, ok := rm.fetchOSRMRoute(truckLat, truckLon, dLat, dLon); ok && len(hPts) >= 2 {
				pts = DownsampleRoutePoints(hPts, 200)
				isHighway = true
			} else {
				// Clean straight-line fallback if OSRM is temporarily unreachable
				pts = [][2]float64{{truckLat, truckLon}, {dLat, dLon}}
			}
			if needDestWx {
				if rep, err := FetchOpenMeteo(dLat, dLon, DefaultWeatherProfiles()); err == nil && rep != nil {
					destRep = rep
				}
			}
		}

		rm.mu.Lock()
		defer rm.mu.Unlock()
		rm.fetching = false
		rm.lastFetchAt = time.Now()
		if rm.destKey != key {
			return // Job changed while request was in flight
		}
		if haveCoord {
			rm.hasDestCoord = true
			rm.destLat = dLat
			rm.destLon = dLon
			rm.destState = dState
			rm.lastRouteLat = truckLat
			rm.lastRouteLon = truckLon
			rm.route.DestLat = dLat
			rm.route.DestLon = dLon
			rm.route.DestState = dState
			rm.route.IsHighway = isHighway
			rm.route.Points = pts
			if destRep != nil {
				rm.lastDestWxAt = time.Now()
				rm.route.HasDestWx = true
				rm.route.DestTempF = destRep.TemperatureF
				rm.route.DestIcon = destRep.Icon
				rm.route.DestDesc = destRep.ProfileLabel
			}
		}
	}()
}

func (rm *RouteManager) geocodeCity(city string, truckLat, truckLon, routeDistKm float64) (geoCandidate, bool) {
	queries := []string{
		fmt.Sprintf("https://nominatim.openstreetmap.org/search?city=%s&countrycodes=us,ca,mx&format=json&addressdetails=1&limit=8", url.QueryEscape(city)),
		fmt.Sprintf("https://nominatim.openstreetmap.org/search?q=%s&countrycodes=us,ca,mx&format=json&addressdetails=1&limit=8", url.QueryEscape(city)),
	}
	for _, u := range queries {
		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "ATS-Live-Weather/"+AppVersion+" (https://github.com/n3rdyj/ats-live-weather)")
		resp, err := rm.client.Do(req)
		if err != nil {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			continue
		}
		var raw []nominatimPlace
		decErr := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&raw)
		resp.Body.Close()
		if decErr != nil || len(raw) == 0 {
			continue
		}
		cands := make([]geoCandidate, 0, len(raw))
		for _, p := range raw {
			lat, err1 := strconv.ParseFloat(p.Lat, 64)
			lon, err2 := strconv.ParseFloat(p.Lon, 64)
			if err1 != nil || err2 != nil {
				continue
			}
			cands = append(cands, geoCandidate{
				Lat:        lat,
				Lon:        lon,
				StateCode:  extractStateAbbr(p.Address.ISO3166, p.Address.State),
				Importance: p.Importance,
			})
		}
		if best, ok := SelectBestDestinationCandidate(cands, truckLat, truckLon, routeDistKm); ok {
			return best, true
		}
	}
	return geoCandidate{}, false
}

func (rm *RouteManager) fetchOSRMRoute(lat1, lon1, lat2, lon2 float64) ([][2]float64, bool) {
	u := fmt.Sprintf("https://router.project-osrm.org/route/v1/driving/%.5f,%.5f;%.5f,%.5f?overview=simplified&geometries=geojson",
		lon1, lat1, lon2, lat2)
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", "ATS-Live-Weather/"+AppVersion)
	resp, err := rm.client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var parsed struct {
		Routes []struct {
			Geometry struct {
				Coordinates [][]float64 `json:"coordinates"` // [lon, lat]
			} `json:"geometry"`
		} `json:"routes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&parsed); err != nil || len(parsed.Routes) == 0 {
		return nil, false
	}
	coords := parsed.Routes[0].Geometry.Coordinates
	if len(coords) < 2 {
		return nil, false
	}
	pts := make([][2]float64, 0, len(coords))
	for _, c := range coords {
		if len(c) >= 2 {
			pts = append(pts, [2]float64{c[1], c[0]}) // GeoJSON is [lon, lat] -> Leaflet [lat, lon]
		}
	}
	return pts, len(pts) >= 2
}
