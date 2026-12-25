package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed ui.html
var embeddedUI string

//go:embed tablet.html
var embeddedTabletUI string

const tabletPWAManifest = `{
  "name": "ATS Live Weather",
  "short_name": "ATS Weather",
  "start_url": "/tablet",
  "display": "standalone",
  "background_color": "#0b1220",
  "theme_color": "#0b1220",
  "icons": [
    { "src": "/icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "any maskable" }
  ]
}`

const tabletIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128">
  <rect width="128" height="128" rx="28" fill="#0b1220"/>
  <circle cx="64" cy="64" r="46" fill="none" stroke="#1e3a5f" stroke-width="4"/>
  <circle cx="64" cy="64" r="28" fill="none" stroke="#1e3a5f" stroke-width="3"/>
  <path d="M64 18 A46 46 0 0 1 110 64 L64 64 Z" fill="rgba(56,189,248,0.28)"/>
  <polygon points="64,34 84,88 64,76 44,88" fill="#38bdf8" stroke="#e0f2fe" stroke-width="3" stroke-linejoin="round"/>
</svg>`

type AppSettings struct {
	LiveKeys             bool                          `json:"liveKeys"`
	DemoMode             bool                          `json:"demoMode"`
	TimeSyncMode         string                        `json:"timeSyncMode"`
	OfflineMode          bool                          `json:"offlineMode"`
	UseSkyboxControl     bool                          `json:"useSkyboxControl"`
	LockVanillaRain      bool                          `json:"lockVanillaRain"`
	InstantTransition    bool                          `json:"instantTransition"`
	WheelSafeStoppedOnly bool                          `json:"wheelSafeStoppedOnly"`
	HeavyTextureDelay    bool                          `json:"heavyTextureDelay"`
	AutoHideWhenClosed   bool                          `json:"autoHideWhenClosed"`
	SlipperySnowHandling bool                          `json:"slipperySnowHandling"`
	DryHandling          HandlingBaseline              `json:"dryHandling"`
	IcyHandlingActive    bool                          `json:"icyHandlingActive"`
	TabletMode           bool                          `json:"tabletMode"`
	HidePCHUD            bool                          `json:"hidePcHud"`
	HUDCorner            string                        `json:"hudCorner"`
	HUDSlimMode          bool                          `json:"hudSlimMode"`
	HUDOpacity           int                           `json:"hudOpacity"` // 70, 85, or 95
	CB                   CBVoiceSettings               `json:"cb"`
	WeatherProfiles      map[string]WeatherProfileRule `json:"weatherProfiles"`
}

type ActionResult struct {
	OK      bool   `json:"ok"`
	State   string `json:"state"` // syncing | applied | queued | dry_run | busy | error
	Message string `json:"message"`
}

type AppState struct {
	mu                   sync.Mutex
	settings             AppSettings
	telemetry            TelemetryFrame
	connectedAt          time.Time
	unpausedAt           time.Time
	fastTraveledAt       time.Time
	manualTestHoldUntil  time.Time
	lat                  float64
	lon                  float64
	prevCoordX           float64
	prevCoordZ           float64
	prevCoordAt          time.Time
	hasPrevCoord         bool
	truckSpeedMph        float64
	truckHeadingDeg      float64
	truckMoving          bool
	weather              *WeatherReport
	routeMgr             *RouteManager
	cbHub                *CBAudioHub
	lanServer            *LANServerManager
	tunnelMgr            *TunnelManager
	localBaseURL         string
	lastFetchAt          time.Time
	lastLat              float64
	lastLon              float64
	hasLastPos           bool
	controller           *SyncController
	demo                 *DemoSimulator
	pendingManual        []string
	pendingManualSummary string
	pendingAutoReason    string
	syncInFlight         bool
	manualSyncRunning    bool
	lastActionSeq        uint64
	lastActionState      string
	lastActionMsg        string
	updateInfo           UpdateInfo
	popupShownTag        string
	cachedSetup          SetupStatus
	cachedAutoStart      bool
	cachedSetupAt        time.Time
	logs                 []string
	settingsLoc          string
	lastWarnAt           time.Time
	lastAutoAttemptAt    time.Time
	cbSeeded             bool
	cbLastCategory       string
	cbLastIcy            bool
	cbLastDestKey        string
	cbLastState           string
	cbLastAlertEvent      string
	cbLastAutoBroadcastAt time.Time
	cbAnnouncedMiles      map[int]bool
	updateCheckInFlight   atomic.Bool
	cbTestInFlight        atomic.Bool
}

func newAppState(demoMode, offlineMode bool) *AppState {
	loc := "settings.json"
	if exe, err := os.Executable(); err == nil {
		loc = filepath.Join(filepath.Dir(exe), "settings.json")
	}

	s := &AppState{
		settings: AppSettings{
			LiveKeys:             false,
			DemoMode:             demoMode,
			TimeSyncMode:         "between_jobs",
			OfflineMode:          offlineMode,
			UseSkyboxControl:     true,
			LockVanillaRain:      true,
			InstantTransition:    false,
			WheelSafeStoppedOnly: true, // Safe default for steering wheel & pedal rigs
			HeavyTextureDelay:    true, // Safe extra close settle delay for 8K/16K weather mods
			AutoHideWhenClosed:   true, // Stay invisible in tray until ATS launches
			SlipperySnowHandling: true, // Automatic slippery braking/stability in snow & freezing precip
			DryHandling:          DetectATSHandlingBaseline(),
			HUDCorner:            "top-left",
			HUDSlimMode:          false,
			HUDOpacity:           88,
			CB:                   DefaultCBVoiceSettings(),
			WeatherProfiles:      DefaultWeatherProfiles(),
		},
		controller:       NewSyncController(),
		demo:             NewDemoSimulator(),
		routeMgr:         NewRouteManager(),
		cbAnnouncedMiles: map[int]bool{},
		updateInfo:       UpdateInfo{CurrentVersion: AppVersion, DownloadURL: GitHubReleasesPageURL},
		settingsLoc:      loc,
	}
	s.cbHub = NewCBAudioHub(func(msg string) {
		s.mu.Lock()
		s.addLog(msg)
		s.mu.Unlock()
	})
	s.loadSettings()
	if demoMode {
		s.settings.DemoMode = true
	}
	if offlineMode {
		s.settings.OfflineMode = true
	}
	s.addLog("ATS Live Weather " + AppVersion + " started (System Tray + Auto-Hide In-Game HUD).")
	return s
}

func (s *AppState) loadSettings() {
	data, err := os.ReadFile(s.settingsLoc)
	if err != nil {
		return
	}
	// Preserve WheelSafeStoppedOnly default=true when upgrading from v1.3 settings.json
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(data, &raw)

	_ = json.Unmarshal(data, &s.settings)
	if _, hasWheel := raw["wheelSafeStoppedOnly"]; !hasWheel {
		s.settings.WheelSafeStoppedOnly = true
	}
	if _, hasHeavy := raw["heavyTextureDelay"]; !hasHeavy {
		s.settings.HeavyTextureDelay = true
	}
	if _, hasAutoHide := raw["autoHideWhenClosed"]; !hasAutoHide {
		s.settings.AutoHideWhenClosed = true
	}
	if _, hasSlippery := raw["slipperySnowHandling"]; !hasSlippery {
		s.settings.SlipperySnowHandling = true
	}
	if _, hasDry := raw["dryHandling"]; !hasDry || s.settings.DryHandling.BrakeIntensity <= 0 {
		s.settings.DryHandling = DetectATSHandlingBaseline()
	}
	if s.settings.TimeSyncMode == "" || s.settings.TimeSyncMode == "external_stops" {
		s.settings.TimeSyncMode = "between_jobs"
	}
	if s.settings.HUDCorner == "" {
		s.settings.HUDCorner = "top-left"
	}
	if s.settings.HUDOpacity < 55 || s.settings.HUDOpacity > 100 {
		s.settings.HUDOpacity = 88
	}
	if _, hasCB := raw["cb"]; !hasCB {
		s.settings.CB = DefaultCBVoiceSettings()
	} else {
		var rawCB map[string]json.RawMessage
		_ = json.Unmarshal(raw["cb"], &rawCB)
		if _, ok := rawCB["alertStates"]; !ok {
			s.settings.CB.AlertStates = true
		}
		if _, ok := rawCB["alertWarnings"]; !ok {
			s.settings.CB.AlertWarnings = true
		}
		if s.settings.CB.Output == "" {
			s.settings.CB.Output = "device"
		}
		if s.settings.CB.Persona == "" {
			s.settings.CB.Persona = "dispatcher"
		}
		if s.settings.CB.VoiceID == "" {
			s.settings.CB.VoiceID = "ryan_hq"
		} else if v, ok := FindNeuralVoice(s.settings.CB.VoiceID); ok {
			s.settings.CB.VoiceID = v.ID
		}
		if s.settings.CB.Tone == "" {
			s.settings.CB.Tone = "normal"
		}
	}
	defaults := DefaultWeatherProfiles()
	if s.settings.WeatherProfiles == nil {
		s.settings.WeatherProfiles = defaults
	} else {
		for k, v := range defaults {
			if _, ok := s.settings.WeatherProfiles[k]; !ok {
				s.settings.WeatherProfiles[k] = v
			}
		}
	}
}

func (s *AppState) saveSettings() {
	data, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return
	}
	tmp := s.settingsLoc + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return
	}
	if err := os.Rename(tmp, s.settingsLoc); err != nil {
		_ = os.Remove(tmp)
		_ = os.WriteFile(s.settingsLoc, data, 0600)
	}
}

// snapshotSettingsLocked returns a concurrency-safe copy of AppSettings with its WeatherProfiles map cloned.
func (s *AppState) snapshotSettingsLocked() AppSettings {
	cp := s.settings
	cp.WeatherProfiles = s.cloneProfilesLocked()
	return cp
}

// getSetupCached refreshes ATS setup & Windows AutoStart outside s.mu so slow disk/registry probes never stall ticks or UI.
func (s *AppState) getSetupCached() (SetupStatus, bool) {
	s.mu.Lock()
	stale := time.Since(s.cachedSetupAt) > 10*time.Second
	st := s.cachedSetup
	autoStart := s.cachedAutoStart
	s.mu.Unlock()
	if !stale {
		return st, autoStart
	}
	freshSt := CheckATSSetup()
	freshAuto := IsAutoStartEnabled()
	s.mu.Lock()
	s.cachedSetup = freshSt
	s.cachedAutoStart = freshAuto
	s.cachedSetupAt = time.Now()
	s.mu.Unlock()
	return freshSt, freshAuto
}

func (s *AppState) addLog(msg string) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg)
	const maxLogs = 50
	n := len(s.logs)
	if n >= maxLogs {
		n = maxLogs - 1
	}
	next := make([]string, n+1)
	next[0] = line
	copy(next[1:], s.logs[:n])
	s.logs = next
}

func (s *AppState) getSetupCachedLocked() (SetupStatus, bool) {
	if time.Since(s.cachedSetupAt) > 10*time.Second {
		s.cachedSetup = CheckATSSetup()
		s.cachedAutoStart = IsAutoStartEnabled()
		s.cachedSetupAt = time.Now()
	}
	return s.cachedSetup, s.cachedAutoStart
}

func (s *AppState) invalidateSetupCacheLocked() {
	s.cachedSetupAt = time.Time{}
}

func (s *AppState) setActionStatusLocked(state, msg string) {
	s.lastActionSeq++
	s.lastActionState = state
	s.lastActionMsg = msg
}

func (s *AppState) inSceneLoadGraceLocked(demoMode bool, now time.Time) bool {
	if !s.settings.LiveKeys || demoMode {
		return false
	}
	if !s.unpausedAt.IsZero() && now.Sub(s.unpausedAt) < 6*time.Second {
		return true
	}
	if !s.fastTraveledAt.IsZero() && now.Sub(s.fastTraveledAt) < 12*time.Second {
		return true
	}
	return false
}

func (s *AppState) dispatchBatch(summary string, cmds []string, autoFocus bool) bool {
	if len(cmds) == 0 {
		return false
	}
	joined := strings.Join(cmds, " ; ")
	if !s.settings.LiveKeys {
		s.addLog("[Dry-Run] Would exec: " + joined)
		return true
	}
	if s.syncInFlight {
		return false
	}

	s.syncInFlight = true
	heavyDelay := s.settings.HeavyTextureDelay
	s.mu.Unlock()
	err := SendATSConsoleBatch(summary, cmds, autoFocus, heavyDelay)
	s.mu.Lock()
	s.syncInFlight = false

	if err != nil {
		if autoFocus || time.Since(s.lastWarnAt) >= 15*time.Second {
			s.addLog(fmt.Sprintf("Deferred (%s): %s", err.Error(), joined))
			s.lastWarnAt = time.Now()
		}
		return false
	}
	s.addLog("Applied via " + atsExecConsoleCommand + ": " + joined)
	return true
}

func (s *AppState) cloneProfilesLocked() map[string]WeatherProfileRule {
	out := make(map[string]WeatherProfileRule, len(s.settings.WeatherProfiles))
	for k, v := range s.settings.WeatherProfiles {
		out[k] = v
	}
	return out
}

func (s *AppState) updateMotionLocked(frame TelemetryFrame, demoMode bool, now time.Time) {
	if demoMode || !frame.Connected || frame.Paused {
		s.truckSpeedMph = 0
		s.truckMoving = false
		s.hasPrevCoord = false
		return
	}
	if s.hasPrevCoord {
		dt := now.Sub(s.prevCoordAt).Seconds()
		if dt >= 0.4 {
			dx := frame.X - s.prevCoordX
			dz := frame.Z - s.prevCoordZ
			distMeters := math.Hypot(dx, dz)
			mps := distMeters / dt
			// Detect fast travel / garage jump (>= 200 m/s): hold console commands for 12s
			// while ATS finishes loading the new city, PNG textures, and plugin cover fades.
			if mps >= 200.0 {
				s.fastTraveledAt = now
				s.truckSpeedMph = 0
				s.truckMoving = false
				s.prevCoordX = frame.X
				s.prevCoordZ = frame.Z
				s.prevCoordAt = now
				return
			}
			s.truckSpeedMph = mps * 2.23694
			if frame.SpeedMph > 0.1 {
				s.truckSpeedMph = frame.SpeedMph
			}
			s.truckMoving = s.truckSpeedMph >= 1.2
			// Update live compass heading (ATS +X = East, -Z = North) when actually moving.
			if distMeters >= 1.5 {
				hdg := math.Atan2(dx, -dz) * 180.0 / math.Pi
				if hdg < 0 {
					hdg += 360.0
				}
				s.truckHeadingDeg = hdg
			}
			s.prevCoordX = frame.X
			s.prevCoordZ = frame.Z
			s.prevCoordAt = now
		}
	} else {
		s.prevCoordX = frame.X
		s.prevCoordZ = frame.Z
		s.prevCoordAt = now
		s.hasPrevCoord = true
		s.truckSpeedMph = 0
		s.truckMoving = false
	}
}

func (s *AppState) tick() bool {
	s.mu.Lock()
	demoMode := s.settings.DemoMode
	offlineMode := s.settings.OfflineMode
	timeMode := s.settings.TimeSyncMode
	useSkybox := s.settings.UseSkyboxControl
	lockRain := s.settings.LockVanillaRain
	instantTrans := s.settings.InstantTransition
	wheelSafe := s.settings.WheelSafeStoppedOnly
	s.mu.Unlock()

	var frame TelemetryFrame
	if demoMode {
		frame = s.demo.Next()
	} else {
		frame = ReadLiveSCSTelemetry()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	s.updateMotionLocked(frame, demoMode, now)

	wasConnected := s.telemetry.Connected
	wasPaused := s.telemetry.Paused
	wasOnJob := s.telemetry.OnJob
	s.telemetry = frame

	if !frame.Connected {
		if wasConnected {
			s.addLog("Disconnected from ATS.")
			s.controller.ResetSession()
			if s.routeMgr != nil {
				s.routeMgr.Update(frame, 0, 0, true)
			}
			s.pendingAutoReason = ""
			s.unpausedAt = time.Time{}
			s.fastTraveledAt = time.Time{}
		}
		return false
	}
	if !wasConnected {
		s.connectedAt = now
		if !frame.Paused {
			s.unpausedAt = now
		} else {
			s.unpausedAt = time.Time{}
		}
		if demoMode {
			s.addLog("Started simulated US road trip.")
		} else {
			s.addLog("Connected to American Truck Simulator! Checking GitHub for updates...")
			// Always run a fresh update check whenever ATS launches so users who keep
			// the app running in the background see new releases right on their HUD!
			s.CheckUpdatesAsync(false, false)
		}
	} else if !wasOnJob && frame.OnJob {
		s.addLog("Delivery started — locking real-world time sync so sleep & deadlines stay intact.")
	} else if wasOnJob && !frame.OnJob && timeMode == "between_jobs" {
		s.addLog("Delivery finished! Ready to resync ATS clock to real-world local time.")
	}
	if frame.Paused {
		s.unpausedAt = time.Time{}
		return true
	}
	if wasPaused || s.unpausedAt.IsZero() {
		// Just entered the live cab from the Main Menu, loading screen, Map, or Pause menu!
		s.unpausedAt = now
	}

	inGrace := s.inSceneLoadGraceLocked(demoMode, now)

	// Flush manually queued Test/Sync commands ONLY after unpause/fast-travel grace ends,
	// ATS is focused & unpaused, no other sync is active, and truck is safely stopped.
	if len(s.pendingManual) > 0 && !s.syncInFlight && !s.manualSyncRunning && (!s.settings.LiveKeys || (IsATSFocused() && !frame.Paused)) {
		if inGrace {
			s.pendingAutoReason = "Waiting for ATS scene load to settle..."
		} else if s.settings.LiveKeys && wheelSafe && s.truckMoving {
			s.pendingAutoReason = "Queued: will apply safely when truck stops"
		} else {
			queued := append([]string(nil), s.pendingManual...)
			summary := s.pendingManualSummary
			if s.dispatchBatch(summary, queued, false) {
				s.pendingManual = nil
				s.pendingManualSummary = ""
				s.pendingAutoReason = ""
				s.setActionStatusLocked("applied", "Applied queued sync: "+summary)
			}
		}
	}

	lat, lon := ATSToLatLon(frame.X, frame.Z)
	s.lat, s.lon = lat, lon

	// Refresh live GPS destination route & cargo summary asynchronously (non-blocking)
	if s.routeMgr != nil {
		s.routeMgr.Update(frame, lat, lon, offlineMode)
	}

	// Small-city localized patch detection: re-check every ~7.5 real miles (12 km) or 3 minutes,
	// with a 30-second rate-limit floor on fast interstates — EXCEPT immediate fetch on fast travel (>= 40 km)!
	distKm := 0.0
	if s.hasLastPos {
		distKm = HaversineKm(s.lastLat, s.lastLon, lat, lon)
	}
	teleported := s.hasLastPos && distKm >= 40.0
	if teleported && (s.fastTraveledAt.IsZero() || now.Sub(s.fastTraveledAt) > 15*time.Second) {
		s.fastTraveledAt = now
		inGrace = s.inSceneLoadGraceLocked(demoMode, now)
	}
	moved := !s.hasLastPos || teleported || (distKm >= 12.0 && now.Sub(s.lastFetchAt) >= 30*time.Second)
	expired := now.Sub(s.lastFetchAt) >= 3*time.Minute

	if moved || expired || s.weather == nil {
		// Only clone profile map when actually fetching new weather (~every 3 min or 12 km).
		profiles := s.cloneProfilesLocked()
		prevWeather := s.weather
		s.mu.Unlock()
		var rep *WeatherReport
		var err error
		if offlineMode {
			rep = OfflineSampleWeather(lat, lon, profiles)
		} else {
			rep, err = FetchLiveWeather(lat, lon, profiles, prevWeather)
			if err != nil && prevWeather == nil {
				rep = OfflineSampleWeather(lat, lon, profiles)
			}
		}
		s.mu.Lock()
		if rep != nil {
			if err != nil {
				s.addLog(fmt.Sprintf("Live weather fetch failed (%v) — using offline sample", err))
			}
			s.weather = rep
			s.lastFetchAt = now
			s.lastLat, s.lastLon = lat, lon
			s.hasLastPos = true

			locDesc := fmt.Sprintf("%.2f, %.2f", lat, lon)
			if rep.LocationName != "" {
				locDesc = rep.LocationName
			} else if frame.Label != "" {
				locDesc = frame.Label
			}
			srcTag := ""
			if rep.Source != "" {
				srcTag = " (" + rep.Source + ")"
			}
			s.addLog(fmt.Sprintf("Weather at %s%s: %s [%s] (%.0f°F) — %s",
				locDesc, srcTag, rep.Description, rep.ProfileLabel, rep.TemperatureF, rep.LocalTimeStr))
		} else {
			// Temporary NOAA blip — keep current valid live airport weather & city name and retry in ~45s!
			s.lastFetchAt = now.Add(-2*time.Minute - 15*time.Second)
			if time.Since(s.lastWarnAt) >= 30*time.Second {
				s.addLog(fmt.Sprintf("Weather refresh deferred: %v", err))
				s.lastWarnAt = now
			}
		}
	}

	if s.weather != nil {
		// Check automatic PC CB Radio Voice Co-Pilot alerts (runs silently in background if PC/Both selected)
		s.checkPCCBTriggersLocked(frame)

		// If the user just clicked a manual Test Weather Profile button, hold automatic
		// weather/handling overrides for 45s so handling doesn't double-inject 1s later.
		// Real-time driving syncs & manual "Sync Live Weather" are completely unaffected!
		if !s.manualTestHoldUntil.IsZero() && now.Before(s.manualTestHoldUntil) {
			return true
		}
		cooldown := 45 * time.Second
		if demoMode {
			cooldown = 0
		}
		weatherCmds := s.controller.PlanWeatherCommands(
			s.weather.Category,
			s.weather.ATSWeatherIndex,
			s.weather.ATSSkyboxIndex,
			useSkybox,
			lockRain,
			instantTrans,
			cooldown,
			now,
			false,
		)
		icyNow := IsIcyWeather(s.weather.Category, s.weather.TemperatureF)
		handlingCmds, targetIcy := s.controller.PlanHandlingCommands(
			s.settings.SlipperySnowHandling,
			icyNow,
			s.settings.IcyHandlingActive,
			s.settings.DryHandling,
		)
		timeCmd := s.controller.PlanTimeCommand(timeMode, s.weather.LocalTime, frame.GameTimeMinutes, frame.OnJob, false)

		batch := append([]string(nil), weatherCmds...)
		batch = append(batch, handlingCmds...)
		if timeCmd != "" {
			batch = append(batch, timeCmd)
		}

		if len(batch) > 0 {
			// Cab load-in / unpause / fast-travel grace period: wait 6s after unpausing and 12s after
			// fast travel so DirectInput, PNG skyboxes, and plugins (TMRealWalk) finish loading before `.
			if s.inSceneLoadGraceLocked(demoMode, now) {
				s.pendingAutoReason = fmt.Sprintf("Waiting for ATS scene load (%s ready)...", s.weather.ProfileLabel)
				return true
			}
			// Wheel-Safe protection: NEVER pop the console while driving!
			if s.settings.LiveKeys && wheelSafe && s.truckMoving {
				s.pendingAutoReason = fmt.Sprintf(
					"Live update ready (%s) — waiting until truck stops so wheel input isn't interrupted",
					s.weather.ProfileLabel,
				)
				return true
			}
			if s.syncInFlight || s.manualSyncRunning {
				return true
			}
			s.pendingAutoReason = ""

			summary := fmt.Sprintf("%s (%.0fF) at GPS %.2f, %.2f",
				s.weather.ProfileLabel, s.weather.TemperatureF, lat, lon)
			// Hard cooldown between automatic console attempts so a loop is impossible.
			if s.settings.LiveKeys && time.Since(s.lastAutoAttemptAt) < 8*time.Second {
				return true
			}
			s.lastAutoAttemptAt = time.Now()
			if s.dispatchBatch(summary, batch, false) {
				if len(weatherCmds) > 0 {
					s.controller.MarkWeatherApplied(
						s.weather.Category,
						s.weather.ATSWeatherIndex,
						s.weather.ATSSkyboxIndex,
						lockRain,
						now,
					)
				}
				if len(handlingCmds) > 0 {
					s.controller.MarkHandlingApplied(targetIcy)
					s.settings.IcyHandlingActive = targetIcy
					s.saveSettings()
				}
				if timeCmd != "" {
					s.controller.MarkTimeApplied()
				}
			}
		} else if len(s.pendingManual) == 0 {
			s.pendingAutoReason = ""
		}
	}
	return true
}

