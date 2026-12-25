package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestATSProjectionSectors(t *testing.T) {
	laX, laZ := LatLonToATS(34.05, -118.24)
	if laX < -108000 || laX > -98000 || laZ < 12000 || laZ > 20000 {
		t.Fatalf("unexpected LA coords: (%f, %f)", laX, laZ)
	}
	lat, lon := ATSToLatLon(laX, laZ)
	if math.Abs(lat-34.05) > 0.01 || math.Abs(lon-(-118.24)) > 0.01 {
		t.Fatalf("LA roundtrip mismatch: (%f, %f)", lat, lon)
	}

	seaX, seaZ := LatLonToATS(47.61, -122.33)
	if seaX < -104000 || seaX > -95000 || seaZ < -68000 || seaZ > -58000 {
		t.Fatalf("unexpected Seattle coords: (%f, %f)", seaX, seaZ)
	}
}

func TestSixWeatherProfiles(t *testing.T) {
	profiles := DefaultWeatherProfiles()

	// Clear sky
	_, cat, _, w, sky := ClassifyWMO(0, 10, 0, true, profiles)
	if cat != "clear" || w != 0 || sky != 1 {
		t.Fatalf("clear mismatch: cat=%s w=%d sky=%d", cat, w, sky)
	}
	// Overcast
	_, cat, _, w, sky = ClassifyWMO(3, 90, 0, true, profiles)
	if cat != "overcast" || w != 0 || sky != 2 {
		t.Fatalf("overcast mismatch: cat=%s w=%d sky=%d", cat, w, sky)
	}
	// Fog
	_, cat, _, w, sky = ClassifyWMO(45, 80, 0, true, profiles)
	if cat != "fog" || w != 0 || sky != 3 {
		t.Fatalf("fog mismatch: cat=%s w=%d sky=%d", cat, w, sky)
	}
	// Light/moderate rain
	_, cat, _, w, sky = ClassifyWMO(61, 90, 1.5, true, profiles)
	if cat != "rain" || w != 1 || sky != 1 {
		t.Fatalf("rain mismatch: cat=%s w=%d sky=%d", cat, w, sky)
	}
	// Snow / flurries
	_, cat, _, w, sky = ClassifyWMO(71, 95, 1.0, true, profiles)
	if cat != "snow" || w != 1 || sky != 1 {
		t.Fatalf("snow mismatch: cat=%s w=%d sky=%d", cat, w, sky)
	}
	// Heavy storm
	_, cat, _, w, sky = ClassifyWMO(95, 100, 8.0, true, profiles)
	if cat != "storm" || w != 1 || sky != 3 {
		t.Fatalf("storm mismatch: cat=%s w=%d sky=%d", cat, w, sky)
	}
}

func TestControllerSkyboxCommands(t *testing.T) {
	ctrl := NewSyncController()
	now := time.Now()

	// First transition into Fog should lock vanilla rain + set weather 0 + skybox 3
	cmds := ctrl.PlanWeatherCommands("fog", 0, 3, true, true, false, 2*time.Minute, now, false)
	if len(cmds) != 3 || cmds[0] != "g_bad_weather_factor 0" || cmds[1] != "g_set_weather 0 i" || cmds[2] != "g_set_skybox 3" {
		t.Fatalf("unexpected initial fog commands: %v", cmds)
	}
	ctrl.MarkWeatherApplied("fog", 0, 3, true, now)

	// Transition from Fog (0/3) to Overcast (0/2) after cooldown should only switch skybox!
	cmds2 := ctrl.PlanWeatherCommands("overcast", 0, 2, true, true, false, 2*time.Minute, now.Add(3*time.Minute), false)
	if len(cmds2) != 1 || cmds2[0] != "g_set_skybox 2" {
		t.Fatalf("expected only skybox change from fog to overcast, got: %v", cmds2)
	}

	// Instant test transition into Heavy Storm should set g_bad_weather_factor 1 + g_set_weather 1 f + g_set_skybox 3
	cmds3 := ctrl.PlanWeatherCommands("storm", 1, 3, true, true, true, 0, now.Add(4*time.Minute), true)
	if len(cmds3) != 3 || cmds3[0] != "g_bad_weather_factor 1" || cmds3[1] != "g_set_weather 1 f" || cmds3[2] != "g_set_skybox 3" {
		t.Fatalf("expected instant storm commands with persistence factor 1, got: %v", cmds3)
	}

	// Gradual automatic transition into Snow/Rain should send g_bad_weather_factor 1 + g_set_weather 1 i (no conflicting g_set_skybox!)
	ctrl.MarkWeatherApplied("overcast", 0, 2, true, now)
	cmds4 := ctrl.PlanWeatherCommands("snow", 1, 2, true, true, false, 2*time.Minute, now.Add(5*time.Minute), false)
	if len(cmds4) != 2 || cmds4[0] != "g_bad_weather_factor 1" || cmds4[1] != "g_set_weather 1 i" {
		t.Fatalf("expected gradual snow with persistence factor 1 and no skybox override, got: %v", cmds4)
	}
	ctrl.MarkWeatherApplied("snow", 1, 2, true, now.Add(5*time.Minute))

	// Transition back OUT of Snow into Clear must drop g_bad_weather_factor to 0 and use 'f' before skybox so snow stops cleanly!
	cmds5 := ctrl.PlanWeatherCommands("clear", 0, 1, true, true, false, 2*time.Minute, now.Add(8*time.Minute), false)
	if len(cmds5) != 3 || cmds5[0] != "g_bad_weather_factor 0" || cmds5[1] != "g_set_weather 0 f" || cmds5[2] != "g_set_skybox 1" {
		t.Fatalf("expected snow->clear transition to reset g_bad_weather_factor to 0 and stop snow cleanly with 'f', got: %v", cmds5)
	}
}

