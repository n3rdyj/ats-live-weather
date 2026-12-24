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
	AlertWeather bool   `json:"alertWeather"`
	AlertIce     bool   `json:"alertIce"`
	AlertMiles   bool   `json:"alertMiles"`
}

func DefaultCBVoiceSettings() CBVoiceSettings {
	return CBVoiceSettings{
		Enabled:      false,
		Output:       "device",
		RadioFX:      true,
		Persona:      "dispatcher",
		VoiceID:      "ryan",
		PCVoice:      "",
		Tone:         "normal",
		AlertWeather: true,
		AlertIce:     true,
		AlertMiles:   true,
	}
}

type PCVoiceInfo struct {
	Name    string `json:"name"`
	Culture string `json:"culture"`
	Gender  string `json:"gender"`
}

// FormatCBMessage builds a CB-radio or navigator weather/trip callout matching the chosen persona.
func FormatCBMessage(kind, persona, city, desc, dest string, tempF float64, icy bool, miles int) string {
	cleanCity := strings.TrimSpace(city)
	if idx := strings.LastIndex(cleanCity, " ("); idx > 0 && strings.HasSuffix(cleanCity, ")") {
		cleanCity = strings.TrimSpace(cleanCity[:idx])
	}
	if cleanCity == "" {
		cleanCity = "your route"
	}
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
	default:
		return fmt.Sprintf("Breaker 1 9, radio check near %s. %s, %s. Over.", cleanCity, desc, tempStr)
	}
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

func resampleLinear(samples []float64, pitchRatio float64) []float64 {
	if pitchRatio <= 0 || math.Abs(pitchRatio-1.0) < 0.005 || len(samples) < 2 {
		return samples
	}
	outLen := int(math.Round(float64(len(samples)) / pitchRatio))
	if outLen < 2 {
		return samples
	}
	out := make([]float64, outLen)
	maxIdx := len(samples) - 1
	for i := 0; i < outLen; i++ {
		pos := float64(i) * pitchRatio
		idx := int(pos)
		if idx >= maxIdx {
			out[i] = samples[maxIdx]
			continue
		}
		frac := pos - float64(idx)
		out[i] = samples[idx]*(1.0-frac) + samples[idx+1]*frac
	}
	return out
}

// ApplyCBRadioDSP transforms a clean PCM16 WAV voice buffer into an authentic
// walkie-talkie / CB radio transmission (with optional pitch tone shift):
//   - Optional tone pitch shift ("deep" = 0.91x, "normal" = 1.0x, "bright" = 1.09x)
//   - 340 Hz – 2550 Hz voice bandpass filter + warm CB speaker overdrive/compression
//   - 145 ms PTT mic-key click + squelch static burst at the start
//   - Gentle crackly CB noise floor mixed underneath the voice
//   - Classic dual-tone CB roger beep (1040 Hz -> 1340 Hz) + 95 ms squelch release tail
func ApplyCBRadioDSP(rawWAV []byte, radioFX bool, tone string) ([]byte, error) {
	voice, sr, err := parsePCM16WAV(rawWAV)
	if err != nil {
		return rawWAV, err
	}

	// Apply noticeable tone shift if user picked Deep or Higher tone
	switch tone {
	case "deep":
		voice = resampleLinear(voice, 0.91)
	case "bright":
		voice = resampleLinear(voice, 1.09)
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

	// 1. Apply authentic 340 Hz high-pass + 2550 Hz 2-pole low-pass walkie-talkie voice bandpass + warm soft-clip
	dt := 1.0 / float64(sr)
	rcHP := 1.0 / (2.0 * math.Pi * 340.0)
	alphaHP := rcHP / (rcHP + dt)
	rcLP := 1.0 / (2.0 * math.Pi * 2550.0)
	alphaLP := dt / (rcLP + dt)

	filtered := make([]float64, len(voice))
	var hpPrevOut, hpPrevIn, lpPrev, lpPrev2 float64
	for i, x := range voice {
		hp := alphaHP * (hpPrevOut + x - hpPrevIn)
		hpPrevIn = x
		hpPrevOut = hp

		lp1 := lpPrev + alphaLP*(hp-lpPrev)
		lpPrev = lp1
		lp2 := lpPrev2 + alphaLP*(lp1-lpPrev2)
		lpPrev2 = lp2

		// Warm CB speaker compression/overdrive + gentle crackly static bed
		driven := math.Tanh(lp2*3.0) * 0.80
		n := nextRand()
		crackle := n * 0.020
		if math.Abs(n) > 0.985 {
			crackle *= 3.8
		}
		filtered[i] = driven + crackle
	}

	// 2. Synthesize 145 ms PTT mic-key click + bandpass squelch burst
	inLen := int(float64(sr) * 0.145)
	squelchIn := make([]float64, inLen)
	var sqLP float64
	for i := 0; i < inLen; i++ {
		t := float64(i) / float64(sr)
		env := math.Sin(math.Pi * float64(i) / float64(inLen))
		n := nextRand()
		sqLP += 0.35 * (n - sqLP)
		click := 0.0
		if t < 0.022 {
			click = math.Sin(2.0*math.Pi*1180.0*t) * (1.0 - t/0.022) * 0.25
		}
		squelchIn[i] = sqLP*env*0.32 + click
	}

	// 3. Synthesize classic dual-tone CB roger beep (1040 Hz -> 1340 Hz) + 95 ms squelch tail
	beepLen := int(float64(sr) * 0.130)
	tailLen := int(float64(sr) * 0.095)
	outTail := make([]float64, beepLen+tailLen)
	for i := 0; i < beepLen; i++ {
		t := float64(i) / float64(sr)
		freq := 1040.0
		if t >= 0.055 {
			freq = 1340.0
		}
		env := 1.0
		if i < sr/200 {
			env = float64(i) / float64(sr/200)
		} else if i > beepLen-sr/150 {
			env = float64(beepLen-i) / float64(sr/150)
		}
		outTail[i] = math.Sin(2.0*math.Pi*freq*t) * 0.22 * env
	}
	var tailLP float64
	for i := 0; i < tailLen; i++ {
		env := math.Sin(math.Pi * float64(i) / float64(tailLen))
		n := nextRand()
		tailLP += 0.35 * (n - tailLP)
		outTail[beepLen+i] = tailLP * env * 0.28
	}

	// Stitch: [PTT Squelch In] + [CB Filtered Voice] + [Roger Beep + Squelch Out]
	combined := make([]float64, 0, len(squelchIn)+len(filtered)+len(outTail))
	combined = append(combined, squelchIn...)
	combined = append(combined, filtered...)
	combined = append(combined, outTail...)
	return encodeMonoPCM16WAV(combined, sr), nil
}
