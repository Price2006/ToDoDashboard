package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
)

var (
	user32Helper              = windows.NewLazySystemDLL("user32.dll")
	shell32Helper             = windows.NewLazySystemDLL("shell32.dll")
	dwmapiHelper              = windows.NewLazySystemDLL("dwmapi.dll")
	procEnumWindows           = user32Helper.NewProc("EnumWindows")
	procGetWindowThreadPID    = user32Helper.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW        = user32Helper.NewProc("GetWindowTextW")
	procGetWindowLongPtrW     = user32Helper.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW     = user32Helper.NewProc("SetWindowLongPtrW")
	procSetWindowPos          = user32Helper.NewProc("SetWindowPos")
	procPostMessageWin        = user32Helper.NewProc("PostMessageW")
	procShowWindowWin         = user32Helper.NewProc("ShowWindow")
	procSetForegroundWin      = user32Helper.NewProc("SetForegroundWindow")
	procIsZoomed              = user32Helper.NewProc("IsZoomed")
	procIsIconic              = user32Helper.NewProc("IsIconic")
	procSystemParametersInfoW = user32Helper.NewProc("SystemParametersInfoW")
	procGetDpiForSystem       = user32Helper.NewProc("GetDpiForSystem")
	procShellExecuteW         = shell32Helper.NewProc("ShellExecuteW")
	procDwmSetWindowAttribute = dwmapiHelper.NewProc("DwmSetWindowAttribute")
)

const (
	gwlStyle        = ^uintptr(15) // -16
	wsThickFrame    = 0x00040000
	wsSysMenu       = 0x00080000
	wsMinimizeBox   = 0x00020000
	wsMaximizeBox   = 0x00010000
	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020

	wmSysCommand = 0x0112
	scMinimize   = 0xF020
	scMaximize   = 0xF030
	scRestore    = 0xF120

	swShow    = 5
	swRestore = 9

	spiGetWorkArea = 0x0030

	dwmwaTransitionsForceDisabled = 3
	dwmwaWindowCornerPreference   = 33
	dwmwcpRound                   = 2
)

type workAreaRect struct {
	left   int32
	top    int32
	right  int32
	bottom int32
}

// getStartWindowSize returns an opening window size (max 1280x800, min 880x560)
// scaled safely to the current screen's work area and DPI.
func getStartWindowSize() (int, int) {
	w, h := 1280, 800
	var r workAreaRect
	ok, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0)
	if ok != 0 {
		dpi := 96.0
		if procGetDpiForSystem.Find() == nil {
			if d, _, _ := procGetDpiForSystem.Call(); d >= 72 {
				dpi = float64(d)
			}
		}
		k := 96.0 / dpi
		workW := float64(r.right-r.left) * k
		workH := float64(r.bottom-r.top) * k
		cw := int(workW * 0.96)
		ch := int(workH - 40)
		if cw > 1280 {
			cw = 1280
		}
		if cw < 880 {
			cw = 880
		}
		if ch > 800 {
			ch = 800
		}
		if ch < 560 {
			ch = 560
		}
		w, h = cw, ch
	}
	return w, h
}

// findOwnMainWindowHWND strictly locates THIS process's own main window by matching
// BOTH our process ID (GetWindowThreadProcessId) and our window title, so it can
// never touch File Explorer or any other Windows application.
// The EnumWindows callback is created only once (syscall.NewCallback slots are never freed
// and the process is limited to about 2000 of them). The per-call state is looked up by id.
type findWinState struct {
	pid    uint32
	result uintptr
}

var (
	findWinOnce sync.Once
	findWinCB   uintptr
	findWinSeq  uintptr
	findWinReg  sync.Map
)

func findWinEnumProc(hwnd uintptr, lparam uintptr) uintptr {
	v, ok := findWinReg.Load(lparam)
	if !ok {
		return 0
	}
	fs := v.(*findWinState)
	var ownerPID uint32
	procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&ownerPID)))
	if ownerPID != fs.pid {
		return 1
	}
	var buf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n > 0 && syscall.UTF16ToString(buf[:n]) == AppTitle {
		fs.result = hwnd
		return 0
	}
	return 1
}

func findOwnMainWindowHWND() uintptr {
	findWinOnce.Do(func() { findWinCB = syscall.NewCallback(findWinEnumProc) })
	id := atomic.AddUintptr(&findWinSeq, 1)
	fs := &findWinState{pid: uint32(os.Getpid())}
	findWinReg.Store(id, fs)
	defer findWinReg.Delete(id)
	procEnumWindows.Call(findWinCB, id)
	return fs.result
}

