package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// HandlingBaseline stores the user's normal dry ATS brake & stability settings from config_local.cfg.
type HandlingBaseline struct {
	BrakeIntensity   float64 `json:"brakeIntensity"`
	TruckStability   float64 `json:"truckStability"`
	TrailerStability float64 `json:"trailerStability"`
	Detected         bool    `json:"detected"`
}

func DefaultHandlingBaseline() HandlingBaseline {
	return HandlingBaseline{
		BrakeIntensity:   1.0,
		TruckStability:   0.5,
		TrailerStability: 0.5,
	}
}

type SetupStatus struct {
	ConfigPath         string `json:"configPath"`
	ConfigFound        bool   `json:"configFound"`
	DeveloperEnabled   bool   `json:"developerEnabled"`
	ConsoleEnabled     bool   `json:"consoleEnabled"`
	PluginsDir         string `json:"pluginsDir"`
	PluginsDirFound    bool   `json:"pluginsDirFound"`
	TelemetryPluginOK  bool   `json:"telemetryPluginOk"`
	BundledDLLPresent  bool   `json:"bundledDllPresent"`
	BundledDLLPath     string `json:"bundledDllPath"`
	TelemetryPluginURL string `json:"telemetryPluginUrl"`
	ModDir             string `json:"modDir"`
	CompanionModOK     bool   `json:"companionModOk"`
	CompanionModPath   string `json:"companionModPath"`
}

const scsPluginReleaseURL = "https://github.com/RenCloud/scs-sdk-plugin/releases"

var (
	reSteamLibPath = regexp.MustCompile(`"path"\s+"([^"]+)"`)
	reDevEnabled   = regexp.MustCompile(`(?m)^\s*uset\s+g_developer\s+"1"`)
	reConEnabled   = regexp.MustCompile(`(?m)^\s*uset\s+g_console\s+"1"`)
	reBrakeInt     = regexp.MustCompile(`(?m)^\s*uset\s+g_brake_intensity\s+"([0-9.]+)"`)
	reTruckStab    = regexp.MustCompile(`(?m)^\s*uset\s+g_truck_stability\s+"([0-9.]+)"`)
	reTrailerStab  = regexp.MustCompile(`(?m)^\s*uset\s+g_trailer_stability\s+"([0-9.]+)"`)
)

// ParseATSHandlingConfig extracts dry g_brake_intensity, g_truck_stability, and g_trailer_stability
// from an ATS profile config_local.cfg so Snow/Ice handling scales from the player's own wheel/pedal setup.
func ParseATSHandlingConfig(text string) HandlingBaseline {
	b := DefaultHandlingBaseline()
	found := false
	parseFloat := func(re *regexp.Regexp, minV, maxV float64, dst *float64) {
		if m := re.FindStringSubmatch(text); len(m) == 2 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil && v >= minV && v <= maxV {
				*dst = v
				found = true
			}
		}
	}
	parseFloat(reBrakeInt, 0.1, 3.0, &b.BrakeIntensity)
	parseFloat(reTruckStab, 0.0, 2.0, &b.TruckStability)
	parseFloat(reTrailerStab, 0.0, 2.0, &b.TrailerStability)
	b.Detected = found
	return b
}

// DetectATSHandlingBaseline finds the most recently modified ATS profile's config_local.cfg
// and reads the player's current dry braking & stability settings.
func DetectATSHandlingBaseline() HandlingBaseline {
	home := detectATSHomeDir()
	if home == "" {
		return DefaultHandlingBaseline()
	}
	var bestPath string
	var bestMod int64
	for _, sub := range []string{"profiles", "steam_profiles"} {
		matches, _ := filepath.Glob(filepath.Join(home, sub, "*", "config_local.cfg"))
		for _, p := range matches {
			if info, err := os.Stat(p); err == nil && info.ModTime().UnixNano() > bestMod {
				bestMod = info.ModTime().UnixNano()
				bestPath = p
			}
		}
	}
	if bestPath == "" {
		return DefaultHandlingBaseline()
	}
	data, err := os.ReadFile(bestPath)
	if err != nil {
		return DefaultHandlingBaseline()
	}
	return ParseATSHandlingConfig(string(data))
}

func detectATSHomeDir() string {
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
				return base
			}
		}
		return filepath.Join(home, "Documents", "American Truck Simulator")
	}
	return filepath.Join(home, ".local", "share", "American Truck Simulator")
}

func detectATSConfigPath() string {
	dir := detectATSHomeDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "config.cfg")
}

