package main

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32Tray              = windows.NewLazySystemDLL("user32.dll")
	shell32Tray             = windows.NewLazySystemDLL("shell32.dll")
	kernel32Tray            = windows.NewLazySystemDLL("kernel32.dll")
	gdi32Tray               = windows.NewLazySystemDLL("gdi32.dll")
	dwmapiTray              = windows.NewLazySystemDLL("dwmapi.dll")
	procRegisterClassExW    = user32Tray.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32Tray.NewProc("CreateWindowExW")
	procDestroyWindow       = user32Tray.NewProc("DestroyWindow")
	procDefWindowProcW      = user32Tray.NewProc("DefWindowProcW")
	procGetMessageW         = user32Tray.NewProc("GetMessageW")
	procTranslateMessage    = user32Tray.NewProc("TranslateMessage")
	procDispatchMessageW    = user32Tray.NewProc("DispatchMessageW")
	procPostMessageW        = user32Tray.NewProc("PostMessageW")
	procPostQuitMessage     = user32Tray.NewProc("PostQuitMessage")
	procSetForegroundWindow = user32Tray.NewProc("SetForegroundWindow")
	procGetCursorPos        = user32Tray.NewProc("GetCursorPos")
	procShowWindowTray      = user32Tray.NewProc("ShowWindow")
	procInvalidateRect      = user32Tray.NewProc("InvalidateRect")
	procBeginPaint          = user32Tray.NewProc("BeginPaint")
	procEndPaint            = user32Tray.NewProc("EndPaint")
	procFillRect            = user32Tray.NewProc("FillRect")
	procFrameRect           = user32Tray.NewProc("FrameRect")
	procTrackMouseEvent     = user32Tray.NewProc("TrackMouseEvent")
	procGetSystemMetrics    = user32Tray.NewProc("GetSystemMetrics")
	procCreateIconIndirect  = user32Tray.NewProc("CreateIconIndirect")
	procDestroyIcon         = user32Tray.NewProc("DestroyIcon")
	procDrawTextW           = user32Tray.NewProc("DrawTextW")
	procShellNotifyIconW    = shell32Tray.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW    = kernel32Tray.NewProc("GetModuleHandleW")
	procDwmSetAttrTray      = dwmapiTray.NewProc("DwmSetWindowAttribute")
	procRegisterWindowMessageW = user32Tray.NewProc("RegisterWindowMessageW")

	procCreateCompatibleDC = gdi32Tray.NewProc("CreateCompatibleDC")
	procCreateDIBSection   = gdi32Tray.NewProc("CreateDIBSection")
	procCreateBitmap       = gdi32Tray.NewProc("CreateBitmap")
	procSelectObject       = gdi32Tray.NewProc("SelectObject")
	procDeleteObject       = gdi32Tray.NewProc("DeleteObject")
	procDeleteDC           = gdi32Tray.NewProc("DeleteDC")
	procSetBkMode          = gdi32Tray.NewProc("SetBkMode")
	procSetTextColor       = gdi32Tray.NewProc("SetTextColor")
	procCreateFontW        = gdi32Tray.NewProc("CreateFontW")
	procCreateSolidBrush   = gdi32Tray.NewProc("CreateSolidBrush")
	procCreatePen          = gdi32Tray.NewProc("CreatePen")
	procRoundRect          = gdi32Tray.NewProc("RoundRect")
)

const (
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmTrayUpdate    = wmApp + 2
	wmTrayNotify    = wmApp + 3
	wmDestroy       = 0x0002
	wmActivate      = 0x0006
	wmPaint         = 0x000F
	wmEraseBkgnd    = 0x0014
	wmKeyDown       = 0x0100
	wmMouseMove     = 0x0200
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmMouseLeave    = 0x02A3

	vkEscape   = 0x1B
	waInactive = 0
	tmeLeave   = 0x00000002

	wsPopup         = 0x80000000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080
	swShowTray      = 5
	smCxSmIcon      = 49
	smCxScreen      = 0
	smCyScreen      = 1
	psSolid         = 0
	cleartypeQual   = 5
	antialiasedQual = 4

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010
	niifInfo   = 0x00000001

	dibRGBColors  = 0
	transparentBk = 1
	dtLeft        = 0x00000000
	dtCenter      = 0x00000001
	dtRight       = 0x00000002
	dtVCenter     = 0x00000004
	dtSingleLine  = 0x00000020
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     windows.Handle
	hIcon         windows.Handle
	hCursor       windows.Handle
	hbrBackground windows.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       windows.Handle
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             windows.Handle
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            windows.Handle
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     windows.Handle
}

