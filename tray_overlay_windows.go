//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	gdi32   = syscall.NewLazyDLL("gdi32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")

	procRegisterClassExW          = user32.NewProc("RegisterClassExW")
	procCreateWindowExW           = user32.NewProc("CreateWindowExW")
	procDefWindowProcW            = user32.NewProc("DefWindowProcW")
	procDestroyWindow             = user32.NewProc("DestroyWindow")
	procPostQuitMessage           = user32.NewProc("PostQuitMessage")
	procGetMessageW               = user32.NewProc("GetMessageW")
	procTranslateMessage          = user32.NewProc("TranslateMessage")
	procDispatchMessageW          = user32.NewProc("DispatchMessageW")
	procShowWindowOverlay         = user32.NewProc("ShowWindow")
	procUpdateWindow              = user32.NewProc("UpdateWindow")
	procInvalidateRect            = user32.NewProc("InvalidateRect")
	procBeginPaint                = user32.NewProc("BeginPaint")
	procEndPaint                  = user32.NewProc("EndPaint")
	procFillRect                  = user32.NewProc("FillRect")
	procFrameRect                 = user32.NewProc("FrameRect")
	procDrawTextW                 = user32.NewProc("DrawTextW")
	procSetLayeredWindowAttrs     = user32.NewProc("SetLayeredWindowAttributes")
	procSetWindowPos              = user32.NewProc("SetWindowPos")
	procGetWindowLongPtrW         = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW         = user32.NewProc("SetWindowLongPtrW")
	procGetSystemMetrics          = user32.NewProc("GetSystemMetrics")
	procSetTimer                  = user32.NewProc("SetTimer")
	procKillTimer                 = user32.NewProc("KillTimer")
	procRegisterHotKey            = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey          = user32.NewProc("UnregisterHotKey")
	procLoadIconW                 = user32.NewProc("LoadIconW")
	procLoadCursorW               = user32.NewProc("LoadCursorW")
	procCreatePopupMenu           = user32.NewProc("CreatePopupMenu")
	procAppendMenuW               = user32.NewProc("AppendMenuW")
	procTrackPopupMenu            = user32.NewProc("TrackPopupMenu")
	procDestroyMenu               = user32.NewProc("DestroyMenu")
	procGetCursorPos              = user32.NewProc("GetCursorPos")
	procPostMessageW              = user32.NewProc("PostMessageW")
	procGetModuleHandleW          = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW          = shell32.NewProc("Shell_NotifyIconW")
	procCreateCompatibleDC        = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap    = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject              = gdi32.NewProc("SelectObject")
	procDeleteObject              = gdi32.NewProc("DeleteObject")
	procDeleteDC                  = gdi32.NewProc("DeleteDC")
	procBitBlt                    = gdi32.NewProc("BitBlt")
	procCreateSolidBrush          = gdi32.NewProc("CreateSolidBrush")
	procCreateFontW               = gdi32.NewProc("CreateFontW")
	procSetBkMode                 = gdi32.NewProc("SetBkMode")
	procSetTextColor              = gdi32.NewProc("SetTextColor")
	procRoundRect                 = gdi32.NewProc("RoundRect")
	procCreatePen                 = gdi32.NewProc("CreatePen")
)

const (
	wsPopup            = 0x80000000
	wsExTopmost        = 0x00000008
	wsExTransparent    = 0x00000020
	wsExToolWindow     = 0x00000080
	wsExLayered        = 0x00080000
	wsExNoActivate     = 0x08000000
	gwlExStyle         = ^uintptr(19) // -20
	lwaAlpha           = 0x00000002
	swHide             = 0
	swShowNoActivate   = 4
	swShow             = 5
	swpNoActivate      = 0x0010
	swpFrameChanged    = 0x0020
	swpShowWindow      = 0x0040
	hwndTopmost        = ^uintptr(0) // -1
	smCxScreen         = 0
	smCyScreen         = 1
	srccopy            = 0x00CC0020
	transparentBk      = 1
	dtLeft             = 0x00000000
	dtCenter           = 0x00000001
	dtVCenter          = 0x00000004
	dtSingleLine       = 0x00000020
	dtEndEllipsis      = 0x00008000
	psSolid            = 0
	idiApplication     = 32512
	idcArrow           = 32512

	wmDestroy          = 0x0002
	wmPaint            = 0x000F
	wmClose            = 0x0010
	wmEraseBkgnd       = 0x0014
	wmMouseActivate    = 0x0021
	maNoActivate       = 3
	wmKeyDown          = 0x0100
	wmCommand          = 0x0111
	wmTimer            = 0x0113
	wmMouseMove        = 0x0200
	wmLButtonUp        = 0x0202
	wmRButtonUp        = 0x0205
	wmHotKey           = 0x0312
	wmApp              = 0x8000
	wmTrayCallback     = wmApp + 1
	wmRequestQuit      = wmApp + 2

	nimAdd             = 0x00000000
	nimDelete          = 0x00000002
	nifMessage         = 0x00000001
	nifIcon            = 0x00000002
	nifTip             = 0x00000004

	mfString           = 0x00000000
	mfChecked          = 0x00000008
	mfSeparator        = 0x00000800
	tpmBottomAlign     = 0x0020
	tpmRightButton     = 0x0002

	modControl         = 0x0002
	modShift           = 0x0004
	modNoRepeat        = 0x4000
	vkEscape           = 0x1B

	hotkeyToggleMenu   = 1
	hotkeyToggleHUD    = 2
	hotkeySyncWeather  = 3
	hotkeySyncTime     = 4

	timerRefreshID     = 1

	trayCmdToggleHUD   = 1001
	trayCmdToggleMenu  = 1002
	trayCmdLiveKeys    = 1003
	trayCmdWheelSafe   = 1004
	trayCmdSyncWeather = 1005
	trayCmdSyncTime    = 1006
	trayCmdOpenWeb     = 1007
	trayCmdQuit        = 1008
	trayCmdAutoStart   = 1009
	trayCmdAutoHide    = 1010
	trayCmdOpenUpdate  = 1011
	trayCmdCheckUpdate = 1012

	overlayWidth       = 376
	compactHeight      = 84
	menuHeight         = 436
	menuUpdateExtra    = 58
	cornerMargin       = 18
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     winRect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeoutOrVer    uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
}

