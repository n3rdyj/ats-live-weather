package main

import (
	"fmt"
	"time"
)

// ForwardMinuteDelta returns how many minutes forward g_set_time would move ATS's clock (0..1439).
func ForwardMinuteDelta(gameMinutesOfDay, targetMinutesOfDay int) int {
	d := (targetMinutesOfDay - gameMinutesOfDay) % (24 * 60)
	if d < 0 {
		d += 24 * 60
	}
	return d
}

// ClockDifferenceMinutes returns the shortest circular distance (0..720) between two times of day.
func ClockDifferenceMinutes(aMod, bMod int) int {
	fwd := ForwardMinuteDelta(aMod, bMod)
	bwd := ForwardMinuteDelta(bMod, aMod)
	if fwd < bwd {
		return fwd
	}
	return bwd
}

type SyncController struct {
	LastCategory          string
	LastWeatherIndex      int
	LastSkyboxIndex       int
	HasWeather            bool
	LastWeatherChangeAt   time.Time
	StartupTimeSynced     bool
	BetweenJobsTimeSynced bool
	LastTimeSyncAt        time.Time
	LastBadWeatherFactor  int // -1 = unset, 0 = locked dry, 1 = locked active rain/snow
}

func NewSyncController() *SyncController {
	return &SyncController{LastBadWeatherFactor: -1}
}

func (c *SyncController) ResetSession() {
	c.HasWeather = false
	c.LastCategory = ""
	c.StartupTimeSynced = false
	c.BetweenJobsTimeSynced = false
	c.LastTimeSyncAt = time.Time{}
	c.LastBadWeatherFactor = -1
}

// PlanWeatherCommands returns the sequence of ATS console commands needed to transition
// to the target weather profile (g_bad_weather_factor, g_set_weather, and g_set_skybox).
// When instant is true (e.g. Test Now / Force Sync or Instant mode), uses 'f' instead of 'i'.
func (c *SyncController) PlanWeatherCommands(
	category string,
	atsWeatherIdx int,
	atsSkyboxIdx int,
	useSkyboxControl bool,
	lockVanillaRain bool,
	instant bool,
	cooldown time.Duration,
	now time.Time,
	force bool,
) []string {
	var cmds []string

	// Match g_bad_weather_factor to the live weather state:
	//   - Dry weather (WeatherIndex == 0): 0 -> stops vanilla random rain from overriding clear/overcast skies.
	//   - Rain/Snow/Storm (WeatherIndex == 1): 1 -> keeps snow/rain falling continuously instead of ATS
	//     shutting it off a couple blocks down the road when its internal climate timer ticks!
	targetFactor := 0
	if atsWeatherIdx%2 == 1 {
		targetFactor = 1
	}

	if !force && c.HasWeather {
		sameWeather := c.LastWeatherIndex == atsWeatherIdx
		sameSkybox := !useSkyboxControl || c.LastSkyboxIndex == atsSkyboxIdx
		sameFactor := !lockVanillaRain || c.LastBadWeatherFactor == targetFactor
		if sameWeather && sameSkybox && sameFactor {
			return cmds
		}
		if now.Sub(c.LastWeatherChangeAt) < cooldown {
			return cmds
		}
	}

	if lockVanillaRain && (force || c.LastBadWeatherFactor != targetFactor) {
		cmds = append(cmds, fmt.Sprintf("g_bad_weather_factor %d", targetFactor))
	}

	flag := "i"
	if instant {
		flag = "f"
	}

	weatherChanged := force || !c.HasWeather || c.LastWeatherIndex != atsWeatherIdx
	if weatherChanged {
		cmds = append(cmds, fmt.Sprintf("g_set_weather %d %s", atsWeatherIdx, flag))
	}

	// During a gradual ('i') transition into rain/storm, skip g_set_skybox so ATS's own
	// bad-weather interpolation darkens clouds and builds raindrops smoothly without being
	// overridden or canceled by an immediate skybox snap.
	isGradualRainRamp := !instant && (atsWeatherIdx%2 == 1)
	if useSkyboxControl && !isGradualRainRamp && (force || !c.HasWeather || c.LastSkyboxIndex != atsSkyboxIdx || c.LastWeatherIndex != atsWeatherIdx) {
		cmds = append(cmds, fmt.Sprintf("g_set_skybox %d", atsSkyboxIdx))
	}

	return cmds
}

func (c *SyncController) MarkWeatherApplied(category string, atsWeatherIdx, atsSkyboxIdx int, lockedRain bool, now time.Time) {
	c.LastCategory = category
	c.LastWeatherIndex = atsWeatherIdx
	c.LastSkyboxIndex = atsSkyboxIdx
	c.HasWeather = true
	c.LastWeatherChangeAt = now
	if lockedRain {
		if atsWeatherIdx%2 == 1 {
			c.LastBadWeatherFactor = 1
		} else {
			c.LastBadWeatherFactor = 0
		}
	}
}

// PlanTimeCommand returns a safe g_set_time command or "" depending on mode and active delivery status.
//
// Modes:
//   - "between_jobs": Never touches ATS time while onJob==true (so sleeping & delivery deadlines work
//     normally). Automatically syncs once on startup (when off-job) and again right after delivering a load!
//   - "startup": Syncs once at session start.
//   - "off": Never changes ATS clock.
//   - "continuous_forward": Nudges forward when real time is 15..120m ahead of ATS clock.
func (c *SyncController) PlanTimeCommand(mode string, localReal time.Time, gameTimeMins uint32, onJob bool, force bool) string {
	cmd := fmt.Sprintf("g_set_time %02d %02d", localReal.Hour(), localReal.Minute())
	if force {
		return cmd
	}
	gameMod := int(gameTimeMins % (24 * 60))
	targetMod := localReal.Hour()*60 + localReal.Minute()

	switch mode {
	case "off":
		return ""
	case "between_jobs":
		if onJob {
			// Player is hauling an active load: lock time sync off and arm resync for after delivery!
			c.BetweenJobsTimeSynced = false
			return ""
		}
		if c.BetweenJobsTimeSynced {
			return ""
		}
		// Skip flashing the console if ATS's clock is already within 10 minutes of real-world time.
		if ClockDifferenceMinutes(gameMod, targetMod) <= 10 {
			c.BetweenJobsTimeSynced = true
			return ""
		}
		return cmd
	case "external_stops":
		// Designed for World of Trucks External Contracts (which use real-world delivery timers,
		// not in-game clock deadlines): resyncs ATS back to real-world local daylight/time whenever
		// ATS drifts >= 45 minutes (even while onJob == true!), gated strictly to when the truck is stopped.
		if !c.LastTimeSyncAt.IsZero() && time.Since(c.LastTimeSyncAt) < 3*time.Minute {
			return ""
		}
		if ClockDifferenceMinutes(gameMod, targetMod) >= 45 {
			return cmd
		}
		return ""
	case "startup":
		if c.StartupTimeSynced {
			return ""
		}
		if ClockDifferenceMinutes(gameMod, targetMod) <= 10 {
			c.StartupTimeSynced = true
			return ""
		}
		return cmd
	case "continuous_forward":
		delta := ForwardMinuteDelta(gameMod, targetMod)
		if delta >= 15 && delta <= 120 {
			return cmd
		}
		return ""
	default:
		return ""
	}
}

func (c *SyncController) MarkTimeApplied() {
	c.StartupTimeSynced = true
	c.BetweenJobsTimeSynced = true
	c.LastTimeSyncAt = time.Now()
}