type winPoint struct {
	x int32
	y int32
}

type winRect struct {
	left   int32
	top    int32
	right  int32
	bottom int32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     winRect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type trackMouseEventStruct struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

type winMsg struct {
	hwnd    windows.Handle
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

type trayMenuItem struct {
	id       string
	label    string
	badge    string
	isSep    bool
	isDanger bool
	isBold   bool
	isToggle bool
	checked  bool
	y1       int32
	y2       int32
}

type SystemTray struct {
	mu           sync.Mutex
	app          *App
	hwnd         windows.Handle
	popupHwnd    windows.Handle
	nid          notifyIconDataW
	curIcon      windows.Handle
	started      bool
	count        int
	isOverdue    bool
	muted        bool
	pendingTitle string
	pendingMsg   string

	// Custom dark popup menu state (accessed on tray UI thread)
	menuItems    []trayMenuItem
	hoverIdx     int
	tracking     bool
	popupW       int32
	popupH       int32
	popupRegDone bool
	overdueCount int
}

var (
	trayGlobalMu sync.Mutex
	globalTray   *SystemTray
)

func rgbColor(r, g, b byte) uintptr {
	return uintptr(uint32(r) | uint32(g)<<8 | uint32(b)<<16)
}

func copyUTF16Fixed(dst []uint16, s string) {
	for i := range dst {
		dst[i] = 0
	}
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return
	}
	maxCopy := len(dst) - 1
	if len(u)-1 < maxCopy {
		maxCopy = len(u) - 1
	}
	copy(dst[:maxCopy], u[:maxCopy])
}

// createBadgeHICON renders the tray badge directly at the system's exact small-icon
// pixel size (SM_CXSMICON) using 4x supersampling + box downsampling so it never gets
// jagged or pixelated by Windows scaling.
func createBadgeHICON(count int, isOverdue bool) windows.Handle {
	sm, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	sz := int(sm)
	if sz < 16 {
		sz = 16
	}
	if sz > 64 {
		sz = 64
	}
	const ss = 4
	hi := sz * ss

	memDC, _, _ := procCreateCompatibleDC.Call(0)
	if memDC == 0 {
		return 0
	}
	defer procDeleteDC.Call(memDC)

	// 1. Render crisp count text at 4x resolution onto an offscreen DIB
	bmiHi := bitmapInfo{
		bmiHeader: bitmapInfoHeader{
			biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			biWidth:       int32(hi),
			biHeight:      -int32(hi),
			biPlanes:      1,
			biBitCount:    32,
			biCompression: 0,
		},
	}
	var txtBits uintptr
	hbmTxt, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bmiHi)), dibRGBColors, uintptr(unsafe.Pointer(&txtBits)), 0, 0)
	if hbmTxt == 0 || txtBits == 0 {
		return 0
	}
	defer procDeleteObject.Call(hbmTxt)

	txtPix := unsafe.Slice((*byte)(unsafe.Pointer(txtBits)), hi*hi*4)
	for i := range txtPix {
		txtPix[i] = 0
	}

	oldBmp, _, _ := procSelectObject.Call(memDC, hbmTxt)
	textStr := fmt.Sprintf("%d", count)
	if count >= 100 {
		textStr = "99"
	}
	fontRatio := 0.68
	if len(textStr) >= 2 {
		fontRatio = 0.54
	}
	fontH := -int32(math.Round(float64(hi) * fontRatio))
	facePtr, _ := windows.UTF16PtrFromString("Segoe UI")
	hFont, _, _ := procCreateFontW.Call(uintptr(uint32(fontH)), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, antialiasedQual, 0, uintptr(unsafe.Pointer(facePtr)))
	if hFont != 0 {
		oldFont, _, _ := procSelectObject.Call(memDC, hFont)
		procSetBkMode.Call(memDC, transparentBk)
		procSetTextColor.Call(memDC, 0x00FFFFFF)
		txtPtr, _ := windows.UTF16PtrFromString(textStr)
		rc := winRect{0, -int32(ss / 2), int32(hi), int32(hi)}
		procDrawTextW.Call(memDC, uintptr(unsafe.Pointer(txtPtr)), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingleLine)
		procSelectObject.Call(memDC, oldFont)
		procDeleteObject.Call(hFont)
	}
	procSelectObject.Call(memDC, oldBmp)

	// 2. Create final native-size (sz x sz) premultiplied BGRA DIB
	bmiOut := bitmapInfo{
		bmiHeader: bitmapInfoHeader{
			biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			biWidth:       int32(sz),
			biHeight:      -int32(sz),
			biPlanes:      1,
			biBitCount:    32,
			biCompression: 0,
		},
	}
	var outBits uintptr
	hbmColor, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bmiOut)), dibRGBColors, uintptr(unsafe.Pointer(&outBits)), 0, 0)
	if hbmColor == 0 || outBits == 0 {
		return 0
	}
	defer procDeleteObject.Call(hbmColor)

	// Palette: sleek app dark-purple badge, or crisp crimson when overdue
	var fillR, fillG, fillB float64 = 20, 22, 47
	var ringR, ringG, ringB float64 = 228, 155, 240
	var txtR, txtG, txtB float64 = 255, 255, 255
	if isOverdue {
		fillR, fillG, fillB = 56, 12, 22
		ringR, ringG, ringB = 255, 68, 82
		txtR, txtG, txtB = 255, 238, 140
	}

	outPix := unsafe.Slice((*byte)(unsafe.Pointer(outBits)), sz*sz*4)
	cx := float64(hi) * 0.5
	cy := float64(hi) * 0.5
	outerR := float64(hi) * 0.485
	innerR := float64(hi) * 0.395

	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			var accR, accG, accB, accA float64
			for sy := 0; sy < ss; sy++ {
				py := float64(y*ss+sy) + 0.5
				rowOff := (y*ss + sy) * hi
				for sx := 0; sx < ss; sx++ {
					px := float64(x*ss+sx) + 0.5
					dist := math.Hypot(px-cx, py-cy)
					if dist >= outerR {
						continue
					}
					r, g, b := fillR, fillG, fillB
					if dist >= innerR {
						r, g, b = ringR, ringG, ringB
					} else {
						tIdx := (rowOff + x*ss + sx) * 4
						ta := float64(txtPix[tIdx+1]) / 255.0
						if ta > 0.01 {
							r = r*(1-ta) + txtR*ta
							g = g*(1-ta) + txtG*ta
							b = b*(1-ta) + txtB*ta
						}
					}
					accR += r
					accG += g
					accB += b
					accA += 1.0
				}
			}
			const inv = 1.0 / float64(ss*ss)
			a := accA * inv
			idx := (y*sz + x) * 4
			if a <= 0.002 {
				outPix[idx], outPix[idx+1], outPix[idx+2], outPix[idx+3] = 0, 0, 0, 0
			} else {
				outPix[idx] = byte(math.Min(255, accB*inv+0.5))
				outPix[idx+1] = byte(math.Min(255, accG*inv+0.5))
				outPix[idx+2] = byte(math.Min(255, accR*inv+0.5))
				outPix[idx+3] = byte(math.Min(255, a*255.0+0.5))
			}
		}
	}

	hbmMask, _, _ := procCreateBitmap.Call(uintptr(sz), uintptr(sz), 1, 1, 0)
	if hbmMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hbmMask)

	ii := iconInfo{fIcon: 1, hbmMask: hbmMask, hbmColor: hbmColor}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return windows.Handle(hIcon)
}

