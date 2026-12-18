//go:build windows

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	consoleMu sync.Mutex

	user32                  = syscall.NewLazyDLL("user32.dll")
	kernel32Thread          = syscall.NewLazyDLL("kernel32.dll")
	procGetForegroundWnd    = user32.NewProc("GetForegroundWindow")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procShowWindow          = user32.NewProc("ShowWindow")
	procIsIconic            = user32.NewProc("IsIconic")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput   = user32.NewProc("AttachThreadInput")
	procGetCurrentThreadID  = kernel32Thread.NewProc("GetCurrentThreadId")
	procSendInput           = user32.NewProc("SendInput")
	procGetKeyState         = user32.NewProc("GetKeyState")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
)

const (
	inputKeyboard     = 1
	keyEventFKeyUp    = 0x0002
	keyEventFScanCode = 0x0008
	swRestore         = 9

	vkShift    = 0x10
	vkControl  = 0x11
	vkCapital  = 0x14 // Caps Lock
	scanShift  = 0x2A
	vkGrave    = 0xC0
	scanGrave  = 0x29
	vkReturn   = 0x0D
	scanReturn = 0x1C
)

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// Windows x64 INPUT struct is 40 bytes total (4-byte type + 4-byte pad + 32-byte union).
type inputUnion struct {
	inputType uint32
	_         uint32
	ki        keybdInput
	_         [8]byte
}

type keyMapping struct {
	vk    uint16
	scan  uint16
	shift bool
}

// Hardware US-QWERTY virtual-key + scan-code table for ATS console commands.
var asciiKeyMap = map[rune]keyMapping{
	'a': {0x41, 0x1E, false}, 'b': {0x42, 0x30, false}, 'c': {0x43, 0x2E, false},
	'd': {0x44, 0x20, false}, 'e': {0x45, 0x12, false}, 'f': {0x46, 0x21, false},
	'g': {0x47, 0x22, false}, 'h': {0x48, 0x23, false}, 'i': {0x49, 0x17, false},
	'j': {0x4A, 0x24, false}, 'k': {0x4B, 0x25, false}, 'l': {0x4C, 0x26, false},
	'm': {0x4D, 0x32, false}, 'n': {0x4E, 0x31, false}, 'o': {0x4F, 0x18, false},
	'p': {0x50, 0x19, false}, 'q': {0x51, 0x10, false}, 'r': {0x52, 0x13, false},
	's': {0x53, 0x1F, false}, 't': {0x54, 0x14, false}, 'u': {0x55, 0x16, false},
	'v': {0x56, 0x2F, false}, 'w': {0x57, 0x11, false}, 'x': {0x58, 0x2D, false},
	'y': {0x59, 0x15, false}, 'z': {0x5A, 0x2C, false},

	'0': {0x30, 0x0B, false}, '1': {0x31, 0x02, false}, '2': {0x32, 0x03, false},
	'3': {0x33, 0x04, false}, '4': {0x34, 0x05, false}, '5': {0x35, 0x06, false},
	'6': {0x36, 0x07, false}, '7': {0x37, 0x08, false}, '8': {0x38, 0x09, false},
	'9': {0x39, 0x0A, false},

	' ': {0x20, 0x39, false},
	'-': {0xBD, 0x0C, false},
	'_': {0xBD, 0x0C, true},
	'.': {0xBE, 0x34, false},
	'/': {0xBF, 0x35, false},
}

func windowTitle(hwnd uintptr) string {
	buf := make([]uint16, 256)
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func isATSWindowTitle(title string) bool {
	lower := strings.ToLower(title)
	return strings.Contains(lower, "american truck simulator") &&
		!strings.Contains(lower, "chrome") &&
		!strings.Contains(lower, "edge") &&
		!strings.Contains(lower, "firefox") &&
		!strings.Contains(lower, "opera") &&
		!strings.Contains(lower, "brave")
}

func IsATSFocused() bool {
	hwnd, _, _ := procGetForegroundWnd.Call()
	if hwnd == 0 {
		return false
	}
	return isATSWindowTitle(windowTitle(hwnd))
}

var (
	enumATSMu     sync.Mutex
	enumFoundHwnd uintptr
)

var enumATSCallback = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		return 1
	}
	if isATSWindowTitle(windowTitle(hwnd)) {
		enumFoundHwnd = hwnd
		return 0
	}
	return 1
})

func findATSWindow() uintptr {
	enumATSMu.Lock()
	defer enumATSMu.Unlock()
	enumFoundHwnd = 0
	procEnumWindows.Call(enumATSCallback, 0)
	return enumFoundHwnd
}

