//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	shell32FW         = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = shell32FW.NewProc("ShellExecuteW")
)

func systemNetshPath() string {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	return filepath.Join(sysRoot, "System32", "netsh.exe")
}

func runElevatedNetsh(paramsStr string) error {
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(systemNetshPath())
	params, _ := syscall.UTF16PtrFromString(paramsStr)

	ret, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)),
		0,
		0, // SW_HIDE
	)
	runtime.KeepAlive(verb)
	runtime.KeepAlive(file)
	runtime.KeepAlive(params)
	if ret <= 32 {
		return fmt.Errorf("Windows UAC prompt was cancelled or declined (code %d)", ret)
	}
	return nil
}

// AllowTabletFirewallRule adds an inbound Windows Defender Firewall rule for TCP port 8766
// scoped strictly to private RFC1918 home LAN/VLAN ranges (10.x, 172.16-31.x, 192.168.x).
func AllowTabletFirewallRule(port int) error {
	paramsStr := fmt.Sprintf(
		`advfirewall firewall add rule name="ATS Live Weather Tablet (TCP %d)" dir=in action=allow protocol=TCP localport=%d remoteip=10.0.0.0/8,172.16.0.0/12,192.168.0.0/16 profile=any`,
		port, port,
	)
	return runElevatedNetsh(paramsStr)
}

// RemoveTabletFirewallRule cleanly removes the inbound Windows Defender Firewall rule for TCP port 8766.
func RemoveTabletFirewallRule(port int) error {
	paramsStr := fmt.Sprintf(
		`advfirewall firewall delete rule name="ATS Live Weather Tablet (TCP %d)"`,
		port,
	)
	return runElevatedNetsh(paramsStr)
}