func TestCompanionSCSArchive(t *testing.T) {
	opts := DefaultCompanionModOptions(time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	data, err := BuildCompanionSCSBytes(opts)
	if err != nil {
		t.Fatalf("BuildCompanionSCSBytes failed: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("invalid zip/.scs archive: %v", err)
	}

	found := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		found[f.Name] = string(b)
	}

	if !strings.Contains(found["manifest.sii"], `category[]: "weather_setup"`) ||
		!strings.Contains(found["manifest.sii"], `mp_mod_optional: true`) {
		t.Fatalf("manifest.sii missing required Convoy/category fields: %s", found["manifest.sii"])
	}
	if !strings.Contains(found["def/env_data.sii"], "day_in_year: 346") ||
		!strings.Contains(found["def/env_data.sii"], "thunderstorm_probability: 0.70") {
		t.Fatalf("env_data.sii unexpected content: %s", found["def/env_data.sii"])
	}
}

func TestParseSCSTelemetryBytes(t *testing.T) {
	buf := make([]byte, 4400)
	buf[0] = 1
	buf[4] = 0
	binary.LittleEndian.PutUint64(buf[24:32], 123456789)
	binary.LittleEndian.PutUint32(buf[52:56], 2)
	binary.LittleEndian.PutUint32(buf[64:68], 905)
	binary.LittleEndian.PutUint64(buf[2200:2208], math.Float64bits(-99671.4))
	binary.LittleEndian.PutUint64(buf[2208:2216], math.Float64bits(42.5))
	binary.LittleEndian.PutUint64(buf[2216:2224], math.Float64bits(-63054.2))
	buf[4300] = 1 // special_b.onJob = true

	f := ParseSCSTelemetryBytes(buf)
	if !f.Connected || f.Paused || !f.OnJob || f.GameID != 2 || f.GameTimeMinutes != 905 || f.RenderTime != 123456789 {
		t.Fatalf("unexpected header/job parse: %+v", f)
	}
	if math.Abs(f.X-(-99671.4)) > 0.001 || math.Abs(f.Z-(-63054.2)) > 0.001 {
		t.Fatalf("unexpected coords parse: (%f, %f)", f.X, f.Z)
	}
}

func TestSafeTimeSyncNoWraparound(t *testing.T) {
	ctrl := NewSyncController()
	realTime := time.Date(2026, 12, 12, 14, 30, 0, 0, time.UTC)

	if cmd := ctrl.PlanTimeCommand("continuous_forward", realTime, 900, false, false); cmd != "" {
		t.Fatalf("expected wraparound to be blocked, got %q", cmd)
	}
	if cmd := ctrl.PlanTimeCommand("continuous_forward", realTime, 840, false, false); cmd != "g_set_time 14 30" {
		t.Fatalf("expected g_set_time 14 30, got %q", cmd)
	}
}

func TestBetweenJobsTimeSyncLifecycle(t *testing.T) {
	ctrl := NewSyncController()
	realTime := time.Date(2026, 12, 13, 19, 30, 0, 0, time.UTC)

	// 1. Session starts off-job with ATS clock at 10:00 (600 min) -> syncs once!
	if cmd := ctrl.PlanTimeCommand("between_jobs", realTime, 600, false, false); cmd != "g_set_time 19 30" {
		t.Fatalf("expected startup off-job sync, got %q", cmd)
	}
	ctrl.MarkTimeApplied()

	// 2. Still off-job -> must NOT spam time sync again.
	if cmd := ctrl.PlanTimeCommand("between_jobs", realTime, 1170, false, false); cmd != "" {
		t.Fatalf("expected no duplicate sync while still off-job, got %q", cmd)
	}

	// 3. Player starts a delivery and sleeps +10 hours (ATS clock is now 05:30 = 330 min) -> MUST NOT sync while onJob!
	if cmd := ctrl.PlanTimeCommand("between_jobs", realTime, 330, true, false); cmd != "" {
		t.Fatalf("expected time sync locked off during active delivery, got %q", cmd)
	}

	// 4. Player finishes delivery (onJob becomes false, ATS clock is still 05:30) -> auto-resyncs!
	if cmd := ctrl.PlanTimeCommand("between_jobs", realTime, 330, false, false); cmd != "g_set_time 19 30" {
		t.Fatalf("expected post-delivery auto-resync, got %q", cmd)
	}
	ctrl.MarkTimeApplied()

	// 5. Already synced after delivery -> does not repeat.
	if cmd := ctrl.PlanTimeCommand("between_jobs", realTime, 1170, false, false); cmd != "" {
		t.Fatalf("expected no repeat after post-delivery sync, got %q", cmd)
	}
}

func TestPatchConfigText(t *testing.T) {
	orig := "uset g_developer \"0\"\nuset g_console \"0\"\nuset g_traffic \"1.0\"\n"
	patched := PatchConfigText(orig)
	if !strings.Contains(patched, `uset g_developer "1"`) || !strings.Contains(patched, `uset g_console "1"`) {
		t.Fatalf("config patch failed:\n%s", patched)
	}
	if !strings.Contains(patched, `uset g_traffic "1.0"`) {
		t.Fatalf("unrelated setting altered:\n%s", patched)
	}
}

func TestBuildATSExecScript(t *testing.T) {
	script := BuildATSExecScript("Heavy Storm (55F)", []string{"g_set_weather 1 f", "g_set_skybox 3"})
	if !strings.Contains(script, `echo "[ATSLiveWeather] Heavy Storm (55F)"`) {
		t.Fatalf("missing header echo:\n%s", script)
	}
	if !strings.Contains(script, `echo "[ATSLiveWeather] > g_set_weather 1 f"`) ||
		!strings.Contains(script, "g_set_weather 1 f\n") ||
		!strings.Contains(script, "g_set_skybox 3\n") {
		t.Fatalf("missing command echo or body:\n%s", script)
	}
}

func TestVersionComparisonAndNotes(t *testing.T) {
	if !IsVersionNewer("v2.3", "v2.4") {
		t.Fatal("expected v2.4 > v2.3")
	}
	if !IsVersionNewer("v2.9", "v2.10") {
		t.Fatal("expected v2.10 > v2.9")
	}
	if !IsVersionNewer("v2.3", "v2.3.1") {
		t.Fatal("expected v2.3.1 > v2.3")
	}
	if IsVersionNewer("v2.3", "v2.3") {
		t.Fatal("expected v2.3 == v2.3")
	}
	if IsVersionNewer("v2.3", "v2.2") {
		t.Fatal("expected v2.2 < v2.3")
	}

	cleaned := CleanReleaseNotes("## What's New\n- **Auto Updates** with `GitHub` link\n", 200)
	if strings.Contains(cleaned, "##") || strings.Contains(cleaned, "**") || strings.Contains(cleaned, "`") {
		t.Fatalf("markdown not cleaned properly: %q", cleaned)
	}
}

func TestClassifyNWSCondition(t *testing.T) {
	profiles := DefaultWeatherProfiles()

	// Light snow flurries (e.g., Sandpoint, ID KSZT) must map to dedicated snow profile -> weather 1!
	_, cat, _, w, _ := ClassifyNWSCondition("Light Snow Flurries", nil, nil, nil, "", true, profiles)
	if cat != "snow" || w != 1 {
		t.Fatalf("expected snow flurries to trigger snow profile (weather 1), got cat=%s w=%d", cat, w)
	}

	// PresentWeather METAR tag with snow even when textDescription is generic
	_, cat, _, w, _ = ClassifyNWSCondition("Overcast", []nwsPresentWeather{{Intensity: "light", Weather: "snow"}}, nil, nil, "", true, profiles)
	if cat != "snow" || w != 1 {
		t.Fatalf("expected METAR snow presentWeather to trigger snow profile, got cat=%s w=%d", cat, w)
	}

	// Raw METAR fallback when NWS JSON textDescription & cloudLayers are blank during MADIS lag!
	desc, cat, _, w, _ := ClassifyNWSCondition("", nil, nil, nil, "KSZT 192055Z AUTO 18007KT 4SM -SN BR OVC012 02/01 A2978 RMK AO2", true, profiles)
	if cat != "snow" || w != 1 || desc != "Light Snow" {
		t.Fatalf("expected raw METAR -SN to trigger snow profile (Light Snow), got desc=%q cat=%s w=%d", desc, cat, w)
	}

	// Raw METAR remarks (RMK) must NOT trigger false rain/thunder (e.g. RAB15 = rain began 15m ago, TSNO = no thunder sensor)
	_, cat, _, w, sky := ClassifyNWSCondition("", nil, nil, nil, "KSZT 192055Z AUTO 23005KT 10SM OVC023 05/02 A2992 RMK AO2 TSNO RAB15", true, profiles)
	if cat != "overcast" || w != 0 || sky != 2 {
		t.Fatalf("expected OVC023 ignoring RMK to classify as overcast, got cat=%s w=%d sky=%d", cat, w, sky)
	}

	// Heavy thunderstorm -> storm profile (weather 1, skybox 3)
	_, cat, _, w, sky = ClassifyNWSCondition("Thunderstorm Heavy Rain", nil, nil, nil, "", true, profiles)
	if cat != "storm" || w != 1 || sky != 3 {
		t.Fatalf("expected storm profile, got cat=%s w=%d sky=%d", cat, w, sky)
	}

	// Low visibility fog
	vis := 1200.0
	_, cat, _, w, sky = ClassifyNWSCondition("Mist", nil, nil, &vis, "", true, profiles)
	if cat != "fog" || w != 0 || sky != 3 {
		t.Fatalf("expected fog profile, got cat=%s w=%d sky=%d", cat, w, sky)
	}

	// Fair / clear
	_, cat, _, w, sky = ClassifyNWSCondition("Fair", nil, []nwsCloudLayer{{Amount: "CLR"}}, nil, "", true, profiles)
	if cat != "clear" || w != 0 || sky != 1 {
		t.Fatalf("expected clear profile, got cat=%s w=%d sky=%d", cat, w, sky)
	}
}

func TestNWSStationFilteringAndLocation(t *testing.T) {
	// Real 4-letter US ICAO airports must pass
	for _, id := range []string{"KSZT", "KCOE", "KGEG", "PANC", "PHNL"} {
		if !isUSICAOAirport(id) {
			t.Fatalf("expected %s to be recognized as a US ICAO airport", id)
		}
	}
	// 5-char RAWS/hydro/CWOP mountain sensors must be filtered out of Tier 1
	for _, id := range []string{"PRSI1", "SCBI1", "BMTI1", "E1234", "FW4921", "65S", "S66"} {
		if isUSICAOAirport(id) {
			t.Fatalf("expected non-ICAO station %s to NOT be Tier-1 airport", id)
		}
	}

	// Temperature-only mountain sensor (no textDescription, no cloudLayers, no presentWeather, no rawMessage) must be rejected!
	var tempOnly nwsObservationResp
	tVal := -4.4
	tempOnly.Properties.Temperature = nwsQuantity{UnitCode: "wmoUnit:degC", Value: &tVal}
	if hasSkyOrWeatherData(&tempOnly) {
		t.Fatal("expected temperature-only sensor without sky/weather data to be rejected")
	}

	// Airport with raw METAR CLR IS accepted
	var clearAirport nwsObservationResp
	clearAirport.Properties.RawMessage = "KSZT 192055Z AUTO 00000KT 10SM CLR 03/01 A3002"
	if !hasSkyOrWeatherData(&clearAirport) {
		t.Fatal("expected airport with METAR CLR to be accepted")
	}

	// Stale observation (>3h old) must be rejected
	now := time.Date(2026, 12, 19, 21, 30, 0, 0, time.UTC)
	if isFreshObservation("2026-12-19T15:00:00+00:00", now, 3*time.Hour) {
		t.Fatal("expected 6.5h old observation to be rejected as stale")
	}
	if !isFreshObservation("2026-12-19T20:55:00+00:00", now, 3*time.Hour) {
		t.Fatal("expected 35m old observation to be fresh")
	}

	// Location name uses reporting airport's city cleanly
	loc := formatNWSLocationName("Coolin", "ID", "KSZT", "Sandpoint, Sandpoint Airport")
	if loc != "Sandpoint (KSZT)" {
		t.Fatalf("unexpected location name: %q", loc)
	}
	locSame := formatNWSLocationName("Sandpoint", "ID", "KSZT", "Sandpoint, Sandpoint Airport")
	if locSame != "Sandpoint, ID (KSZT)" {
		t.Fatalf("unexpected same-city location name: %q", locSame)
	}
}

func TestAutomaticSlipperySnowHandling(t *testing.T) {
	// 1. Parse player's dry baseline from ATS config_local.cfg
	cfg := "uset g_brake_intensity \"0.60\"\nuset g_truck_stability \"0.40\"\nuset g_trailer_stability \"0.30\"\n"
	base := ParseATSHandlingConfig(cfg)
	if !base.Detected || math.Abs(base.BrakeIntensity-0.60) > 0.001 || math.Abs(base.TruckStability-0.40) > 0.001 || math.Abs(base.TrailerStability-0.30) > 0.001 {
		t.Fatalf("unexpected parsed baseline: %+v", base)
	}

	// 2. Ice/snow condition detection
	if !IsIcyWeather("snow", 34.0) {
		t.Fatal("expected snow category to trigger icy handling")
	}
	if !IsIcyWeather("rain", 32.0) {
		t.Fatal("expected freezing rain (<=33F) to trigger icy handling")
	}
	if IsIcyWeather("rain", 45.0) || IsIcyWeather("clear", 15.0) {
		t.Fatal("expected warm rain or dry cold clear sky NOT to trigger icy handling")
	}

	ctrl := NewSyncController()

	// 3. Starting in dry weather with wasIcyOnDisk=false must NOT touch player's sliders
	cmds, icy := ctrl.PlanHandlingCommands(true, false, false, base)
	if len(cmds) != 0 || icy {
		t.Fatalf("expected no commands on normal dry startup, got %v (icy=%v)", cmds, icy)
	}

	// 4. Driving into snow scales down brake & stability proportionally
	cmds, icy = ctrl.PlanHandlingCommands(true, true, false, base)
	if !icy || len(cmds) != 3 || cmds[0] != "g_brake_intensity 0.33" || cmds[1] != "g_truck_stability 0.20" || cmds[2] != "g_trailer_stability 0.14" {
		t.Fatalf("unexpected snow handling commands: %v (icy=%v)", cmds, icy)
	}
	ctrl.MarkHandlingApplied(true)

	// 5. Already icy -> no duplicate commands
	cmds, _ = ctrl.PlanHandlingCommands(true, true, true, base)
	if len(cmds) != 0 {
		t.Fatalf("expected no duplicate icy commands, got %v", cmds)
	}

	// 6. Driving back into dry weather restores exact dry baseline
	cmds, icy = ctrl.PlanHandlingCommands(true, false, true, base)
	if icy || len(cmds) != 3 || cmds[0] != "g_brake_intensity 0.60" || cmds[1] != "g_truck_stability 0.40" || cmds[2] != "g_trailer_stability 0.30" {
		t.Fatalf("unexpected dry restore commands: %v (icy=%v)", cmds, icy)
	}

	// 7. Quit-during-snowstorm recovery: fresh session starts in dry weather with wasIcyOnDisk=true -> restores dry!
	freshCtrl := NewSyncController()
	cmds, icy = freshCtrl.PlanHandlingCommands(true, false, true, base)
	if icy || len(cmds) != 3 || cmds[0] != "g_brake_intensity 0.60" {
		t.Fatalf("expected crash/exit recovery dry restore, got %v", cmds)
	}
}

func TestTabletQRCodeAndLANServer(t *testing.T) {
	url := "http://192.168.1.50:8766/tablet"
	grid, err := EncodeQRMatrix(url)
	if err != nil {
		t.Fatalf("EncodeQRMatrix failed: %v", err)
	}
	n := len(grid)
	// 31 bytes fits in Version 3 (29x29) at EC Level M (capacity 44 bytes)
	if n != 29 {
		t.Fatalf("expected 29x29 Version 3 QR for %d-byte URL, got %dx%d", len(url), n, n)
	}
	// Verify top-left finder center (3,3) is dark and dark module (8, n-8) is dark
	if !grid[3][3] || !grid[n-8][8] {
		t.Fatalf("QR finder/dark-module sanity check failed")
	}

	svg, err := RenderQRSVG(url)
	if err != nil || !strings.HasPrefix(svg, "<svg ") || !strings.Contains(svg, `viewBox="0 0 37 37"`) {
		t.Fatalf("unexpected QR SVG output: err=%v len=%d", err, len(svg))
	}

	// Verify LANServerManager Info returns clean URLs even when disabled (0% LAN sockets opened)
	mgr := NewLANServerManager(nil)
	info := mgr.Info(false, "http://127.0.0.1:48270")
	if info.Running || info.LocalURL != "http://127.0.0.1:48270/tablet" {
		t.Fatalf("unexpected disabled tablet info: %+v", info)
	}
}

func TestSecureTunnelTokenGuardAndHTTPSQR(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	tm := NewTunnelManager(okHandler, nil)
	tok, err := generatePairToken()
	if err != nil || len(tok) < 22 {
		t.Fatalf("expected 128-bit token (>=22 chars), got %q err=%v", tok, err)
	}
	tm.token = tok
	guarded := tm.WrapWithTokenGuard(okHandler)

	// 1. Missing token -> 403 Forbidden
	rec := httptest.NewRecorder()
	guarded.ServeHTTP(rec, httptest.NewRequest("GET", "/tablet", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", rec.Code)
	}

	// 2. Wrong token -> 403 Forbidden
	rec = httptest.NewRecorder()
	guarded.ServeHTTP(rec, httptest.NewRequest("GET", "/tablet?k=wrongtoken1234567890", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 with wrong token, got %d", rec.Code)
	}

	// 3. Valid ?k= token -> 200 OK + HttpOnly Secure cookie set
	rec = httptest.NewRecorder()
	guarded.ServeHTTP(rec, httptest.NewRequest("GET", "/tablet?k="+tm.token, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid ?k= token, got %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), pairCookieName+"="+tm.token) {
		t.Fatalf("expected HttpOnly pairing cookie to be set, got %q", rec.Header().Get("Set-Cookie"))
	}

	// 4. Valid X-ATS-Pair header -> 200 OK
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/status", nil)
	req.Header.Set("X-ATS-Pair", tm.token)
	guarded.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid X-ATS-Pair header, got %d", rec.Code)
	}

	// 5. Public PWA icon works without token
	rec = httptest.NewRecorder()
	guarded.ServeHTTP(rec, httptest.NewRequest("GET", "/icon.svg", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /icon.svg, got %d", rec.Code)
	}

	// 6. Full Cloudflare Quick Tunnel HTTPS URL + 20-char token encodes cleanly into QR SVG!
	pairURL := "https://bright-mountain-highway-truck.trycloudflare.com/tablet?k=" + tm.token
	svg, err := RenderQRSVG(pairURL)
	if err != nil || !strings.HasPrefix(svg, "<svg ") {
		t.Fatalf("expected valid QR SVG for %d-char tunnel URL, got err=%v", len(pairURL), err)
	}
}

func TestFastTravelGraceAndActionFeedback(t *testing.T) {
	// 1. Shortened exec command eliminates hazardous cab keys (t=trailer, l=lights, w=throttle, s=brake, a=steer, _=shift)
	if atsExecConsoleCommand != "exec /home/0.cfg" {
		t.Fatalf("unexpected exec console command: %q", atsExecConsoleCommand)
	}
	for _, ch := range []string{"t", "l", "w", "s", "a", "_"} {
		if strings.Contains(atsExecConsoleCommand, ch) {
			t.Fatalf("exec command %q should not contain hazardous cab key %q", atsExecConsoleCommand, ch)
		}
	}

	// 2. Fast travel (>= 200 m/s teleport) triggers 12-second scene-load grace period
	app := newAppState(false, true)
	app.settings.LiveKeys = true
	t0 := time.Date(2026, 12, 23, 21, 0, 0, 0, time.UTC)
	app.updateMotionLocked(TelemetryFrame{Connected: true, Paused: false, X: 0, Z: 0}, false, t0)
	app.updateMotionLocked(TelemetryFrame{Connected: true, Paused: false, X: 50000, Z: 25000}, false, t0.Add(1*time.Second))

	if app.fastTraveledAt.IsZero() {
		t.Fatal("expected fastTraveledAt to be set on fast travel teleport")
	}
	if !app.inSceneLoadGraceLocked(false, t0.Add(6*time.Second)) {
		t.Fatal("expected scene-load grace to stay active 6s after fast travel")
	}
	if app.inSceneLoadGraceLocked(false, t0.Add(14*time.Second)) {
		t.Fatal("expected scene-load grace to expire 14s after fast travel")
	}

	// 3. TriggerForceWeather returns immediate clear ActionResult without blocking
	app.settings.LiveKeys = false
	res := app.TriggerForceWeather()
	if res.OK || res.State != "dry_run" || !strings.Contains(res.Message, "Live Control is OFF") {
		t.Fatalf("unexpected dry_run action result: %+v", res)
	}

	app.settings.LiveKeys = true
	app.telemetry = TelemetryFrame{Connected: true, Paused: true}
	app.weather = OfflineSampleWeather(40.19, -92.58, app.settings.WeatherProfiles)
	res = app.TriggerForceWeather()
	if !res.OK || res.State != "queued" || len(app.pendingManual) == 0 {
		t.Fatalf("expected paused TriggerForceWeather to queue immediately, got %+v", res)
	}
}

func TestCargoTelemetryAndRouteDisambiguation(t *testing.T) {
	buf := make([]byte, 4400)
	buf[0] = 1                                                    // sdkActive
	binary.LittleEndian.PutUint32(buf[748:752], math.Float32bits(20000.0))  // cargoMass = 20,000 kg (~44,092 lbs)
	binary.LittleEndian.PutUint32(buf[1060:1064], math.Float32bits(160934.4)) // routeDistance = 100.0 mi
	binary.LittleEndian.PutUint32(buf[1064:1068], math.Float32bits(7200.0)) // routeTime = 2h
	binary.LittleEndian.PutUint32(buf[1068:1072], math.Float32bits(29.0576)) // speedLimit = 65 mph
	copy(buf[2620:], "Excavator\x00")
	copy(buf[2748:], "Denver\x00")
	copy(buf[2876:], "Wallbert\x00")
	copy(buf[3004:], "Kansas City\x00")
	buf[4300] = 1 // onJob = true

	f := ParseSCSTelemetryBytes(buf)
	if !f.OnJob || f.CargoName != "Excavator" || f.CityDst != "Denver" || f.CompDst != "Wallbert" || f.CitySrc != "Kansas City" {
		t.Fatalf("unexpected cargo strings parse: %+v", f)
	}
	if f.CargoWeightLbs < 44000 || f.CargoWeightLbs > 44200 {
		t.Fatalf("expected ~44092 lbs, got %d", f.CargoWeightLbs)
	}
	if math.Abs(f.RouteDistMiles-100.0) > 0.2 || f.SpeedLimitMph != 65 {
		t.Fatalf("unexpected route/speed parse: dist=%.1f spd=%d", f.RouteDistMiles, f.SpeedLimitMph)
	}

	// Off-job clears stale cargo/destination strings
	buf[4300] = 0
	fOff := ParseSCSTelemetryBytes(buf)
	if fOff.CargoName != "" || fOff.CityDst != "" || fOff.CargoWeightLbs != 0 {
		t.Fatalf("expected off-job telemetry to clear stale cargo info, got %+v", fOff)
	}

	// Disambiguate Springfield (MO vs IL vs OR) from Kansas City with ~270 km ATS road distance
	cands := []geoCandidate{
		{Lat: 44.0462, Lon: -123.0220, StateCode: "OR"}, // ~2400 km away
		{Lat: 39.7817, Lon: -89.6501, StateCode: "IL"},  // ~430 km away
		{Lat: 37.2090, Lon: -93.2923, StateCode: "MO"},  // ~235 km away (~270/1.18 = 229 km!)
	}
	best, ok := SelectBestDestinationCandidate(cands, 39.0997, -94.5786, 270.0)
	if !ok || best.StateCode != "MO" {
		t.Fatalf("expected Springfield, MO to win proximity match, got %+v", best)
	}

	// DownsampleRoutePoints preserves exact start & end
	raw := make([][2]float64, 500)
	for i := range raw {
		raw[i] = [2]float64{35.0 + float64(i)*0.01, -100.0}
	}
	ds := DownsampleRoutePoints(raw, 100)
	if len(ds) != 100 || ds[0] != raw[0] || ds[len(ds)-1] != raw[len(raw)-1] {
		t.Fatalf("unexpected downsampled route: len=%d", len(ds))
	}
}

func TestFreezingUnknownPrecipUpgradesToSnow(t *testing.T) {
	profiles := DefaultWeatherProfiles()

	// Automated station in Iowa reporting UP (Unknown Precipitation) at 18°F must become Snow, not Rain!
	_, cat, icon, w, sky := ClassifyNWSCondition("Unknown Precipitation and Fog/Mist", nil, nil, nil, "KIIB 241755Z AUTO 32009KT 2SM UP BR OVC008 M08/M09 A3010", true, profiles)
	cat, icon, w, sky = UpgradeFreezingPrecip(cat, icon, w, sky, 18.0, profiles)
	if cat != "snow" || w != 1 || icon != "🌨️" {
		t.Fatalf("expected 18F UP to upgrade to snow, got cat=%s icon=%s w=%d sky=%d", cat, icon, w, sky)
	}

	// Same UP at 45°F stays rain!
	catWarm, _, _, _ := UpgradeFreezingPrecip("rain", "🌧️", 1, 1, 45.0, profiles)
	if catWarm != "rain" {
		t.Fatalf("expected 45F rain to remain rain, got %s", catWarm)
	}
}

func TestCBRadioDSPAndMessageFormatting(t *testing.T) {
	// 1. Distinct persona formatting strips station code cleanly and adds icy warning
	msg := FormatCBMessage("weather", "dispatcher", "Des Moines (KDSM)", "Light Snow", "", 21.4, true, 0)
	if !strings.Contains(msg, "Dispatch") || !strings.Contains(msg, "Des Moines") || strings.Contains(msg, "KDSM") || !strings.Contains(msg, "icy road") {
		t.Fatalf("unexpected dispatcher CB message: %q", msg)
	}
	msgTrucker := FormatCBMessage("weather", "trucker", "Des Moines (KDSM)", "Light Snow", "", 21.4, false, 0)
	if !strings.Contains(msgTrucker, "Breaker one nine") || !strings.Contains(msgTrucker, "shiny side up") {
		t.Fatalf("unexpected trucker CB message: %q", msgTrucker)
	}
	msgMile := FormatCBMessage("milestone", "trucker", "Greeley", "Overcast", "Denver", 32.0, false, 50)
	if !strings.Contains(msgMile, "50 miles") || !strings.Contains(msgMile, "Denver") {
		t.Fatalf("unexpected milestone CB message: %q", msgMile)
	}

	// 2. Neural voice catalog contains distinct HD/natural US/UK/Scottish male & female voices
	//    and upgrades legacy v2.8.7 IDs seamlessly
	voices := ListNeuralVoices()
	if len(voices) < 9 {
		t.Fatalf("expected at least 9 curated neural voices, got %d", len(voices))
	}
	vRyan, ok := FindNeuralVoice("ryan")
	if !ok || vRyan.ID != "ryan_hq" {
		t.Fatalf("expected legacy 'ryan' to upgrade to 'ryan_hq', got %+v ok=%v", vRyan, ok)
	}
	vAlan, ok := FindNeuralVoice("alan")
	if !ok || vAlan.Accent != "UK" || vAlan.Gender != "Male" {
		t.Fatalf("unexpected Alan voice lookup: %+v ok=%v", vAlan, ok)
	}

	// 2b. Custom drop-in Piper .onnx + .onnx.json scanner discovers extra user voices cleanly
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "highway_patrol_dispatch.onnx"), make([]byte, 128*1024), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "highway_patrol_dispatch.onnx.json"), []byte(`{"audio":{"sample_rate":22050}}`), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "incomplete_no_json.onnx"), make([]byte, 128*1024), 0644)
	customs := ScanCustomVoicesInDir(tmpDir)
	if len(customs) != 1 || customs[0].ID != "custom:highway_patrol_dispatch" {
		t.Fatalf("expected 1 valid custom voice, got %+v", customs)
	}
	vCustom, ok := FindNeuralVoice(customs[0].ID)
	if !ok || vCustom.ID != "custom:highway_patrol_dispatch" {
		t.Fatalf("expected FindNeuralVoice to resolve custom voice, got %+v ok=%v", vCustom, ok)
	}

	// 3. Pure-Go CB Radio bandpass + pitch shift + PTT squelch + roger beep DSP outputs valid PCM16 WAV
	sr := 22050
	rawSamples := make([]float64, sr/2) // 0.5s sine tone voice surrogate
	for i := range rawSamples {
		rawSamples[i] = 0.5 * math.Sin(2.0*math.Pi*600.0*float64(i)/float64(sr))
	}
	rawWAV := encodeMonoPCM16WAV(rawSamples, sr)

	outWAV, err := ApplyCBRadioDSP(rawWAV, true, "normal")
	if err != nil {
		t.Fatalf("ApplyCBRadioDSP normal failed: %v", err)
	}
	if len(outWAV) <= len(rawWAV) {
		t.Fatalf("expected CB DSP WAV (with squelch + roger beep) to be longer than raw WAV (%d <= %d)", len(outWAV), len(rawWAV))
	}
	deepWAV, err := ApplyCBRadioDSP(rawWAV, true, "deep")
	if err != nil || len(deepWAV) <= len(outWAV) {
		t.Fatalf("expected deep pitch shift to produce longer WAV: err=%v deep=%d norm=%d", err, len(deepWAV), len(outWAV))
	}
	parsed, outSR, err := parsePCM16WAV(deepWAV)
	if err != nil || outSR != sr || len(parsed) < len(rawSamples) {
		t.Fatalf("CB DSP output WAV did not parse cleanly: err=%v sr=%d len=%d", err, outSR, len(parsed))
	}
}