func (s *AppState) TriggerTestProfile(category string) ActionResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	rule, ok := s.settings.WeatherProfiles[category]
	if !ok {
		return ActionResult{OK: false, State: "error", Message: "Unknown weather profile"}
	}
	if !s.settings.LiveKeys {
		msg := "Live Control is OFF — turn Live Control ON first!"
		s.addLog("[Dry-Run] Test " + ProfileDisplayName(category) + " skipped (Live Control OFF)")
		return ActionResult{OK: false, State: "dry_run", Message: msg}
	}
	if s.syncInFlight || s.manualSyncRunning {
		return ActionResult{OK: false, State: "busy", Message: "Sync already in progress — wait a couple seconds"}
	}
	if !s.settings.DemoMode && !s.telemetry.Connected {
		return ActionResult{OK: false, State: "error", Message: "ATS is not running yet — launch ATS first"}
	}

	now := time.Now()
	cmds := s.controller.PlanWeatherCommands(
		category,
		rule.WeatherIndex,
		rule.SkyboxIndex,
		s.settings.UseSkyboxControl,
		s.settings.LockVanillaRain,
		true,
		0,
		now,
		true,
	)
	handlingCmds, targetIcy := s.controller.PlanHandlingCommands(
		s.settings.SlipperySnowHandling,
		category == "snow",
		s.settings.IcyHandlingActive,
		s.settings.DryHandling,
	)
	cmds = append(cmds, handlingCmds...)
	label := ProfileDisplayName(category)
	summary := fmt.Sprintf("Manual Test: %s (Weather %d f, Skybox %d)",
		label, rule.WeatherIndex, rule.SkyboxIndex)
	s.addLog(summary)

	if s.settings.WheelSafeStoppedOnly && s.truckMoving {
		s.pendingManual = cmds
		s.pendingManualSummary = summary
		s.pendingAutoReason = "Queued: will apply safely when truck stops"
		s.addLog("Wheel-Safe: truck is moving — queued weather test until you stop!")
		return ActionResult{OK: true, State: "queued", Message: "Truck moving — queued " + label + " until stopped"}
	}
	if !s.settings.DemoMode && s.telemetry.Paused {
		s.pendingManual = cmds
		s.pendingManualSummary = summary
		s.pendingAutoReason = "ATS paused — will apply " + label + " when resumed"
		return ActionResult{OK: true, State: "queued", Message: "ATS paused — will apply " + label + " on resume"}
	}
	if s.inSceneLoadGraceLocked(s.settings.DemoMode, now) {
		s.pendingManual = cmds
		s.pendingManualSummary = summary
		s.pendingAutoReason = "Waiting for ATS scene load to settle..."
		return ActionResult{OK: true, State: "queued", Message: "ATS loading city — applying " + label + " in a few seconds"}
	}

	s.manualSyncRunning = true
	lockRain := s.settings.LockVanillaRain
	hasHandling := len(handlingCmds) > 0
	go func() {
		s.mu.Lock()
		defer func() {
			s.manualSyncRunning = false
			s.mu.Unlock()
		}()
		if s.dispatchBatch(summary, cmds, true) {
			s.pendingManual = nil
			s.pendingManualSummary = ""
			s.lastAutoAttemptAt = time.Now()
			s.manualTestHoldUntil = time.Now().Add(45 * time.Second)
			s.controller.MarkWeatherApplied(category, rule.WeatherIndex, rule.SkyboxIndex, lockRain, time.Now())
			if hasHandling {
				s.controller.MarkHandlingApplied(targetIcy)
				s.settings.IcyHandlingActive = targetIcy
				s.saveSettings()
			}
			s.setActionStatusLocked("applied", "Applied "+label+" to ATS!")
		} else {
			s.pendingManual = cmds
			s.pendingManualSummary = summary
			s.pendingAutoReason = "Queued: click ATS (unpaused) to apply " + label
			s.setActionStatusLocked("queued", "Queued "+label+" — click ATS (unpaused) to apply")
		}
	}()
	return ActionResult{OK: true, State: "syncing", Message: "Syncing " + label + " to ATS..."}
}