// FocusATSWindow brings American Truck Simulator to the foreground and waits for it to unpause.
func FocusATSWindow() bool {
	if !IsATSFocused() {
		hwnd := findATSWindow()
		if hwnd == 0 {
			return false
		}
		if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
			procShowWindow.Call(hwnd, uintptr(swRestore))
		}

		fgHwnd, _, _ := procGetForegroundWnd.Call()
		curTID, _, _ := procGetCurrentThreadID.Call()
		fgTID, _, _ := procGetWindowThreadPID.Call(fgHwnd, 0)
		targetTID, _, _ := procGetWindowThreadPID.Call(hwnd, 0)

		if fgTID != 0 && fgTID != curTID {
			procAttachThreadInput.Call(curTID, fgTID, 1)
			defer procAttachThreadInput.Call(curTID, fgTID, 0)
		}
		if targetTID != 0 && targetTID != curTID {
			procAttachThreadInput.Call(curTID, targetTID, 1)
			defer procAttachThreadInput.Call(curTID, targetTID, 0)
		}

		procSetForegroundWindow.Call(hwnd)
	}

	// Wait up to 1.5s for ATS to regain DirectInput focus and finish unpausing from Alt-Tab.
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if IsATSFocused() {
			f := ReadLiveSCSTelemetry()
			if !f.Connected || !f.Paused {
				time.Sleep(150 * time.Millisecond)
				return true
			}
		}
		time.Sleep(60 * time.Millisecond)
	}
	return IsATSFocused()
}

func waitForPausedState(wantPaused bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		f := ReadLiveSCSTelemetry()
		if f.Connected && f.Paused == wantPaused {
			return true
		}
		time.Sleep(45 * time.Millisecond)
	}
	return false
}

func sendHWKey(vk, scan uint16, keyUp bool) {
	flags := uint32(keyEventFScanCode)
	if keyUp {
		flags |= keyEventFKeyUp
	}
	in := inputUnion{
		inputType: inputKeyboard,
		ki: keybdInput{
			wVk:     vk,
			wScan:   scan,
			dwFlags: flags,
		},
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

// tapPhysicalKey sends BOTH the virtual-key (wVk) AND hardware scan code (wScan) with dwFlags=0,
// matching a real physical keyboard press so BOTH ATS's DirectInput game loop AND the open
// console's Win32 text-input box recognize the ` key reliably.
func tapPhysicalKey(vk, scan uint16) {
	down := inputUnion{
		inputType: inputKeyboard,
		ki: keybdInput{
			wVk:     vk,
			wScan:   scan,
			dwFlags: 0,
		},
	}
	up := inputUnion{
		inputType: inputKeyboard,
		ki: keybdInput{
			wVk:     vk,
			wScan:   scan,
			dwFlags: keyEventFKeyUp,
		},
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&down)), unsafe.Sizeof(down))
	time.Sleep(50 * time.Millisecond)
	procSendInput.Call(1, uintptr(unsafe.Pointer(&up)), unsafe.Sizeof(up))
	time.Sleep(35 * time.Millisecond)
}

func tapHWKey(vk, scan uint16) {
	sendHWKey(vk, scan, false)
	time.Sleep(35 * time.Millisecond)
	sendHWKey(vk, scan, true)
	time.Sleep(25 * time.Millisecond)
}

func isCapsLockOn() bool {
	state, _, _ := procGetKeyState.Call(uintptr(vkCapital))
	return (state & 0x0001) != 0
}