func TestTruckVitalsDeliveryBufferAndAlerts(t *testing.T) {
	// 1. Decode live truck vitals (fuel, range, MPG, cruise, air brakes, health, delivery buffer)
	buf := make([]byte, 4400)
	buf[0] = 1                                                              // sdkActive
	binary.LittleEndian.PutUint32(buf[64:68], 1000)                         // gameTime = 1000 min
	binary.LittleEndian.PutUint32(buf[88:92], 1240)                         // delivery deadline = 1240 min (+240m remaining)
	binary.LittleEndian.PutUint32(buf[704:708], math.Float32bits(908.5))    // fuelCapacity = ~240 gal
	binary.LittleEndian.PutUint32(buf[948:952], math.Float32bits(29.0576))  // speed = 65 mph
	binary.LittleEndian.PutUint32(buf[988:992], math.Float32bits(29.0576))  // cruise = 65 mph
	binary.LittleEndian.PutUint32(buf[992:996], math.Float32bits(118.4))    // airPressure = 118 PSI
	binary.LittleEndian.PutUint32(buf[1000:1004], math.Float32bits(454.25)) // fuel = ~120 gal (50%)
	binary.LittleEndian.PutUint32(buf[1004:1008], math.Float32bits(0.345))  // ~6.8 MPG (L/km)
	binary.LittleEndian.PutUint32(buf[1008:1012], math.Float32bits(804.67)) // fuelRange = 500 mi (km)
	binary.LittleEndian.PutUint32(buf[1036:1040], math.Float32bits(0.06))   // 6% engine wear -> 94% health
	binary.LittleEndian.PutUint32(buf[1064:1068], math.Float32bits(7200.0)) // routeTime = 120m -> buffer = +120m
	buf[4300] = 1                                                           // onJob = true

	f := ParseSCSTelemetryBytes(buf)
	if f.CruiseMph != 65 || f.AirPressurePSI != 118 || f.FuelPct != 50 || f.FuelRangeMiles != 500 || f.TruckHealthPct != 94 {
		t.Fatalf("unexpected truck vitals parse: %+v", f)
	}
	if math.Abs(f.SpeedMph-65.0) > 0.2 || f.FuelMPG < 6.5 || f.FuelMPG > 7.1 {
		t.Fatalf("unexpected speed/MPG parse: speed=%.1f mpg=%.2f", f.SpeedMph, f.FuelMPG)
	}
	if !f.HasDeliveryBuffer || f.DeliveryBufferMin != 120 {
		t.Fatalf("expected +120m delivery buffer, got has=%v min=%d", f.HasDeliveryBuffer, f.DeliveryBufferMin)
	}

	// World of Trucks External Contract has deliveryTimeAbs == 0 -> must hide delivery buffer cleanly
	binary.LittleEndian.PutUint32(buf[88:92], 0)
	fWot := ParseSCSTelemetryBytes(buf)
	if fWot.HasDeliveryBuffer {
		t.Fatalf("expected WoT zero deliveryTimeAbs to hide delivery buffer, got %+v", fWot)
	}

	// 2. State-Line & NOAA Alert CB Radio callout formatting + US state lookup
	if USStateFullName("MT") != "Montana" || USStateFullName("co") != "Colorado" {
		t.Fatalf("unexpected USStateFullName lookup: MT=%q CO=%q", USStateFullName("MT"), USStateFullName("co"))
	}
	stateMsg := FormatCBMessage("state_line", "trucker", "Denver (KDEN)", "Light Snow", "CO", 24.0, true, 0)
	if !strings.Contains(stateMsg, "Welcome to Colorado") || !strings.Contains(stateMsg, "Denver") || !strings.Contains(stateMsg, "24 degrees") {
		t.Fatalf("unexpected state_line CB message: %q", stateMsg)
	}
	alertMsg := FormatCBMessage("alert", "storm", "Cheyenne (KCYS)", "Windy", "High-Profile Crosswind Advisory", 28.0, false, 0)
	if !strings.Contains(alertMsg, "priority alert") || !strings.Contains(alertMsg, "High-Profile Crosswind Advisory") || strings.Contains(alertMsg, "KCYS") {
		t.Fatalf("unexpected alert CB message: %q", alertMsg)
	}

	// 3. Speech sanitizer & merged fast-travel callout (prevents Piper VITS vowel stretching & 3x repeats)
	sanitized := SanitizeSpeechText("Missoula, MT — Fog/Mist")
	if !strings.Contains(sanitized, "Montana") || strings.Contains(sanitized, "/") {
		t.Fatalf("unexpected SanitizeSpeechText output: %q", sanitized)
	}
	merged := FormatCombinedCBMessage("trucker", "Missoula, MT (KMSO)", "Mostly Cloudy", "MT", "Winter Weather Advisory", 25.0, false)
	if !strings.Contains(merged, "Welcome to Montana") || !strings.Contains(merged, "Winter Weather Advisory") || !strings.Contains(merged, "25 degrees") || strings.Contains(merged, "KMSO") {
		t.Fatalf("unexpected FormatCombinedCBMessage output: %q", merged)
	}
}

