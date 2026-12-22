package window

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	imm32    = windows.NewLazySystemDLL("imm32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	adjustWindowRectExForDpi      = user32.NewProc("AdjustWindowRectExForDpi")
	beginPaint                    = user32.NewProc("BeginPaint")
	closeClipboard                = user32.NewProc("CloseClipboard")
	createWindowEx                = user32.NewProc("CreateWindowExW")
	defWindowProc                 = user32.NewProc("DefWindowProcW")
	destroyWindow                 = user32.NewProc("DestroyWindow")
	dispatchMessage               = user32.NewProc("DispatchMessageW")
	emptyClipboard                = user32.NewProc("EmptyClipboard")
	endPaint                      = user32.NewProc("EndPaint")
	getClientRect                 = user32.NewProc("GetClientRect")
	getClipboardData              = user32.NewProc("GetClipboardData")
	getDC                         = user32.NewProc("GetDC")
	getDpiForWindow               = user32.NewProc("GetDpiForWindow")
	getKeyState                   = user32.NewProc("GetKeyState")
	getMonitorInfo                = user32.NewProc("GetMonitorInfoW")
	getPointerType                = user32.NewProc("GetPointerType")
	getWindowLong                 = user32.NewProc("GetWindowLongW")
	getWindowPlacement            = user32.NewProc("GetWindowPlacement")
	isZoomed                      = user32.NewProc("IsZoomed")
	killTimer                     = user32.NewProc("KillTimer")
	loadCursor                    = user32.NewProc("LoadCursorW")
	loadIcon                      = user32.NewProc("LoadIconW")
	mapVirtualKey                 = user32.NewProc("MapVirtualKeyW")
	monitorFromWindow             = user32.NewProc("MonitorFromWindow")
	msgWait                       = user32.NewProc("MsgWaitForMultipleObjectsEx")
	openClipboard                 = user32.NewProc("OpenClipboard")
	peekMessage                   = user32.NewProc("PeekMessageW")
	postMessage                   = user32.NewProc("PostMessageW")
	registerClassEx               = user32.NewProc("RegisterClassExW")
	releaseCapture                = user32.NewProc("ReleaseCapture")
	releaseDC                     = user32.NewProc("ReleaseDC")
	screenToClient                = user32.NewProc("ScreenToClient")
	setCapture                    = user32.NewProc("SetCapture")
	setClipboardData              = user32.NewProc("SetClipboardData")
	setCursor                     = user32.NewProc("SetCursor")
	setProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	setTimer                      = user32.NewProc("SetTimer")
	setWindowLong                 = user32.NewProc("SetWindowLongW")
	setWindowPlacement            = user32.NewProc("SetWindowPlacement")
	setWindowPos                  = user32.NewProc("SetWindowPos")
	setWindowText                 = user32.NewProc("SetWindowTextW")
	showWindow                    = user32.NewProc("ShowWindow")
	systemParametersInfo          = user32.NewProc("SystemParametersInfoW")
	trackMouseEvent               = user32.NewProc("TrackMouseEvent")
	translateMessage              = user32.NewProc("TranslateMessage")

	bitBlt             = gdi32.NewProc("BitBlt")
	createCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	createDIBSection   = gdi32.NewProc("CreateDIBSection")
	deleteObject       = gdi32.NewProc("DeleteObject")
	gdiFlush           = gdi32.NewProc("GdiFlush")
	selectObject       = gdi32.NewProc("SelectObject")

	createWaitableTimerEx = kernel32.NewProc("CreateWaitableTimerExW")
	setWaitableTimer      = kernel32.NewProc("SetWaitableTimer")
	globalAlloc           = kernel32.NewProc("GlobalAlloc")
	globalFree            = kernel32.NewProc("GlobalFree")
	globalLock            = kernel32.NewProc("GlobalLock")
	globalUnlock          = kernel32.NewProc("GlobalUnlock")
	moveMemory            = kernel32.NewProc("RtlMoveMemory")

	immAssociateContextEx   = imm32.NewProc("ImmAssociateContextEx")
	immGetCompositionString = imm32.NewProc("ImmGetCompositionStringW")
	immGetContext           = imm32.NewProc("ImmGetContext")
	immNotifyIME            = imm32.NewProc("ImmNotifyIME")
	immReleaseContext       = imm32.NewProc("ImmReleaseContext")
	immSetCandidateWindow   = imm32.NewProc("ImmSetCandidateWindow")
	immSetCompositionWindow = imm32.NewProc("ImmSetCompositionWindow")

	dwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmPaint          = 0x000f
	wmClose          = 0x0010
	wmQuit           = 0x0012
	wmEraseBkgnd     = 0x0014
	wmSettingChange  = 0x001a
	wmSetCursor      = 0x0020
	wmKeyDown        = 0x0100
	wmChar           = 0x0102
	wmDeadChar       = 0x0103
	wmSysKeyDown     = 0x0104
	wmSysChar        = 0x0106
	wmIMEStart       = 0x010d
	wmIMEEnd         = 0x010e
	wmIMEComposition = 0x010f
	wmSysCommand     = 0x0112
	wmTimer          = 0x0113
	wmMouseMove      = 0x0200
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmMouseWheel     = 0x020a
	wmMouseHWheel    = 0x020e
	wmCaptureChanged = 0x0215
	wmEnterSizeMove  = 0x0231
	wmExitSizeMove   = 0x0232
	wmPointerUpdate  = 0x0245
	wmPointerDown    = 0x0246
	wmPointerUp      = 0x0247
	wmPointerLost    = 0x024c
	wmIMESetContext  = 0x0281
	wmMouseLeave     = 0x02a3
	wmDPIChanged     = 0x02e0
	wmWake           = 0x8000

	styleOverlapped = 0x00cf0000 // an ordinary window
	stylePopup      = 0x80000000
	styleVisible    = 0x10000000
)