func (s *AppState) TriggerForceWeather() ActionResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.settings.LiveKeys {
		msg := "Live Control is OFF — turn Live Control ON first!"
		s.addLog("[Dry-Run] Manual Weather Sync skipped (Live Control OFF)")
		return ActionResult{OK: false, State: "dry_run", Message: msg}
	}
	if s.syncInFlight || s.manualSyncRunning {
		return ActionResult{OK: false, State: "busy", Message: "Sync already in progress — wait a couple seconds"}
	}
	if !s.settings.DemoMode && !s.telemetry.Connected {
		return ActionResult{OK: false, State: "error", Message: "ATS is not running yet — launch ATS first"}
	}
	if s.weather == nil && (s.settings.DemoMode || (s.lat == 0 && s.lon == 0)) {
		s.addLog("No weather loaded yet — connect to ATS or enable Demo Mode first.")
		return ActionResult{OK: false, State: "error", Message: "Waiting for ATS GPS weather..."}
	}

	now := time.Now()
	// Manual "Sync Live Weather" cancels any manual test hold so real-time weather resumes immediately.
	s.manualTestHoldUntil = time.Time{}
	if s.weather != nil && s.settings.WheelSafeStoppedOnly && s.truckMoving {
		cmds, summary, _, _ := s.buildForceWeatherCmdsLocked(now)
		s.pendingManual = cmds
		s.pendingManualSummary = summary
		s.pendingAutoReason = "Queued: will apply safely when truck stops"
		s.addLog("Wheel-Safe: truck is moving — queued weather sync until you stop!")
		return ActionResult{OK: true, State: "queued", Message: "Truck moving — queued weather sync until stopped"}
	}
	if s.weather != nil && !s.settings.DemoMode && s.telemetry.Paused {
		cmds, summary, _, _ := s.buildForceWeatherCmdsLocked(now)
		s.pendingManual = cmds
		s.pendingManualSummary = summary
		s.pendingAutoReason = "ATS paused — will apply live weather when resumed"
		return ActionResult{OK: true, State: "queued", Message: "ATS paused — queued live weather on resume"}
	}
	if s.weather != nil && s.inSceneLoadGraceLocked(s.settings.DemoMode, now) {
		cmds, summary, _, _ := s.buildForceWeatherCmdsLocked(now)
		s.pendingManual = cmds
		s.pendingManualSummary = summary
		s.pendingAutoReason = "Waiting for ATS scene load to settle..."
		return ActionResult{OK: true, State: "queued", Message: "ATS loading city — applying weather in a few seconds"}
	}

	s.manualSyncRunning = true
	go func() {
		s.mu.Lock()
		defer func() {
			s.manualSyncRunning = false
			s.mu.Unlock()
		}()

		// Refresh live NOAA weather first if stale (>15s) or position moved (>5 km)
		needFresh := s.weather == nil || time.Since(s.lastFetchAt) >= 15*time.Second ||
			(s.hasLastPos && HaversineKm(s.lastLat, s.lastLon, s.lat, s.lon) >= 5.0)
		if !s.settings.DemoMode && !s.settings.OfflineMode && needFresh && (s.lat != 0 || s.lon != 0) {
			lat, lon := s.lat, s.lon
			profiles := s.cloneProfilesLocked()
			prev := s.weather
			s.mu.Unlock()
			rep, err := FetchLiveWeather(lat, lon, profiles, prev)
			s.mu.Lock()
			if err == nil && rep != nil {
				s.weather = rep
				s.lastFetchAt = time.Now()
				s.lastLat, s.lastLon = lat, lon
				s.hasLastPos = true
			}
		}
		if s.weather == nil {
			s.setActionStatusLocked("error", "Could not fetch live weather — try again")
			return
		}

		cmds, summary, hasHandling, targetIcy := s.buildForceWeatherCmdsLocked(time.Now())
		if s.dispatchBatch(summary, cmds, true) {
			s.pendingManual = nil
			s.pendingManualSummary = ""
			s.pendingAutoReason = ""
			s.lastAutoAttemptAt = time.Now()
			s.controller.MarkWeatherApplied(
				s.weather.Category,
				s.weather.ATSWeatherIndex,
				s.weather.ATSSkyboxIndex,
				s.settings.LockVanillaRain,
				time.Now(),
			)
			if hasHandling {
				s.controller.MarkHandlingApplied(targetIcy)
				s.settings.IcyHandlingActive = targetIcy
				s.saveSettings()
			}
			s.setActionStatusLocked("applied", fmt.Sprintf("Applied %s (%.0f°F) to ATS!", s.weather.ProfileLabel, s.weather.TemperatureF))
		} else {
			s.pendingManual = cmds
			s.pendingManualSummary = summary
			s.pendingAutoReason = "Queued weather sync — click ATS (unpaused) to apply"
			s.addLog("Queued weather sync! Click back into ATS (unpaused) to apply.")
			s.setActionStatusLocked("queued", "Queued weather sync — will apply when ATS is ready")
		}
	}()

	label := "live weather"
	if s.weather != nil {
		label = fmt.Sprintf("%s (%.0f°F)", s.weather.ProfileLabel, s.weather.TemperatureF)
	}
	return ActionResult{OK: true, State: "syncing", Message: "Syncing " + label + " to ATS..."}
}

