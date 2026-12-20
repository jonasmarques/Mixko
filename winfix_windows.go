//go:build windows

package main

import (
	"context"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmMove                 = 0x0003
	wmSize                 = 0x0005
	wmActivate             = 0x0006
	wmSetFocus             = 0x0007
	wmKillFocus            = 0x0008
	wmNcDestroy            = 0x0082
	wmKeyDown              = 0x0100
	wmSysCommand           = 0x0112
	wmMoving               = 0x0216
	wmDeferredWebViewFocus = 0x804D

	sizeMinimized = 1
	waInactive    = 0
	scMinimize    = 0xF020

	iconicCoordThreshold     = -30000
	stabilitySubclassID      = 0x4D584B4F
	stabilitySubclassTimerID = 0x4D584B50
)

var (
	user32DLL   = windows.NewLazySystemDLL("user32.dll")
	comctl32DLL = windows.NewLazySystemDLL("comctl32.dll")

	procEnumWindows              = user32DLL.NewProc("EnumWindows")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
	procGetClassNameW            = user32DLL.NewProc("GetClassNameW")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procGetForegroundWindow      = user32DLL.NewProc("GetForegroundWindow")
	procDefWindowProcW           = user32DLL.NewProc("DefWindowProcW")
	procPostMessageW             = user32DLL.NewProc("PostMessageW")
	procSetTimer                 = user32DLL.NewProc("SetTimer")
	procKillTimer                = user32DLL.NewProc("KillTimer")

	procSetWindowSubclass    = comctl32DLL.NewProc("SetWindowSubclass")
	procDefSubclassProc      = comctl32DLL.NewProc("DefSubclassProc")
	procRemoveWindowSubclass = comctl32DLL.NewProc("RemoveWindowSubclass")
)

type windowSubclassState struct {
	minimizing        bool
	hasFocus          bool
	deferredFocusSent bool
	requireForeground bool
}

var (
	subclassCallbacksOnce sync.Once
	subclassProcPtr       uintptr
	timerProcPtr          uintptr
	enumProcPtr           uintptr

	subclassStatesMu sync.Mutex
	subclassStates   = make(map[uintptr]*windowSubclassState)

	findWindowMu    sync.Mutex
	searchTargetPID uint32
	searchFoundHWND uintptr
)

func initSubclassCallbacks() {
	subclassCallbacksOnce.Do(func() {
		subclassProcPtr = windows.NewCallback(wailsWindowSubclassProc)
		timerProcPtr = windows.NewCallback(installSubclassTimerProc)
		enumProcPtr = windows.NewCallback(enumWailsWindowProc)
	})
}