type (
	point struct{ x, y int32 }
	rect  struct{ left, top, right, bottom int32 }
	msg   struct {
		hwnd    windows.HWND
		message uint32
		wparam  uintptr
		lparam  uintptr
		time    uint32
		pt      point
		private uint32
	}
	wndClassEx struct {
		size, style         uint32
		proc                uintptr
		clsExtra, wndExtra  int32
		instance, icon      windows.Handle
		cursor, background  windows.Handle
		menuName, className *uint16
		iconSmall           windows.Handle
	}
	placement struct {
		length, flags, show uint32
		min, max            point
		normal              rect
	}
	monitorInfo struct {
		size          uint32
		monitor, work rect
		flags         uint32
	}
	paintStruct struct {
		hdc     uintptr
		erase   int32
		paint   rect
		restore int32
		update  int32
		rgb     [32]byte
	}
	bitmapInfo struct {
		size            uint32
		width, height   int32
		planes, bits    uint16
		compression     uint32
		imageSize       uint32
		xppm, yppm      int32
		used, important uint32
		colors          [4]byte
	}
	trackMouse struct {
		size, flags uint32
		hwnd        windows.HWND
		hover       uint32
	}
	compositionForm struct {
		style uint32
		pos   point
		area  rect
	}
	candidateForm struct {
		index, style uint32
		pos          point
		area         rect
	}
)

type win32Window struct {
	client Client
	hwnd   windows.HWND

	fixed, scale float64
	pw, ph       int

	dc, bitmap uintptr // the back buffer
	pixels     []byte  // BGRA
	bw, bh     int

	cursor    uintptr
	cursors   map[uint8]uintptr
	inside    bool // the mouse is, and its leaving is being watched for
	touch     int  // pointer being followed, or -1
	pressed   bool
	surrogate uint16
	sysUsed   bool // the app used an Alt key, so Windows should not
	composing bool
	input     Input

	full       bool
	style      uintptr // before going full screen
	before     placement
	max        bool
	framing    bool
	open       bool // the client may be called
	moving     bool // Windows is running its own loop to move or resize the window
	done       bool
	timer      windows.Handle
	wait       time.Duration
	modalFrame time.Time
}

// theWindow is the only window; window procedures have no other way to find it.
var theWindow *win32Window

// MacKeys reports whether shortcuts use Command, as on a Mac.
func MacKeys() bool { return false }