// syscall.NewCallback slots are never freed (limit ~2000 per process), so each window
// procedure gets its callback created only once.
var (
	trayMainCbOnce   sync.Once
	trayMainCb       uintptr
	taskbarMsgOnce   sync.Once
	wmTaskbarCreated uint32
)

func trayMainCallback() uintptr {
	trayMainCbOnce.Do(func() { trayMainCb = syscall.NewCallback(trayWndProc) })
	return trayMainCb
}

func StartSystemTray(app *App, count int, isOverdue bool) *SystemTray {
	st := &SystemTray{
		app:       app,
		count:     count,
		isOverdue: isOverdue,
		hoverIdx:  -1,
	}
	if app != nil {
		st.overdueCount = app.overdueCount
	}
	trayGlobalMu.Lock()
	globalTray = st
	trayGlobalMu.Unlock()

	go func() {
		// Not unlocked on purpose: the thread then ends with this goroutine and Windows
		// destroys the hidden tray window with it.
		runtime.LockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		taskbarMsgOnce.Do(func() {
			tbName, _ := windows.UTF16PtrFromString("TaskbarCreated")
			m, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbName)))
			wmTaskbarCreated = uint32(m)
		})
		clsName, _ := windows.UTF16PtrFromString("AriexisToDoDashboardTrayWnd")
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   trayMainCallback(),
			hInstance:     windows.Handle(hInst),
			lpszClassName: clsName,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		hwndRet, _, _ := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(clsName)),
			uintptr(unsafe.Pointer(clsName)),
			0, 0, 0, 0, 0, 0, 0, hInst, 0,
		)
		if hwndRet == 0 {
			return
		}
		hwnd := windows.Handle(hwndRet)

		st.mu.Lock()
		c := st.count
		ov := st.isOverdue
		st.mu.Unlock()

		hIcon := createBadgeHICON(c, ov)
		nid := notifyIconDataW{
			cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
			hWnd:             hwnd,
			uID:              1,
			uFlags:           nifMessage | nifIcon | nifTip,
			uCallbackMessage: wmTrayCallback,
			hIcon:            hIcon,
		}
		tip := fmt.Sprintf("To Do Dashboard - Today's Tasks: %d", c)
		if ov {
			tip += " (Overdue!)"
		}
		copyUTF16Fixed(nid.szTip[:], tip)
		procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

		st.mu.Lock()
		st.hwnd = hwnd
		st.nid = nid
		st.curIcon = hIcon
		st.started = true
		st.mu.Unlock()

		var msg winMsg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}

		st.mu.Lock()
		if st.curIcon != 0 {
			procDestroyIcon.Call(uintptr(st.curIcon))
			st.curIcon = 0
		}
		st.mu.Unlock()
	}()

	return st
}