type hudButton struct {
	id     string
	label  string
	rect   winRect
	bg     uint32
	fg     uint32
	border uint32
}

func rgb(r, g, b byte) uint32 {
	return uint32(r) | (uint32(g) << 8) | (uint32(b) << 16)
}

var (
	colBg       = rgb(15, 23, 42)
	colCard     = rgb(30, 41, 59)
	colCardHov  = rgb(51, 65, 85)
	colBorder   = rgb(51, 65, 85)
	colAccent   = rgb(56, 189, 248)
	colText     = rgb(248, 250, 252)
	colMuted    = rgb(148, 163, 184)
	colGreen    = rgb(34, 197, 94)
	colGreenBg  = rgb(20, 83, 45)
	colAmber    = rgb(245, 158, 11)
	colRedBg    = rgb(127, 29, 29)
	colRedText  = rgb(252, 165, 165)
)

type desktopOverlay struct {
	app           *AppState
	dashboardURL  string
	hwnd          uintptr
	fontTitle     uintptr
	fontBody      uintptr
	fontSmall     uintptr
	fontTiny      uintptr
	userHidden    bool
	showingNow    bool
	menuOpen      bool
	hoverID       string
	lastRenderKey string
	lastGeomKey   string
	buttons       []hudButton
}

var (
	globalOverlay *desktopOverlay
	overlayHwnd   atomic.Uintptr
)

// RequestAppQuit cleanly shuts down the Win32 tray + overlay message loop.
func RequestAppQuit() {
	if hwnd := overlayHwnd.Load(); hwnd != 0 {
		procPostMessageW.Call(hwnd, wmRequestQuit, 0, 0)
	}
}

func createFont(size int32, weight int32) uintptr {
	face, _ := syscall.UTF16PtrFromString("Segoe UI")
	h, _, _ := procCreateFontW.Call(
		uintptr(-size), 0, 0, 0, uintptr(weight),
		0, 0, 0, 1, 0, 0, 5, 0, // CLEARTYPE_QUALITY = 5
		uintptr(unsafe.Pointer(face)),
	)
	return h
}

func (o *desktopOverlay) initFonts() {
	o.fontTitle = createFont(15, 700)
	o.fontBody = createFont(13, 600)
	o.fontSmall = createFont(12, 400)
	o.fontTiny = createFont(11, 500)
}

func (o *desktopOverlay) destroyFonts() {
	for _, f := range []uintptr{o.fontTitle, o.fontBody, o.fontSmall, o.fontTiny} {
		if f != 0 {
			procDeleteObject.Call(f)
		}
	}
}

func (o *desktopOverlay) currentCorner() string {
	o.app.mu.Lock()
	c := o.app.settings.HUDCorner
	o.app.mu.Unlock()
	if c == "" {
		return "top-left"
	}
	return c
}

// shouldShowHUD decides if the floating HUD should currently be visible on screen.
// When AutoHideWhenClosed is ON (default), the HUD stays hidden while ATS is closed
// and automatically appears the instant ATS connects!
func (o *desktopOverlay) shouldShowHUD() bool {
	if o.menuOpen {
		return true
	}
	o.app.mu.Lock()
	autoHide := o.app.settings.AutoHideWhenClosed
	hidePC := o.app.settings.HidePCHUD
	connected := o.app.telemetry.Connected
	demo := o.app.settings.DemoMode
	o.app.mu.Unlock()
	if hidePC {
		return false
	}
	if autoHide && !connected && !demo {
		return false
	}
	return true
}

func formatHUDLoadLine(onJob bool, cargoName string, cargoLbs int, cityDst string, distMiles float64, etaSec float64) string {
	if !onJob {
		return ""
	}
	cargo := strings.TrimSpace(cargoName)
	dst := strings.TrimSpace(cityDst)
	if cargo == "" && dst == "" && distMiles <= 0 {
		return ""
	}
	var left string
	if cargo != "" && cargoLbs > 0 {
		left = fmt.Sprintf("Load: %s (%dk lbs)", cargo, (cargoLbs+500)/1000)
	} else if cargo != "" {
		left = "Load: " + cargo
	} else {
		left = "Delivery"
	}
	if dst != "" {
		left += " -> " + dst
	}
	if distMiles > 0.5 {
		distStr := fmt.Sprintf("%.0f mi left", distMiles)
		if etaSec >= 60 {
			totMin := int(etaSec/60.0 + 0.5)
			h := totMin / 60
			m := totMin % 60
			if h > 0 {
				distStr += fmt.Sprintf(" (%dh %dm)", h, m)
			} else {
				distStr += fmt.Sprintf(" (%dm)", m)
			}
		}
		return left + "  •  " + distStr
	}
	return left
}

func (o *desktopOverlay) hudLayoutSnapshot() (corner string, slim bool, opacity int, hasLoad bool, hasAlert bool) {
	o.app.mu.Lock()
	corner = o.app.settings.HUDCorner
	slim = o.app.settings.HUDSlimMode
	opacity = o.app.settings.HUDOpacity
	t := o.app.telemetry
	hasLoad = formatHUDLoadLine(t.OnJob, t.CargoName, t.CargoWeightLbs, t.CityDst, t.RouteDistMiles, t.RouteTimeSec) != ""
	if o.app.weather != nil && len(o.app.weather.Alerts) > 0 {
		hasAlert = true
	}
	o.app.mu.Unlock()
	if corner == "" {
		corner = "top-left"
	}
	if opacity < 60 || opacity > 100 {
		opacity = 88
	}
	return corner, slim, opacity, hasLoad, hasAlert
}

func (o *desktopOverlay) currentCompactDims(slim bool, hasLoad bool, hasAlert bool) (int32, int32) {
	if slim {
		h := int32(36)
		if hasLoad {
			h += 17
		}
		if hasAlert {
			h += 18
		}
		return 486, h
	}
	h := int32(compactHeight)
	if hasLoad {
		h += 17
	}
	if hasAlert {
		h += 17
	}
	return int32(overlayWidth), h
}

