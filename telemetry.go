package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
)

// TelemetryFrame holds the essential ATS telemetry values read from scs-sdk-plugin shared memory.
type TelemetryFrame struct {
	Connected       bool    `json:"connected"`
	Paused          bool    `json:"paused"`
	OnJob           bool    `json:"onJob"`
	GameID          uint32  `json:"gameId"` // 1 = ETS2, 2 = ATS
	RenderTime      uint64  `json:"-"`      // Zone 1 offset 24: ticks every rendered frame
	X               float64 `json:"x"`
	Y               float64 `json:"y"`
	Z               float64 `json:"z"`
	GameTimeMinutes uint32  `json:"gameTimeMinutes"`
	Label           string  `json:"label"`

	// Job / Cargo / Navigation telemetry (RenCloud scs-sdk-plugin Zone 4 & Zone 9)
	CargoMassKg    float64 `json:"cargoMassKg"`
	CargoWeightLbs int     `json:"cargoWeightLbs"`
	CargoName      string  `json:"cargoName,omitempty"`
	CityDst        string  `json:"cityDst,omitempty"`
	CompDst        string  `json:"compDst,omitempty"`
	CitySrc        string  `json:"citySrc,omitempty"`
	CompSrc        string  `json:"compSrc,omitempty"`
	RouteDistM     float64 `json:"routeDistM"`
	RouteDistMiles float64 `json:"routeDistMiles"`
	RouteTimeSec   float64 `json:"routeTimeSec"`
	SpeedLimitMph  int     `json:"speedLimitMph"`
}

func readFloat32Safe(buf []byte, off int) float64 {
	if off < 0 || off+4 > len(buf) {
		return 0
	}
	v := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[off : off+4])))
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

func readCStringSafe(buf []byte, off, maxLen int) string {
	if off < 0 || off+maxLen > len(buf) {
		return ""
	}
	raw := buf[off : off+maxLen]
	if idx := bytes.IndexByte(raw, 0); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimSpace(string(raw))
}

// ParseSCSTelemetryBytes decodes RenCloud scs-sdk-plugin (v1.12+) shared memory layout:
//   - Zone 1 (0..39): sdkActive, paused, renderTime
//   - Zone 2 (40..67): gameID, gameTime
//   - Zone 4 (700..1499): config_f.cargoMass (748), truck_f.routeDistance (1060),
//                         truck_f.routeTime (1064), truck_f.speedLimit (1068)
//   - Zone 8 (2200..2223): truck world coordinates X, Y, Z
//   - Zone 9 (2300..3195): config_s strings (64 bytes each): cargo (2620), cityDst (2748),
//                          compDst (2876), citySrc (3004), compSrc (3132)
//   - Zone 12 (4300): special_b.onJob
func ParseSCSTelemetryBytes(buf []byte) TelemetryFrame {
	if len(buf) < 2224 {
		return TelemetryFrame{}
	}

	sdkActive := buf[0] != 0
	paused := buf[4] != 0
	renderTime := binary.LittleEndian.Uint64(buf[24:32])
	gameID := binary.LittleEndian.Uint32(buf[52:56])
	gameTime := binary.LittleEndian.Uint32(buf[64:68])

	coordX := math.Float64frombits(binary.LittleEndian.Uint64(buf[2200:2208]))
	coordY := math.Float64frombits(binary.LittleEndian.Uint64(buf[2208:2216]))
	coordZ := math.Float64frombits(binary.LittleEndian.Uint64(buf[2216:2224]))

	onJob := false
	if len(buf) >= 4301 {
		onJob = buf[4300] != 0
	}

	cargoMassKg := readFloat32Safe(buf, 748)
	routeDistM := readFloat32Safe(buf, 1060)
	routeTimeSec := readFloat32Safe(buf, 1064)
	speedLimitMs := readFloat32Safe(buf, 1068)

	cargoName := readCStringSafe(buf, 2620, 64)
	cityDst := readCStringSafe(buf, 2748, 64)
	compDst := readCStringSafe(buf, 2876, 64)
	citySrc := readCStringSafe(buf, 3004, 64)
	compSrc := readCStringSafe(buf, 3132, 64)

	// Clear stale job strings when not currently on an active delivery
	if !onJob {
		cargoMassKg = 0
		cargoName = ""
		cityDst = ""
		compDst = ""
		citySrc = ""
		compSrc = ""
	}

	cargoLbs := 0
	if cargoMassKg > 0 && cargoMassKg < 500000 {
		cargoLbs = int(math.Round(cargoMassKg * 2.20462262))
	}
	routeMiles := 0.0
	if routeDistM > 0 && routeDistM < 50000000 {
		routeMiles = math.Round((routeDistM/1609.344)*10.0) / 10.0
	}
	speedLimitMph := 0
	if speedLimitMs > 0 && speedLimitMs < 100 {
		speedLimitMph = int(math.Round(speedLimitMs * 2.23693629))
	}

	return TelemetryFrame{
		Connected:       sdkActive,
		Paused:          paused,
		OnJob:           onJob,
		GameID:          gameID,
		RenderTime:      renderTime,
		X:               coordX,
		Y:               coordY,
		Z:               coordZ,
		GameTimeMinutes: gameTime,
		CargoMassKg:     cargoMassKg,
		CargoWeightLbs:  cargoLbs,
		CargoName:       cargoName,
		CityDst:         cityDst,
		CompDst:         compDst,
		CitySrc:         citySrc,
		CompSrc:         compSrc,
		RouteDistM:      routeDistM,
		RouteDistMiles:  routeMiles,
		RouteTimeSec:    routeTimeSec,
		SpeedLimitMph:   speedLimitMph,
	}
}

type simWaypoint struct {
	name string
	lat  float64
	lon  float64
}

var demoRoute = []simWaypoint{
	{"Seattle, WA", 47.6062, -122.3321},
	{"Portland, OR", 45.5152, -122.6784},
	{"Sacramento, CA", 38.5816, -121.4944},
	{"Las Vegas, NV", 36.1699, -115.1398},
	{"Phoenix, AZ", 33.4484, -112.0740},
	{"Denver, CO", 39.7392, -104.9903},
	{"Dallas, TX", 32.7767, -96.7970},
}

type DemoSimulator struct {
	index    int
	gameMins uint32
}

func NewDemoSimulator() *DemoSimulator {
	return &DemoSimulator{gameMins: 9 * 60}
}

func (d *DemoSimulator) Next() TelemetryFrame {
	wp := demoRoute[d.index%len(demoRoute)]
	dst := demoRoute[len(demoRoute)-1]
	x, z := LatLonToATS(wp.lat, wp.lon)
	distKm := HaversineKm(wp.lat, wp.lon, dst.lat, dst.lon) * 1.18
	distM := distKm * 1000.0
	frame := TelemetryFrame{
		Connected:       true,
		Paused:          false,
		OnJob:           true,
		GameID:          2,
		X:               x,
		Y:               50,
		Z:               z,
		GameTimeMinutes: d.gameMins,
		Label:           wp.name,
		CargoMassKg:     20411.6,
		CargoWeightLbs:  45000,
		CargoName:       "Heavy Machinery",
		CitySrc:         "Seattle",
		CompSrc:         "HMS Machinery",
		CityDst:         "Dallas",
		CompDst:         "Wallbert",
		RouteDistM:      distM,
		RouteDistMiles:  math.Round((distM/1609.344)*10.0) / 10.0,
		RouteTimeSec:    (distKm / 92.0) * 3600.0,
		SpeedLimitMph:   65,
	}
	d.index++
	d.gameMins += 35
	return frame
}