func (st *SystemTray) Stop() {
	if st == nil {
		return
	}
	st.mu.Lock()
	if !st.started {
		st.mu.Unlock()
		return
	}
	hwnd := st.hwnd
	pop := st.popupHwnd
	nid := st.nid
	st.started = false
	st.popupHwnd = 0
	st.mu.Unlock()

	if pop != 0 {
		procPostMessageW.Call(uintptr(pop), wmDestroy, 0, 0)
	}
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	if hwnd != 0 {
		procPostMessageW.Call(uintptr(hwnd), wmDestroy, 0, 0)
	}
}

// running reports whether the tray icon window was created and is still active.
func (st *SystemTray) running() bool {
	if st == nil {
		return false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.started
}

// SetOverdueCount stores the number shown next to "Overdue" in the tray menu.
func (st *SystemTray) SetOverdueCount(n int) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.overdueCount = n
	st.mu.Unlock()
}

func (st *SystemTray) UpdateBadge(count int, isOverdue bool) {
	if st == nil {
		return
	}
	st.mu.Lock()
	changed := (st.count != count || st.isOverdue != isOverdue)
	st.count = count
	st.isOverdue = isOverdue
	hwnd := st.hwnd
	started := st.started
	st.mu.Unlock()
	if changed && started && hwnd != 0 {
		procPostMessageW.Call(uintptr(hwnd), wmTrayUpdate, 0, 0)
	}
}

func (st *SystemTray) SendNotification(title, message string, isTest bool) bool {
	if st == nil {
		return false
	}
	st.mu.Lock()
	if !st.started || st.hwnd == 0 {
		st.mu.Unlock()
		return false
	}
	if st.muted && !isTest {
		st.mu.Unlock()
		return false
	}
	st.pendingTitle = title
	st.pendingMsg = message
	hwnd := st.hwnd
	st.mu.Unlock()

	procPostMessageW.Call(uintptr(hwnd), wmTrayNotify, 0, 0)
	return true
}

// =====================================================================
// NATIVE WINDOWS TRAY MENU
// =====================================================================
// Native Windows context menu (the normal Windows look, no custom drawing).
const (
	mfString    = 0x00000000
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmReturnCmd   = 0x0100

	wmNullMsg = 0x0000

	trayCmdOpen     = 1
	trayCmdToday    = 2
	trayCmdOverdue  = 3
	trayCmdCalendar = 4
	trayCmdMute     = 5
	trayCmdBackup   = 6
	trayCmdExit     = 7
)

var (
	procCreatePopupMenu    = user32Tray.NewProc("CreatePopupMenu")
	procAppendMenuW        = user32Tray.NewProc("AppendMenuW")
	procSetMenuDefaultItem = user32Tray.NewProc("SetMenuDefaultItem")
	procTrackPopupMenu     = user32Tray.NewProc("TrackPopupMenu")
	procDestroyMenu        = user32Tray.NewProc("DestroyMenu")
)