func (o *desktopOverlay) currentMenuHeight() int32 {
	o.app.mu.Lock()
	avail := o.app.updateInfo.Available
	o.app.mu.Unlock()
	if avail {
		return menuHeight + 42 + menuUpdateExtra
	}
	return menuHeight + 42
}

func (o *desktopOverlay) updateWindowGeometry() {
	if o.hwnd == 0 {
		return
	}

	// When the interactive menu is open, activate it so ATS releases the hidden mouse cursor
	// and you can click buttons cleanly. When collapsed to the compact HUD, keep it click-through
	// and non-activating so it never interrupts driving.
	exStyle, _, _ := procGetWindowLongPtrW.Call(o.hwnd, gwlExStyle)
	if o.menuOpen {
		exStyle &^= (wsExTransparent | wsExNoActivate)
	} else {
		exStyle |= (wsExTransparent | wsExNoActivate)
	}
	procSetWindowLongPtrW.Call(o.hwnd, gwlExStyle, exStyle)

	show := o.shouldShowHUD()
	o.showingNow = show
	if !show {
		procShowWindowOverlay.Call(o.hwnd, swHide)
		return
	}

	corner, slim, opacity, hasLoad, hasAlert := o.hudLayoutSnapshot()
	o.lastGeomKey = fmt.Sprintf("%v|%s|%v|%d|%v|%v", o.menuOpen, corner, slim, opacity, hasLoad, hasAlert)

	alphaPct := opacity
	if o.menuOpen {
		alphaPct = 96
	}
	alphaByte := byte((alphaPct * 255) / 100)
	procSetLayeredWindowAttrs.Call(o.hwnd, 0, uintptr(alphaByte), lwaAlpha)

	screenW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	screenH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	w, h := o.currentCompactDims(slim, hasLoad, hasAlert)
	if o.menuOpen {
		w = int32(overlayWidth)
		h = o.currentMenuHeight()
	}

	x := int32(cornerMargin)
	y := int32(cornerMargin)
	switch corner {
	case "top-center":
		x = (int32(screenW) - w) / 2
		y = 12
	case "top-right":
		x = int32(screenW) - w - cornerMargin
		y = cornerMargin
	case "bottom-left":
		x = cornerMargin
		y = int32(screenH) - h - cornerMargin - 42
	case "bottom-center":
		x = (int32(screenW) - w) / 2
		y = int32(screenH) - h - cornerMargin - 42
	case "bottom-right":
		x = int32(screenW) - w - cornerMargin
		y = int32(screenH) - h - cornerMargin - 42
	}

	flags := uintptr(swpFrameChanged | swpShowWindow)
	if !o.menuOpen {
		flags |= swpNoActivate
	}
	procSetWindowPos.Call(o.hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), flags)
	if o.menuOpen {
		procShowWindowOverlay.Call(o.hwnd, swShow)
		procSetForegroundWindow.Call(o.hwnd)
	} else {
		procShowWindowOverlay.Call(o.hwnd, swShowNoActivate)
	}
	procInvalidateRect.Call(o.hwnd, 0, 0)
}

func (o *desktopOverlay) toggleMenu() {
	if o.menuOpen {
		o.menuOpen = false
	} else {
		o.userHidden = false
		o.menuOpen = true
	}
	o.hoverID = ""
	o.updateWindowGeometry()
}

func (o *desktopOverlay) toggleHUD() {
	o.app.mu.Lock()
	if o.showingNow {
		o.userHidden = true
		o.app.settings.HidePCHUD = true
		o.menuOpen = false
	} else {
		o.userHidden = false
		o.app.settings.HidePCHUD = false
	}
	o.app.saveSettings()
	o.app.mu.Unlock()
	o.hoverID = ""
	o.updateWindowGeometry()
}

func (o *desktopOverlay) closeMenuToCompact() {
	if o.menuOpen {
		o.menuOpen = false
		o.hoverID = ""
		o.updateWindowGeometry()
	}
}

