//go:build !windows

package main

import "fmt"

func ShowUpdatePopup(info UpdateInfo) {
	fmt.Printf("Update available: %s -> %s (%s)\n", info.CurrentVersion, info.LatestVersion, info.DownloadURL)
}
