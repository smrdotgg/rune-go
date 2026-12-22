package main

import (
	"errors"
	"image"
	"image/png"
	"math"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user = windows.NewLazySystemDLL("user32.dll")
	gdi  = windows.NewLazySystemDLL("gdi32.dll")
)

type winDriver struct {
	hwnd  uintptr
	scale float64
}

func newDriver() driver {
	user.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3))
	return &winDriver{}
}

type winRect struct{ left, top, right, bottom int32 }

func (d *winDriver) find(pid int, _, _ float64) error {
	each := windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		var owner uint32
		user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&owner)))
		visible, _, _ := user.NewProc("IsWindowVisible").Call(hwnd)
		if int(owner) == pid && visible != 0 {
			d.hwnd = hwnd
			return 0
		}
		return 1
	})
	for range 50 {
		user.NewProc("EnumWindows").Call(each, 0)
		if d.hwnd != 0 {
			dpi, _, _ := user.NewProc("GetDpiForWindow").Call(d.hwnd)
			d.scale = float64(dpi) / 96
			d.tap(0x1b, 0) // close a menu that may be in the way
			user.NewProc("SetForegroundWindow").Call(d.hwnd)
			// Notifications pop up at the bottom right.
			const topmost, noSize = ^uintptr(0), 1
			user.NewProc("SetWindowPos").Call(d.hwnd, topmost, 40, 40, 0, 0, noSize)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("no window")
}

func (d *winDriver) client() (r winRect) {
	user.NewProc("GetClientRect").Call(d.hwnd, uintptr(unsafe.Pointer(&r)))
	user.NewProc("MapWindowPoints").Call(d.hwnd, 0, uintptr(unsafe.Pointer(&r)), 2)
	return r
}

type mouseInput struct {
	kind        uint32
	_           uint32
	dx, dy      int32
	data, flags uint32
	time        uint32
	_           uint32
	extra       uintptr
}

type keyInput struct {
	kind     uint32
	_        uint32
	vk, scan uint16
	flags    uint32
	time     uint32
	_        uint32
	extra    uintptr
	_        [8]byte
}

func (d *winDriver) mouse(flags uint32, data int32) {
	in := mouseInput{flags: flags, data: uint32(data)}
	user.NewProc("SendInput").Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	time.Sleep(15 * time.Millisecond)
}

func (d *winDriver) at(x, y float64) {
	r := d.client()
	d.screen(int(r.left)+int(math.Round(x*d.scale)), int(r.top)+int(math.Round(y*d.scale)))
}

func (d *winDriver) screen(x, y int) {
	user.NewProc("SetCursorPos").Call(uintptr(x), uintptr(y))
	d.mouse(1, 0) // a move of nothing, so that it counts as input
}

func (d *winDriver) click(x, y float64) { d.at(x, y); d.mouse(2, 0); d.mouse(4, 0) }

func (d *winDriver) wheel(x, y float64, n int) {
	d.at(x, y)
	for range n {
		d.mouse(0x800, -120)
	}
}

func (d *winDriver) key(vk uint16, up bool) {
	scan, _, _ := user.NewProc("MapVirtualKeyW").Call(uintptr(vk), 0)
	in := keyInput{kind: 1, vk: vk, scan: uint16(scan)}
	if up {
		in.flags = 2
	}
	user.NewProc("SendInput").Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	time.Sleep(8 * time.Millisecond)
}

func (d *winDriver) tap(vk, mod uint16) {
	if mod != 0 {
		d.key(mod, false)
	}
	d.key(vk, false)
	d.key(vk, true)
	if mod != 0 {
		d.key(mod, true)
	}
}

func (d *winDriver) press(key string, cmd bool) {
	vk := map[string]uint16{"Backspace": 8, "Enter": 13}[key]
	if vk == 0 {
		vk = uint16(key[0] - 'a' + 'A')
	}
	if cmd {
		d.tap(vk, 0x11)
	} else {
		d.tap(vk, 0)
	}
}

func (d *winDriver) text(s string) {
	for _, r := range s {
		v, _, _ := user.NewProc("VkKeyScanW").Call(uintptr(r))
		mod := uint16(0)
		if v&0x100 != 0 {
			mod = 0x10
		}
		d.tap(uint16(v&0xff), mod)
	}
}

// resize drags the bottom right corner.
func (d *winDriver) resize(dw, dh float64) {
	r := d.client()
	x, y := int(r.right)+2, int(r.bottom)+2
	d.screen(x, y)
	d.mouse(2, 0)
	for i := 1; i <= 10; i++ {
		f := float64(i) / 10 * d.scale
		d.screen(x+int(math.Round(dw*f)), y+int(math.Round(dh*f)))
	}
	d.mouse(4, 0)
}

func (d *winDriver) shot(file string) error {
	var r winRect
	user.NewProc("GetWindowRect").Call(d.hwnd, uintptr(unsafe.Pointer(&r)))
	w, h := int(r.right-r.left), int(r.bottom-r.top)
	screen, _, _ := user.NewProc("GetDC").Call(0)
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(screen)
	info := struct {
		size         uint32
		w, h         int32
		planes, bits uint16
		rest         [6]uint32
	}{size: 40, w: int32(w), h: -int32(h), planes: 1, bits: 32}
	var bits unsafe.Pointer
	bm, _, err := gdi.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bm == 0 {
		return err
	}
	gdi.NewProc("SelectObject").Call(dc, bm)
	if ok, _, err := gdi.NewProc("BitBlt").Call(dc, 0, 0, uintptr(w), uintptr(h), screen, uintptr(r.left), uintptr(r.top), 0x40cc0020); ok == 0 {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	px := unsafe.Slice((*byte)(bits), w*h*4)
	for i := 0; i < len(px); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = px[i+2], px[i+1], px[i], 255
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func (d *winDriver) close() { user.NewProc("PostMessageW").Call(d.hwnd, 0x0010, 0, 0) }