func (o *desktopOverlay) buildMenuButtons() []hudButton {
	o.app.mu.Lock()
	live := o.app.settings.LiveKeys
	wheel := o.app.settings.WheelSafeStoppedOnly
	timeMode := o.app.settings.TimeSyncMode
	corner := o.app.settings.HUDCorner
	slim := o.app.settings.HUDSlimMode
	opacity := o.app.settings.HUDOpacity
	activeCat := ""
	if o.app.weather != nil {
		activeCat = o.app.weather.Category
	}
	o.app.mu.Unlock()
	if corner == "" {
		corner = "top-left"
	}
	if opacity < 60 || opacity > 100 {
		opacity = 88
	}

	var btns []hudButton
	pad := int32(14)
	gap := int32(8)
	col4W := (int32(overlayWidth) - 2*pad - 3*gap) / 4
	col3W := (int32(overlayWidth) - 2*pad - 2*gap) / 3
	col2W := (int32(overlayWidth) - 2*pad - gap) / 2

	addWeatherBtn := func(row, col, totalCols int32, id, label string) {
		btnW := col3W
		if totalCols == 4 {
			btnW = col4W
		}
		x := pad + col*(btnW+gap)
		y := int32(126) + row*38
		border := colBorder
		if activeCat == id {
			border = colAccent
		}
		btns = append(btns, hudButton{
			id:     "weather:" + id,
			label:  label,
			rect:   winRect{x, y, x + btnW, y + 32},
			bg:     colCard,
			fg:     colText,
			border: border,
		})
	}

	addWeatherBtn(0, 0, 3, "clear", "Clear")
	addWeatherBtn(0, 1, 3, "cloudy", "Cloudy")
	addWeatherBtn(0, 2, 3, "overcast", "Overcast")
	addWeatherBtn(1, 0, 4, "fog", "Fog")
	addWeatherBtn(1, 1, 4, "rain", "Rain")
	addWeatherBtn(1, 2, 4, "snow", "Snow")
	addWeatherBtn(1, 3, 4, "storm", "Storm")

	// Action buttons (y = 212)
	btns = append(btns,
		hudButton{
			id: "sync_weather", label: "Sync Live Weather",
			rect: winRect{pad, 212, pad + col2W, 246},
			bg:   colAccent, fg: rgb(8, 47, 73), border: colAccent,
		},
		hudButton{
			id: "sync_time", label: "Sync Time Once",
			rect: winRect{pad + col2W + gap, 212, pad + 2*col2W + gap, 246},
			bg:   colCard, fg: colText, border: colBorder,
		},
	)

	// Toggle row 1 (y = 262)
	liveLabel := "Live Control: OFF"
	liveBg, liveBorder := colCard, colBorder
	if live {
		liveLabel = "Live Control: ON"
		liveBg, liveBorder = colGreenBg, colGreen
	}
	wheelLabel := "Wheel-Safe: OFF"
	wheelBg, wheelBorder := colCard, colBorder
	if wheel {
		wheelLabel = "Wheel-Safe: ON"
		wheelBg, wheelBorder = colGreenBg, colGreen
	}
	btns = append(btns,
		hudButton{
			id: "toggle_live", label: liveLabel,
			rect: winRect{pad, 262, pad + col2W, 296},
			bg:   liveBg, fg: colText, border: liveBorder,
		},
		hudButton{
			id: "toggle_wheel", label: wheelLabel,
			rect: winRect{pad + col2W + gap, 262, pad + 2*col2W + gap, 296},
			bg:   wheelBg, fg: colText, border: wheelBorder,
		},
	)

	// Toggle row 2 (y = 304)
	timeShort := "Time: Between Jobs"
	switch timeMode {
	case "startup":
		timeShort = "Time: Startup Only"
	case "off":
		timeShort = "Time: Off"
	case "continuous_forward":
		timeShort = "Time: Safe Forward"
	}
	cornerLabel := "HUD: " + corner
	btns = append(btns,
		hudButton{
			id: "cycle_time", label: timeShort,
			rect: winRect{pad, 304, pad + col2W, 338},
			bg:   colCard, fg: colText, border: colBorder,
		},
		hudButton{
			id: "cycle_corner", label: cornerLabel,
			rect: winRect{pad + col2W + gap, 304, pad + 2*col2W + gap, 338},
			bg:   colCard, fg: colText, border: colBorder,
		},
	)

	// Toggle row 3: Slim Visor Mode & Opacity (y = 346)
	slimLabel := "Style: Standard HUD"
	slimBg, slimBorder := colCard, colBorder
	if slim {
		slimLabel = "Style: Slim 1-Line"
		slimBg, slimBorder = colGreenBg, colGreen
	}
	btns = append(btns,
		hudButton{
			id: "toggle_slim", label: slimLabel,
			rect: winRect{pad, 346, pad + col2W, 380},
			bg:   slimBg, fg: colText, border: slimBorder,
		},
		hudButton{
			id: "cycle_opacity", label: fmt.Sprintf("HUD Opacity: %d%%", opacity),
			rect: winRect{pad + col2W + gap, 346, pad + 2*col2W + gap, 380},
			bg:   colCard, fg: colText, border: colBorder,
		},
	)

	// Footer row (y = 400)
	btns = append(btns,
		hudButton{
			id: "open_web", label: "Web Setup",
			rect: winRect{pad, 400, pad + col3W, 434},
			bg:   colCard, fg: colAccent, border: colBorder,
		},
		hudButton{
			id: "close_menu", label: "Hide Menu",
			rect: winRect{pad + col3W + gap, 400, pad + 2*col3W + gap, 434},
			bg:   colCard, fg: colText, border: colBorder,
		},
		hudButton{
			id: "quit_app", label: "Quit App",
			rect: winRect{pad + 2*(col3W+gap), 400, pad + 3*col3W + 2*gap, 434},
			bg:   colRedBg, fg: colRedText, border: colRedBg,
		},
	)

	// Optional Update Available download button when a newer GitHub Release exists!
	o.app.mu.Lock()
	upd := o.app.updateInfo
	o.app.mu.Unlock()
	if upd.Available {
		btns = append(btns, hudButton{
			id:     "open_update",
			label:  fmt.Sprintf("Update Available: %s -> Download", upd.LatestVersion),
			rect:   winRect{pad, 446, int32(overlayWidth) - pad, 480},
			bg:     colAccent,
			fg:     rgb(8, 47, 73),
			border: colAccent,
		})
	}

	return btns
}

func drawText(hdc uintptr, font uintptr, color uint32, text string, r winRect, flags uint32) {
	oldFont, _, _ := procSelectObject.Call(hdc, font)
	procSetTextColor.Call(hdc, uintptr(color))
	ptr, _ := syscall.UTF16PtrFromString(text)
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(ptr)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), uintptr(flags))
	runtime.KeepAlive(ptr)
	procSelectObject.Call(hdc, oldFont)
}

func fillRoundedBox(hdc uintptr, r winRect, bg, border uint32, radius int32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(bg))
	pen, _, _ := procCreatePen.Call(psSolid, 1, uintptr(border))
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	procRoundRect.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(radius), uintptr(radius))
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)
}