func b2u(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

// Run opens a window and runs the client in it until either closes.
func Run(o Options, c Client) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := getDpiForWindow.Find(); err != nil {
		return fmt.Errorf("this needs Windows 10 or newer: %w", err)
	}
	setProcessDpiAwarenessContext.Call(^uintptr(3)) // per monitor, version 2

	x := &win32Window{client: c, fixed: o.Scale, cursors: map[uint8]uintptr{}, touch: -1}
	theWindow = x
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return err
	}
	x.SetCursor(1)
	icon, _, _ := loadIcon.Call(uintptr(instance), 1)
	if icon == 0 {
		icon, _, _ = loadIcon.Call(0, 32512)
	}
	class := wndClassEx{proc: windows.NewCallback(windowProc), instance: instance, icon: windows.Handle(icon),
		className: windows.StringToUTF16Ptr("Rune")}
	class.size = uint32(unsafe.Sizeof(class))
	if r, _, err := registerClassEx.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return fmt.Errorf("cannot register a window class: %w", err)
	}
	title := windows.StringToUTF16Ptr(strings.ReplaceAll(o.Title, "\x00", ""))
	const useDefault = 0x80000000
	hwnd, _, err := createWindowEx.Call(0, uintptr(unsafe.Pointer(class.className)), uintptr(unsafe.Pointer(title)),
		styleOverlapped, useDefault, useDefault, 400, 300, 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		return fmt.Errorf("cannot create a window: %w", err)
	}
	x.hwnd = windows.HWND(hwnd)
	x.rescale()
	x.fit(o.W, o.H)
	x.measure()
	x.darken()
	x.SetInput(Input{})
	const highResolution, allAccess = 2, 0x1f0003
	if t, _, _ := createWaitableTimerEx.Call(0, 0, highResolution, allAccess); t != 0 {
		x.timer = windows.Handle(t)
		defer windows.CloseHandle(x.timer)
	}

	c.Open(x)
	x.open = true
	x.frame() // so there is something to show
	showWindow.Call(hwnd, 1)
	for !x.done {
		var m msg
		for !x.done {
			if r, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1); r == 0 {
				break
			}
			if m.message == wmQuit {
				x.done = true
				break
			}
			translateMessage.Call(uintptr(unsafe.Pointer(&m)))
			dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
		if !x.done {
			x.frame()
		}
		if !x.done {
			x.sleep()
		}
	}
	x.drop()
	destroyWindow.Call(hwnd)
	theWindow = nil
	return nil
}

func (x *win32Window) frame() {
	if x.framing || x.done {
		return
	}
	x.framing = true
	x.wait, x.done = x.client.Frame()
	x.framing = false
}

// sleep waits for a message or until the next frame is due.
func (x *win32Window) sleep() {
	const allInput, inputAvailable, infinite = 0x04ff, 4, 0xffffffff
	ms, n := uintptr(infinite), uintptr(0)
	if x.wait == 0 {
		return
	}
	if x.wait > 0 {
		ms = uintptr(min((x.wait+time.Millisecond-1)/time.Millisecond, 1<<30))
		if x.timer != 0 { // ordinary timeouts can be 15 ms late
			due := -int64(x.wait / 100)
			if r, _, _ := setWaitableTimer.Call(uintptr(x.timer), uintptr(unsafe.Pointer(&due)), 0, 0, 0, 0); r != 0 {
				ms, n = infinite, 1
			}
		}
	}
	msgWait.Call(n, uintptr(unsafe.Pointer(&x.timer)), ms, allInput, inputAvailable)
}

func (x *win32Window) rescale() {
	if x.scale = x.fixed; x.scale <= 0 {
		dpi, _, _ := getDpiForWindow.Call(uintptr(x.hwnd))
		x.scale = float64(max(dpi, 96)) / 96
	}
}