// waitForModifiersReleased waits briefly so Ctrl/Shift from a global hotkey (Ctrl+Shift+S/T)
// are released before we type into ATS's case-sensitive developer console.
func waitForModifiersReleased(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sh, _, _ := procGetAsyncKeyState.Call(uintptr(vkShift))
		ct, _, _ := procGetAsyncKeyState.Call(uintptr(vkControl))
		if (sh&0x8000) == 0 && (ct&0x8000) == 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func typeCommandHardware(cmd string) {
	// If Caps Lock is currently ON, holding Shift on letters a-z produces guaranteed lowercase
	// without touching or toggling the user's Caps Lock keybind/LED!
	capsOn := isCapsLockOn()
	for _, r := range strings.ToLower(cmd) {
		km, ok := asciiKeyMap[r]
		if !ok {
			continue
		}
		needShift := km.shift
		if r >= 'a' && r <= 'z' && capsOn {
			needShift = !needShift
		}
		if needShift {
			sendHWKey(vkShift, scanShift, false)
			time.Sleep(24 * time.Millisecond)
		}
		sendHWKey(km.vk, km.scan, false)
		time.Sleep(24 * time.Millisecond)
		sendHWKey(km.vk, km.scan, true)
		time.Sleep(24 * time.Millisecond)
		if needShift {
			sendHWKey(vkShift, scanShift, true)
			time.Sleep(24 * time.Millisecond)
		}
	}
}

// waitForTimeJumpAndLiveFrames waits for ATS to finish processing g_set_time
// before sending the closing ` key.
func waitForTimeJumpAndLiveFrames(preGameTime uint32, maxWait time.Duration) {
	deadline := time.Now().Add(maxWait)

	// Minimum initial settle so ATS has received Enter and started executing the script.
	time.Sleep(350 * time.Millisecond)

	for time.Now().Before(deadline) {
		f := ReadLiveSCSTelemetry()
		if !f.Connected {
			return
		}
		if f.GameTimeMinutes != preGameTime {
			// g_set_time applied! Wait 1.8s for lighting/traffic/autosave to finish.
			time.Sleep(1800 * time.Millisecond)
			return
		}
		time.Sleep(60 * time.Millisecond)
	}
	time.Sleep(800 * time.Millisecond)
}

// SendATSConsoleBatch executes cmds via `exec /home/ats_lw.cfg` using a strict mutex
// and clean 1-tap open -> exec -> 1-tap close via KEYEVENTF_SCANCODE.
// When heavyTextureDelay is true (for 8K/16K skybox mods like Weather_4.0_16k),
// adds extra settle time after Enter so large VRAM texture loads don't swallow the closing ` key.
func SendATSConsoleBatch(summary string, cmds []string, autoFocus bool, heavyTextureDelay bool) error {
	if len(cmds) == 0 {
		return nil
	}

	consoleMu.Lock()
	defer consoleMu.Unlock()

	// Step 1: Write ats_lw.cfg BEFORE touching the keyboard.
	if _, err := WriteATSExecScript(summary, cmds); err != nil {
		return fmt.Errorf("failed to write %s: %w", atsExecScriptFilename, err)
	}

	// Step 2: Ensure ATS is focused.
	if !IsATSFocused() {
		if !autoFocus || !FocusATSWindow() {
			return errors.New("ATS window is not focused")
		}
	}

	// Step 3: Make sure ATS is connected and not sitting in the Escape pause menu.
	preFrame := ReadLiveSCSTelemetry()
	if !preFrame.Connected {
		return errors.New("ATS telemetry not active yet")
	}
	if preFrame.Paused {
		return errors.New("ATS is currently paused")
	}

	// Wait briefly if Ctrl or Shift is still held from a global hotkey (Ctrl+Shift+S/T).
	waitForModifiersReleased(500 * time.Millisecond)

	// Step 4: ONE clean KEYEVENTF_SCANCODE ` tap to OPEN the console.
	tapHWKey(vkGrave, scanGrave)
	time.Sleep(240 * time.Millisecond)

	// Step 5: Type `exec /home/ats_lw.cfg` + Enter (Caps-Lock safe!).
	typeCommandHardware(atsExecConsoleCommand)
	time.Sleep(90 * time.Millisecond)
	tapHWKey(vkReturn, scanReturn)

	// Wait for ATS to finish executing the script before sending the closing ` key.
	hasTime := false
	hasSkyboxOrWeather := false
	for _, c := range cmds {
		trimmed := strings.TrimSpace(c)
		if strings.HasPrefix(trimmed, "g_set_time") {
			hasTime = true
		}
		if strings.HasPrefix(trimmed, "g_set_skybox") || strings.HasPrefix(trimmed, "g_set_weather") {
			hasSkyboxOrWeather = true
		}
	}

	if hasTime {
		waitForTimeJumpAndLiveFrames(preFrame.GameTimeMinutes, 3*time.Second)
	} else {
		settleDelay := 450 * time.Millisecond
		if heavyTextureDelay && hasSkyboxOrWeather {
			settleDelay = 2000 * time.Millisecond
		}
		time.Sleep(settleDelay)
	}

	// Step 6: ONE clean KEYEVENTF_SCANCODE ` tap to CLOSE the console.
	// Never send a second blind retry tap (which would re-open it!).
	if IsATSFocused() {
		tapHWKey(vkGrave, scanGrave)
		time.Sleep(150 * time.Millisecond)
	}

	return nil
}

func OpenBrowser(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func OpenFolder(path string) {
	_ = exec.Command("explorer", path).Start()
}