func (o *desktopOverlay) paint() {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(o.hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(o.hwnd, uintptr(unsafe.Pointer(&ps)))

	// Snapshot live app state
	o.app.mu.Lock()
	conn := o.app.telemetry.Connected
	paused := o.app.telemetry.Paused
	onJob := o.app.telemetry.OnJob
	tSnap := o.app.telemetry
	demo := o.app.settings.DemoMode
	liveKeys := o.app.settings.LiveKeys
	icyActive := o.app.settings.IcyHandlingActive
	slimMode := o.app.settings.HUDSlimMode
	pendingAuto := o.app.pendingAutoReason
	wRep := o.app.weather
	upd := o.app.updateInfo
	lat, lon := o.app.lat, o.app.lon
	o.app.mu.Unlock()

	loadLine := formatHUDLoadLine(onJob, tSnap.CargoName, tSnap.CargoWeightLbs, tSnap.CityDst, tSnap.RouteDistMiles, tSnap.RouteTimeSec)
	hasLoad := loadLine != ""

	topAlert := ""
	if wRep != nil && len(wRep.Alerts) > 0 {
		topAlert = wRep.Alerts[0].Event
	}
	hasAlert := topAlert != ""

	w, h := o.currentCompactDims(slimMode, hasLoad, hasAlert)
	if o.menuOpen {
		w = int32(overlayWidth)
		h = o.currentMenuHeight()
	}

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	memBmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	oldBmp, _, _ := procSelectObject.Call(memDC, memBmp)
	defer func() {
		procSelectObject.Call(memDC, oldBmp)
		procDeleteObject.Call(memBmp)
		procDeleteDC.Call(memDC)
	}()

	procSetBkMode.Call(memDC, transparentBk)

	// Background panel
	fullRect := winRect{0, 0, w, h}
	bgBrush, _, _ := procCreateSolidBrush.Call(uintptr(colBg))
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&fullRect)), bgBrush)
	procDeleteObject.Call(bgBrush)

	borderBrush, _, _ := procCreateSolidBrush.Call(uintptr(colBorder))
	procFrameRect.Call(memDC, uintptr(unsafe.Pointer(&fullRect)), borderBrush)
	procDeleteObject.Call(borderBrush)

	// Weather-mood color-coded 4px left accent bar
	accentBarCol := colAccent
	if hasAlert {
		accentBarCol = colAmber
	} else if icyActive || (wRep != nil && wRep.Category == "snow") {
		accentBarCol = rgb(103, 232, 249) // Frost cyan
	} else if wRep != nil {
		switch wRep.Category {
		case "storm":
			accentBarCol = rgb(167, 139, 250) // Storm violet
		case "clear":
			accentBarCol = rgb(250, 204, 21) // Warm sun gold
		case "overcast", "fog":
			accentBarCol = rgb(148, 163, 184) // Cool slate
		}
	}
	barRect := winRect{1, 1, 5, h - 1}
	barBrush, _, _ := procCreateSolidBrush.Call(uintptr(accentBarCol))
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&barRect)), barBrush)
	procDeleteObject.Call(barBrush)

	dotCol := colAmber
	statusText := "Waiting for ATS..."
	if demo {
		dotCol = colAccent
		statusText = "Demo Road Trip"
	} else if conn {
		dotCol = colGreen
		if paused {
			statusText = "ATS Connected (Paused)"
		} else {
			statusText = "ATS Live"
		}
	}

	weatherLine := "Waiting for truck GPS..."
	subLine := "Start ATS to load live local weather"
	slimLine := "ATS Live Weather  •  Waiting for truck GPS..."
	if wRep != nil {
		profTag := wRep.ProfileLabel
		if icyActive {
			profTag += " • ICY"
		}
		weatherLine = fmt.Sprintf("%.0f°F  %s  [%s]", wRep.TemperatureF, wRep.Description, profTag)
		jobTag := "Between Jobs"
		if onJob {
			jobTag = "On Delivery"
		}
		locText := fmt.Sprintf("%.2f, %.2f", lat, lon)
		if wRep.LocationName != "" {
			locText = wRep.LocationName
		}
		shortTime := wRep.LocalTimeStr
		if idx := strings.Index(shortTime, " ("); idx > 0 {
			shortTime = shortTime[:idx]
		}
		subLine = fmt.Sprintf("%s  |  %s  |  %s", locText, shortTime, jobTag)
		if !liveKeys {
			subLine += "  |  Dry-Run"
		}
		slimLine = fmt.Sprintf("%.0f°F %s  •  %s  •  %s", wRep.TemperatureF, wRep.Description, locText, shortTime)
		if icyActive {
			slimLine += "  •  ICY"
		}
	}
	if pendingAuto != "" {
		subLine = "Queued: will apply when truck stops"
	}

	if !o.menuOpen && slimMode {
		// Ultra-slim Cab Visor HUD (+ optional smaller Load & Distance line directly underneath!)
		fillRoundedBox(memDC, winRect{13, 13, 23, 23}, dotCol, dotCol, 10)
		drawText(memDC, o.fontBody, colText, slimLine, winRect{30, 8, w - 12, 28}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)
		nextY := int32(31)
		if hasLoad {
			drawText(memDC, o.fontTiny, rgb(186, 230, 253), loadLine, winRect{14, nextY, w - 12, nextY + 16}, dtLeft|dtSingleLine|dtEndEllipsis)
			nextY += 17
		}
		if hasAlert {
			drawText(memDC, o.fontTiny, colAmber, "ALERT: "+topAlert, winRect{14, nextY, w - 12, nextY + 16}, dtLeft|dtSingleLine|dtEndEllipsis)
		}
	} else if !o.menuOpen {
		// Status indicator dot + Header
		fillRoundedBox(memDC, winRect{14, 15, 24, 25}, dotCol, dotCol, 10)
		drawText(memDC, o.fontTitle, colText, "ATS LIVE WEATHER", winRect{30, 10, 210, 30}, dtLeft|dtSingleLine|dtVCenter)
		drawText(memDC, o.fontSmall, dotCol, statusText, winRect{200, 10, w - 14, 30}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)

		drawText(memDC, o.fontBody, colAccent, weatherLine, winRect{14, 33, w - 14, 53}, dtLeft|dtSingleLine|dtEndEllipsis)
		drawText(memDC, o.fontSmall, colMuted, subLine, winRect{14, 52, w - 14, 68}, dtLeft|dtSingleLine|dtEndEllipsis)
		nextY := int32(68)
		if hasLoad {
			drawText(memDC, o.fontTiny, rgb(186, 230, 253), loadLine, winRect{14, nextY, w - 14, nextY + 15}, dtLeft|dtSingleLine|dtEndEllipsis)
			nextY += 17
		}
		if hasAlert {
			drawText(memDC, o.fontTiny, colAmber, "ALERT: "+topAlert, winRect{14, nextY, w - 14, nextY + 15}, dtLeft|dtSingleLine|dtEndEllipsis)
			nextY += 17
		}
		if upd.Available && !hasAlert {
			drawText(memDC, o.fontSmall, colAmber, fmt.Sprintf("Update %s available! Press Ctrl+Shift+M to download", upd.LatestVersion), winRect{14, nextY - 2, w - 14, nextY + 14}, dtLeft|dtSingleLine)
		} else {
			drawText(memDC, o.fontSmall, rgb(100, 116, 139), "Ctrl+Shift+M: In-Game Menu   •   Ctrl+Shift+H: Hide HUD", winRect{14, nextY - 2, w - 14, nextY + 14}, dtLeft|dtSingleLine)
		}
	} else {
		// Status indicator dot + Header
		fillRoundedBox(memDC, winRect{14, 15, 24, 25}, dotCol, dotCol, 10)
		drawText(memDC, o.fontTitle, colText, "ATS LIVE WEATHER", winRect{30, 10, 210, 30}, dtLeft|dtSingleLine|dtVCenter)
		drawText(memDC, o.fontSmall, dotCol, statusText, winRect{200, 10, w - 14, 30}, dtLeft|dtSingleLine|dtVCenter|dtEndEllipsis)

		// Summary box inside expanded menu
		fillRoundedBox(memDC, winRect{14, 38, w - 14, 102}, colCard, colBorder, 10)
		drawText(memDC, o.fontBody, colAccent, weatherLine, winRect{24, 46, w - 24, 66}, dtLeft|dtSingleLine|dtEndEllipsis)
		drawText(memDC, o.fontSmall, colText, subLine, winRect{24, 68, w - 24, 86}, dtLeft|dtSingleLine|dtEndEllipsis)
		drawText(memDC, o.fontSmall, colMuted, "TEST WEATHER PROFILE (INSTANT)", winRect{14, 108, w - 14, 124}, dtLeft|dtSingleLine)

		o.buttons = o.buildMenuButtons()
		for _, btn := range o.buttons {
			bg := btn.bg
			if o.hoverID == btn.id && btn.bg == colCard {
				bg = colCardHov
			}
			fillRoundedBox(memDC, btn.rect, bg, btn.border, 8)
			drawText(memDC, o.fontBody, btn.fg, btn.label, btn.rect, dtCenter|dtVCenter|dtSingleLine)
		}

		hintY := int32(446)
		if upd.Available {
			drawText(memDC, o.fontSmall, colAmber, "After updating, Quit & relaunch app to clear this notice", winRect{14, 484, w - 14, 502}, dtCenter|dtSingleLine)
			hintY = 504
		}
		drawText(memDC, o.fontSmall, colMuted, "Hotkeys: Ctrl+Shift+M Menu • H Hide • S Weather • T Time", winRect{14, hintY, w - 14, hintY + 20}, dtCenter|dtSingleLine)
	}

	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, srccopy)
}