// fit makes the window's contents w × h points, or as near as the screen allows, and centres it.
func (x *win32Window) fit(w, h float64) {
	dpi, _, _ := getDpiForWindow.Call(uintptr(x.hwnd))
	r := rect{right: int32(math.Round(w * x.scale)), bottom: int32(math.Round(h * x.scale))}
	adjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&r)), styleOverlapped, 0, 0, dpi)
	area := x.monitor().work
	aw, ah := area.right-area.left, area.bottom-area.top
	ww, wh := min(r.right-r.left, aw), min(r.bottom-r.top, ah)
	const noZOrder, noActivate = 4, 0x10
	setWindowPos.Call(uintptr(x.hwnd), 0, uintptr(area.left+(aw-ww)/2), uintptr(area.top+(ah-wh)/2),
		uintptr(ww), uintptr(wh), noZOrder|noActivate)
}

func (x *win32Window) monitor() monitorInfo {
	m, _, _ := monitorFromWindow.Call(uintptr(x.hwnd), 2)
	var info monitorInfo
	info.size = uint32(unsafe.Sizeof(info))
	getMonitorInfo.Call(m, uintptr(unsafe.Pointer(&info)))
	return info
}

func (x *win32Window) measure() {
	var r rect
	getClientRect.Call(uintptr(x.hwnd), uintptr(unsafe.Pointer(&r)))
	x.pw, x.ph = max(int(r.right), 1), max(int(r.bottom), 1)
}

func (x *win32Window) darken() {
	dark, _ := x.Dark()
	on := int32(b2u(dark))
	dwmSetWindowAttribute.Call(uintptr(x.hwnd), 20, uintptr(unsafe.Pointer(&on)), 4)
}

func windowProc(hwnd windows.HWND, message uint32, wparam, lparam uintptr) uintptr {
	if x := theWindow; x != nil && x.open && x.hwnd == hwnd {
		if r, ok := x.handle(message, wparam, lparam); ok {
			return r
		}
	}
	r, _, _ := defWindowProc.Call(uintptr(hwnd), uintptr(message), wparam, lparam)
	return r
}

func xy(l uintptr) (x, y int32) { return int32(int16(l)), int32(int16(l >> 16)) }

func (x *win32Window) event(k Kind, px, py int32) Event {
	return Event{Kind: k, X: float64(px) / x.scale, Y: float64(py) / x.scale, Mods: heldMods()}
}

func down(vk uintptr) bool { s, _, _ := getKeyState.Call(vk); return int16(s) < 0 }

func heldMods() Mods {
	return Mods{Shift: down(0x10), Ctrl: down(0x11), Alt: down(0x12), Super: down(0x5b) || down(0x5c)}
}

