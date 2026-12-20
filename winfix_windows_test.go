//go:build windows

package main

import (
	"runtime"
	"sync"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

type recordedWinMsg struct {
	msg    uint32
	wparam uintptr
	lparam uintptr
}

type win32Msg struct {
	hwnd    uintptr
	message uint32
	wparam  uintptr
	lparam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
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

var (
	testClassOnce    sync.Once
	testClassNamePtr *uint16

	procRegisterClassExW = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow    = user32DLL.NewProc("DestroyWindow")
	procSendMessageW     = user32DLL.NewProc("SendMessageW")
	procPeekMessageW     = user32DLL.NewProc("PeekMessageW")
	procTranslateMessage = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW = user32DLL.NewProc("DispatchMessageW")
	procGetModuleHandleW = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")

	testRecordedMu   sync.Mutex
	testRecordedMsgs []recordedWinMsg
)

func baseTestWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch uint32(msg) {
	case wmSize, wmMove, wmActivate, wmSetFocus, wmKillFocus, wmKeyDown:
		testRecordedMu.Lock()
		testRecordedMsgs = append(testRecordedMsgs, recordedWinMsg{
			msg:    uint32(msg),
			wparam: wparam,
			lparam: lparam,
		})
		testRecordedMu.Unlock()
	}
	return callDefWindowProc(hwnd, msg, wparam, lparam)
}

func createTestWindow(t *testing.T) uintptr {
	t.Helper()

	testClassOnce.Do(func() {
		namePtr, err := windows.UTF16PtrFromString("mixkoStabilityTestWindow")
		if err != nil {
			t.Fatalf("UTF16PtrFromString failed: %v", err)
		}
		testClassNamePtr = namePtr
		hInst, _, _ := procGetModuleHandleW.Call(0)
		cls := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   windows.NewCallback(baseTestWndProc),
			hInstance:     hInst,
			lpszClassName: testClassNamePtr,
		}
		atom, _, regErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&cls)))
		runtime.KeepAlive(&cls)
		if atom == 0 {
			t.Fatalf("RegisterClassExW failed: %v", regErr)
		}
	})

	hInst, _, _ := procGetModuleHandleW.Call(0)
	titlePtr, err := windows.UTF16PtrFromString("MixkoTest")
	if err != nil {
		t.Fatalf("UTF16PtrFromString title failed: %v", err)
	}
	const wsOverlappedWindow = 0x00CF0000
	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(testClassNamePtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsOverlappedWindow,
		100, 100, 800, 600,
		0, 0, hInst, 0,
	)
	runtime.KeepAlive(titlePtr)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW failed: %v", createErr)
	}
	return hwnd
}

func drainThreadMessages() {
	const pmRemove = 0x0001
	var m win32Msg
	for {
		hasMsg, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, pmRemove)
		if hasMsg == 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	runtime.KeepAlive(&m)
}

func takeRecordedMsgs() []recordedWinMsg {
	testRecordedMu.Lock()
	defer testRecordedMu.Unlock()
	out := append([]recordedWinMsg(nil), testRecordedMsgs...)
	testRecordedMsgs = nil
	return out
}

func packLParamCoords(x, y int16) uintptr {
	ux := uintptr(uint16(x))
	uy := uintptr(uint16(y))
	return ux | (uy << 16)
}

func TestWindowStabilitySubclassSuppressesMinimizeAndDefersFocus(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hwnd := createTestWindow(t)
	defer func() {
		_, _, _ = procDestroyWindow.Call(hwnd)
		drainThreadMessages()
	}()

	if !attachWindowSubclassDirect(hwnd, false) {
		t.Fatal("attachWindowSubclassDirect returned false")
	}
	drainThreadMessages()
	_ = takeRecordedMsgs()

	_, _, _ = procSendMessageW.Call(hwnd, wmSize, sizeMinimized, 0)
	_, _, _ = procSendMessageW.Call(hwnd, wmSize, 0, 0)
	_, _, _ = procSendMessageW.Call(hwnd, wmMove, 0, packLParamCoords(-32000, -32000))
	_, _, _ = procSendMessageW.Call(hwnd, wmActivate, waInactive, 0)
	_, _, _ = procSendMessageW.Call(hwnd, wmKeyDown, 0x12, 0)

	if got := takeRecordedMsgs(); len(got) != 0 {
		t.Fatalf("expected minimize/zero-size/offscreen/activate/synthetic-keydown to bypass base WndProc, got %+v", got)
	}

	normalSizeLParam := uintptr(1024) | (uintptr(768) << 16)
	_, _, _ = procSendMessageW.Call(hwnd, wmSize, 0, normalSizeLParam)
	_, _, _ = procSendMessageW.Call(hwnd, wmMove, 0, packLParamCoords(120, 140))
	_, _, _ = procSendMessageW.Call(hwnd, wmKeyDown, 0x4A, 1)

	gotNormal := takeRecordedMsgs()
	if len(gotNormal) != 3 {
		t.Fatalf("expected 3 normal messages to reach base WndProc, got %+v", gotNormal)
	}

	_, _, _ = procSendMessageW.Call(hwnd, wmSetFocus, 0, 0)
	if syncFocus := takeRecordedMsgs(); len(syncFocus) != 0 {
		t.Fatalf("expected WM_SETFOCUS not to invoke base WndProc synchronously, got %+v", syncFocus)
	}
	drainThreadMessages()
	asyncFocus := takeRecordedMsgs()
	if len(asyncFocus) != 1 || asyncFocus[0].msg != wmSetFocus {
		t.Fatalf("expected deferred WM_SETFOCUS after message pump drain, got %+v", asyncFocus)
	}

	_, _, _ = procSendMessageW.Call(hwnd, wmSetFocus, 0, 0)
	_, _, _ = procSendMessageW.Call(hwnd, wmKillFocus, 0, 0)
	drainThreadMessages()
	cancelledFocus := takeRecordedMsgs()
	for _, m := range cancelledFocus {
		if m.msg == wmSetFocus {
			t.Fatalf("expected WM_KILLFOCUS to cancel pending deferred WM_SETFOCUS, got %+v", cancelledFocus)
		}
	}
}
