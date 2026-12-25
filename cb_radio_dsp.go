package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// CBVoiceSettings configures the optional CB Radio / Walkie-Talkie Voice Weather Co-Pilot.
// Synthesizes studio neural voices (Piper ONNX) on PC, filters through real CB bandpass DSP,
// and streams identically to Phone/Tablet speakers, PC speakers/headset, or both.
type CBVoiceSettings struct {
	Enabled      bool   `json:"enabled"`
	Output       string `json:"output"`  // "device" | "pc" | "both"
	RadioFX      bool   `json:"radioFx"` // Walkie-talkie bandpass filter, PTT static, and roger beep
	Persona      string `json:"persona"` // "dispatcher" | "trucker" | "copilot" | "storm"
	VoiceID      string `json:"voiceId"` // Curated neural voice ID ("ryan", "joe", "amy", "alan", "alba", ...)
	PCVoice      string `json:"pcVoice"` // Optional Windows SAPI5 fallback voice name
	Tone         string `json:"tone"`    // "deep" | "normal" | "bright"
	AlertWeather  bool   `json:"alertWeather"`
	AlertIce      bool   `json:"alertIce"`
	AlertMiles    bool   `json:"alertMiles"`
	AlertStates   bool   `json:"alertStates"`
	AlertWarnings bool   `json:"alertWarnings"`
}

func DefaultCBVoiceSettings() CBVoiceSettings {
	return CBVoiceSettings{
		Enabled:       false,
		Output:        "device",
		RadioFX:       true,
		Persona:       "dispatcher",
		VoiceID:       "ryan_hq",
		PCVoice:       "",
		Tone:          "normal",
		AlertWeather:  true,
		AlertIce:      true,
		AlertMiles:    true,
		AlertStates:   true,
		AlertWarnings: true,
	}
}

type PCVoiceInfo struct {
	Name    string `json:"name"`
	Culture string `json:"culture"`
	Gender  string `json:"gender"`
}

// SanitizeSpeechText cleans abbreviations and punctuation before neural TTS so Piper VITS
// never stumbles on slashes ("Fog/Mist") or 2-letter state codes (", MT") and stretches vowels.
func SanitizeSpeechText(text string) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, " / ", " and ")
	s = strings.ReplaceAll(s, "/", " and ")
	s = strings.ReplaceAll(s, "  ", " ")
	// Expand ", XX" US state abbreviations into full spoken state names
	parts := strings.Split(s, ", ")
	for i := 1; i < len(parts); i++ {
		seg := parts[i]
		if len(seg) >= 2 {
			code := seg[:2]
			nextOK := len(seg) == 2 || seg[2] == ' ' || seg[2] == '.' || seg[2] == ',' || seg[2] == '!' || seg[2] == '?'
			if nextOK && code == strings.ToUpper(code) {
				if full := USStateFullName(code); full != "" {
					parts[i] = full + seg[2:]
				}
			}
		}
	}
	s = strings.Join(parts, ", ")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return strings.TrimSpace(s)
}