func enableSmoothWindowAnimations() bool {
	hwnd := findOwnMainWindowHWND()
	if hwnd == 0 {
		return false
	}
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	newStyle := style | wsSysMenu | wsMinimizeBox | wsMaximizeBox | wsThickFrame
	if newStyle != style {
		procSetWindowLongPtrW.Call(hwnd, gwlStyle, newStyle)
		procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	}
	zero := int32(0)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaTransitionsForceDisabled, uintptr(unsafe.Pointer(&zero)), 4)
	round := int32(dwmwcpRound)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&round)), 4)
	return true
}

func animateMinimizeWindow() bool {
	hwnd := findOwnMainWindowHWND()
	if hwnd == 0 {
		return false
	}
	procPostMessageWin.Call(hwnd, wmSysCommand, scMinimize, 0)
	return true
}

func animateToggleMaximizeWindow() (isMax bool, ok bool) {
	hwnd := findOwnMainWindowHWND()
	if hwnd == 0 {
		return false, false
	}
	zoomed, _, _ := procIsZoomed.Call(hwnd)
	if zoomed != 0 {
		procPostMessageWin.Call(hwnd, wmSysCommand, scRestore, 0)
		return false, true
	}
	procPostMessageWin.Call(hwnd, wmSysCommand, scMaximize, 0)
	return true, true
}

// ownWindowMinimised returns (found, minimised) for this process's main window.
func ownWindowMinimised() (bool, bool) {
	hwnd := findOwnMainWindowHWND()
	if hwnd == 0 {
		return false, false
	}
	r, _, _ := procIsIconic.Call(hwnd)
	return true, r != 0
}

func bringOwnWindowToFrontWin32() {
	hwnd := findOwnMainWindowHWND()
	if hwnd != 0 {
		procShowWindowWin.Call(hwnd, swShow)
		// SW_RESTORE is needed only for a MINIMISED window; on a maximised window it would
		// shrink it back to the normal size.
		if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
			procShowWindowWin.Call(hwnd, swRestore)
		}
		procSetForegroundWin.Call(hwnd)
	}
}

func getStartupCommand() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return `"` + exe + `" --startup`
}

func removeOldVBS() {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return
	}
	vbs := filepath.Join(appData, `Microsoft\Windows\Start Menu\Programs\Startup`, "MyToDoDashboard.vbs")
	if _, err := os.Stat(vbs); err == nil {
		_ = os.Remove(vbs)
	}
}

func refreshStartupEntry() {
	exe, err := os.Executable()
	if err != nil || strings.Contains(strings.ToLower(exe), `go-build`) {
		return
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	cur, _, err := k.GetStringValue(AppTitle)
	if err != nil {
		return
	}
	wanted := getStartupCommand()
	if wanted != "" && cur != wanted {
		_ = k.SetStringValue(AppTitle, wanted)
	}
}

func getStartupStatusReg() bool {
	removeOldVBS()
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(AppTitle)
	return err == nil
}

func setStartupStatusReg(enable bool) bool {
	removeOldVBS()
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if enable {
		cmd := getStartupCommand()
		if cmd == "" {
			return false
		}
		return k.SetStringValue(AppTitle, cmd) == nil
	}
	err = k.DeleteValue(AppTitle)
	return err == nil || err == registry.ErrNotExist
}

var blockedOpenExts = map[string]bool{
	".exe": true, ".bat": true, ".cmd": true, ".com": true, ".scr": true, ".msi": true,
	".ps1": true, ".vbs": true, ".vbe": true, ".js": true, ".jse": true, ".wsf": true,
	".wsh": true, ".hta": true, ".jar": true, ".reg": true, ".lnk": true, ".pif": true,
	".cpl": true, ".dll": true,
	".msc": true, ".msp": true, ".mst": true, ".scf": true, ".inf": true, ".jnlp": true,
	".application": true, ".appref-ms": true, ".ws": true, ".gadget": true, ".sct": true,
	".psm1": true, ".psc1": true, ".ps1xml": true, ".msix": true, ".appx": true,
}

var reDomainLike = regexp.MustCompile(`^(?i)(www\.)?[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+(:\d+)?([/?#].*)?$`)

func shellOpenTarget(target string) bool {
	verbPtr, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return false
	}
	tgtPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return false
	}
	ret, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verbPtr)), uintptr(unsafe.Pointer(tgtPtr)), 0, 0, swShow)
	return ret > 32
}

func openPathOrURLSafe(target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}
	low := strings.ToLower(t)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return shellOpenTarget(t)
	}
	if st, err := os.Stat(t); err == nil {
		if !st.IsDir() && blockedOpenExts[strings.ToLower(filepath.Ext(strings.TrimRight(t, ". ")))] {
			return false
		}
		return shellOpenTarget(t)
	}
	if reDomainLike.MatchString(t) {
		return shellOpenTarget("https://" + t)
	}
	return false
}

func logFatal(details string) {
	p := filepath.Join(getDataDir(), "error.log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(time.Now().Format("2006-01-02 15:04:05") + "\n" + details + "\n")
}
