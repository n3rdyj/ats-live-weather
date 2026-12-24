//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	winmmDLL       = syscall.NewLazyDLL("winmm.dll")
	procPlaySoundW = winmmDLL.NewProc("PlaySoundW")

	cbSpeakMu      sync.Mutex
	pcVoicesMu     sync.Mutex
	pcVoicesLoaded bool
	pcVoicesCache  []PCVoiceInfo
)

const (
	sndSync     = 0x0000
	sndMemory   = 0x0004
	sndNoDefault = 0x0002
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
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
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

func escapeXMLText(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}

func escapePSQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// SpeakPCVoice synthesizes text using Windows SAPI5, passes it through our pure-Go CB Radio
// walkie-talkie bandpass/squelch/roger-beep DSP, and plays it natively through PC speakers/headset.
func SpeakPCVoice(text string, cfg CBVoiceSettings) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	cbSpeakMu.Lock()
	defer cbSpeakMu.Unlock()

	tmpFile, err := os.CreateTemp("", "ats_lw_cb_*.wav")
	if err != nil {
		return err
	}
	wavPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(wavPath)

	// Map persona + tone to SAPI speech rate (-3..+3) and SSML prosody pitch
	rate := 0
	pitchPct := 0
	switch cfg.Persona {
	case "dispatcher":
		rate = 1
		pitchPct = -3
	case "trucker":
		rate = -1
		pitchPct = -12
	case "storm":
		rate = 2
		pitchPct = 2
	}
	switch cfg.Tone {
	case "deep":
		pitchPct -= 14
	case "bright":
		pitchPct += 14
	}

	pitchAttr := fmt.Sprintf("%+d%%", pitchPct)
	ssml := fmt.Sprintf(`<speak version='1.0' xmlns='http://www.w3.org/2001/10/synthesis' xml:lang='en-US'><prosody pitch='%s'>%s</prosody></speak>`,
		pitchAttr, escapeXMLText(text))

	voiceSel := ""
	if strings.TrimSpace(cfg.PCVoice) != "" {
		voiceSel = fmt.Sprintf("try { $s.SelectVoice('%s') } catch {}; ", escapePSQuote(cfg.PCVoice))
	}

	ps := fmt.Sprintf(
		"Add-Type -AssemblyName System.Speech; $s = New-Object System.Speech.Synthesis.SpeechSynthesizer; %s$s.Rate = %d; $s.Volume = 100; $s.SetOutputToWaveFile('%s'); try { $s.SpeakSsml('%s') } catch { $s.Speak('%s') }; $s.Dispose()",
		voiceSel,
		rate,
		escapePSQuote(wavPath),
		escapePSQuote(ssml),
		escapePSQuote(text),
	)

	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	hideCmdWindow(cmd)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Windows speech synthesis failed: %w", err)
	}

	rawWAV, err := os.ReadFile(wavPath)
	if err != nil || len(rawWAV) < 44 {
		return fmt.Errorf("speech WAV missing or empty")
	}

	finalWAV, err := ApplyCBRadioDSP(rawWAV, cfg.RadioFX)
	if err != nil || len(finalWAV) < 44 {
		finalWAV = rawWAV
	}

	procPlaySoundW.Call(
		uintptr(unsafe.Pointer(&finalWAV[0])),
		0,
		uintptr(sndMemory|sndSync|sndNoDefault),
	)
	return nil
}
