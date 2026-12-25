//go:build windows

package main

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueW  = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW = advapi32.NewProc("RegDeleteValueW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyRead         = 0x20019
	keySetValue     = 0x0002
	regSZ           = 1
	runSubKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName    = "ATSLiveWeather"
)

// IsAutoStartEnabled reports whether ATS-Live-Weather.exe is registered in HKCU\...\Run.
func IsAutoStartEnabled() bool {
	subKeyPtr, err := syscall.UTF16PtrFromString(runSubKey)
	if err != nil {
		return false
	}
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0,
		uintptr(keyRead),
		uintptr(unsafe.Pointer(&hKey)),
	)
	runtime.KeepAlive(subKeyPtr)
	if r != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	valPtr, _ := syscall.UTF16PtrFromString(runValueName)
	var dataType uint32
	var dataSize uint32
	q, _, _ := procRegQueryValueW.Call(
		hKey,
		uintptr(unsafe.Pointer(valPtr)),
		0,
		uintptr(unsafe.Pointer(&dataType)),
		0,
		uintptr(unsafe.Pointer(&dataSize)),
	)
	runtime.KeepAlive(valPtr)
	return q == 0 && dataSize > 2
}

// SetAutoStartEnabled adds or removes ATS-Live-Weather.exe from Windows Startup (no Admin needed).
func SetAutoStartEnabled(enable bool) error {
	subKeyPtr, err := syscall.UTF16PtrFromString(runSubKey)
	if err != nil {
		return err
	}
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0,
		uintptr(keySetValue),
		uintptr(unsafe.Pointer(&hKey)),
	)
	runtime.KeepAlive(subKeyPtr)
	if r != 0 {
		return fmt.Errorf("failed to open Windows startup registry key (code %d)", r)
	}
	defer procRegCloseKey.Call(hKey)

	valPtr, err := syscall.UTF16PtrFromString(runValueName)
	if err != nil {
		return err
	}

	if !enable {
		d, _, _ := procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valPtr)))
		runtime.KeepAlive(valPtr)
		// ERROR_FILE_NOT_FOUND (2) is fine when already removed
		if d != 0 && d != 2 {
			return fmt.Errorf("failed to remove startup entry (code %d)", d)
		}
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	quoted, err := syscall.UTF16FromString(`"` + exePath + `"`)
	if err != nil {
		return err
	}
	byteLen := uint32(len(quoted) * 2)
	s, _, _ := procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valPtr)),
		0,
		uintptr(regSZ),
		uintptr(unsafe.Pointer(&quoted[0])),
		uintptr(byteLen),
	)
	runtime.KeepAlive(valPtr)
	runtime.KeepAlive(quoted)
	if s != 0 {
		return fmt.Errorf("failed to save Windows startup entry (code %d)", s)
	}
	return nil
}