func (s *AppState) buildForceWeatherCmdsLocked(now time.Time) (cmds []string, summary string, hasHandling bool, targetIcy bool) {
	cmds = s.controller.PlanWeatherCommands(
		s.weather.Category,
		s.weather.ATSWeatherIndex,
		s.weather.ATSSkyboxIndex,
		s.settings.UseSkyboxControl,
		s.settings.LockVanillaRain,
		true,
		0,
		now,
		true,
	)
	icyNow := IsIcyWeather(s.weather.Category, s.weather.TemperatureF)
	handlingCmds, tgt := s.controller.PlanHandlingCommands(
		s.settings.SlipperySnowHandling,
		icyNow,
		s.settings.IcyHandlingActive,
		s.settings.DryHandling,
	)
	cmds = append(cmds, handlingCmds...)
	summary = fmt.Sprintf("Manual Weather Sync: %s (%.0fF)", s.weather.ProfileLabel, s.weather.TemperatureF)
	return cmds, summary, len(handlingCmds) > 0, tgt
}

func (s *AppState) TriggerForceTime() ActionResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.settings.LiveKeys {
		msg := "Live Control is OFF — turn Live Control ON first!"
		s.addLog("[Dry-Run] Manual Time Sync skipped (Live Control OFF)")
		return ActionResult{OK: false, State: "dry_run", Message: msg}
	}
	if s.syncInFlight || s.manualSyncRunning {
		return ActionResult{OK: false, State: "busy", Message: "Sync already in progress — wait a couple seconds"}
	}
	if !s.settings.DemoMode && !s.telemetry.Connected {
		return ActionResult{OK: false, State: "error", Message: "ATS is not running yet — launch ATS first"}
	}
	if s.weather == nil {
		s.addLog("No local time loaded yet — connect to ATS or enable Demo Mode first.")
		return ActionResult{OK: false, State: "error", Message: "Waiting for ATS GPS local time..."}
	}

	now := time.Now()
	cmd := s.controller.PlanTimeCommand("startup", s.weather.LocalTime, s.telemetry.GameTimeMinutes, false, true)
	summary := fmt.Sprintf("Manual Time Sync: %s (%s)",
		s.weather.LocalTimeStr, s.weather.TimezoneName)
	if s.settings.WheelSafeStoppedOnly && s.truckMoving {
		s.pendingManual = []string{cmd}
		s.pendingManualSummary = summary
		s.pendingAutoReason = "Queued: will sync time safely when truck stops"
		s.addLog("Wheel-Safe: truck is moving — queued Sync Time until you come to a stop!")
		return ActionResult{OK: true, State: "queued", Message: "Truck moving — queued time sync until stopped"}
	}
	if !s.settings.DemoMode && s.telemetry.Paused {
		s.pendingManual = []string{cmd}
		s.pendingManualSummary = summary
		s.pendingAutoReason = "ATS paused — will sync time when resumed"
		return ActionResult{OK: true, State: "queued", Message: "ATS paused — queued time sync on resume"}
	}
	if s.inSceneLoadGraceLocked(s.settings.DemoMode, now) {
		s.pendingManual = []string{cmd}
		s.pendingManualSummary = summary
		s.pendingAutoReason = "Waiting for ATS scene load to settle..."
		return ActionResult{OK: true, State: "queued", Message: "ATS loading city — syncing time in a few seconds"}
	}

	s.manualSyncRunning = true
	timeStr := s.weather.LocalTimeStr
	go func() {
		s.mu.Lock()
		defer func() {
			s.manualSyncRunning = false
			s.mu.Unlock()
		}()
		if s.dispatchBatch(summary, []string{cmd}, true) {
			s.pendingManual = nil
			s.pendingManualSummary = ""
			s.pendingAutoReason = ""
			s.lastAutoAttemptAt = time.Now()
			s.controller.MarkTimeApplied()
			s.setActionStatusLocked("applied", "Synced ATS clock to "+timeStr+"!")
		} else {
			s.pendingManual = []string{cmd}
			s.pendingManualSummary = summary
			s.pendingAutoReason = "Queued time sync — click ATS (unpaused) to apply"
			s.addLog("Queued time sync! Click back into ATS (unpaused) to apply.")
			s.setActionStatusLocked("queued", "Queued time sync — will apply when ATS is ready")
		}
	}()
	return ActionResult{OK: true, State: "syncing", Message: "Syncing ATS clock to " + timeStr + "..."}
}

