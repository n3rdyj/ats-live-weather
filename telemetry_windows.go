//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const (
	fileMapRead = 0x0004
	mmfReadSize = 4400 // Covers through Zone 12 (special_b.onJob at offset 4300)
)

var (
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procOpenFileMapW  = kernel32.NewProc("OpenFileMappingW")
	procMapViewOfFile = kernel32.NewProc("MapViewOfFile")
	procUnmapViewFile = kernel32.NewProc("UnmapViewOfFile")
	procCloseHandle   = kernel32.NewProc("CloseHandle")
)

// ReadLiveSCSTelemetry reads `Local\SCSTelemetry` shared memory exposed by scs-telemetry.dll.
func ReadLiveSCSTelemetry() TelemetryFrame {
	namePtr, err := syscall.UTF16PtrFromString(`Local\SCSTelemetry`)
	if err != nil {
		return TelemetryFrame{}
	}

	handle, _, _ := procOpenFileMapW.Call(
		uintptr(fileMapRead),
		0,
		uintptr(unsafe.Pointer(namePtr)),
	)
	if handle == 0 {
		return TelemetryFrame{}
	}
	defer procCloseHandle.Call(handle)

	addr, _, _ := procMapViewOfFile.Call(
		handle,
		uintptr(fileMapRead),
		0,
		0,
		uintptr(mmfReadSize),
	)
	if addr == 0 {
		return TelemetryFrame{}
	}
	defer procUnmapViewFile.Call(addr)

	buf := make([]byte, mmfReadSize)
	src := unsafe.Slice((*byte)(unsafe.Pointer(addr)), mmfReadSize)
	copy(buf, src)

	return ParseSCSTelemetryBytes(buf)
}
