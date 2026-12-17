//go:build !windows

package main

import "os"

// ReadLiveSCSTelemetry reads `/dev/shm/SCSTelemetry` on Linux/macOS when scs-sdk-plugin is installed.
func ReadLiveSCSTelemetry() TelemetryFrame {
	for _, p := range []string{"/dev/shm/SCSTelemetry", "/tmp/SCSTelemetry"} {
		data, err := os.ReadFile(p)
		if err == nil && len(data) >= 2224 {
			return ParseSCSTelemetryBytes(data)
		}
	}
	return TelemetryFrame{}
}