func (o *desktopOverlay) handleButtonClick(id string) {
	switch {
	case len(id) > 8 && id[:8] == "weather:":
		cat := id[8:]
		o.closeMenuToCompact()
		go o.app.TriggerTestProfile(cat)
	case id == "sync_weather":
		o.closeMenuToCompact()
		go o.app.TriggerForceWeather()
	case id == "sync_time":
		o.closeMenuToCompact()
		go o.app.TriggerForceTime()
	case id == "toggle_live":
		o.app.mu.Lock()
		v := !o.app.settings.LiveKeys
		o.app.settings.LiveKeys = v
		if v {
			o.app.controller.ResetSession()
		}
		o.app.addLog(fmt.Sprintf("Live ATS console control set to %v (in-game menu)", v))
		o.app.saveSettings()
		o.app.mu.Unlock()
		procInvalidateRect.Call(o.hwnd, 0, 0)
	case id == "toggle_wheel":
		o.app.mu.Lock()
		v := !o.app.settings.WheelSafeStoppedOnly
		o.app.settings.WheelSafeStoppedOnly = v
		o.app.addLog(fmt.Sprintf("Wheel-Safe mode set to %v (in-game menu)", v))
		o.app.saveSettings()
		o.app.mu.Unlock()
		procInvalidateRect.Call(o.hwnd, 0, 0)
	case id == "cycle_time":
		order := []string{"between_jobs", "startup", "off", "continuous_forward"}
		o.app.mu.Lock()
		next := order[0]
		for i, m := range order {
			if m == o.app.settings.TimeSyncMode {
				next = order[(i+1)%len(order)]
				break
			}
		}
		o.app.settings.TimeSyncMode = next
		o.app.controller.StartupTimeSynced = false
		o.app.controller.BetweenJobsTimeSynced = false
		o.app.controller.LastTimeSyncAt = time.Time{}
		o.app.addLog("Time-of-day sync mode set to: " + next)
		o.app.saveSettings()
		o.app.mu.Unlock()
		procInvalidateRect.Call(o.hwnd, 0, 0)
	case id == "cycle_corner":
		corners := []string{"top-left", "top-center", "top-right", "bottom-left", "bottom-center", "bottom-right"}
		o.app.mu.Lock()
		next := corners[1]
		for i, c := range corners {
			if c == o.app.settings.HUDCorner {
				next = corners[(i+1)%len(corners)]
				break
			}
		}
		o.app.settings.HUDCorner = next
		o.app.saveSettings()
		o.app.mu.Unlock()
		o.updateWindowGeometry()
	case id == "toggle_slim":
		o.app.mu.Lock()
		o.app.settings.HUDSlimMode = !o.app.settings.HUDSlimMode
		o.app.saveSettings()
		o.app.mu.Unlock()
		o.updateWindowGeometry()
	case id == "cycle_opacity":
		opts := []int{70, 85, 95}
		o.app.mu.Lock()
		cur := o.app.settings.HUDOpacity
		next := opts[1]
		for i, v := range opts {
			if cur <= v+3 {
				next = opts[(i+1)%len(opts)]
				break
			}
		}
		o.app.settings.HUDOpacity = next
		o.app.saveSettings()
		o.app.mu.Unlock()
		o.updateWindowGeometry()
	case id == "open_update":
		o.closeMenuToCompact()
		o.app.mu.Lock()
		u := o.app.updateInfo
		o.app.mu.Unlock()
		go ShowUpdatePopup(u)
	case id == "open_web":
		o.closeMenuToCompact()
		OpenBrowser(o.dashboardURL)
	case id == "close_menu":
		o.closeMenuToCompact()
		go FocusATSWindow()
	case id == "quit_app":
		procDestroyWindow.Call(o.hwnd)
	}
}