func (x *win32Window) handle(message uint32, w, l uintptr) (result uintptr, ok bool) {
	c := x.client
	switch message {
	case wmClose:
		c.Event(Event{Kind: Close})
		return 0, true
	case wmDestroy:
		x.done = true
	case wmEraseBkgnd:
		return 1, true
	case wmPaint:
		var ps paintStruct
		dc, _, _ := beginPaint.Call(uintptr(x.hwnd), uintptr(unsafe.Pointer(&ps)))
		if x.dc != 0 {
			bitBlt.Call(dc, 0, 0, uintptr(x.bw), uintptr(x.bh), x.dc, 0, 0, 0x00cc0020)
		}
		endPaint.Call(uintptr(x.hwnd), uintptr(unsafe.Pointer(&ps)))
		return 0, true
	case wmSize:
		const minimized, maximized = 1, 2
		if w == minimized {
			return 0, true
		}
		x.max = w == maximized
		c.Event(Event{Kind: State, Maximized: x.max && !x.full, FullScreen: x.full})
		x.resized()
		return 0, true
	case wmDPIChanged:
		r := *(**rect)(unsafe.Pointer(&l))
		x.rescale()
		const noZOrder, noActivate = 4, 0x10
		setWindowPos.Call(uintptr(x.hwnd), 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), noZOrder|noActivate)
		x.resized()
		return 0, true
	case wmEnterSizeMove:
		x.moving = true
		setTimer.Call(uintptr(x.hwnd), 1, 10, 0)
	case wmExitSizeMove:
		x.moving = false
		killTimer.Call(uintptr(x.hwnd), 1)
	case wmTimer:
		if x.moving && (x.wait >= 0 && time.Since(x.modalFrame) >= x.wait) {
			x.modalFrame = time.Now()
			x.frame()
		}
		return 0, true
	case wmWake:
		if x.moving {
			x.frame()
		}
		return 0, true
	case wmSettingChange:
		if l != 0 && windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&l))) == "ImmersiveColorSet" {
			x.darken()
			dark, _ := x.Dark()
			c.Event(Event{Kind: Scheme, Dark: dark})
		}
	case wmSetCursor:
		if l&0xffff == 1 { // over the contents
			setCursor.Call(x.cursor)
			return 1, true
		}

	case wmMouseMove:
		if !x.inside {
			x.inside = true
			t := trackMouse{flags: 2, hwnd: x.hwnd}
			t.size = uint32(unsafe.Sizeof(t))
			trackMouseEvent.Call(uintptr(unsafe.Pointer(&t)))
		}
		px, py := xy(l)
		c.Event(x.event(Move, px, py))
		return 0, true
	case wmMouseLeave:
		x.inside = false
		c.Event(Event{Kind: Leave})
		return 0, true
	case wmLButtonDown:
		setCapture.Call(uintptr(x.hwnd))
		x.pressed = true
		px, py := xy(l)
		c.Event(x.event(Down, px, py))
		return 0, true
	case wmLButtonUp:
		if x.pressed {
			x.pressed = false
			px, py := xy(l)
			c.Event(x.event(Up, px, py))
			releaseCapture.Call()
		}
		return 0, true
	case wmCaptureChanged:
		if x.pressed {
			x.pressed = false
			c.Event(Event{Kind: Cancel})
		}
		return 0, true
	case wmMouseWheel, wmMouseHWheel:
		p := x.fromScreen(l)
		ev := x.event(Wheel, p.x, p.y)
		turn := float64(int16(w >> 16))
		ev.Precise = math.Mod(turn, 120) != 0 // touchpads send parts of a notch
		lines := uint32(3)
		systemParametersInfo.Call(0x68, 0, uintptr(unsafe.Pointer(&lines)), 0)
		if lines > 100 { // a page at a time
			lines = 10
		}
		d := turn / 120 * wheelStep * float64(lines) / 3
		if message == wmMouseHWheel {
			ev.DX = d
		} else if ev.Mods.Shift {
			ev.DX = -d
		} else {
			ev.DY = -d
		}
		c.Event(ev)
		return 0, true
	case wmPointerDown, wmPointerUpdate, wmPointerUp, wmPointerLost:
		return 0, x.finger(message, int(w&0xffff), l, w>>16)

	case wmSysCommand:
		const keyMenu = 0xf100
		return 0, w&0xfff0 == keyMenu && l == 0 // tapping Alt would freeze the window in a menu
	case wmKeyDown, wmSysKeyDown:
		return x.key(message, w)
	case wmChar:
		if s := x.char(w); s != "" { // typed by a program rather than a key
			c.Event(Event{Kind: Insert, Text: s})
		}
		return 0, true
	case wmSysChar:
		return 0, x.sysUsed || w != ' ' // only Alt+Space means something to Windows
	case wmIMESetContext:
		const showComposition = 0x80000000
		r, _, _ := defWindowProc.Call(uintptr(x.hwnd), uintptr(message), w, l&^showComposition)
		return r, true
	case wmIMEStart:
		x.composing = true
		x.placeIME()
		return 0, true
	case wmIMEEnd:
		x.composing = false
		c.Event(Event{Kind: Compose})
		return 0, true
	case wmIMEComposition:
		const composition, result = 0x8, 0x800
		if l&result != 0 {
			c.Event(Event{Kind: Insert, Text: x.composed(result)})
		}
		if l&composition != 0 {
			c.Event(Event{Kind: Compose, Text: x.composed(composition)})
		}
		return 0, true
	}
	return 0, false
}

func (x *win32Window) fromScreen(l uintptr) point {
	px, py := xy(l)
	p := point{px, py}
	screenToClient.Call(uintptr(x.hwnd), uintptr(unsafe.Pointer(&p)))
	return p
}

