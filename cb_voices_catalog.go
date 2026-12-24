package main

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	piperWindowsZipURL = "https://github.com/rhasspy/piper/releases/download/2023.11.14-2/piper_windows_amd64.zip"
	piperVoicesBaseURL = "https://huggingface.co/rhasspy/piper-voices/resolve/main/"
)

// NeuralVoiceDef describes an authentic, distinct local Piper ONNX neural voice pack
// (100% free, open-source, offline once downloaded into <exe_dir>/voices/).
type NeuralVoiceDef struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Accent     string `json:"accent"`
	Gender     string `json:"gender"`
	StyleHint  string `json:"styleHint"`
	RepoPath   string `json:"-"` // e.g. "en/en_US/ryan/medium/en_US-ryan-medium"
	Installed  bool   `json:"installed"`
}

var neuralVoiceCatalog = []NeuralVoiceDef{
	{
		ID:        "ryan",
		Label:     "Ryan — US Male (Deep Dispatcher)",
		Accent:    "US",
		Gender:    "Male",
		StyleHint: "Deep authoritative American male",
		RepoPath:  "en/en_US/ryan/medium/en_US-ryan-medium",
	},
	{
		ID:        "joe",
		Label:     "Joe — US Male (Veteran Trucker)",
		Accent:    "US",
		Gender:    "Male",
		StyleHint: "Warm gravelly American male",
		RepoPath:  "en/en_US/joe/medium/en_US-joe-medium",
	},
	{
		ID:        "bryce",
		Label:     "Bryce — US Male (Crisp Co-Pilot)",
		Accent:    "US",
		Gender:    "Male",
		StyleHint: "Clear modern American male",
		RepoPath:  "en/en_US/bryce/medium/en_US-bryce-medium",
	},
	{
		ID:        "amy",
		Label:     "Amy — US Female (Warm Navigator)",
		Accent:    "US",
		Gender:    "Female",
		StyleHint: "Natural clear American female",
		RepoPath:  "en/en_US/amy/medium/en_US-amy-medium",
	},
	{
		ID:        "kristin",
		Label:     "Kristin — US Female (Radio Dispatch)",
		Accent:    "US",
		Gender:    "Female",
		StyleHint: "Crisp American female dispatcher",
		RepoPath:  "en/en_US/kristin/medium/en_US-kristin-medium",
	},
	{
		ID:        "alan",
		Label:     "Alan — British Male (UK Dispatch)",
		Accent:    "UK",
		Gender:    "Male",
		StyleHint: "Classic British male accent",
		RepoPath:  "en/en_GB/alan/medium/en_GB-alan-medium",
	},
	{
		ID:        "northern_uk",
		Label:     "Northern UK — British Male (Rugged)",
		Accent:    "UK",
		Gender:    "Male",
		StyleHint: "Distinctive Northern England male",
		RepoPath:  "en/en_GB/northern_english_male/medium/en_GB-northern_english_male-medium",
	},
	{
		ID:        "alba",
		Label:     "Alba — Scottish Female (UK Accent)",
		Accent:    "SCO",
		Gender:    "Female",
		StyleHint: "Authentic Scottish female accent",
		RepoPath:  "en/en_GB/alba/medium/en_GB-alba-medium",
	},
	{
		ID:        "cori",
		Label:     "Cori — British Female (Clear UK)",
		Accent:    "UK",
		Gender:    "Female",
		StyleHint: "Refined British female accent",
		RepoPath:  "en/en_GB/cori/medium/en_GB-cori-medium",
	},
}

func FindNeuralVoice(id string) (NeuralVoiceDef, bool) {
	id = strings.TrimSpace(strings.ToLower(id))
	if id == "" {
		return neuralVoiceCatalog[0], true // Default: Ryan (US Male)
	}
	for _, v := range neuralVoiceCatalog {
		if v.ID == id {
			return v, true
		}
	}
	return neuralVoiceCatalog[0], false
}

func voicesBaseDir() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "voices")
	}
	return "voices"
}

func piperBinaryPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(voicesBaseDir(), "piper", "piper.exe")
	}
	return filepath.Join(voicesBaseDir(), "piper", "piper")
}

func voiceModelPaths(v NeuralVoiceDef) (onnxPath, jsonPath string) {
	dir := filepath.Join(voicesBaseDir(), "models")
	return filepath.Join(dir, v.ID+".onnx"), filepath.Join(dir, v.ID+".onnx.json")
}

func isVoiceInstalled(v NeuralVoiceDef) bool {
	onnxPath, jsonPath := voiceModelPaths(v)
	st1, err1 := os.Stat(onnxPath)
	st2, err2 := os.Stat(jsonPath)
	return err1 == nil && err2 == nil && st1.Size() > 1024*1024 && st2.Size() > 100
}

func ListNeuralVoices() []NeuralVoiceDef {
	out := make([]NeuralVoiceDef, len(neuralVoiceCatalog))
	for i, v := range neuralVoiceCatalog {
		v.Installed = isVoiceInstalled(v)
		out[i] = v
	}
	return out
}

// CBAudioHub manages on-demand Piper voice downloads and caches the most recent synthesized
// walkie-talkie WAV transmission so Phone/Tablet browsers stream authentic studio audio
// instead of relying on broken Android/iOS speechSynthesis.
type CBAudioHub struct {
	mu           sync.Mutex
	dlMu         sync.Mutex
	downloading  bool
	dlStatus     string
	seq          uint64
	lastText     string
	lastVoice    string
	lastWAV      []byte
	lastAt       time.Time
	onLog        func(string)
}

type CBAudioMeta struct {
	Seq         uint64 `json:"seq"`
	Text        string `json:"text,omitempty"`
	Voice       string `json:"voice,omitempty"`
	Downloading bool   `json:"downloading"`
	Status      string `json:"status,omitempty"`
}

func NewCBAudioHub(onLog func(string)) *CBAudioHub {
	return &CBAudioHub{onLog: onLog}
}

func (h *CBAudioHub) logf(format string, args ...any) {
	if h.onLog != nil {
		h.onLog(fmt.Sprintf(format, args...))
	}
}

func (h *CBAudioHub) Meta() CBAudioMeta {
	h.mu.Lock()
	defer h.mu.Unlock()
	return CBAudioMeta{
		Seq:         h.seq,
		Text:        h.lastText,
		Voice:       h.lastVoice,
		Downloading: h.downloading,
		Status:      h.dlStatus,
	}
}

func (h *CBAudioHub) LatestWAV() (uint64, []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.lastWAV) == 0 {
		return 0, nil
	}
	cp := make([]byte, len(h.lastWAV))
	copy(cp, h.lastWAV)
	return h.seq, cp
}

func (h *CBAudioHub) setDownloadStatus(active bool, msg string) {
	h.mu.Lock()
	h.downloading = active
	h.dlStatus = msg
	h.mu.Unlock()
}

