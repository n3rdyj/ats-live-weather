package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const tabletLANPort = 8766

// LANServerManager manages an opt-in local Wi-Fi HTTP listener on :8766 for tablets/phones.
// When TabletMode is OFF (default), zero LAN sockets are opened and zero firewall prompts occur.
type LANServerManager struct {
	mu          sync.Mutex
	handler     http.Handler
	server      *http.Server
	running     bool
	lastErr     string
	cachedIPs   []string
	cachedIPsAt time.Time
}

func NewLANServerManager(handler http.Handler) *LANServerManager {
	return &LANServerManager{handler: handler}
}

func (m *LANServerManager) SetEnabled(enable bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if enable {
		if m.running {
			return nil
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", tabletLANPort))
		if err != nil {
			m.lastErr = err.Error()
			return err
		}
		srv := &http.Server{
			Handler:           m.handler,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    1 << 20,
		}
		m.server = srv
		m.running = true
		m.lastErr = ""
		m.cachedIPsAt = time.Time{} // Refresh IPs on enable
		go func() {
			_ = srv.Serve(ln)
			m.mu.Lock()
			if m.server == srv {
				m.running = false
				m.server = nil
			}
			m.mu.Unlock()
		}()
		return nil
	}

	if !m.running || m.server == nil {
		return nil
	}
	srv := m.server
	m.running = false
	m.server = nil
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	return nil
}

type TabletInfo struct {
	Enabled    bool     `json:"enabled"`
	Running    bool     `json:"running"`
	Port       int      `json:"port"`
	PrimaryURL string   `json:"primaryUrl"`
	LocalURL   string   `json:"localUrl"`
	AllURLs    []string `json:"allUrls"`
	Error      string   `json:"error,omitempty"`
}

func (m *LANServerManager) Info(enabled bool, localBaseURL string) TabletInfo {
	m.mu.Lock()
	running := m.running
	lastErr := m.lastErr
	ips := append([]string(nil), m.cachedIPs...)
	needRefresh := m.cachedIPsAt.IsZero() || time.Since(m.cachedIPsAt) > 30*time.Second
	m.mu.Unlock()

	if needRefresh {
		fresh := DetectLANIPv4s()
		m.mu.Lock()
		m.cachedIPs = fresh
		m.cachedIPsAt = time.Now()
		m.mu.Unlock()
		ips = fresh
	}
	var urls []string
	for _, ip := range ips {
		urls = append(urls, fmt.Sprintf("http://%s:%d/tablet", ip, tabletLANPort))
	}
	localURL := strings.TrimRight(localBaseURL, "/") + "/tablet"
	if localBaseURL == "" {
		localURL = "http://127.0.0.1:48270/tablet"
	}
	primary := localURL
	if len(urls) > 0 {
		primary = urls[0]
	}
	return TabletInfo{
		Enabled:    enabled,
		Running:    running,
		Port:       tabletLANPort,
		PrimaryURL: primary,
		LocalURL:   localURL,
		AllURLs:    urls,
		Error:      lastErr,
	}
}

// detectOutboundIPv4 asks the OS routing table which local IPv4 interface routes out
// to the home router/internet (UDP dial sends zero network packets).
func detectOutboundIPv4() string {
	conn, err := net.DialTimeout("udp4", "1.1.1.1:80", 300*time.Millisecond)
	if err != nil {
		return ""
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil {
		if ip4 := addr.IP.To4(); ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
			return ip4.String()
		}
	}
	return ""
}

// DetectLANIPv4s returns real private Wi-Fi/Ethernet IPv4 addresses sorted with the
// active default-route interface first, skipping loopback and virtual adapters.
func DetectLANIPv4s() []string {
	var ordered []string
	seen := map[string]bool{}
	addUnique := func(ip string) {
		if ip != "" && !seen[ip] {
			seen[ip] = true
			ordered = append(ordered, ip)
		}
	}

	// 1. Primary active router-facing IPv4 first!
	if primary := detectOutboundIPv4(); primary != "" {
		addUnique(primary)
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return ordered
	}
	var preferred, secondary []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lower := strings.ToLower(iface.Name)
		if strings.Contains(lower, "vethernet") || strings.Contains(lower, "wsl") ||
			strings.Contains(lower, "docker") || strings.Contains(lower, "virtualbox") ||
			strings.Contains(lower, "vmware") || strings.Contains(lower, "tailscale") ||
			strings.Contains(lower, "zerotier") || strings.Contains(lower, "loopback") ||
			strings.Contains(lower, "bluetooth") || strings.Contains(lower, "nordlynx") ||
			strings.Contains(lower, "wireguard") || strings.Contains(lower, "tun") ||
			strings.Contains(lower, "tap") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			s := ip4.String()
			if ip4[0] == 192 && ip4[1] == 168 {
				preferred = append(preferred, s)
			} else if ip4[0] == 10 || (ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31) {
				secondary = append(secondary, s)
			}
		}
	}
	for _, ip := range preferred {
		addUnique(ip)
	}
	for _, ip := range secondary {
		addUnique(ip)
	}
	return ordered
}
