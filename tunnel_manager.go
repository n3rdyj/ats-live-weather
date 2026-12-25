package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	cloudflaredWinDownloadURL = "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.exe"
	pairCookieName            = "ats_lw_pair"
)

var reTryCloudflareURL = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

type TunnelStatus struct {
	Enabled   bool   `json:"enabled"`
	State     string `json:"state"` // off | downloading | starting | running | error
	PublicURL string `json:"publicUrl"`
	PairURL   string `json:"pairUrl"`
	Error     string `json:"error,omitempty"`
}

// TunnelManager runs an opt-in outbound Cloudflare Quick Tunnel pointing strictly at
// an isolated loopback-only tablet handler protected by a per-session 128-bit secret token.
// Zero inbound ports or firewall rules are required; works across any VLAN or 5G network.
type TunnelManager struct {
	mu        sync.Mutex
	handler   http.Handler
	server    *http.Server
	localPort int
	cmd       *exec.Cmd
	token     string
	state     string
	publicURL string
	lastErr   string
	onLog     func(string)
}

func NewTunnelManager(tabletOnlyHandler http.Handler, onLog func(string)) *TunnelManager {
	return &TunnelManager{
		handler: tabletOnlyHandler,
		state:   "off",
		onLog:   onLog,
	}
}

func generatePairToken() (string, error) {
	b := make([]byte, 16) // True 128-bit cryptographic secret (22 URL-safe chars — fits QR Version <= 6!)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("crypto/rand failed: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (tm *TunnelManager) logf(format string, args ...any) {
	if tm.onLog != nil {
		tm.onLog(fmt.Sprintf(format, args...))
	}
}

func (tm *TunnelManager) Status() TunnelStatus {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	pairURL := ""
	if tm.publicURL != "" && tm.token != "" {
		pairURL = fmt.Sprintf("%s/tablet?k=%s", tm.publicURL, tm.token)
	}
	return TunnelStatus{
		Enabled:   tm.state == "downloading" || tm.state == "starting" || tm.state == "running",
		State:     tm.state,
		PublicURL: tm.publicURL,
		PairURL:   pairURL,
		Error:     tm.lastErr,
	}
}

func (tm *TunnelManager) verifyToken(candidate string) bool {
	tm.mu.Lock()
	tok := tm.token
	tm.mu.Unlock()
	if tok == "" || len(candidate) != len(tok) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(tok)) == 1
}

// WrapWithTokenGuard enforces per-session 128-bit secret token authentication on the
// tunnel-only HTTP handler so nobody on the internet without the QR token can view or control ATS.
func (tm *TunnelManager) WrapWithTokenGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// PWA icon & manifest can be fetched by mobile browsers without custom headers;
		// they contain zero user/telemetry data.
		if r.URL.Path == "/icon.svg" || r.URL.Path == "/manifest.webmanifest" {
			next.ServeHTTP(w, r)
			return
		}

		// Check query ?k=, header X-ATS-Pair, or HttpOnly cookie
		qTok := strings.TrimSpace(r.URL.Query().Get("k"))
		hTok := strings.TrimSpace(r.Header.Get("X-ATS-Pair"))
		cTok := ""
		if c, err := r.Cookie(pairCookieName); err == nil {
			cTok = strings.TrimSpace(c.Value)
		}

		valid := false
		if qTok != "" && tm.verifyToken(qTok) {
			valid = true
			// Set Secure HttpOnly cookie so reloads and subsequent fetches stay authenticated
			http.SetCookie(w, &http.Cookie{
				Name:     pairCookieName,
				Value:    qTok,
				Path:     "/",
				HttpOnly: true,
				Secure:   true,
				SameSite: http.SameSiteLaxMode,
				MaxAge:   86400,
			})
		} else if hTok != "" && tm.verifyToken(hTok) {
			valid = true
		} else if cTok != "" && tm.verifyToken(cTok) {
			valid = true
		}

		if !valid {
			http.Error(w, "403 Forbidden — scan the active QR code in ATS Live Weather to pair this device.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func cloudflaredBinaryPath() string {
	name := "cloudflared"
	if runtime.GOOS == "windows" {
		name = "cloudflared.exe"
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), name)
	}
	return name
}