// FormatCBMessage builds a CB-radio or navigator weather/trip callout matching the chosen persona.
func FormatCBMessage(kind, persona, city, desc, dest string, tempF float64, icy bool, miles int) string {
	cleanCity := strings.TrimSpace(city)
	if idx := strings.LastIndex(cleanCity, " ("); idx > 0 && strings.HasSuffix(cleanCity, ")") {
		cleanCity = strings.TrimSpace(cleanCity[:idx])
	}
	cleanCity = SanitizeSpeechText(cleanCity)
	if cleanCity == "" {
		cleanCity = "your route"
	}
	desc = SanitizeSpeechText(desc)
	if desc == "" {
		desc = "changing weather"
	}
	tempStr := fmt.Sprintf("%.0f degrees", math.Round(tempF))

	switch kind {
	case "weather":
		icyNote := ""
		if icy {
			icyNote = " Watch your stopping distance, icy road grip is active."
		}
		switch persona {
		case "trucker":
			return fmt.Sprintf("Breaker one nine, good buddy! Heads up rolling past %s. Looking at %s and %s out on the big road.%s Keep the shiny side up and the rubber side down.", cleanCity, desc, tempStr, icyNote)
		case "storm":
			return fmt.Sprintf("Attention driver, live weather radio advisory near %s! Current conditions: %s at %s.%s Stay alert and monitor radar ahead.", cleanCity, desc, tempStr, icyNote)
		case "copilot":
			return fmt.Sprintf("Route weather update near %s. Currently %s with a temperature of %s.%s", cleanCity, desc, tempStr, icyNote)
		default:
			return fmt.Sprintf("Dispatch to unit one, weather check near %s. Reporting %s, %s.%s Copy? Over.", cleanCity, desc, tempStr, icyNote)
		}
	case "ice":
		switch persona {
		case "trucker":
			return fmt.Sprintf("Whoa driver, ease off that throttle near %s! It is %s and slicker than glass out here. Take it easy on the Jake brake.", cleanCity, tempStr)
		case "storm":
			return fmt.Sprintf("Freezing road advisory near %s, %s! Reduced tire traction and extended stopping distances are now active.", cleanCity, tempStr)
		case "copilot":
			return fmt.Sprintf("Caution: freezing road conditions near %s at %s. Slippery snow and ice handling is now active.", cleanCity, tempStr)
		default:
			return fmt.Sprintf("Dispatch priority alert, icy road conditions near %s, %s. Slippery snow and ice handling active. Over.", cleanCity, tempStr)
		}
	case "milestone":
		if dest == "" {
			dest = "your destination"
		}
		switch persona {
		case "trucker":
			return fmt.Sprintf("Ten four driver, you are down to %d miles out from %s! Rolling through %s at %s. Bring her home safe.", miles, dest, desc, tempStr)
		case "storm":
			return fmt.Sprintf("Corridor check: %d miles remaining to %s. Current weather is %s at %s.", miles, dest, desc, tempStr)
		case "copilot":
			return fmt.Sprintf("%d miles remaining to %s. Current conditions are %s and %s.", miles, dest, desc, tempStr)
		default:
			return fmt.Sprintf("Dispatch check in. %d miles remaining to %s. Current weather %s, %s. Over.", miles, dest, desc, tempStr)
		}
	case "state_line":
		stateFull := USStateFullName(dest)
		if stateFull == "" {
			stateFull = "a new state"
		}
		switch persona {
		case "trucker":
			return fmt.Sprintf("Welcome to %s, driver! Rolling past %s with %s and %s. Keep an eye on those grades and crosswinds.", stateFull, cleanCity, desc, tempStr)
		case "copilot":
			return fmt.Sprintf("Now entering %s near %s. Local conditions are %s at %s.", stateFull, cleanCity, desc, tempStr)
		default:
			return fmt.Sprintf("State line check in, welcome to %s near %s. Local weather %s, %s. Over.", stateFull, cleanCity, desc, tempStr)
		}
	case "alert":
		alertTitle := dest
		if alertTitle == "" {
			alertTitle = "Active Weather Warning"
		}
		switch persona {
		case "trucker":
			return fmt.Sprintf("Heads up good buddy! %s active near %s at %s. Keep both hands on the wheel.", alertTitle, cleanCity, tempStr)
		case "copilot":
			return fmt.Sprintf("Weather advisory: %s in effect near %s, %s.", alertTitle, cleanCity, tempStr)
		default:
			return fmt.Sprintf("Weather radio priority alert! %s in effect near %s, %s. Monitor radar ahead. Over.", alertTitle, cleanCity, tempStr)
		}
	default:
		return fmt.Sprintf("Breaker 1 9, radio check near %s. %s, %s. Over.", cleanCity, desc, tempStr)
	}
}