// resized tells the client, and redraws at once while Windows runs its own resizing loop.
func (x *win32Window) resized() {
	x.measure()
	x.client.Event(Event{Kind: Resize})
	if x.moving {
		x.frame()
	}
}

// finger follows one touch; pens and the rest go on to act as a mouse.
func (x *win32Window) finger(message uint32, id int, l uintptr, flags uintptr) bool {
	const touch, canceled = 2, 0x8000
	var kind uint32
	getPointerType.Call(uintptr(id), uintptr(unsafe.Pointer(&kind)))
	if kind != touch {
		return false
	}
	if message == wmPointerDown && x.touch < 0 {
		x.touch = id
	}
	if x.touch != id {
		return true
	}
	p := x.fromScreen(l)
	ev := x.event(Move, p.x, p.y)
	ev.Touch = true
	switch {
	case message == wmPointerDown:
		ev.Kind = Down
	case message == wmPointerLost || flags&canceled != 0:
		ev.Kind, x.touch = Cancel, -1
	case message == wmPointerUp:
		ev.Kind, x.touch = Up, -1
	}
	x.client.Event(ev)
	return true
}

var keyNames = map[uintptr]string{
	0x08: "Backspace", 0x09: "Tab", 0x0d: "Enter", 0x1b: "Escape", 0x20: " ", 0x21: "PageUp", 0x22: "PageDown",
	0x23: "End", 0x24: "Home", 0x25: "ArrowLeft", 0x26: "ArrowUp", 0x27: "ArrowRight", 0x28: "ArrowDown",
	0x2d: "Insert", 0x2e: "Delete", 0x70: "F1", 0x71: "F2", 0x72: "F3", 0x73: "F4", 0x74: "F5", 0x75: "F6",
	0x76: "F7", 0x77: "F8", 0x78: "F9", 0x79: "F10", 0x7a: "F11", 0x7b: "F12",
}

func (x *win32Window) key(message uint32, vk uintptr) (uintptr, bool) {
	const process = 0xe5 // the input method has it
	if vk == process {
		return 0, false
	}
	ev := Event{Kind: Key, Key: keyNames[vk], Mods: heldMods()}
	if message == wmKeyDown {
		// TranslateMessage has already queued what the key types.
		var m msg
		for {
			r, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&m)), uintptr(x.hwnd), wmChar, wmDeadChar, 1)
			if r == 0 {
				break
			}
			if m.message == wmChar {
				ev.Text += x.char(m.wparam)
			}
		}
	}
	if ev.Text != "" && ev.Mods.Ctrl && ev.Mods.Alt { // AltGr
		ev.Mods.Ctrl, ev.Mods.Alt = false, false
	}
	if ev.Key == "" {
		if ev.Key = ev.Text; ev.Key == "" {
			c, _, _ := mapVirtualKey.Call(vk, 2)
			if c &= 0x7fff; c < 0x20 {
				return 0, false
			}
			if ev.Key = string(rune(c)); !ev.Mods.Shift {
				ev.Key = strings.ToLower(ev.Key)
			}
		}
	}
	used := x.client.Event(ev)
	if message == wmSysKeyDown {
		x.sysUsed = used
		return 0, used
	}
	return 0, true
}

// char decodes one UTF-16 unit of typing, dropping control characters.
func (x *win32Window) char(w uintptr) string {
	r := rune(w & 0xffff)
	if utf16.IsSurrogate(r) {
		if x.surrogate == 0 {
			x.surrogate = uint16(r)
			return ""
		}
		r = utf16.DecodeRune(rune(x.surrogate), r)
	}
	x.surrogate = 0
	if r < 0x20 || r == 0x7f || r == utf8.RuneError {
		return ""
	}
	return string(r)
}

func (x *win32Window) composed(which uintptr) string {
	ctx, _, _ := immGetContext.Call(uintptr(x.hwnd))
	if ctx == 0 {
		return ""
	}
	defer immReleaseContext.Call(uintptr(x.hwnd), ctx)
	n, _, _ := immGetCompositionString.Call(ctx, which, 0, 0)
	if int32(n) <= 0 {
		return ""
	}
	buf := make([]uint16, n/2)
	immGetCompositionString.Call(ctx, which, uintptr(unsafe.Pointer(&buf[0])), n)
	return string(utf16.Decode(buf))
}

