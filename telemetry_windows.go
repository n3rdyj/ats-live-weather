//go:build windows

package main

import (
	"runtime"
	"sync"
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
	procRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")

	// Pre-allocated once at startup so polling telemetry allocates zero heap memory.
	mmfNameUTF16, _ = syscall.UTF16PtrFromString(`Local\SCSTelemetry`)
	mmfBufMu        sync.Mutex
	mmfReadBuf      [mmfReadSize]byte
)

// ReadLiveSCSTelemetry reads `Local\SCSTelemetry` shared memory exposed by scs-telemetry.dll.
func ReadLiveSCSTelemetry() TelemetryFrame {
	if mmfNameUTF16 == nil {
		return TelemetryFrame{}
	}

	handle, _, _ := procOpenFileMapW.Call(
		uintptr(fileMapRead),
		0,
		uintptr(unsafe.Pointer(mmfNameUTF16)),
	)
	runtime.KeepAlive(mmfNameUTF16)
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

	mmfBufMu.Lock()
	procRtlMoveMemory.Call(
		uintptr(unsafe.Pointer(&mmfReadBuf[0])),
		addr,
		uintptr(mmfReadSize),
	)
	runtime.KeepAlive(&mmfReadBuf)
	frame := ParseSCSTelemetryBytes(mmfReadBuf[:])
	mmfBufMu.Unlock()

	return frame
}