// FormatCombinedCBMessage merges simultaneous fast-travel / border-crossing events (e.g. State Line +
// NOAA Advisory + New Weather) into a single crisp radio transmission so voices never collide or repeat.
func FormatCombinedCBMessage(persona, city, desc, stateCode, alertTitle string, tempF float64, icy bool) string {
	cleanCity := strings.TrimSpace(city)
	if idx := strings.LastIndex(cleanCity, " ("); idx > 0 && strings.HasSuffix(cleanCity, ")") {
		cleanCity = strings.TrimSpace(cleanCity[:idx])
	}
	cleanCity = SanitizeSpeechText(cleanCity)
	if cleanCity == "" {
		cleanCity = "your route"
	}
	desc = SanitizeSpeechText(desc)
	if desc == "" {
		desc = "changing weather"
	}
	tempStr := fmt.Sprintf("%.0f degrees", math.Round(tempF))
	stateFull := USStateFullName(stateCode)

	var parts []string
	if stateFull != "" {
		switch persona {
		case "trucker":
			parts = append(parts, fmt.Sprintf("Welcome to %s, driver.", stateFull))
		case "copilot":
			parts = append(parts, fmt.Sprintf("Now entering %s.", stateFull))
		default:
			parts = append(parts, fmt.Sprintf("State line check in, welcome to %s.", stateFull))
		}
	}
	if alertTitle != "" {
		parts = append(parts, fmt.Sprintf("Heads up, %s in effect near %s.", SanitizeSpeechText(alertTitle), cleanCity))
	}
	if stateFull != "" && alertTitle == "" {
		parts = append(parts, fmt.Sprintf("Rolling past %s with %s and %s.", cleanCity, desc, tempStr))
	} else {
		parts = append(parts, fmt.Sprintf("Current conditions are %s at %s.", desc, tempStr))
	}
	if icy {
		parts = append(parts, "Watch your stopping distance, icy road grip is active.")
	}
	if persona == "dispatcher" || persona == "storm" {
		parts = append(parts, "Over.")
	}
	return SanitizeSpeechText(strings.Join(parts, " "))
}

// parsePCM16WAV extracts mono float64 samples (-1..+1) and sample rate from a standard RIFF PCM16 WAV buffer.
func parsePCM16WAV(data []byte) ([]float64, int, error) {
	if len(data) < 44 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, 0, errors.New("not a valid RIFF/WAVE buffer")
	}
	var sampleRate, channels, bitsPerSample int
	var pcm []byte
	pos := 12
	for pos+8 <= len(data) {
		chunkID := string(data[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if chunkSize < 0 || pos+chunkSize > len(data) {
			chunkSize = len(data) - pos
		}
		switch chunkID {
		case "fmt ":
			if chunkSize >= 16 {
				audioFmt := binary.LittleEndian.Uint16(data[pos : pos+2])
				if audioFmt != 1 {
					return nil, 0, fmt.Errorf("unsupported WAV format %d (need PCM)", audioFmt)
				}
				channels = int(binary.LittleEndian.Uint16(data[pos+2 : pos+4]))
				sampleRate = int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
				bitsPerSample = int(binary.LittleEndian.Uint16(data[pos+14 : pos+16]))
			}
		case "data":
			pcm = data[pos : pos+chunkSize]
		}
		pos += chunkSize
		if chunkSize%2 == 1 {
			pos++
		}
	}
	if sampleRate <= 0 || channels <= 0 || bitsPerSample != 16 || len(pcm) < 2 {
		return nil, 0, errors.New("incomplete 16-bit PCM WAV data")
	}

	frameBytes := channels * 2
	numFrames := len(pcm) / frameBytes
	samples := make([]float64, numFrames)
	for i := 0; i < numFrames; i++ {
		var sum float64
		for ch := 0; ch < channels; ch++ {
			off := i*frameBytes + ch*2
			s := int16(binary.LittleEndian.Uint16(pcm[off : off+2]))
			sum += float64(s) / 32768.0
		}
		samples[i] = sum / float64(channels)
	}
	return samples, sampleRate, nil
}

func encodeMonoPCM16WAV(samples []float64, sampleRate int) []byte {
	dataBytes := len(samples) * 2
	out := make([]byte, 44+dataBytes)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+dataBytes))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:24], 1) // Mono
	binary.LittleEndian.PutUint32(out[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(out[32:34], 2)
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(dataBytes))

	for i, v := range samples {
		if v > 0.99 {
			v = 0.99
		} else if v < -0.99 {
			v = -0.99
		}
		binary.LittleEndian.PutUint16(out[44+i*2:46+i*2], uint16(int16(v*32767.0)))
	}
	return out
}

