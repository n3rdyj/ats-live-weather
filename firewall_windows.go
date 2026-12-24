//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	shell32FW         = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = shell32FW.NewProc("ShellExecuteW")
)

// AllowTabletFirewallRule triggers a single clean Windows UAC elevation prompt to add
// an inbound Windows Defender Firewall rule for TCP port 8766 (Private + Public + Domain)
// so phones and tablets on the same Wi-Fi can reach the Tablet Companion without timeouts.
func AllowTabletFirewallRule(port int) error {
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString("netsh.exe")
	paramsStr := fmt.Sprintf(
		`advfirewall firewall add rule name="ATS Live Weather Tablet (TCP %d)" dir=in action=allow protocol=TCP localport=%d remoteip=LocalSubnet profile=any`,
		port, port,
	)
	params, _ := syscall.UTF16PtrFromString(paramsStr)

	ret, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)),
		0,
		0, // SW_HIDE
	)
	if ret <= 32 {
		return fmt.Errorf("Windows UAC prompt was cancelled or declined (code %d)", ret)
	}
	return nil
}