func downloadFileAtomic(urlStr, dstPath string, minBytes int64, maxBytes int64) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 180 * time.Second}
	req, err := http.NewRequest("GET", urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "ATS-Live-Weather/"+AppVersion)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, urlStr)
	}
	tmp := dstPath + ".download"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxBytes))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil || n < minBytes {
		_ = os.Remove(tmp)
		if copyErr != nil {
			return copyErr
		}
		return fmt.Errorf("incomplete download (%d bytes)", n)
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func extractZipSafe(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for _, f := range zr.File {
		target := filepath.Join(destDir, f.Name)
		cleanTarget := filepath.Clean(target)
		if !strings.HasPrefix(cleanTarget, cleanDest) && cleanTarget != filepath.Clean(destDir) {
			continue // Zip-slip guard
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(cleanTarget, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(cleanTarget), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(cleanTarget, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

// EnsureNeuralVoiceReady downloads Piper (once) and the chosen voice model (once) on Windows.
func (h *CBAudioHub) EnsureNeuralVoiceReady(voiceID string) (piperPath, onnxPath, jsonPath string, err error) {
	v, _ := FindNeuralVoice(voiceID)
	piperPath = piperBinaryPath()
	onnxPath, jsonPath = voiceModelPaths(v)

	if runtime.GOOS != "windows" {
		if _, stErr := os.Stat(piperPath); stErr == nil && isVoiceInstalled(v) {
			return piperPath, onnxPath, jsonPath, nil
		}
		return "", "", "", fmt.Errorf("piper binary not installed on %s", runtime.GOOS)
	}

	h.dlMu.Lock()
	defer h.dlMu.Unlock()

	if info, stErr := os.Stat(piperPath); stErr != nil || info.Size() < 100*1024 {
		h.setDownloadStatus(true, "Downloading Neural Voice Engine (first time only, ~20 MB)...")
		h.logf("CB Radio: Downloading Piper neural voice engine (one-time setup)...")
		zipDst := filepath.Join(voicesBaseDir(), "piper_windows_amd64.zip")
		if dlErr := downloadFileAtomic(piperWindowsZipURL, zipDst, 2*1024*1024, 120*1024*1024); dlErr != nil {
			h.setDownloadStatus(false, "")
			return "", "", "", fmt.Errorf("piper download failed: %w", dlErr)
		}
		h.setDownloadStatus(true, "Extracting Neural Voice Engine...")
		if exErr := extractZipSafe(zipDst, voicesBaseDir()); exErr != nil {
			_ = os.Remove(zipDst)
			h.setDownloadStatus(false, "")
			return "", "", "", fmt.Errorf("piper extract failed: %w", exErr)
		}
		_ = os.Remove(zipDst)
		if _, stErr := os.Stat(piperPath); stErr != nil {
			h.setDownloadStatus(false, "")
			return "", "", "", fmt.Errorf("piper.exe missing after extract")
		}
		h.logf("CB Radio: Neural voice engine ready!")
	}

	if !isVoiceInstalled(v) {
		h.setDownloadStatus(true, fmt.Sprintf("Downloading voice pack: %s (~60 MB, one-time)...", v.Label))
		h.logf("CB Radio: Downloading neural voice pack %s...", v.Label)
		onnxURL := piperVoicesBaseURL + v.RepoPath + ".onnx?download=true"
		jsonURL := piperVoicesBaseURL + v.RepoPath + ".onnx.json?download=true"
		if dlErr := downloadFileAtomic(jsonURL, jsonPath, 100, 5*1024*1024); dlErr != nil {
			h.setDownloadStatus(false, "")
			return "", "", "", fmt.Errorf("voice config download failed: %w", dlErr)
		}
		if dlErr := downloadFileAtomic(onnxURL, onnxPath, 1024*1024, 250*1024*1024); dlErr != nil {
			h.setDownloadStatus(false, "")
			return "", "", "", fmt.Errorf("voice model download failed: %w", dlErr)
		}
		h.logf("CB Radio: Voice pack %s installed and cached offline!", v.Label)
	}

	h.setDownloadStatus(false, "")
	return piperPath, onnxPath, jsonPath, nil
}

// Broadcast synthesizes the CB voice clip (Piper neural voice -> real walkie-talkie DSP, with SAPI5 fallback),
// stores it for Phone/Tablet <audio> streaming when output includes "device"/"both",
// and plays it natively on PC speakers when output includes "pc"/"both".
func (h *CBAudioHub) Broadcast(text string, cfg CBVoiceSettings, forceOutput string) (uint64, error) {
	outMode := cfg.Output
	if forceOutput != "" {
		outMode = forceOutput
	}
	if outMode == "" {
		outMode = "device"
	}

	wavBytes, voiceLabel, err := SynthesizeCBWav(h, text, cfg)
	if err != nil {
		return 0, err
	}

	var seq uint64
	if outMode == "device" || outMode == "both" {
		h.mu.Lock()
		h.seq++
		seq = h.seq
		h.lastText = text
		h.lastVoice = voiceLabel
		h.lastWAV = wavBytes
		h.lastAt = time.Now()
		h.mu.Unlock()
	}

	if outMode == "pc" || outMode == "both" {
		go PlayWAVOnPC(wavBytes)
	}
	return seq, nil
}