func detectSteamLibraries() []string {
	var libs []string
	if runtime.GOOS == "windows" {
		roots := []string{
			`C:\Program Files (x86)\Steam`,
			`C:\Program Files\Steam`,
			`D:\Steam`,
			`D:\SteamLibrary`,
			`E:\Steam`,
			`E:\SteamLibrary`,
		}
		for _, r := range roots {
			libs = append(libs, r)
			vdf := filepath.Join(r, "steamapps", "libraryfolders.vdf")
			if data, err := os.ReadFile(vdf); err == nil {
				for _, m := range reSteamLibPath.FindAllStringSubmatch(string(data), -1) {
					p := strings.ReplaceAll(m[1], `\\`, `\`)
					libs = append(libs, p)
				}
			}
		}
	} else {
		if home, err := os.UserHomeDir(); err == nil {
			libs = append(libs,
				filepath.Join(home, ".local", "share", "Steam"),
				filepath.Join(home, ".steam", "steam"),
			)
		}
	}
	return libs
}

func detectATSPluginsDir() (string, bool) {
	sub := filepath.Join("steamapps", "common", "American Truck Simulator", "bin", "win_x64", "plugins")
	binSub := filepath.Join("steamapps", "common", "American Truck Simulator", "bin", "win_x64")
	if runtime.GOOS != "windows" {
		sub = filepath.Join("steamapps", "common", "American Truck Simulator", "bin", "linux_x64", "plugins")
		binSub = filepath.Join("steamapps", "common", "American Truck Simulator", "bin", "linux_x64")
	}

	for _, lib := range detectSteamLibraries() {
		binDir := filepath.Join(lib, binSub)
		if _, err := os.Stat(binDir); err == nil {
			return filepath.Join(lib, sub), true
		}
	}
	return "", false
}

func pluginFilename() string {
	if runtime.GOOS == "windows" {
		return "scs-telemetry.dll"
	}
	return "libscs-telemetry.so"
}

func CheckATSSetup() SetupStatus {
	st := SetupStatus{
		ConfigPath:         detectATSConfigPath(),
		TelemetryPluginURL: scsPluginReleaseURL,
	}

	if data, err := os.ReadFile(st.ConfigPath); err == nil {
		st.ConfigFound = true
		text := string(data)
		st.DeveloperEnabled = reDevEnabled.MatchString(text)
		st.ConsoleEnabled = reConEnabled.MatchString(text)
	}

	pluginsDir, found := detectATSPluginsDir()
	st.PluginsDir = pluginsDir
	st.PluginsDirFound = found

	if found {
		if entries, err := os.ReadDir(pluginsDir); err == nil {
			for _, e := range entries {
				name := strings.ToLower(e.Name())
				if name == "scs-telemetry.dll" || name == "scs-telemetry-64.dll" || name == "libscs-telemetry.so" {
					st.TelemetryPluginOK = true
					break
				}
			}
		}
	}

	// Check if user placed scs-telemetry.dll right beside the .exe for 1-click install!
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), pluginFilename())
		if _, err := os.Stat(candidate); err == nil {
			st.BundledDLLPresent = true
			st.BundledDLLPath = candidate
		}
	}

	st.ModDir = detectATSModDir()
	if st.ModDir != "" {
		modPath := filepath.Join(st.ModDir, companionModFilename)
		st.CompanionModPath = modPath
		if _, err := os.Stat(modPath); err == nil {
			st.CompanionModOK = true
		}
	}

	return st
}

var (
	rePatchDeveloper = regexp.MustCompile(`(?m)^(\s*uset\s+g_developer\s+)"[^"]*"`)
	rePatchConsole   = regexp.MustCompile(`(?m)^(\s*uset\s+g_console\s+)"[^"]*"`)
)

// PatchConfigText enables g_developer "1" and g_console "1" in ATS config.cfg content.
func PatchConfigText(content string) string {
	patchKey := func(text string, re *regexp.Regexp, key string) string {
		if re.MatchString(text) {
			return re.ReplaceAllString(text, `${1}"1"`)
		}
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		return text + fmt.Sprintf("uset %s \"1\"\n", key)
	}
	out := patchKey(content, rePatchDeveloper, "g_developer")
	out = patchKey(out, rePatchConsole, "g_console")
	return out
}

func EnableATSConsoleInConfig() error {
	cfgPath := detectATSConfigPath()
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return fmt.Errorf("could not find ATS config.cfg at %s (launch ATS once first)", cfgPath)
	}
	// Save a backup before modifying
	_ = os.WriteFile(cfgPath+".bak", data, 0644)
	patched := PatchConfigText(string(data))
	return os.WriteFile(cfgPath, []byte(patched), 0644)
}

func InstallBundledTelemetryPlugin() error {
	st := CheckATSSetup()
	if !st.PluginsDirFound {
		return errors.New("could not automatically locate your ATS Steam folder")
	}
	if !st.BundledDLLPresent {
		return fmt.Errorf("place %s in the same folder as this app, then click again", pluginFilename())
	}
	if err := os.MkdirAll(st.PluginsDir, 0755); err != nil {
		return err
	}
	src, err := os.Open(st.BundledDLLPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dstPath := filepath.Join(st.PluginsDir, pluginFilename())
	dst, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer dst.Close()

	_, err = io.Copy(dst, src)
	return err
}
