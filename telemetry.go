package main

import (
	"encoding/binary"
	"math"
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
}

// ParseSCSTelemetryBytes decodes RenCloud scs-sdk-plugin (v1.12+) shared memory layout.
// Reads Zone 1 (0..39), Zone 2 (40..67), Zone 8 (2200..2223), and Zone 12 special_b (4300).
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
	x, z := LatLonToATS(wp.lat, wp.lon)
	frame := TelemetryFrame{
		Connected:       true,
		Paused:          false,
		GameID:          2,
		X:               x,
		Y:               50,
		Z:               z,
		GameTimeMinutes: d.gameMins,
		Label:           wp.name,
	}
	d.index++
	d.gameMins += 35
	return frame
}
