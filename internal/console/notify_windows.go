//go:build windows

package console

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modUser32               = windows.NewLazySystemDLL("user32.dll")
	modShell32              = windows.NewLazySystemDLL("shell32.dll")
	modKernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procRegisterClassExW    = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW     = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW      = modUser32.NewProc("DefWindowProcW")
	procGetMessageW         = modUser32.NewProc("GetMessageW")
	procTranslateMessage    = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW    = modUser32.NewProc("DispatchMessageW")
	procLoadIconW           = modUser32.NewProc("LoadIconW")
	procShellNotifyIconW    = modShell32.NewProc("Shell_NotifyIconW")
	procExtractIconExW      = modShell32.NewProc("ExtractIconExW")
	procSetAppUserModelID   = modShell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
	procGetModuleHandleW    = modKernel32.NewProc("GetModuleHandleW")
)

const (
	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nifIcon   = 0x00000002
	nifTip    = 0x00000004
	nifInfo   = 0x00000010

	niifInfo      = 0x00000001
	niifError     = 0x00000003
	niifUser      = 0x00000004
	niifLargeIcon = 0x00000020

	idiApplication = 32512
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type winMsg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

type windowsTrayNotifier struct {
	once  sync.Once
	mu    sync.Mutex
	hwnd  uintptr
	hicon uintptr
	err   error
}

var globalWinTray windowsTrayNotifier

func copyUTF16Fixed(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	encoded := utf16.Encode([]rune(s))
	maxLen := len(dst) - 1
	if len(encoded) > maxLen {
		encoded = encoded[:maxLen]
	}
	copy(dst, encoded)
	dst[len(encoded)] = 0
}

func (w *windowsTrayNotifier) init() error {
	w.once.Do(func() {
		ready := make(chan error, 1)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()

			if appID, err := syscall.UTF16PtrFromString("AstralHub.Desktop"); err == nil {
				_, _, _ = procSetAppUserModelID.Call(uintptr(unsafe.Pointer(appID)))
			}
			hInst, _, _ := procGetModuleHandleW.Call(0)
			hIcon := loadAstralHubIcon()

			className, _ := syscall.UTF16PtrFromString("AstralHubHiddenNotifyWnd")
			wndProc := syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
				ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
				return ret
			})
			wc := wndClassExW{
				CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
				LpfnWndProc:   wndProc,
				HInstance:     hInst,
				HIcon:         hIcon,
				LpszClassName: className,
			}
			_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

			wndTitle, _ := syscall.UTF16PtrFromString("星枢 · AstralHub")
			hwnd, _, createErr := procCreateWindowExW.Call(
				0,
				uintptr(unsafe.Pointer(className)),
				uintptr(unsafe.Pointer(wndTitle)),
				0, 0, 0, 0, 0,
				0, 0, hInst, 0,
			)
			if hwnd == 0 {
				ready <- fmt.Errorf("CreateWindowExW failed: %v", createErr)
				return
			}

			var nid notifyIconDataW
			nid.CbSize = uint32(unsafe.Sizeof(nid))
			nid.HWnd = hwnd
			nid.UID = 1
			nid.UFlags = nifIcon | nifTip
			nid.HIcon = hIcon
			copyUTF16Fixed(nid.SzTip[:], "星枢 · AstralHub")
			ok, _, callErr := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
			if ok == 0 {
				ready <- fmt.Errorf("Shell_NotifyIconW(NIM_ADD) failed: %v", callErr)
				return
			}

			w.hwnd = hwnd
			w.hicon = hIcon
			ready <- nil

			var msg winMsg
			for {
				ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(ret) <= 0 {
					break
				}
				_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
				_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
			}
		}()
		w.err = <-ready
	})
	return w.err
}

func loadAstralHubIcon() uintptr {
	if exe, err := os.Executable(); err == nil {
		candidates := []string{
			exe[:len(exe)-len(filepathBase(exe))] + "AstralHub.exe",
			exe,
		}
		for _, cand := range candidates {
			if exePtr, err := syscall.UTF16PtrFromString(cand); err == nil {
				var large, small uintptr
				n, _, _ := procExtractIconExW.Call(
					uintptr(unsafe.Pointer(exePtr)),
					0,
					uintptr(unsafe.Pointer(&large)),
					uintptr(unsafe.Pointer(&small)),
					1,
				)
				if n > 0 && large != 0 {
					return large
				}
				if n > 0 && small != 0 {
					return small
				}
			}
		}
	}
	hIcon, _, _ := procLoadIconW.Call(0, idiApplication)
	return hIcon
}

func filepathBase(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '\\' || p[i] == '/' {
			return p[i+1:]
		}
	}
	return p
}

func sendSystemNotification(title, message string, isError bool) error {
	if err := globalWinTray.init(); err != nil {
		return err
	}
	globalWinTray.mu.Lock()
	defer globalWinTray.mu.Unlock()
	if globalWinTray.hwnd == 0 {
		return errors.New("Windows 系统通知窗口未初始化")
	}
	if title == "" {
		title = "星枢 · AstralHub"
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = globalWinTray.hwnd
	nid.UID = 1
	nid.UFlags = nifInfo
	copyUTF16Fixed(nid.SzInfoTitle[:], title)
	copyUTF16Fixed(nid.SzInfo[:], message)
	if isError {
		nid.DwInfoFlags = niifError
	} else if globalWinTray.hicon != 0 {
		nid.DwInfoFlags = niifUser | niifLargeIcon
		nid.HBalloonIcon = globalWinTray.hicon
	} else {
		nid.DwInfoFlags = niifInfo
	}
	ok, _, err := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	if ok == 0 && !isError && nid.DwInfoFlags != niifInfo {
		// Fallback to standard info icon if custom balloon icon dimensions are rejected by Shell.
		nid.DwInfoFlags = niifInfo
		nid.HBalloonIcon = 0
		ok, _, err = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	}
	if ok == 0 {
		return fmt.Errorf("发送 Windows 系统通知失败：%v", err)
	}
	return nil
}