func installWindowStabilityGuard(ctx context.Context) {
	initSubclassCallbacks()
	targetPID := uint32(os.Getpid())

	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()

		for attempt := 0; attempt < 50; attempt++ {
			hwnd := findProcessWailsWindow(targetPID)
			if hwnd != 0 {
				scheduleWindowSubclassOnUIThread(hwnd, true)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func findProcessWailsWindow(targetPID uint32) uintptr {
	initSubclassCallbacks()

	findWindowMu.Lock()
	defer findWindowMu.Unlock()

	searchTargetPID = targetPID
	searchFoundHWND = 0
	_, _, _ = procEnumWindows.Call(enumProcPtr, 0)
	return searchFoundHWND
}

func enumWailsWindowProc(hwnd, _ uintptr) uintptr {
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	runtime.KeepAlive(&pid)
	if pid != searchTargetPID {
		return 1
	}

	var classBuf [64]uint16
	n, _, _ := procGetClassNameW.Call(
		hwnd,
		uintptr(unsafe.Pointer(&classBuf[0])),
		uintptr(len(classBuf)),
	)
	runtime.KeepAlive(&classBuf)
	if n > 0 && int(n) < len(classBuf) && windows.UTF16ToString(classBuf[:n]) == "wailsWindow" {
		searchFoundHWND = hwnd
		return 0
	}
	return 1
}

func scheduleWindowSubclassOnUIThread(hwnd uintptr, requireForeground bool) bool {
	initSubclassCallbacks()

	subclassStatesMu.Lock()
	if _, exists := subclassStates[hwnd]; !exists {
		subclassStates[hwnd] = &windowSubclassState{requireForeground: requireForeground}
	}
	subclassStatesMu.Unlock()

	timerID, _, _ := procSetTimer.Call(hwnd, stabilitySubclassTimerID, 10, timerProcPtr)
	return timerID != 0
}

func attachWindowSubclassDirect(hwnd uintptr, requireForeground bool) bool {
	initSubclassCallbacks()

	subclassStatesMu.Lock()
	subclassStates[hwnd] = &windowSubclassState{requireForeground: requireForeground}
	subclassStatesMu.Unlock()

	ok, _, _ := procSetWindowSubclass.Call(hwnd, subclassProcPtr, stabilitySubclassID, 0)
	if ok == 0 {
		subclassStatesMu.Lock()
		delete(subclassStates, hwnd)
		subclassStatesMu.Unlock()
		return false
	}
	return true
}

func installSubclassTimerProc(hwnd, _, timerID, _ uintptr) uintptr {
	_, _, _ = procKillTimer.Call(hwnd, timerID)
	ok, _, _ := procSetWindowSubclass.Call(hwnd, subclassProcPtr, stabilitySubclassID, 0)
	if ok == 0 {
		subclassStatesMu.Lock()
		delete(subclassStates, hwnd)
		subclassStatesMu.Unlock()
	}
	return 0
}

func getSubclassState(hwnd uintptr) *windowSubclassState {
	subclassStatesMu.Lock()
	st := subclassStates[hwnd]
	subclassStatesMu.Unlock()
	return st
}

func removeSubclassState(hwnd uintptr) {
	subclassStatesMu.Lock()
	delete(subclassStates, hwnd)
	subclassStatesMu.Unlock()
}

func isWindowIconic(hwnd uintptr) bool {
	r, _, _ := procIsIconic.Call(hwnd)
	return r != 0
}

func getForegroundWindow() uintptr {
	r, _, _ := procGetForegroundWindow.Call()
	return r
}

func callDefWindowProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func callDefSubclassProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	r, _, _ := procDefSubclassProc.Call(hwnd, msg, wparam, lparam)
	return r
}

func wailsWindowSubclassProc(hwnd, msg, wparam, lparam, subclassID, _ uintptr) uintptr {
	st := getSubclassState(hwnd)

	switch uint32(msg) {
	case wmNcDestroy:
		removeSubclassState(hwnd)
		_, _, _ = procRemoveWindowSubclass.Call(hwnd, subclassProcPtr, subclassID)
		return callDefSubclassProc(hwnd, msg, wparam, lparam)

	case wmSysCommand:
		if (wparam & 0xFFF0) == scMinimize {
			if st != nil {
				st.minimizing = true
				st.hasFocus = false
				st.deferredFocusSent = false
			}
			res := callDefSubclassProc(hwnd, msg, wparam, lparam)
			if st != nil {
				st.minimizing = false
			}
			return res
		}

	case wmSize:
		width := int(uint16(lparam & 0xFFFF))
		height := int(uint16((lparam >> 16) & 0xFFFF))
		minimizing := st != nil && st.minimizing
		if wparam == sizeMinimized || minimizing || isWindowIconic(hwnd) || width <= 0 || height <= 0 {
			if st != nil {
				st.hasFocus = false
				st.deferredFocusSent = false
			}
			return callDefWindowProc(hwnd, msg, wparam, lparam)
		}

	case wmMove, wmMoving:
		minimizing := st != nil && st.minimizing
		if minimizing || isWindowIconic(hwnd) {
			return callDefWindowProc(hwnd, msg, wparam, lparam)
		}
		if uint32(msg) == wmMove {
			x := int(int16(uint16(lparam & 0xFFFF)))
			y := int(int16(uint16((lparam >> 16) & 0xFFFF)))
			if x <= iconicCoordThreshold || y <= iconicCoordThreshold {
				return callDefWindowProc(hwnd, msg, wparam, lparam)
			}
		}

	case wmActivate:
		if uint16(wparam&0xFFFF) == waInactive && st != nil {
			st.hasFocus = false
			st.deferredFocusSent = false
		}
		return callDefWindowProc(hwnd, msg, wparam, lparam)

	case wmKillFocus:
		if st != nil {
			st.hasFocus = false
			st.deferredFocusSent = false
			if st.minimizing || isWindowIconic(hwnd) {
				return callDefWindowProc(hwnd, msg, wparam, lparam)
			}
		}

	case wmSetFocus:
		minimizing := st != nil && st.minimizing
		if minimizing || isWindowIconic(hwnd) {
			if st != nil {
				st.hasFocus = false
				st.deferredFocusSent = false
			}
			return callDefWindowProc(hwnd, msg, wparam, lparam)
		}
		if st != nil {
			st.hasFocus = true
			if !st.deferredFocusSent {
				st.deferredFocusSent = true
				posted, _, _ := procPostMessageW.Call(hwnd, wmDeferredWebViewFocus, 0, 0)
				if posted == 0 {
					st.deferredFocusSent = false
				}
			}
		}
		return callDefWindowProc(hwnd, msg, wparam, lparam)

	case wmDeferredWebViewFocus:
		if st == nil || !st.deferredFocusSent || !st.hasFocus {
			if st != nil {
				st.deferredFocusSent = false
			}
			return 0
		}
		st.deferredFocusSent = false
		if st.minimizing || isWindowIconic(hwnd) {
			return 0
		}
		if st.requireForeground && getForegroundWindow() != hwnd {
			return 0
		}
		return callDefSubclassProc(hwnd, wmSetFocus, 0, 0)

	case wmKeyDown:
		if lparam == 0 {
			return 0
		}
	}

	return callDefSubclassProc(hwnd, msg, wparam, lparam)
}