// placeIME puts the input method's windows at the caret.
func (x *win32Window) placeIME() {
	ctx, _, _ := immGetContext.Call(uintptr(x.hwnd))
	if ctx == 0 {
		return
	}
	defer immReleaseContext.Call(uintptr(x.hwnd), ctx)
	px, py, h := int32(x.input.X*x.scale), int32(x.input.Y*x.scale), int32(x.input.H*x.scale)
	const atPoint, exclude = 2, 0x80
	form := compositionForm{style: atPoint, pos: point{px, py}}
	immSetCompositionWindow.Call(ctx, uintptr(unsafe.Pointer(&form)))
	list := candidateForm{style: exclude, pos: point{px, py}, area: rect{px, py, px + 1, py + h}}
	immSetCandidateWindow.Call(ctx, uintptr(unsafe.Pointer(&list)))
}

// SetInput implements [Window].
func (x *win32Window) SetInput(in Input) {
	was := x.input
	x.input = in
	if x.composing && (in.Epoch != was.Epoch || !in.Active) {
		if ctx, _, _ := immGetContext.Call(uintptr(x.hwnd)); ctx != 0 {
			const compositionString, cancel = 0x15, 4
			immNotifyIME.Call(ctx, compositionString, cancel, 0)
			immReleaseContext.Call(uintptr(x.hwnd), ctx)
		}
	}
	flags := uintptr(0)
	if in.Active && !in.Secure {
		flags = 0x10 // the default input method
	}
	immAssociateContextEx.Call(uintptr(x.hwnd), 0, flags)
	if x.composing {
		x.placeIME()
	}
}

// Size implements [Window].
func (x *win32Window) Size() (w, h, scale float64) {
	return float64(x.pw) / x.scale, float64(x.ph) / x.scale, x.scale
}

// Pixels implements [Window].
func (x *win32Window) Pixels() (w, h int) { return x.pw, x.ph }

// Insets implements [Window].
func (x *win32Window) Insets() [4]float64 { return [4]float64{} }

// Dark implements [Window].
func (x *win32Window) Dark() (dark, known bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false, true
	}
	defer k.Close()
	light, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && light == 0, true
}

// SetTitle implements [Window].
func (x *win32Window) SetTitle(s string) {
	p := windows.StringToUTF16Ptr(strings.ReplaceAll(s, "\x00", ""))
	setWindowText.Call(uintptr(x.hwnd), uintptr(unsafe.Pointer(p)))
}

// SetMaximized implements [Window].
func (x *win32Window) SetMaximized(on bool) {
	const maximize, restore = 3, 9
	if on {
		showWindow.Call(uintptr(x.hwnd), maximize)
	} else if z, _, _ := isZoomed.Call(uintptr(x.hwnd)); z != 0 {
		showWindow.Call(uintptr(x.hwnd), restore)
	}
}

// SetFullScreen implements [Window].
func (x *win32Window) SetFullScreen(on bool) {
	if on == x.full {
		return
	}
	style := ^uintptr(15) // GWL_STYLE
	const frameChanged, noOwnerZOrder, noMove, noSize, noZOrder = 0x20, 0x200, 2, 1, 4
	x.full = on
	if on {
		x.style, _, _ = getWindowLong.Call(uintptr(x.hwnd), style)
		x.before.length = uint32(unsafe.Sizeof(x.before))
		getWindowPlacement.Call(uintptr(x.hwnd), uintptr(unsafe.Pointer(&x.before)))
		r := x.monitor().monitor
		setWindowLong.Call(uintptr(x.hwnd), style, stylePopup|styleVisible)
		setWindowPos.Call(uintptr(x.hwnd), 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), frameChanged|noOwnerZOrder)
		return
	}
	setWindowLong.Call(uintptr(x.hwnd), style, x.style)
	setWindowPlacement.Call(uintptr(x.hwnd), uintptr(unsafe.Pointer(&x.before)))
	setWindowPos.Call(uintptr(x.hwnd), 0, 0, 0, 0, 0, frameChanged|noOwnerZOrder|noMove|noSize|noZOrder)
}