// resampleCubic shifts pitch smoothly using Catmull-Rom 4-point cubic interpolation
// to avoid linear-resampling metallic aliasing artifacts.
func resampleCubic(samples []float64, pitchRatio float64) []float64 {
	if pitchRatio <= 0 || math.Abs(pitchRatio-1.0) < 0.005 || len(samples) < 4 {
		return samples
	}
	outLen := int(math.Round(float64(len(samples)) / pitchRatio))
	if outLen < 4 {
		return samples
	}
	out := make([]float64, outLen)
	n := len(samples)
	sampleAt := func(i int) float64 {
		if i < 0 {
			return samples[0]
		}
		if i >= n {
			return samples[n-1]
		}
		return samples[i]
	}
	for i := 0; i < outLen; i++ {
		pos := float64(i) * pitchRatio
		idx := int(math.Floor(pos))
		t := pos - float64(idx)
		y0 := sampleAt(idx - 1)
		y1 := sampleAt(idx)
		y2 := sampleAt(idx + 1)
		y3 := sampleAt(idx + 2)
		t2 := t * t
		t3 := t2 * t
		out[i] = 0.5 * ((2 * y1) +
			(-y0+y2)*t +
			(2*y0-5*y1+4*y2-y3)*t2 +
			(-y0+3*y1-3*y2+y3)*t3)
	}
	return out
}

type biquadFilter struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
}

func (f *biquadFilter) process(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2, f.x1 = f.x1, x
	f.y2, f.y1 = f.y1, y
	return y
}

func newHighPassBiquad(sr float64, freq, q float64) biquadFilter {
	w0 := 2.0 * math.Pi * freq / sr
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / (2.0 * q)
	a0 := 1.0 + alpha
	return biquadFilter{
		b0: ((1.0 + cosW) / 2.0) / a0,
		b1: -(1.0 + cosW) / a0,
		b2: ((1.0 + cosW) / 2.0) / a0,
		a1: (-2.0 * cosW) / a0,
		a2: (1.0 - alpha) / a0,
	}
}

func newLowPassBiquad(sr float64, freq, q float64) biquadFilter {
	w0 := 2.0 * math.Pi * freq / sr
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / (2.0 * q)
	a0 := 1.0 + alpha
	return biquadFilter{
		b0: ((1.0 - cosW) / 2.0) / a0,
		b1: (1.0 - cosW) / a0,
		b2: ((1.0 - cosW) / 2.0) / a0,
		a1: (-2.0 * cosW) / a0,
		a2: (1.0 - alpha) / a0,
	}
}

func newPeakingBiquad(sr float64, freq, q, gainDB float64) biquadFilter {
	A := math.Pow(10.0, gainDB/40.0)
	w0 := 2.0 * math.Pi * freq / sr
	cosW := math.Cos(w0)
	alpha := math.Sin(w0) / (2.0 * q)
	a0 := 1.0 + alpha/A
	return biquadFilter{
		b0: (1.0 + alpha*A) / a0,
		b1: (-2.0 * cosW) / a0,
		b2: (1.0 - alpha*A) / a0,
		a1: (-2.0 * cosW) / a0,
		a2: (1.0 - alpha/A) / a0,
	}
}