func (s *AppState) TriggerTestCB(forceOutput string) ActionResult {
	s.mu.Lock()
	cfg := s.settings.CB
	city := "Des Moines"
	tempF := 24.0
	desc := "Light Snow"
	icy := s.settings.IcyHandlingActive
	if s.weather != nil {
		if s.weather.LocationName != "" {
			city = s.weather.LocationName
		}
		tempF = s.weather.TemperatureF
		if s.weather.Description != "" {
			desc = s.weather.Description
		} else if s.weather.ProfileLabel != "" {
			desc = s.weather.ProfileLabel
		}
	}
	vDef, _ := FindNeuralVoice(cfg.VoiceID)
	installed := isVoiceInstalled(vDef)
	msg := FormatCBMessage("weather", cfg.Persona, city, desc, "", tempF, icy, 0)
	s.addLog(fmt.Sprintf("CB Radio Test (%s): %s", vDef.Label, msg))
	s.mu.Unlock()

	if !s.cbTestInFlight.CompareAndSwap(false, true) {
		return ActionResult{OK: false, State: "busy", Message: "CB Radio test already transmitting — wait a moment"}
	}
	go func() {
		defer s.cbTestInFlight.Store(false)
		if _, err := s.cbHub.Broadcast(msg, cfg, forceOutput); err != nil {
			s.mu.Lock()
			s.addLog("CB Radio playback error: " + err.Error())
			s.mu.Unlock()
		}
	}()

	if !installed {
		return ActionResult{
			OK:      true,
			State:   "syncing",
			Message: fmt.Sprintf("⬇️ First-time download for %s — playing automatically in a few seconds...", vDef.Label),
		}
	}
	return ActionResult{
		OK:      true,
		State:   "applied",
		Message: fmt.Sprintf("📻 Transmitting %s...", vDef.Label),
	}
}

func (s *AppState) checkPCCBTriggersLocked(frame TelemetryFrame) {
	if s.weather == nil || s.cbHub == nil {
		return
	}
	cat := s.weather.Category
	tempF := s.weather.TemperatureF
	// Predict icy conditions immediately from live weather so we fold the icy warning
	// into the SAME single radio callout instead of firing a second clip 6-12s later
	// when the console grace period finishes toggling IcyHandlingActive!
	icy := s.settings.IcyHandlingActive || (s.settings.SlipperySnowHandling && IsIcyWeather(cat, tempF))
	city := s.weather.LocationName
	desc := s.weather.Description
	if desc == "" {
		desc = s.weather.ProfileLabel
	}
	dest := strings.TrimSpace(frame.CityDst)
	miles := frame.RouteDistMiles
	stateCode := strings.ToUpper(strings.TrimSpace(s.weather.StateCode))
	topAlert := ""
	if len(s.weather.Alerts) > 0 {
		topAlert = s.weather.Alerts[0].Event
	}

	if !s.cbSeeded {
		s.cbSeeded = true
		s.cbLastCategory = cat
		s.cbLastIcy = icy
		s.cbLastState = stateCode
		s.cbLastAlertEvent = topAlert
		if frame.OnJob && dest != "" {
			s.cbLastDestKey = dest
			for _, m := range []int{100, 50, 25, 10} {
				if miles > 0 && miles <= float64(m) {
					s.cbAnnouncedMiles[m] = true
				}
			}
		}
		return
	}

	cfg := s.settings.CB
	if !cfg.Enabled {
		// Keep tracking state cleanly while muted so unmuting doesn't replay stale events
		s.cbLastCategory = cat
		s.cbLastIcy = icy
		if stateCode != "" {
			s.cbLastState = stateCode
		}
		s.cbLastAlertEvent = topAlert
		if frame.OnJob && dest != "" {
			s.cbLastDestKey = dest
		} else {
			s.cbLastDestKey = ""
			s.cbAnnouncedMiles = map[int]bool{}
		}
		return
	}

	// Collect all triggered CB events in this tick so fast-traveling or crossing a state line
	// emits ONE clean merged radio transmission instead of 2-3 overlapping clips!
	var newAlert string
	if topAlert != "" && topAlert != s.cbLastAlertEvent {
		s.cbLastAlertEvent = topAlert
		if cfg.AlertWarnings {
			newAlert = topAlert
		}
	} else if topAlert == "" {
		s.cbLastAlertEvent = ""
	}

	var newState string
	if stateCode != "" && s.cbLastState != "" && stateCode != s.cbLastState {
		s.cbLastState = stateCode
		if cfg.AlertStates {
			newState = stateCode
		}
	} else if stateCode != "" && s.cbLastState == "" {
		s.cbLastState = stateCode
	}

	weatherChanged := false
	iceTriggered := false
	if cat != "" && cat != s.cbLastCategory {
		s.cbLastCategory = cat
		weatherChanged = cfg.AlertWeather
		s.cbLastIcy = icy
	} else if icy && !s.cbLastIcy {
		s.cbLastIcy = true
		iceTriggered = cfg.AlertIce
	} else if !icy {
		s.cbLastIcy = false
	}

	milestoneHit := 0
	if frame.OnJob && dest != "" {
		if dest != s.cbLastDestKey {
			s.cbLastDestKey = dest
			s.cbAnnouncedMiles = map[int]bool{}
			for _, m := range []int{100, 50, 25, 10} {
				if miles > 0 && miles <= float64(m) {
					s.cbAnnouncedMiles[m] = true
				}
			}
		} else if miles > 0 && cfg.AlertMiles {
			for _, m := range []int{100, 50, 25, 10} {
				if miles <= float64(m) && !s.cbAnnouncedMiles[m] {
					s.cbAnnouncedMiles[m] = true
					milestoneHit = m
					break
				}
			}
		}
	} else {
		s.cbLastDestKey = ""
		s.cbAnnouncedMiles = map[int]bool{}
	}

	// Choose ONE clean radio message for this tick (merging multi-triggers like fast-travel!)
	triggerCount := 0
	if newAlert != "" {
		triggerCount++
	}
	if newState != "" {
		triggerCount++
	}
	if weatherChanged {
		triggerCount++
	}
	if iceTriggered {
		triggerCount++
	}

	var msg string
	var logTag string
	switch {
	case triggerCount >= 2:
		msg = FormatCombinedCBMessage(cfg.Persona, city, desc, newState, newAlert, tempF, icy)
		logTag = "CB Radio (Update): "
	case newAlert != "":
		msg = FormatCBMessage("alert", cfg.Persona, city, desc, newAlert, tempF, icy, 0)
		logTag = "CB Radio (Alert): "
	case newState != "":
		msg = FormatCBMessage("state_line", cfg.Persona, city, desc, newState, tempF, icy, 0)
		logTag = "CB Radio (State Line): "
	case weatherChanged:
		msg = FormatCBMessage("weather", cfg.Persona, city, desc, dest, tempF, icy, 0)
		logTag = "CB Radio: "
	case iceTriggered:
		msg = FormatCBMessage("ice", cfg.Persona, city, desc, dest, tempF, true, 0)
		logTag = "CB Radio (Ice): "
	case milestoneHit > 0:
		msg = FormatCBMessage("milestone", cfg.Persona, city, desc, dest, tempF, icy, milestoneHit)
		logTag = "CB Radio: "
	}

	if msg != "" {
		// Prevent back-to-back double chatter if two different triggers arrive a few seconds apart
		if !s.cbLastAutoBroadcastAt.IsZero() && time.Since(s.cbLastAutoBroadcastAt) < 20*time.Second {
			return
		}
		s.cbLastAutoBroadcastAt = time.Now()
		s.cbLastIcy = icy
		s.addLog(logTag + msg)
		go func(text string, c CBVoiceSettings) { _, _ = s.cbHub.Broadcast(text, c, "") }(msg, cfg)
	}
}