func TestSecurityHardeningGuards(t *testing.T) {
	// 1. ValidateGitHubReleaseURL blocks non-HTTPS, UNC, javascript:, and foreign domains
	for _, bad := range []string{
		"javascript:alert(1)",
		"file:///C:/Windows/System32/calc.exe",
		`\\attacker\share\evil.exe`,
		"https://evil.com/n3rdyj/ats-live-weather/releases/latest",
		"http://github.com/n3rdyj/ats-live-weather/releases/latest",
	} {
		if got := ValidateGitHubReleaseURL(bad); got != GitHubReleasesPageURL {
			t.Fatalf("expected bad URL %q to fall back to safe default, got %q", bad, got)
		}
	}
	good := "https://github.com/n3rdyj/ats-live-weather/releases/tag/v2.8.11"
	if got := ValidateGitHubReleaseURL(good); got != good {
		t.Fatalf("expected valid release URL %q to pass, got %q", good, got)
	}

	// 2. BuildATSExecScript strips CR/LF newlines so untrusted text cannot inject extra console commands
	script := BuildATSExecScript("Storm\nquit", []string{"g_set_weather 1 f\nquit"})
	if strings.Contains(script, "\nquit") {
		t.Fatalf("expected newlines stripped from 0.cfg script, got:\n%s", script)
	}

	// 3. Localhost DNS-rebinding Host header check & POST/CSRF enforcement
	protected := wrapLocalhostSecurity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !requirePostJSON(w, r) {
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	// 3a. Non-loopback Host header (DNS rebinding) -> 403
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "http://evil.attacker:48270/api/settings", strings.NewReader(`{}`))
	req.Header.Set("X-ATS-UI", "1")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Host header, got %d", rec.Code)
	}

	// 3b. GET on mutating endpoint -> 405
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "http://127.0.0.1:48270/api/settings", nil)
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET on mutating endpoint, got %d", rec.Code)
	}

	// 3c. Cross-origin POST without X-ATS-UI -> 403
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "http://127.0.0.1:48270/api/settings", strings.NewReader(`{}`))
	req.Header.Set("Origin", "https://evil.example")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin CSRF POST, got %d", rec.Code)
	}

	// 3d. Legitimate same-origin POST with X-ATS-UI: 1 -> 200 OK
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "http://127.0.0.1:48270/api/settings", strings.NewReader(`{}`))
	req.Header.Set("X-ATS-UI", "1")
	req.Header.Set("Origin", "http://127.0.0.1:48270")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for legitimate same-origin POST, got %d", rec.Code)
	}
	if rec.Header().Get("Referrer-Policy") != "no-referrer" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected security headers to be set, got %v", rec.Header())
	}

	// 4. snapshotSettingsLocked clones WeatherProfiles map cleanly under concurrent reads/writes
	app := newAppState(false, true)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			app.mu.Lock()
			app.settings.WeatherProfiles["snow"] = WeatherProfileRule{WeatherIndex: 1, SkyboxIndex: i % 5}
			app.mu.Unlock()
		}
	}()
	for i := 0; i < 200; i++ {
		app.mu.Lock()
		snap := app.snapshotSettingsLocked()
		app.mu.Unlock()
		_ = snap.WeatherProfiles["snow"]
	}
	<-done
}