// ApplyCBRadioDSP transforms a clean PCM16 WAV voice buffer into a warm, natural
// cab CB / walkie-talkie transmission without harsh metallic distortion:
//   - Optional cubic pitch shift ("deep" = 0.94x, "normal" = 1.0x, "bright" = 1.06x)
//   - True 2nd-order Butterworth 300 Hz – 3200 Hz communication bandpass + 1650 Hz vocal presence
//   - Smooth RMS-normalized warm soft limiter (1.35x gentle radio compression, zero harsh clipping)
//   - 130 ms PTT mic-key click + bandpass squelch burst + subtle radio noise bed + classic CB roger beep
func ApplyCBRadioDSP(rawWAV []byte, radioFX bool, tone string) ([]byte, error) {
	voice, sr, err := parsePCM16WAV(rawWAV)
	if err != nil {
		return rawWAV, err
	}

	// Subtle cubic pitch shift if user picked Deep or Higher tone
	switch tone {
	case "deep":
		voice = resampleCubic(voice, 0.94)
	case "bright":
		voice = resampleCubic(voice, 1.06)
	}

	if !radioFX {
		if tone == "deep" || tone == "bright" {
			return encodeMonoPCM16WAV(voice, sr), nil
		}
		return rawWAV, nil
	}

	// Deterministic fast PRNG (xorshift32) for consistent, allocation-free radio static
	var rng uint32 = 0x5A17C3B1
	nextRand := func() float64 {
		rng ^= rng << 13
		rng ^= rng >> 17
		rng ^= rng << 5
		return (float64(rng)/float64(math.MaxUint32))*2.0 - 1.0
	}

	// 1. Clean 2nd-order biquad communications bandpass (300 - 3200 Hz) + vocal presence boost
	srF := float64(sr)
	hp := newHighPassBiquad(srF, 300.0, 0.707)
	lp := newLowPassBiquad(srF, 3200.0, 0.707)
	presence := newPeakingBiquad(srF, 1650.0, 1.2, 3.5)
	noiseBP := newLowPassBiquad(srF, 2400.0, 0.8)
	noiseHP := newHighPassBiquad(srF, 450.0, 0.8)

	filtered := make([]float64, len(voice))
	var sumSq float64
	for i, x := range voice {
		y := presence.process(lp.process(hp.process(x)))
		filtered[i] = y
		sumSq += y * y
	}

	// Normalize speech level cleanly before gentle warm radio compression (1.35x -> zero harsh buzz!)
	rms := math.Sqrt(sumSq / math.Max(1, float64(len(filtered))))
	normGain := 1.0
	if rms > 0.005 {
		normGain = 0.24 / rms
		if normGain > 3.0 {
			normGain = 3.0
		} else if normGain < 0.5 {
			normGain = 0.5
		}
	}
	for i, y := range filtered {
		warm := math.Tanh(y*normGain*1.35) * 0.84
		// Subtle warm bandpass-filtered CB radio noise bed
		n := noiseBP.process(noiseHP.process(nextRand()))
		crackle := n * 0.011
		if math.Abs(n) > 0.75 {
			crackle *= 2.0
		}
		filtered[i] = warm + crackle
	}

	// 2. Synthesize 130 ms PTT mic-key click + bandpass squelch burst
	inLen := int(srF * 0.130)
	squelchIn := make([]float64, inLen)
	sqHP := newHighPassBiquad(srF, 500.0, 0.8)
	sqLP := newLowPassBiquad(srF, 2600.0, 0.8)
	for i := 0; i < inLen; i++ {
		t := float64(i) / srF
		env := math.Sin(math.Pi * float64(i) / float64(inLen))
		n := sqLP.process(sqHP.process(nextRand()))
		click := 0.0
		if t < 0.018 {
			click = math.Sin(2.0*math.Pi*1150.0*t) * (1.0 - t/0.018) * 0.20
		}
		squelchIn[i] = n*env*0.26 + click
	}

	// 3. Synthesize classic dual-tone CB roger beep (1040 Hz -> 1320 Hz) + 85 ms squelch release
	beepLen := int(srF * 0.125)
	tailLen := int(srF * 0.085)
	outTail := make([]float64, beepLen+tailLen)
	for i := 0; i < beepLen; i++ {
		t := float64(i) / srF
		freq := 1040.0
		if t >= 0.055 {
			freq = 1320.0
		}
		env := 1.0
		if i < sr/200 {
			env = float64(i) / float64(sr/200)
		} else if i > beepLen-sr/150 {
			env = float64(beepLen-i) / float64(sr/150)
		}
		outTail[i] = math.Sin(2.0*math.Pi*freq*t) * 0.18 * env
	}
	for i := 0; i < tailLen; i++ {
		env := math.Sin(math.Pi * float64(i) / float64(tailLen))
		n := sqLP.process(sqHP.process(nextRand()))
		outTail[beepLen+i] = n * env * 0.22
	}

	// Stitch: [PTT Squelch In] + [Warm CB Filtered Voice] + [Roger Beep + Squelch Out]
	combined := make([]float64, 0, len(squelchIn)+len(filtered)+len(outTail))
	combined = append(combined, squelchIn...)
	combined = append(combined, filtered...)
	combined = append(combined, outTail...)
	return encodeMonoPCM16WAV(combined, sr), nil
}
