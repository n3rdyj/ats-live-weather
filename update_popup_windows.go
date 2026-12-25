//go:build windows

package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var procMessageBoxW = user32.NewProc("MessageBoxW")

const (
	mbYesNo           = 0x00000004
	mbIconInformation = 0x00000040
	mbSetForeground   = 0x00010000
	mbTopMost         = 0x00040000
	idYes             = 6
)

// ShowUpdatePopup shows a clean native Windows dialog with update version, notes,
// and a Yes button that opens the GitHub Release download page directly.
func ShowUpdatePopup(info UpdateInfo) {
	title := fmt.Sprintf("ATS Live Weather — Update Available (%s)", info.LatestVersion)
	notes := CleanReleaseNotes(info.Notes, 420)
	body := fmt.Sprintf(
		"A new version of ATS Live Weather is available!\n\n"+
			"Current version:  %s\n"+
			"New version:      %s\n\n"+
			"What's new:\n%s\n\n"+
			"Note: After downloading, click Quit App (System Tray or In-Game Menu), "+
			"replace ATS-Live-Weather.exe, and relaunch the app so this notice clears.\n\n"+
			"Open the GitHub download page now?",
		info.CurrentVersion, info.LatestVersion, notes,
	)

	titlePtr, _ := syscall.UTF16PtrFromString(title)
	bodyPtr, _ := syscall.UTF16PtrFromString(body)

	ret, _, _ := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(bodyPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(mbYesNo|mbIconInformation|mbSetForeground|mbTopMost),
	)
	runtime.KeepAlive(bodyPtr)
	runtime.KeepAlive(titlePtr)
	if ret == idYes {
		OpenBrowser(ValidateGitHubReleaseURL(info.DownloadURL))
	}
}