func (s *AppState) applyCBPatchLocked(p *CBVoiceSettings) {
	if p == nil {
		return
	}
	if p.Output == "device" || p.Output == "pc" || p.Output == "both" {
		s.settings.CB.Output = p.Output
	}
	if p.Persona == "dispatcher" || p.Persona == "trucker" || p.Persona == "copilot" || p.Persona == "storm" {
		s.settings.CB.Persona = p.Persona
	}
	if p.VoiceID != "" {
		if v, ok := FindNeuralVoice(p.VoiceID); ok {
			s.settings.CB.VoiceID = v.ID
		}
	}
	if p.Tone == "deep" || p.Tone == "normal" || p.Tone == "bright" {
		s.settings.CB.Tone = p.Tone
	}
	s.settings.CB.Enabled = p.Enabled
	s.settings.CB.RadioFX = p.RadioFX
	s.settings.CB.PCVoice = p.PCVoice
	s.settings.CB.AlertWeather = p.AlertWeather
	s.settings.CB.AlertIce = p.AlertIce
	s.settings.CB.AlertMiles = p.AlertMiles
	s.settings.CB.AlertStates = p.AlertStates
	s.settings.CB.AlertWarnings = p.AlertWarnings
}

// CheckUpdatesAsync checks GitHub Releases in the background without blocking ATS or the UI.
// If showPopupWhenIdle is true and ATS is not currently running, opens a clean native update dialog once per version.
func (s *AppState) CheckUpdatesAsync(showPopupWhenIdle bool, manual bool) {
	if !s.updateCheckInFlight.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.updateCheckInFlight.Store(false)
		info := FetchLatestGitHubRelease()
		s.mu.Lock()
		s.updateInfo = info
		atsRunning := s.telemetry.Connected
		alreadyPopped := s.popupShownTag == info.LatestVersion && info.LatestVersion != ""
		if info.Error != "" {
			if manual {
				s.addLog("Update check failed: " + info.Error)
			}
		} else if info.Available {
			s.addLog(fmt.Sprintf("Update available: %s (you have %s) — %s",
				info.LatestVersion, info.CurrentVersion, info.DownloadURL))
			if (manual || (showPopupWhenIdle && !atsRunning)) && !alreadyPopped {
				s.popupShownTag = info.LatestVersion
				s.mu.Unlock()
				ShowUpdatePopup(info)
				return
			}
		} else if manual {
			s.addLog(fmt.Sprintf("You are up to date (%s).", info.CurrentVersion))
		}
		s.mu.Unlock()
	}()
}

func (s *AppState) startLoop() {
	// Adaptive polling loop: sleeps 3s while ATS is closed (near-zero idle CPU)
	// and switches to responsive 1s ticks the moment ATS connects.
	go func() {
		for {
			active := s.tick()
			if active {
				time.Sleep(1 * time.Second)
			} else {
				time.Sleep(3 * time.Second)
			}
		}
	}()

	// Automatic background GitHub Release check (3s after startup, then every 6 hours)
	go func() {
		time.Sleep(3 * time.Second)
		s.CheckUpdatesAsync(true, false)
		updateTicker := time.NewTicker(6 * time.Hour)
		defer updateTicker.Stop()
		for range updateTicker.C {
			s.CheckUpdatesAsync(true, false)
		}
	}()
}