func ensureCloudflaredBinary() (string, error) {
	// Check alongside ATS-Live-Weather.exe first, then system PATH.
	localPath := cloudflaredBinaryPath()
	if info, err := os.Stat(localPath); err == nil && info.Size() > 1024*1024 {
		return localPath, nil
	}
	if inPath, err := exec.LookPath(filepath.Base(localPath)); err == nil {
		return inPath, nil
	}
	if runtime.GOOS != "windows" {
		return "", fmt.Errorf("cloudflared not found in PATH")
	}

	// Download official signed cloudflared-windows-amd64.exe once from Cloudflare's GitHub releases.
	dlClient := &http.Client{Timeout: 90 * time.Second}
	req, err := http.NewRequest("GET", cloudflaredWinDownloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ATS-Live-Weather/"+AppVersion)
	resp, err := dlClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download cloudflared failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("cloudflared download HTTP %d", resp.StatusCode)
	}

	tmpPath := localPath + ".download"
	f, err := os.Create(tmpPath)
	if err != nil {
		return "", fmt.Errorf("cannot write %s: %w", localPath, err)
	}
	// Cap download at 80 MB for safety (read +1 byte to detect truncation/overflow)
	const maxCloudflaredBytes int64 = 80 * 1024 * 1024
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxCloudflaredBytes+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || n < 5*1024*1024 || n > maxCloudflaredBytes {
		_ = os.Remove(tmpPath)
		if n > maxCloudflaredBytes {
			return "", fmt.Errorf("cloudflared download exceeded safety cap (%d bytes)", n)
		}
		return "", fmt.Errorf("incomplete cloudflared download (%d bytes)", n)
	}
	if err := os.Rename(tmpPath, localPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return localPath, nil
}

// StartAsync downloads cloudflared.exe if needed, starts the isolated loopback server,
// and launches an outbound Cloudflare Quick Tunnel in the background.
func (tm *TunnelManager) StartAsync() {
	tm.mu.Lock()
	if tm.state == "downloading" || tm.state == "starting" || tm.state == "running" {
		tm.mu.Unlock()
		return
	}
	tok, tokErr := generatePairToken()
	if tokErr != nil {
		tm.mu.Unlock()
		tm.setError(tokErr)
		return
	}
	tm.state = "downloading"
	tm.lastErr = ""
	tm.publicURL = ""
	tm.token = tok
	tm.mu.Unlock()

	go func() {
		tm.logf("Preparing Secure HTTPS Tunnel (checking official cloudflared)...")
		binPath, err := ensureCloudflaredBinary()
		if err != nil {
			tm.mu.Lock()
			if tm.state != "off" {
				tm.state = "error"
				tm.lastErr = err.Error()
			}
			tm.mu.Unlock()
			tm.logf("Secure HTTPS Tunnel failed: %v", err)
			return
		}

		tm.mu.Lock()
		if tm.state == "off" {
			tm.mu.Unlock()
			return
		}
		tm.state = "starting"
		tm.mu.Unlock()

		// Bind an isolated loopback-only listener for the tunnel (never exposed on LAN/firewall!)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			tm.setError(fmt.Errorf("local tunnel port error: %w", err))
			return
		}
		tcpAddr := ln.Addr().(*net.TCPAddr)
		srv := &http.Server{
			Handler:           tm.WrapWithTokenGuard(tm.handler),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    1 << 20,
		}
		go func() { _ = srv.Serve(ln) }()

		cmd := exec.Command(binPath, "tunnel", "--no-autoupdate", "--url", fmt.Sprintf("http://127.0.0.1:%d", tcpAddr.Port))
		hideCmdWindow(cmd)
		stderr, err := cmd.StderrPipe()
		if err != nil {
			_ = srv.Close()
			tm.setError(err)
			return
		}
		stdout, _ := cmd.StdoutPipe()

		if err := cmd.Start(); err != nil {
			_ = srv.Close()
			tm.setError(fmt.Errorf("failed to start cloudflared: %w", err))
			return
		}

		tm.mu.Lock()
		if tm.state == "off" {
			// User cancelled while starting — kill and reap child cleanly
			tm.mu.Unlock()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			_ = srv.Close()
			return
		}
		tm.server = srv
		tm.localPort = tcpAddr.Port
		tm.cmd = cmd
		tm.mu.Unlock()

		urlCh := make(chan string, 1)
		scanPipe := func(r io.Reader) {
			if r == nil {
				return
			}
			sc := bufio.NewScanner(r)
			for sc.Scan() {
				line := sc.Text()
				if m := reTryCloudflareURL.FindString(line); m != "" {
					select {
					case urlCh <- m:
					default:
					}
				}
			}
		}
		go scanPipe(stderr)
		go scanPipe(stdout)

		select {
		case pubURL := <-urlCh:
			tm.mu.Lock()
			if tm.cmd == cmd && tm.state != "off" {
				tm.publicURL = pubURL
				tm.state = "running"
				tm.lastErr = ""
			}
			tm.mu.Unlock()
			tm.logf("Secure HTTPS Tunnel ready (works across any VLAN/5G): %s/tablet", pubURL)
		case <-time.After(25 * time.Second):
			tm.Stop()
			_ = cmd.Wait()
			tm.setError(fmt.Errorf("timed out waiting for Cloudflare Quick Tunnel URL — check internet connection"))
			return
		}

		// Monitor child process exit so UI reflects unexpected disconnect cleanly
		_ = cmd.Wait()
		tm.mu.Lock()
		if tm.cmd == cmd {
			tm.cmd = nil
			if tm.server != nil {
				_ = tm.server.Close()
				tm.server = nil
			}
			if tm.state != "off" {
				tm.state = "error"
				tm.lastErr = "Secure tunnel disconnected — click to reconnect"
				tm.publicURL = ""
			}
		}
		tm.mu.Unlock()
	}()
}

func (tm *TunnelManager) setError(err error) {
	tm.mu.Lock()
	if tm.state != "off" {
		tm.state = "error"
		tm.lastErr = err.Error()
		tm.publicURL = ""
	}
	tm.mu.Unlock()
	tm.logf("Secure HTTPS Tunnel error: %v", err)
}

// Stop terminates cloudflared cleanly and shuts down the isolated tunnel listener.
func (tm *TunnelManager) Stop() {
	tm.mu.Lock()
	cmd := tm.cmd
	srv := tm.server
	wasActive := tm.state != "off"
	tm.cmd = nil
	tm.server = nil
	tm.state = "off"
	tm.publicURL = ""
	tm.lastErr = ""
	tm.token = ""
	tm.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
	if wasActive {
		tm.logf("Stopped Secure HTTPS Tunnel.")
	}
}
