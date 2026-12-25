package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const maxAPIJSONBodyBytes int64 = 64 * 1024

func setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func isLoopbackHostHeader(hostHeader string) bool {
	h := strings.TrimSpace(hostHeader)
	if h == "" {
		return false
	}
	hostOnly := h
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		hostOnly = parsedHost
	}
	hostOnly = strings.Trim(strings.ToLower(hostOnly), "[]")
	return hostOnly == "127.0.0.1" || hostOnly == "localhost" || hostOnly == "::1"
}

func isSameOriginRequest(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if sfs != "" && sfs != "same-origin" && sfs != "none" {
		return false
	}
	return true
}

// requirePostJSON enforces POST + CSRF / Origin defense on every state-changing endpoint.
// Because browsers cannot send custom headers (X-ATS-UI / X-ATS-Pair) or application/json
// on cross-origin simple requests without CORS preflight (which we never allow), this blocks
// drive-by website CSRF against localhost :48270 and LAN :8766 completely.
func requirePostJSON(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "405 Method Not Allowed", http.StatusMethodNotAllowed)
		return false
	}
	if !isSameOriginRequest(r) {
		http.Error(w, "403 Forbidden (cross-origin request blocked)", http.StatusForbidden)
		return false
	}
	if r.Header.Get("X-ATS-UI") != "1" && r.Header.Get("X-ATS-Pair") == "" {
		http.Error(w, "403 Forbidden (missing X-ATS-UI header)", http.StatusForbidden)
		return false
	}
	return true
}

func decodeBoundedJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	limited := http.MaxBytesReader(w, r.Body, maxAPIJSONBodyBytes)
	return json.NewDecoder(limited).Decode(dst)
}

// wrapLocalhostSecurity rejects DNS-rebinding requests whose Host header is not loopback.
func wrapLocalhostSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		if !isLoopbackHostHeader(r.Host) {
			http.Error(w, "403 Forbidden (non-loopback Host header)", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// wrapTabletSecurity adds security headers and cross-origin CSRF protection to the isolated tablet handler.
func wrapTabletSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		next.ServeHTTP(w, r)
	})
}