func (o *desktopOverlay) showTrayPopupMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	appendItem := func(flags uint32, id uintptr, text string) {
		var ptr uintptr
		if text != "" {
			u, _ := syscall.UTF16PtrFromString(text)
			ptr = uintptr(unsafe.Pointer(u))
		}
		procAppendMenuW.Call(menu, uintptr(flags), id, ptr)
	}

	o.app.mu.Lock()
	live := o.app.settings.LiveKeys
	wheel := o.app.settings.WheelSafeStoppedOnly
	autoHide := o.app.settings.AutoHideWhenClosed
	upd := o.app.updateInfo
	o.app.mu.Unlock()
	autoStart := IsAutoStartEnabled()

	if upd.Available {
		appendItem(mfString, trayCmdOpenUpdate, fmt.Sprintf("Update Available (%s) — Download...", upd.LatestVersion))
		appendItem(mfSeparator, 0, "")
	}

	hudFlag := uint32(mfString)
	if !o.userHidden {
		hudFlag |= mfChecked
	}
	liveFlag := uint32(mfString)
	if live {
		liveFlag |= mfChecked
	}
	wheelFlag := uint32(mfString)
	if wheel {
		wheelFlag |= mfChecked
	}
	autoHideFlag := uint32(mfString)
	if autoHide {
		autoHideFlag |= mfChecked
	}
	autoStartFlag := uint32(mfString)
	if autoStart {
		autoStartFlag |= mfChecked
	}

	appendItem(mfString, trayCmdToggleMenu, "Open In-Game Menu (Ctrl+Shift+M)")
	appendItem(hudFlag, trayCmdToggleHUD, "Show In-Game HUD (Ctrl+Shift+H)")
	appendItem(autoHideFlag, trayCmdAutoHide, "Auto-Hide HUD When ATS Closed")
	appendItem(mfSeparator, 0, "")
	appendItem(liveFlag, trayCmdLiveKeys, "Send Commands to ATS")
	appendItem(wheelFlag, trayCmdWheelSafe, "Wheel-Safe Mode (Stopped Only)")
	appendItem(autoStartFlag, trayCmdAutoStart, "Start Automatically with Windows")
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, trayCmdSyncWeather, "Sync Live Weather Now (Ctrl+Shift+S)")
	appendItem(mfString, trayCmdSyncTime, "Sync Time Once Now (Ctrl+Shift+T)")
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, trayCmdOpenWeb, "Open Full Setup & Web Dashboard")
	appendItem(mfString, trayCmdCheckUpdate, "Check for Updates ("+AppVersion+")")
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, trayCmdQuit, "Quit ATS Live Weather")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(o.hwnd)
	procTrackPopupMenu.Call(menu, tpmBottomAlign|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), 0, o.hwnd, 0)
}

func (o *desktopOverlay) handleTrayCommand(cmd uint16) {
	switch cmd {
	case trayCmdToggleHUD:
		o.toggleHUD()
	case trayCmdToggleMenu:
		o.toggleMenu()
	case trayCmdLiveKeys:
		o.handleButtonClick("toggle_live")
	case trayCmdWheelSafe:
		o.handleButtonClick("toggle_wheel")
	case trayCmdSyncWeather:
		go o.app.TriggerForceWeather()
	case trayCmdSyncTime:
		go o.app.TriggerForceTime()
	case trayCmdOpenWeb:
		OpenBrowser(o.dashboardURL)
	case trayCmdOpenUpdate:
		o.app.mu.Lock()
		u := o.app.updateInfo
		o.app.mu.Unlock()
		go ShowUpdatePopup(u)
	case trayCmdCheckUpdate:
		o.app.CheckUpdatesAsync(true, true)
	case trayCmdAutoStart:
		next := !IsAutoStartEnabled()
		if err := SetAutoStartEnabled(next); err == nil {
			o.app.mu.Lock()
			o.app.addLog(fmt.Sprintf("Start with Windows set to %v (tray menu)", next))
			o.app.mu.Unlock()
		}
	case trayCmdAutoHide:
		o.app.mu.Lock()
		v := !o.app.settings.AutoHideWhenClosed
		o.app.settings.AutoHideWhenClosed = v
		o.app.saveSettings()
		o.app.addLog(fmt.Sprintf("Auto-Hide HUD when ATS closed set to %v", v))
		o.app.mu.Unlock()
		o.updateWindowGeometry()
	case trayCmdQuit:
		procDestroyWindow.Call(o.hwnd)
	}
}

func (o *desktopOverlay) renderKey() string {
	o.app.mu.Lock()
	defer o.app.mu.Unlock()
	wKey := "none"
	if o.app.weather != nil {
		alertTag := ""
		if len(o.app.weather.Alerts) > 0 {
			alertTag = o.app.weather.Alerts[0].Event
		}
		wKey = fmt.Sprintf("%s|%s|%.0f|%s|%s|%s",
			o.app.weather.LocationName, o.app.weather.Category, o.app.weather.TemperatureF,
			o.app.weather.Description, o.app.weather.LocalTimeStr, alertTag)
	}
	t := o.app.telemetry
	loadKey := formatHUDLoadLine(t.OnJob, t.CargoName, t.CargoWeightLbs, t.CityDst, t.RouteDistMiles, t.RouteTimeSec)
	return fmt.Sprintf("%v|%v|%v|%v|%v|%v|%v|%v|%v|%v|%d|%s|%s|%s|%s|%s|%s|%.2f|%.2f",
		o.menuOpen, t.Connected, t.Paused, t.OnJob,
		o.app.settings.DemoMode, o.app.settings.LiveKeys, o.app.settings.WheelSafeStoppedOnly,
		o.app.settings.IcyHandlingActive, o.app.settings.HUDSlimMode,
		o.app.updateInfo.Available, o.app.settings.HUDOpacity, o.app.settings.HUDCorner,
		o.app.updateInfo.LatestVersion,
		o.app.settings.TimeSyncMode, o.app.pendingAutoReason, loadKey, wKey, o.app.lat, o.app.lon)
}

func overlayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	o := globalOverlay
	if o == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	}

	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		o.paint()
		return 0
	case wmTimer:
		wantShow := o.shouldShowHUD()
		corner, slim, opacity, hasLoad, hasAlert := o.hudLayoutSnapshot()
		geomKey := fmt.Sprintf("%v|%s|%v|%d|%v|%v", o.menuOpen, corner, slim, opacity, hasLoad, hasAlert)
		if wantShow != o.showingNow || (wantShow && geomKey != o.lastGeomKey) {
			o.updateWindowGeometry()
		}
		if o.showingNow {
			key := o.renderKey()
			if key != o.lastRenderKey {
				o.lastRenderKey = key
				procInvalidateRect.Call(hwnd, 0, 0)
			}
		}
		return 0
	case wmMouseMove:
		if o.menuOpen {
			x := int32(int16(lParam & 0xFFFF))
			y := int32(int16((lParam >> 16) & 0xFFFF))
			hov := ""
			for _, b := range o.buttons {
				if x >= b.rect.Left && x <= b.rect.Right && y >= b.rect.Top && y <= b.rect.Bottom {
					hov = b.id
					break
				}
			}
			if hov != o.hoverID {
				o.hoverID = hov
				procInvalidateRect.Call(hwnd, 0, 0)
			}
		}
		return 0
	case wmLButtonUp:
		if o.menuOpen {
			x := int32(int16(lParam & 0xFFFF))
			y := int32(int16((lParam >> 16) & 0xFFFF))
			for _, b := range o.buttons {
				if x >= b.rect.Left && x <= b.rect.Right && y >= b.rect.Top && y <= b.rect.Bottom {
					o.handleButtonClick(b.id)
					break
				}
			}
		}
		return 0
	case wmKeyDown:
		if wParam == vkEscape && o.menuOpen {
			o.closeMenuToCompact()
			go FocusATSWindow()
		}
		return 0
	case wmHotKey:
		switch wParam {
		case hotkeyToggleMenu:
			o.toggleMenu()
		case hotkeyToggleHUD:
			o.toggleHUD()
		case hotkeySyncWeather:
			go o.app.TriggerForceWeather()
		case hotkeySyncTime:
			go o.app.TriggerForceTime()
		}
		return 0
	case wmTrayCallback:
		switch uint32(lParam & 0xFFFF) {
		case wmLButtonUp:
			o.toggleMenu()
		case wmRButtonUp:
			o.showTrayPopupMenu()
		}
		return 0
	case wmCommand:
		o.handleTrayCommand(uint16(wParam & 0xFFFF))
		return 0
	case wmRequestQuit, wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procKillTimer.Call(hwnd, timerRefreshID)
		procUnregisterHotKey.Call(hwnd, hotkeyToggleMenu)
		procUnregisterHotKey.Call(hwnd, hotkeyToggleHUD)
		procUnregisterHotKey.Call(hwnd, hotkeySyncWeather)
		procUnregisterHotKey.Call(hwnd, hotkeySyncTime)
		nid := notifyIconDataW{
			cbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
			hWnd:   hwnd,
			uID:    1,
		}
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		runtime.KeepAlive(&nid)
		overlayHwnd.Store(0)
		o.destroyFonts()
		procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// RunDesktopUI runs the native Windows System Tray icon and floating In-Game HUD Overlay.
func RunDesktopUI(app *AppState, dashboardURL string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	hIcon, _, _ := procLoadIconW.Call(0, idiApplication)
	hCursor, _, _ := procLoadCursorW.Call(0, idcArrow)

	className, _ := syscall.UTF16PtrFromString("ATSLiveWeatherOverlayClass")
	winTitle, _ := syscall.UTF16PtrFromString("ATS Live Weather HUD")

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(overlayWndProc),
		hInstance:     hInst,
		hIcon:         hIcon,
		hCursor:       hCursor,
		lpszClassName: className,
		hIconSm:       hIcon,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	o := &desktopOverlay{
		app:          app,
		dashboardURL: dashboardURL,
		userHidden:   false,
		menuOpen:     false,
	}
	o.initFonts()
	globalOverlay = exAssign(o)

	exStyle := uintptr(wsExTopmost | wsExLayered | wsExToolWindow | wsExTransparent | wsExNoActivate)
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winTitle)),
		wsPopup,
		cornerMargin, cornerMargin, overlayWidth, compactHeight,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		o.destroyFonts()
		return
	}
	o.hwnd = hwnd
	overlayHwnd.Store(hwnd)
	runtime.KeepAlive(className)
	runtime.KeepAlive(winTitle)

	// Semi-transparent dark glass look (222/255 alpha ~ 87%)
	procSetLayeredWindowAttrs.Call(hwnd, 0, 222, lwaAlpha)

	// Register System Tray icon
	nid := notifyIconDataW{
		cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:             hwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayCallback,
		hIcon:            hIcon,
	}
	tip, _ := syscall.UTF16FromString("ATS Live Weather " + AppVersion + " — Left-click: Menu | Right-click: Options")
	copy(nid.szTip[:], tip)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

	// Register global in-game hotkeys
	mods := uintptr(modControl | modShift | modNoRepeat)
	procRegisterHotKey.Call(hwnd, hotkeyToggleMenu, mods, 'M')
	procRegisterHotKey.Call(hwnd, hotkeyToggleHUD, mods, 'H')
	procRegisterHotKey.Call(hwnd, hotkeySyncWeather, mods, 'S')
	procRegisterHotKey.Call(hwnd, hotkeySyncTime, mods, 'T')

	// Refresh overlay every 1000ms
	procSetTimer.Call(hwnd, timerRefreshID, 1000, 0)
	o.updateWindowGeometry()
	procUpdateWindow.Call(hwnd)

	var m winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func exAssign(o *desktopOverlay) *desktopOverlay { return o }