// SetCursor implements [Window].
func (x *win32Window) SetCursor(c uint8) {
	cur := x.cursors[c]
	if cur == 0 {
		ids := [...]uintptr{32512, 32512, 32649, 32513, 32644, 32645}
		cur, _, _ = loadCursor.Call(0, ids[min(int(c), len(ids)-1)])
		x.cursors[c] = cur
	}
	x.cursor = cur
	if x.inside {
		setCursor.Call(cur)
	}
}

const unicodeText = 13

func (x *win32Window) openClipboard() bool {
	for range 10 { // another program may have it for a moment
		if r, _, _ := openClipboard.Call(uintptr(x.hwnd)); r != 0 {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// Copy implements [Window].
func (x *win32Window) Copy(s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\x00", ""), "\n", "\r\n")
	data := windows.StringToUTF16(s)
	if !x.openClipboard() {
		return
	}
	defer closeClipboard.Call()
	emptyClipboard.Call()
	const movable = 2
	mem, _, _ := globalAlloc.Call(movable, uintptr(len(data)*2))
	if mem == 0 {
		return
	}
	p, _, _ := globalLock.Call(mem)
	moveMemory.Call(p, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	globalUnlock.Call(mem)
	if r, _, _ := setClipboardData.Call(unicodeText, mem); r == 0 {
		globalFree.Call(mem) // otherwise Windows owns it now
	}
}

// Paste implements [Window].
func (x *win32Window) Paste() string {
	if !x.openClipboard() {
		return ""
	}
	defer closeClipboard.Call()
	mem, _, _ := getClipboardData.Call(unicodeText)
	if mem == 0 {
		return ""
	}
	p, _, _ := globalLock.Call(mem)
	if p == 0 {
		return ""
	}
	defer globalUnlock.Call(mem)
	return windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&p)))
}

func (x *win32Window) drop() {
	if x.dc != 0 {
		deleteObject.Call(x.dc)
		deleteObject.Call(x.bitmap)
		x.dc, x.bitmap, x.pixels = 0, 0, nil
	}
}

// buffer makes a w × h back buffer.
func (x *win32Window) buffer(w, h int) bool {
	if x.dc != 0 && x.bw == w && x.bh == h {
		return true
	}
	x.drop()
	info := bitmapInfo{width: int32(w), height: -int32(h), planes: 1, bits: 32}
	info.size = 40
	x.dc, _, _ = createCompatibleDC.Call(0)
	var bits unsafe.Pointer
	x.bitmap, _, _ = createDIBSection.Call(x.dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if x.dc == 0 || x.bitmap == 0 || bits == nil {
		x.drop()
		return false
	}
	selectObject.Call(x.dc, x.bitmap)
	x.pixels, x.bw, x.bh = unsafe.Slice((*byte)(bits), w*h*4), w, h
	return true
}

// Present implements [Window].
func (x *win32Window) Present(rgba []byte, w, h, x0, y0, x1, y1 int) {
	fresh := x.dc == 0 || x.bw != w || x.bh != h
	if !x.buffer(w, h) {
		return
	}
	if fresh {
		x0, y0, x1, y1 = 0, 0, w, h
	}
	gdiFlush.Call()
	for y := y0; y < y1; y++ {
		src, dst := rgba[(y*w+x0)*4:(y*w+x1)*4], x.pixels[(y*w+x0)*4:(y*w+x1)*4]
		for i := 0; i+3 < len(src) && i+3 < len(dst); i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 255
		}
	}
	dc, _, _ := getDC.Call(uintptr(x.hwnd))
	bitBlt.Call(dc, uintptr(x0), uintptr(y0), uintptr(x1-x0), uintptr(y1-y0), x.dc, uintptr(x0), uintptr(y0), 0x00cc0020)
	releaseDC.Call(uintptr(x.hwnd), dc)
}

// Wake implements [Window].
func (x *win32Window) Wake() { postMessage.Call(uintptr(x.hwnd), wmWake, 0, 0) }
