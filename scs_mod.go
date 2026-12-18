package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const companionModFilename = "ats_live_weather_companion.scs"

// CompanionModOptions controls what goes inside ats_live_weather_companion.scs.
type CompanionModOptions struct {
	DayInYear               int     // 1..366 (real-world seasonal sun angle & daylight length)
	SummerTime              int     // 0 or 1 (Daylight Saving Time)
	LampsOnElevation        float64 // Default 5.0 degrees
	ThunderstormProbability float64 // Boosted (e.g. 0.70) so heavy storms reliably have thunder/lightning
}

// DefaultCompanionModOptions computes real-world seasonal env_data values for the given time.
func DefaultCompanionModOptions(now time.Time) CompanionModOptions {
	summer := 0
	if now.IsDST() {
		summer = 1
	}
	return CompanionModOptions{
		DayInYear:               now.YearDay(),
		SummerTime:              summer,
		LampsOnElevation:        5.0,
		ThunderstormProbability: 0.70,
	}
}

// BuildCompanionSCSBytes builds an uncompressed (Store) .scs ZIP archive safe for ATS 1.49-1.54+.
//
// Why this stays 100% patch-safe:
//   - Uses official SiiNunit manifest.sii (category: weather_setup, graphics) with no version lock.
//   - Updates def/env_data.sii for real-world seasonal daylight (day_in_year & summer_time) and
//     boosted thunderstorm probability during live storms.
//   - Avoids overwriting fragile version-specific nice.sii/bad.sii skybox .tobj paths, letting
//     ATS-Live-Weather.exe drive Clear / Cloudy / Overcast / Fog / Rain / Storm via native
//     g_set_weather + g_set_skybox alongside any vanilla or third-party graphics mod.
func BuildCompanionSCSBytes(opts CompanionModOptions) ([]byte, error) {
	if opts.DayInYear < 1 || opts.DayInYear > 366 {
		opts.DayInYear = time.Now().YearDay()
	}
	if opts.LampsOnElevation == 0 {
		opts.LampsOnElevation = 5.0
	}
	if opts.ThunderstormProbability <= 0 {
		opts.ThunderstormProbability = 0.70
	}

	manifest := `SiiNunit
{
mod_package : .ats_live_weather_companion {
	package_version: "1.2"
	display_name: "ATS Live Weather Companion (Seasons & Storms)"
	author: "ATS Live Weather"
	category[]: "weather_setup"
	category[]: "graphics"
	mp_mod_optional: true
	description_file: "mod_description.txt"
}
}
`

	description := fmt.Sprintf(`ATS Live Weather Companion Mod
==============================

Enhances American Truck Simulator when driving with ATS-Live-Weather.exe:

- Real-World Seasonal Sun & Daylight: Syncs ATS's solar calendar to Day %d of the year (instead of staying permanently locked on June 21) so winter sunsets and summer evenings match real life.
- Enhanced Thunderstorms: Boosts storm thunder/lightning probability (%.0f%%) so real-world thunderstorms feel dramatic in-game.
- 100%% Patch & Graphics-Mod Safe: Works with vanilla ATS 1.49+ and alongside third-party skybox/graphics mods.

Activate this mod in the ATS Mod Manager (place above map mods) and run ATS-Live-Weather.exe while driving!
`, opts.DayInYear, opts.ThunderstormProbability*100.0)

	envData := fmt.Sprintf(`SiiNunit
{
env_profile : env.data
{
	lamps_on_elevation: %.1f
	day_in_year: %d
	summer_time: %d
	thunderstorm_probability: %.2f
}
}
`, opts.LampsOnElevation, opts.DayInYear, opts.SummerTime, opts.ThunderstormProbability)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	files := []struct {
		name    string
		content string
	}{
		{"manifest.sii", manifest},
		{"mod_description.txt", description},
		{"def/env_data.sii", envData},
	}

	for _, f := range files {
		hdr := &zip.FileHeader{
			Name:     f.name,
			Method:   zip.Store, // SCS recommends uncompressed Store for fast .scs mounting
			Modified: time.Now(),
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.content)); err != nil {
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func detectATSModDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		for _, base := range []string{
			filepath.Join(home, "Documents", "American Truck Simulator"),
			filepath.Join(home, "OneDrive", "Documents", "American Truck Simulator"),
		} {
			if _, err := os.Stat(base); err == nil {
				return filepath.Join(base, "mod")
			}
		}
		return filepath.Join(home, "Documents", "American Truck Simulator", "mod")
	}
	return filepath.Join(home, ".local", "share", "American Truck Simulator", "mod")
}

// InstallCompanionSCSMod generates and writes ats_live_weather_companion.scs into ATS's mod/ folder.
func InstallCompanionSCSMod(now time.Time) (string, error) {
	modDir := detectATSModDir()
	if modDir == "" {
		return "", fmt.Errorf("could not determine ATS mod folder path")
	}
	if err := os.MkdirAll(modDir, 0755); err != nil {
		return "", err
	}
	data, err := BuildCompanionSCSBytes(DefaultCompanionModOptions(now))
	if err != nil {
		return "", err
	}
	dst := filepath.Join(modDir, companionModFilename)
	if err := os.WriteFile(dst, data, 0644); err != nil {
		return "", err
	}
	return dst, nil
}
