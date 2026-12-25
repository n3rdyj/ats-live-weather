//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	winmmDLL       = syscall.NewLazyDLL("winmm.dll")
	procPlaySoundW = winmmDLL.NewProc("PlaySoundW")

	cbSynthMu      sync.Mutex
	cbPlayMu       sync.Mutex
	pcVoicesMu     sync.Mutex
	pcVoicesLoaded bool
	pcVoicesCache  []PCVoiceInfo
)

const (
	sndSync      = 0x0000
	sndMemory    = 0x0004
	sndNoDefault = 0x0002

	sapi5StaticScript = `Add-Type -AssemblyName System.Speech
$s = New-Object System.Speech.Synthesis.SpeechSynthesizer
if ($env:ATS_TTS_VOICE) { try { $s.SelectVoice($env:ATS_TTS_VOICE) } catch {} }
elseif ($env:ATS_TTS_GENDER) { try { $s.SelectVoiceByHints([System.Speech.Synthesis.VoiceGender]::$env:ATS_TTS_GENDER) } catch {} }
$s.Rate = [int]$env:ATS_TTS_RATE
$s.Volume = 100
$s.SetOutputToWaveFile($env:ATS_TTS_WAV)
$s.Speak($env:ATS_TTS_TEXT)
$s.Dispose()`
)

// ListPCVoices returns installed Windows SAPI5 voices (male/female/accents), cached after first lookup.
func ListPCVoices() []PCVoiceInfo {
	pcVoicesMu.Lock()
	if pcVoicesLoaded {
		cp := append([]PCVoiceInfo(nil), pcVoicesCache...)
		pcVoicesMu.Unlock()
		return cp
	}
	pcVoicesMu.Unlock()

	ps := `Add-Type -AssemblyName System.Speech; $s = New-Object System.Speech.Synthesis.SpeechSynthesizer; $s.GetInstalledVoices() | Where-Object { $_.Enabled } | ForEach-Object { $i = $_.VoiceInfo; Write-Output ($i.Name + '|' + $i.Culture.Name + '|' + $i.Gender) }`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	hideCmdWindow(cmd)
	out, err := cmd.Output()

	var list []PCVoiceInfo
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			parts := strings.Split(line, "|")
			if len(parts) >= 3 && strings.TrimSpace(parts[0]) != "" {
				list = append(list, PCVoiceInfo{
					Name:    strings.TrimSpace(parts[0]),
					Culture: strings.TrimSpace(parts[1]),
					Gender:  strings.TrimSpace(parts[2]),
				})
			}
		}
	}

	pcVoicesMu.Lock()
	pcVoicesCache = list
	pcVoicesLoaded = true
	pcVoicesMu.Unlock()
	return list
}

func piperLengthScaleForPersona(persona string) string {
	switch persona {
	case "trucker":
		return "1.04" // Subtle relaxed cadence without VITS vowel-drawl instability
	case "storm":
		return "0.93" // Brisk weather-radio pacing
	case "dispatcher":
		return "0.97" // Crisp radio dispatch pacing
	default:
		return "1.00"
	}
}

func synthesizeWithPiper(piperExe, onnxPath, jsonPath, text, persona string) ([]byte, error) {
	tmpFile, err := os.CreateTemp("", "ats_lw_piper_*.wav")
	if err != nil {
		return nil, err
	}
	wavPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(wavPath)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		ctx,
		piperExe,
		"--model", onnxPath,
		"--config", jsonPath,
		"--length_scale", piperLengthScaleForPersona(persona),
		"--noise_scale", "0.50",
		"--noise_w", "0.333",
		"--sentence_silence", "0.22",
		"--output_file", wavPath,
	)
	cmd.Dir = filepath.Dir(piperExe)
	cmd.Stdin = strings.NewReader(text + "\n")
	hideCmdWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("piper synthesis failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	raw, err := os.ReadFile(wavPath)
	if err != nil || len(raw) < 44 {
		return nil, fmt.Errorf("piper produced empty wav")
	}
	return raw, nil
}