func main() {
	noBrowser := flag.Bool("no-browser", false, "Do not automatically open the dashboard in your browser")
	demo := flag.Bool("demo", false, "Start in Demo Road Trip mode")
	offline := flag.Bool("offline", false, "Use offline sample weather instead of Open-Meteo")
	port := flag.Int("port", 48270, "Local dashboard port")
	buildMod := flag.String("build-mod", "", "Generate ats_live_weather_companion.scs to this path and exit")
	flag.Parse()

	if *buildMod != "" {
		data, err := BuildCompanionSCSBytes(DefaultCompanionModOptions(time.Now()))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to build .scs mod: %v\n", err)
			os.Exit(1)
		}
		if err := os.MkdirAll(filepath.Dir(*buildMod), 0755); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to create directory: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*buildMod, data, 0644); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to write .scs mod: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Built companion mod: %s (%d bytes)\n", *buildMod, len(data))
		return
	}

	app := newAppState(*demo, *offline)
	app.startLoop()

	mux := http.NewServeMux()

	// Isolated Tablet-only handler for BOTH the LAN Wi-Fi server (:8766) and the Secure HTTPS Tunnel:
	// NEVER exposes PC Setup (/), Quit (/api/quit), Firewall, AutoStart, or Tunnel PairURL!
	tunnelMux := http.NewServeMux()
	tunnelMux.HandleFunc("/tablet", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(embeddedTabletUI))
	})
	tunnelMux.HandleFunc("/manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(tabletPWAManifest))
	})
	tunnelMux.HandleFunc("/icon.svg", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(tabletIconSVG))
	})
	tunnelMux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		routeSnap := app.routeMgr.Snapshot()
		cbMeta := app.cbHub.Meta()
		app.mu.Lock()
		payload := map[string]any{
			"version":           AppVersion,
			"settings":          app.snapshotSettingsLocked(),
			"telemetry":         app.telemetry,
			"lat":               app.lat,
			"lon":               app.lon,
			"truckSpeedMph":     app.truckSpeedMph,
			"truckHeadingDeg":   app.truckHeadingDeg,
			"truckMoving":       app.truckMoving,
			"weather":           app.weather,
			"route":             routeSnap,
			"cbAudio":           cbMeta,
			"pendingManual":     app.pendingManualSummary,
			"pendingAutoReason": app.pendingAutoReason,
			"lastAction": map[string]any{
				"seq":     app.lastActionSeq,
				"state":   app.lastActionState,
				"message": app.lastActionMsg,
			},
		}
		app.mu.Unlock()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	})
	tunnelMux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		var patch struct {
			LiveKeys             *bool            `json:"liveKeys"`
			WheelSafeStoppedOnly *bool            `json:"wheelSafeStoppedOnly"`
			HidePCHUD            *bool            `json:"hidePcHud"`
			SlipperySnowHandling *bool            `json:"slipperySnowHandling"`
			CB                   *CBVoiceSettings `json:"cb"`
		}
		_ = decodeBoundedJSON(w, r, &patch)
		app.mu.Lock()
		if patch.LiveKeys != nil {
			wasLive := app.settings.LiveKeys
			app.settings.LiveKeys = *patch.LiveKeys
			if *patch.LiveKeys && !wasLive {
				app.controller.ResetSession()
			}
			app.addLog(fmt.Sprintf("Live ATS control set to %v (tablet)", *patch.LiveKeys))
		}
		if patch.WheelSafeStoppedOnly != nil {
			app.settings.WheelSafeStoppedOnly = *patch.WheelSafeStoppedOnly
			app.addLog(fmt.Sprintf("Wheel-Safe mode set to %v (tablet)", *patch.WheelSafeStoppedOnly))
		}
		if patch.HidePCHUD != nil {
			app.settings.HidePCHUD = *patch.HidePCHUD
			app.addLog(fmt.Sprintf("PC Screen HUD hidden set to %v (tablet)", *patch.HidePCHUD))
		}
		if patch.SlipperySnowHandling != nil {
			app.settings.SlipperySnowHandling = *patch.SlipperySnowHandling
			app.addLog(fmt.Sprintf("Snow/Ice Handling set to %v (tablet)", *patch.SlipperySnowHandling))
		}
		if patch.CB != nil {
			app.applyCBPatchLocked(patch.CB)
			app.addLog(fmt.Sprintf("CB Radio Voice Co-Pilot updated (enabled=%v, output=%s)", app.settings.CB.Enabled, app.settings.CB.Output))
		}
		app.saveSettings()
		app.mu.Unlock()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	tunnelMux.HandleFunc("/api/cb/voices", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"neuralVoices": ListNeuralVoices(),
			"voices":       ListPCVoices(),
		})
	})
	tunnelMux.HandleFunc("/api/cb/test", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		var req struct {
			ForceOutput string `json:"forceOutput"`
		}
		_ = decodeBoundedJSON(w, r, &req)
		res := app.TriggerTestCB(req.ForceOutput)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})
	tunnelMux.HandleFunc("/api/cb/audio", func(w http.ResponseWriter, r *http.Request) {
		_, wav := app.cbHub.LatestWAV()
		if len(wav) < 44 {
			http.NotFound(w, r)
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(wav)
	})
	tunnelMux.HandleFunc("/api/force-weather", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		res := app.TriggerForceWeather()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})
	tunnelMux.HandleFunc("/api/force-time", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		res := app.TriggerForceTime()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})
	tunnelMux.HandleFunc("/api/test-profile", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		var req struct {
			Category string `json:"category"`
		}
		_ = decodeBoundedJSON(w, r, &req)
		res := app.TriggerTestProfile(req.Category)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})

	// Bind BOTH LAN :8766 and Cloudflare Tunnel strictly to the isolated tablet-only handler!
	securedTabletHandler := wrapTabletSecurity(tunnelMux)
	app.lanServer = NewLANServerManager(securedTabletHandler)
	defer func() { _ = app.lanServer.SetEnabled(false) }()

	app.tunnelMgr = NewTunnelManager(securedTabletHandler, func(msg string) {
		app.mu.Lock()
		app.addLog(msg)
		app.mu.Unlock()
	})
	defer app.tunnelMgr.Stop()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(embeddedUI))
	})

	mux.HandleFunc("/tablet", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(embeddedTabletUI))
	})

	mux.HandleFunc("/manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(tabletPWAManifest))
	})

	mux.HandleFunc("/icon.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(tabletIconSVG))
	})

	mux.HandleFunc("/api/tablet-qr.svg", func(w http.ResponseWriter, r *http.Request) {
		app.mu.Lock()
		tEnabled := app.settings.TabletMode
		base := app.localBaseURL
		app.mu.Unlock()
		info := app.lanServer.Info(tEnabled, base)
		svg, err := RenderQRSVG(info.PrimaryURL)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(svg))
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		routeSnap := app.routeMgr.Snapshot()
		cbMeta := app.cbHub.Meta()
		setupSt, autoStart := app.getSetupCached()
		tunInfo := app.tunnelMgr.Status()

		app.mu.Lock()
		tabletMode := app.settings.TabletMode
		localBase := app.localBaseURL
		settingsSnap := app.snapshotSettingsLocked()
		logsSnap := append([]string(nil), app.logs...)
		pendingSnap := append([]string(nil), app.pendingManual...)
		payload := map[string]any{
			"version":           AppVersion,
			"settings":          settingsSnap,
			"telemetry":         app.telemetry,
			"lat":               app.lat,
			"lon":               app.lon,
			"truckSpeedMph":     app.truckSpeedMph,
			"truckHeadingDeg":   app.truckHeadingDeg,
			"truckMoving":       app.truckMoving,
			"weather":           app.weather,
			"route":             routeSnap,
			"cbAudio":           cbMeta,
			"tunnel":            tunInfo,
			"setup":             setupSt,
			"autoStart":         autoStart,
			"update":            app.updateInfo,
			"pendingCommands":   pendingSnap,
			"pendingManual":     app.pendingManualSummary,
			"pendingAutoReason": app.pendingAutoReason,
			"lastAction": map[string]any{
				"seq":     app.lastActionSeq,
				"state":   app.lastActionState,
				"message": app.lastActionMsg,
			},
			"logs": logsSnap,
		}
		app.mu.Unlock()

		// Query cached LAN adapter info strictly outside app.mu!
		payload["tablet"] = app.lanServer.Info(tabletMode, localBase)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	})

	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		var patch struct {
			LiveKeys             *bool                         `json:"liveKeys"`
			DemoMode             *bool                         `json:"demoMode"`
			TimeSyncMode         *string                       `json:"timeSyncMode"`
			UseSkyboxControl     *bool                         `json:"useSkyboxControl"`
			LockVanillaRain      *bool                         `json:"lockVanillaRain"`
			InstantTransition    *bool                         `json:"instantTransition"`
			WheelSafeStoppedOnly *bool                         `json:"wheelSafeStoppedOnly"`
			HeavyTextureDelay    *bool                         `json:"heavyTextureDelay"`
			AutoHideWhenClosed   *bool                         `json:"autoHideWhenClosed"`
			SlipperySnowHandling *bool                         `json:"slipperySnowHandling"`
			TabletMode           *bool                         `json:"tabletMode"`
			HidePCHUD            *bool                         `json:"hidePcHud"`
			HUDCorner            *string                       `json:"hudCorner"`
			HUDSlimMode          *bool                         `json:"hudSlimMode"`
			HUDOpacity           *int                          `json:"hudOpacity"`
			CB                   *CBVoiceSettings              `json:"cb"`
			RedetectHandling     bool                          `json:"redetectHandling"`
			WeatherProfiles      map[string]WeatherProfileRule `json:"weatherProfiles"`
			ResetProfiles        bool                          `json:"resetProfiles"`
		}
		_ = decodeBoundedJSON(w, r, &patch)

		// Toggle LAN server strictly OUTSIDE app.mu to prevent 2s Shutdown deadlock!
		var tabletErr error
		var tabletWant *bool
		if patch.TabletMode != nil {
			want := *patch.TabletMode
			tabletWant = &want
			tabletErr = app.lanServer.SetEnabled(want)
		}

		app.mu.Lock()
		localBase := app.localBaseURL
		if patch.LiveKeys != nil {
			wasLive := app.settings.LiveKeys
			app.settings.LiveKeys = *patch.LiveKeys
			if *patch.LiveKeys && !wasLive {
				app.controller.ResetSession()
			}
			app.addLog(fmt.Sprintf("Live ATS console control set to %v", *patch.LiveKeys))
		}
		if patch.DemoMode != nil {
			app.settings.DemoMode = *patch.DemoMode
			app.hasLastPos = false
			app.controller.ResetSession()
			app.addLog(fmt.Sprintf("Demo Road Trip mode set to %v", *patch.DemoMode))
		}
		if patch.TimeSyncMode != nil {
			switch *patch.TimeSyncMode {
			case "between_jobs", "startup", "off", "continuous_forward":
				app.settings.TimeSyncMode = *patch.TimeSyncMode
				app.controller.StartupTimeSynced = false
				app.controller.BetweenJobsTimeSynced = false
				app.controller.LastTimeSyncAt = time.Time{}
				app.addLog("Time-of-day sync mode set to: " + *patch.TimeSyncMode)
			}
		}
		if patch.UseSkyboxControl != nil {
			app.settings.UseSkyboxControl = *patch.UseSkyboxControl
			app.addLog(fmt.Sprintf("Skybox profile control (g_set_skybox) set to %v", *patch.UseSkyboxControl))
		}
		if patch.LockVanillaRain != nil {
			app.settings.LockVanillaRain = *patch.LockVanillaRain
			app.controller.LastBadWeatherFactor = -1
			app.addLog(fmt.Sprintf("Auto-manage rain/snow persistence set to %v", *patch.LockVanillaRain))
		}
		if patch.InstantTransition != nil {
			app.settings.InstantTransition = *patch.InstantTransition
			modeName := "Gradual (i)"
			if *patch.InstantTransition {
				modeName = "Instant (f)"
			}
			app.addLog("Automatic weather transition mode set to: " + modeName)
		}
		if patch.WheelSafeStoppedOnly != nil {
			app.settings.WheelSafeStoppedOnly = *patch.WheelSafeStoppedOnly
			app.addLog(fmt.Sprintf("Wheel-Safe (Stopped Only) mode set to %v", *patch.WheelSafeStoppedOnly))
		}
		if patch.HeavyTextureDelay != nil {
			app.settings.HeavyTextureDelay = *patch.HeavyTextureDelay
			app.addLog(fmt.Sprintf("8K/16K Texture Mod Delay set to %v", *patch.HeavyTextureDelay))
		}
		if patch.AutoHideWhenClosed != nil {
			app.settings.AutoHideWhenClosed = *patch.AutoHideWhenClosed
			app.addLog(fmt.Sprintf("Auto-Hide HUD when ATS is closed set to %v", *patch.AutoHideWhenClosed))
		}
		if patch.SlipperySnowHandling != nil {
			app.settings.SlipperySnowHandling = *patch.SlipperySnowHandling
			app.addLog(fmt.Sprintf("Automatic Slippery Snow & Ice Handling set to %v", *patch.SlipperySnowHandling))
		}
		if tabletWant != nil {
			if tabletErr != nil {
				app.addLog(fmt.Sprintf("Tablet Wi-Fi broadcast error: %v", tabletErr))
			} else {
				app.settings.TabletMode = *tabletWant
			}
		}
		if patch.HidePCHUD != nil {
			app.settings.HidePCHUD = *patch.HidePCHUD
			if *patch.HidePCHUD {
				app.addLog("Hid PC Screen HUD (tablet/monitor-only display mode).")
			} else {
				app.addLog("Restored PC Screen HUD.")
			}
		}
		if patch.HUDCorner != nil {
			switch *patch.HUDCorner {
			case "top-left", "top-center", "top-right", "bottom-left", "bottom-center", "bottom-right":
				app.settings.HUDCorner = *patch.HUDCorner
			}
		}
		if patch.HUDSlimMode != nil {
			app.settings.HUDSlimMode = *patch.HUDSlimMode
			app.addLog(fmt.Sprintf("PC HUD Slim Visor Mode set to %v", *patch.HUDSlimMode))
		}
		if patch.HUDOpacity != nil && *patch.HUDOpacity >= 60 && *patch.HUDOpacity <= 100 {
			app.settings.HUDOpacity = *patch.HUDOpacity
		}
		if patch.CB != nil {
			app.applyCBPatchLocked(patch.CB)
			app.addLog(fmt.Sprintf("CB Radio Voice Co-Pilot updated (enabled=%v, output=%s)", app.settings.CB.Enabled, app.settings.CB.Output))
		}
		if patch.RedetectHandling {
			if !app.settings.IcyHandlingActive {
				app.settings.DryHandling = DetectATSHandlingBaseline()
				app.addLog(fmt.Sprintf("Re-read ATS dry baseline: Brake %.2f / Truck %.2f / Trailer %.2f",
					app.settings.DryHandling.BrakeIntensity, app.settings.DryHandling.TruckStability, app.settings.DryHandling.TrailerStability))
			} else {
				app.addLog("Skipped baseline re-read while icy handling is active (switch to dry weather first).")
			}
		}
		if patch.ResetProfiles {
			app.settings.WeatherProfiles = DefaultWeatherProfiles()
			app.addLog("Reset weather profile mappings to defaults.")
		} else if len(patch.WeatherProfiles) > 0 {
			allowedProfiles := DefaultWeatherProfiles()
			for k, v := range patch.WeatherProfiles {
				if _, ok := allowedProfiles[k]; !ok {
					continue
				}
				if v.WeatherIndex < 0 {
					v.WeatherIndex = 0
				} else if v.WeatherIndex > 1 {
					v.WeatherIndex = 1
				}
				if v.SkyboxIndex < 0 {
					v.SkyboxIndex = 0
				} else if v.SkyboxIndex > 20 {
					v.SkyboxIndex = 20
				}
				app.settings.WeatherProfiles[k] = v
			}
			app.addLog("Updated custom weather profile skybox mappings.")
		}
		app.saveSettings()
		app.mu.Unlock()

		if tabletWant != nil && tabletErr == nil {
			if *tabletWant {
				tInfo := app.lanServer.Info(true, localBase)
				app.mu.Lock()
				app.addLog("Enabled Tablet / Phone Wi-Fi Companion at " + tInfo.PrimaryURL)
				app.mu.Unlock()
			} else {
				app.mu.Lock()
				app.addLog("Disabled Tablet / Phone Wi-Fi broadcast (0% LAN overhead).")
				app.mu.Unlock()
			}
		}

		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/test-profile", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		var req struct {
			Category string `json:"category"`
		}
		_ = decodeBoundedJSON(w, r, &req)
		res := app.TriggerTestProfile(req.Category)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("/api/force-weather", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		res := app.TriggerForceWeather()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("/api/force-time", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		res := app.TriggerForceTime()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("/api/cb/voices", func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"neuralVoices": ListNeuralVoices(),
			"voices":       ListPCVoices(),
		})
	})

	mux.HandleFunc("/api/cb/test", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		var req struct {
			ForceOutput string `json:"forceOutput"`
		}
		_ = decodeBoundedJSON(w, r, &req)
		res := app.TriggerTestCB(req.ForceOutput)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("/api/cb/audio", func(w http.ResponseWriter, r *http.Request) {
		_, wav := app.cbHub.LatestWAV()
		if len(wav) < 44 {
			http.NotFound(w, r)
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(wav)
	})

	mux.HandleFunc("/api/cb/open-voices-folder", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		dir := voicesModelsDir()
		_ = os.MkdirAll(dir, 0755)
		OpenFolder(dir)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "path": dir})
	})

	mux.HandleFunc("/api/setup/enable-console", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		if err := EnableATSConsoleInConfig(); err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		app.mu.Lock()
		app.invalidateSetupCacheLocked()
		app.addLog("Enabled g_developer and g_console in ATS config.cfg (backup saved as config.cfg.bak).")
		app.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/setup/install-plugin", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		if err := InstallBundledTelemetryPlugin(); err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		app.mu.Lock()
		app.invalidateSetupCacheLocked()
		app.addLog("Installed telemetry plugin into ATS plugins folder!")
		app.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/setup/open-plugins", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		st := CheckATSSetup()
		if !st.PluginsDirFound {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":    false,
				"error": "Could not auto-detect your ATS Steam folder. Open Steam -> right-click ATS -> Manage -> Browse local files -> bin/win_x64/plugins",
			})
			return
		}
		_ = os.MkdirAll(st.PluginsDir, 0755)
		OpenFolder(st.PluginsDir)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/setup/install-scs-mod", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		dst, err := InstallCompanionSCSMod(time.Now())
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		app.mu.Lock()
		app.invalidateSetupCacheLocked()
		app.addLog(fmt.Sprintf("Installed/updated companion mod at %s (Day %d of year, Convoy-optional, boosted storms).",
			dst, time.Now().YearDay()))
		app.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "path": dst})
	})

	mux.HandleFunc("/api/setup/open-mods", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		modDir := detectATSModDir()
		_ = os.MkdirAll(modDir, 0755)
		OpenFolder(modDir)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/setup/autostart", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		var req struct {
			Enable bool `json:"enable"`
		}
		_ = decodeBoundedJSON(w, r, &req)
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		if err := SetAutoStartEnabled(req.Enable); err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		app.mu.Lock()
		app.invalidateSetupCacheLocked()
		if req.Enable {
			app.addLog("Enabled Start with Windows — app will wait silently in tray until ATS launches!")
		} else {
			app.addLog("Disabled Start with Windows.")
		}
		app.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/setup/allow-tablet-firewall", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		if err := AllowTabletFirewallRule(tabletLANPort); err != nil {
			app.mu.Lock()
			app.addLog("Windows Firewall rule skipped/failed: " + err.Error())
			app.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		app.mu.Lock()
		app.addLog(fmt.Sprintf("Added Windows Firewall inbound rule for private LANs (TCP port %d)!", tabletLANPort))
		app.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/setup/remove-tablet-firewall", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		if err := RemoveTabletFirewallRule(tabletLANPort); err != nil {
			app.mu.Lock()
			app.addLog("Remove Firewall rule skipped/failed: " + err.Error())
			app.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		app.mu.Lock()
		app.addLog(fmt.Sprintf("Removed Windows Firewall inbound rule (TCP port %d).", tabletLANPort))
		app.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/tunnel/start", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		app.tunnelMgr.StartAsync()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(app.tunnelMgr.Status())
	})

	mux.HandleFunc("/api/tunnel/stop", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		app.tunnelMgr.Stop()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(app.tunnelMgr.Status())
	})

	mux.HandleFunc("/api/tunnel-qr.svg", func(w http.ResponseWriter, r *http.Request) {
		st := app.tunnelMgr.Status()
		if st.PairURL == "" {
			http.Error(w, "tunnel not running", http.StatusServiceUnavailable)
			return
		}
		svg, err := RenderQRSVG(st.PairURL)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(svg))
	})

	mux.HandleFunc("/api/check-update", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		info := FetchLatestGitHubRelease()
		app.mu.Lock()
		app.updateInfo = info
		if info.Available {
			app.addLog(fmt.Sprintf("Update available: %s (you have %s)", info.LatestVersion, info.CurrentVersion))
		} else if info.Error == "" {
			app.addLog(fmt.Sprintf("Up to date (%s).", info.CurrentVersion))
		}
		app.mu.Unlock()
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(info)
	})

	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		setSecurityHeaders(w)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
		go func() {
			app.tunnelMgr.Stop()
			_ = app.lanServer.SetEnabled(false)
			time.Sleep(180 * time.Millisecond)
			RequestAppQuit()
		}()
	})

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Single-instance guard: if ATS Live Weather is already running on this port,
		// just open its existing dashboard in the browser and exit cleanly so two copies never fight!
		existingURL := "http://" + addr
		probeClient := &http.Client{Timeout: 800 * time.Millisecond}
		if resp, pErr := probeClient.Get(existingURL + "/api/status"); pErr == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				fmt.Println("ATS Live Weather is already running at", existingURL)
				if !*noBrowser {
					OpenBrowser(existingURL)
				}
				return
			}
		}
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to start local server: %v\n", err)
			os.Exit(1)
		}
	}

	url := "http://" + ln.Addr().String()
	app.mu.Lock()
	app.localBaseURL = url
	startTabletLAN := app.settings.TabletMode
	app.mu.Unlock()
	if startTabletLAN {
		if err := app.lanServer.SetEnabled(true); err != nil {
			app.mu.Lock()
			app.addLog(fmt.Sprintf("Tablet Wi-Fi auto-start error: %v", err))
			app.mu.Unlock()
		}
	}
	fmt.Println("==========================================")
	fmt.Println("  ATS Live Weather " + AppVersion + " is running!")
	fmt.Println("  Dashboard:", url)
	fmt.Println("  In-Game Hotkeys: Ctrl+Shift+M (Menu), Ctrl+Shift+H (Hide HUD)")
	fmt.Println("==========================================")

	// Serve the optional local web dashboard with DNS-rebinding & CSRF defenses + full HTTP timeouts.
	localSrv := &http.Server{
		Handler:           wrapLocalhostSecurity(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	defer func() { _ = localSrv.Close() }()
	go func() {
		if err := localSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "Server stopped: %v\n", err)
		}
	}()

	// Smart browser launch: only auto-open the setup dashboard if first-time ATS setup
	// is still incomplete. Once configured, the app starts silently in the System Tray + HUD!
	if !*noBrowser {
		st := CheckATSSetup()
		if !st.DeveloperEnabled || !st.ConsoleEnabled || !st.TelemetryPluginOK {
			OpenBrowser(url)
		}
	}

	// Run native Windows System Tray + In-Game HUD Overlay on main OS thread (blocks until Quit).
	RunDesktopUI(app, url)
}