// showNativeTrayMenu runs on the tray thread (inside the tray window procedure).
func showNativeTrayMenu(st *SystemTray, hwnd uintptr) {
	if st == nil {
		return
	}
	st.mu.Lock()
	today := st.count
	overdue := st.overdueCount
	muted := st.muted
	st.mu.Unlock()

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	add := func(flags uintptr, id uintptr, text string) {
		var p *uint16
		if text != "" {
			p, _ = windows.UTF16PtrFromString(text)
		}
		procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(p)))
	}

	muteFlags := uintptr(mfString)
	if muted {
		muteFlags |= mfChecked
	}
	add(mfString, trayCmdOpen, "Open Dashboard")
	add(mfString, trayCmdToday, fmt.Sprintf("Today (%d)", today))
	add(mfString, trayCmdOverdue, fmt.Sprintf("Overdue (%d)", overdue))
	add(mfString, trayCmdCalendar, "Calendar")
	add(mfSeparator, 0, "")
	add(muteFlags, trayCmdMute, "Mute Alerts")
	add(mfString, trayCmdBackup, "Backup Now")
	add(mfSeparator, 0, "")
	add(mfString, trayCmdExit, "Exit")
	procSetMenuDefaultItem.Call(hMenu, trayCmdOpen, 0) // "Open Dashboard" in bold

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// Required so the menu closes when the user clicks somewhere else.
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(hMenu, tpmRightButton|tpmBottomAlign|tpmReturnCmd,
		uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNullMsg, 0, 0)

	switch cmd {
	case trayCmdOpen:
		if st.app != nil {
			go st.app.ShowWindow()
		}
	case trayCmdToday:
		if st.app != nil {
			go st.app.TriggerTrayAction("today")
		}
	case trayCmdOverdue:
		if st.app != nil {
			go st.app.TriggerTrayAction("overdue")
		}
	case trayCmdCalendar:
		if st.app != nil {
			go st.app.TriggerTrayAction("calendar")
		}
	case trayCmdBackup:
		if st.app != nil {
			go st.app.TriggerTrayAction("backup")
		}
	case trayCmdMute:
		st.mu.Lock()
		st.muted = !st.muted
		st.mu.Unlock()
	case trayCmdExit:
		if st.app != nil {
			go st.app.ExitApp()
		}
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	trayGlobalMu.Lock()
	st := globalTray
	trayGlobalMu.Unlock()

	if wmTaskbarCreated != 0 && msg == wmTaskbarCreated {
		if st != nil {
			st.mu.Lock()
			nid := st.nid
			started := st.started
			st.mu.Unlock()
			if started {
				nid.uFlags = nifMessage | nifIcon | nifTip
				procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
			}
		}
		return 0
	}

	switch msg {
	case wmTrayCallback:
		ev := uint32(lParam & 0xFFFF)
		if ev == wmLButtonUp || ev == wmLButtonDblClk {
			if st != nil && st.app != nil {
				st.app.ShowWindow()
			}
			return 0
		}
		if ev == wmRButtonUp {
			showNativeTrayMenu(st, hwnd)
			return 0
		}

	case wmTrayUpdate:
		if st != nil {
			st.mu.Lock()
			c := st.count
			ov := st.isOverdue
			oldIcon := st.curIcon
			nid := st.nid
			st.mu.Unlock()

			newIcon := createBadgeHICON(c, ov)
			nid.uFlags = nifIcon | nifTip
			nid.hIcon = newIcon
			tip := fmt.Sprintf("To Do Dashboard - Today's Tasks: %d", c)
			if ov {
				tip += " (Overdue!)"
			}
			copyUTF16Fixed(nid.szTip[:], tip)
			procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))

			st.mu.Lock()
			st.nid = nid
			st.curIcon = newIcon
			st.mu.Unlock()
			if oldIcon != 0 {
				procDestroyIcon.Call(uintptr(oldIcon))
			}
		}
		return 0

	case wmTrayNotify:
		if st != nil {
			st.mu.Lock()
			title := st.pendingTitle
			body := st.pendingMsg
			nid := st.nid
			st.mu.Unlock()

			nid.uFlags = nifInfo
			nid.dwInfoFlags = niifInfo
			copyUTF16Fixed(nid.szInfoTitle[:], title)
			copyUTF16Fixed(nid.szInfo[:], body)
			procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
		}
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