func validateInstalledPCVoice(want string) string {
	want = strings.TrimSpace(want)
	if want == "" {
		return ""
	}
	for _, v := range ListPCVoices() {
		if v.Name == want {
			return want
		}
	}
	return ""
}

func synthesizeWithSAPI5(text string, cfg CBVoiceSettings, wantGender string) ([]byte, error) {
	tmpFile, err := os.CreateTemp("", "ats_lw_sapi_*.wav")
	if err != nil {
		return nil, err
	}
	wavPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(wavPath)

	rate := 0
	switch cfg.Persona {
	case "dispatcher":
		rate = 1
	case "trucker":
		rate = -1
	case "storm":
		rate = 2
	}

	safeGender := ""
	if wantGender == "Male" || wantGender == "Female" {
		safeGender = wantGender
	}
	safeVoice := validateInstalledPCVoice(cfg.PCVoice)

	// Pass all dynamic parameters strictly via environment variables to a static script block
	// (zero string interpolation -> completely immune to ASCII or Unicode PowerShell quote injection).
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", sapi5StaticScript)
	cmd.Env = append(os.Environ(),
		"ATS_TTS_VOICE="+safeVoice,
		"ATS_TTS_GENDER="+safeGender,
		fmt.Sprintf("ATS_TTS_RATE=%d", rate),
		"ATS_TTS_WAV="+wavPath,
		"ATS_TTS_TEXT="+text,
	)
	hideCmdWindow(cmd)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("Windows speech synthesis failed: %w", err)
	}
	raw, err := os.ReadFile(wavPath)
	if err != nil || len(raw) < 44 {
		return nil, fmt.Errorf("SAPI5 produced empty wav")
	}
	return raw, nil
}

// SynthesizeCBWav renders a realistic human neural voice (Piper ONNX — auto-downloaded once per voice)
// with graceful Windows SAPI5 fallback, then applies our warm biquad CB walkie-talkie DSP.
func SynthesizeCBWav(hub *CBAudioHub, text string, cfg CBVoiceSettings) ([]byte, string, error) {
	text = SanitizeSpeechText(text)
	if text == "" {
		return nil, "", fmt.Errorf("empty text")
	}

	vDef, _ := FindNeuralVoice(cfg.VoiceID)
	var rawWAV []byte
	voiceUsed := vDef.Label

	cbSynthMu.Lock()
	defer cbSynthMu.Unlock()

	if hub != nil {
		if piperExe, onnxPath, jsonPath, err := hub.EnsureNeuralVoiceReady(vDef.ID); err == nil {
			if wav, pErr := synthesizeWithPiper(piperExe, onnxPath, jsonPath, text, cfg.Persona); pErr == nil {
				rawWAV = wav
			} else {
				hub.logf("CB Radio: Piper run error (%v) — using Windows voice fallback", pErr)
			}
		} else {
			hub.logf("CB Radio: Neural voice download skipped (%v) — using Windows voice fallback", err)
		}
	}

	if len(rawWAV) < 44 {
		var err error
		rawWAV, err = synthesizeWithSAPI5(text, cfg, vDef.Gender)
		if err != nil {
			return nil, "", err
		}
		voiceUsed = "Windows " + vDef.Gender + " Voice"
	}

	finalWAV, err := ApplyCBRadioDSP(rawWAV, cfg.RadioFX, cfg.Tone)
	if err != nil || len(finalWAV) < 44 {
		finalWAV = rawWAV
	}
	return finalWAV, voiceUsed, nil
}

// PlayWAVOnPC plays a finished PCM WAV buffer directly from memory through Windows speakers/headset.
func PlayWAVOnPC(wav []byte) {
	if len(wav) < 44 {
		return
	}
	cbPlayMu.Lock()
	defer cbPlayMu.Unlock()
	procPlaySoundW.Call(
		uintptr(unsafe.Pointer(&wav[0])),
		0,
		uintptr(sndMemory|sndSync|sndNoDefault),
	)
	runtime.KeepAlive(wav)
}
