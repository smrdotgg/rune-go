//go:build !ios

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type cgPoint struct{ X, Y float64 }

var (
	windowList  func(options, relative uint32) objc.ID
	mouseEvent  func(source uintptr, kind uint32, at cgPoint, button uint32) uintptr
	keyEvent    func(source uintptr, code uint16, down bool) uintptr
	scrollEvent func(source uintptr, units, wheels uint32, a, b, c int32) uintptr
	setFlags    func(ev uintptr, flags uint64)
	setText     func(ev uintptr, n uint64, s *uint16)
	setInt      func(ev uintptr, field uint32, v int64)
	postEvent   func(tap uint32, ev uintptr)
	mayPost     func() bool
)

type macDriver struct {
	id         int
	x, y, w, h float64 // the contents on screen
	bar        float64
}

func newDriver() driver {
	cg, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	purego.RegisterLibFunc(&windowList, cg, "CGWindowListCopyWindowInfo")
	purego.RegisterLibFunc(&mouseEvent, cg, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&keyEvent, cg, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&scrollEvent, cg, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&setFlags, cg, "CGEventSetFlags")
	purego.RegisterLibFunc(&setText, cg, "CGEventKeyboardSetUnicodeString")
	purego.RegisterLibFunc(&setInt, cg, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&postEvent, cg, "CGEventPost")
	purego.RegisterLibFunc(&mayPost, cg, "CGPreflightPostEventAccess")
	fmt.Println("may post events:", mayPost())
	return &macDriver{}
}

func send(id objc.ID, name string, args ...any) objc.ID {
	return id.Send(objc.RegisterName(name), args...)
}

func (d *macDriver) find(pid int, w, h float64) error {
	str := func(s string) objc.ID {
		return send(objc.ID(objc.GetClass("NSString")), "stringWithUTF8String:", s)
	}
	num := func(dict objc.ID, key string) float64 {
		return objc.Send[float64](send(dict, "objectForKey:", str(key)), objc.RegisterName("doubleValue"))
	}
	for range 50 {
		list := windowList(1, 0)
		for i := range int(send(list, "count")) {
			it := send(list, "objectAtIndex:", uint64(i))
			b := send(it, "objectForKey:", str("kCGWindowBounds"))
			if int(num(it, "kCGWindowOwnerPID")) != pid || num(it, "kCGWindowLayer") != 0 || num(b, "Width") != w {
				continue
			}
			d.id = int(num(it, "kCGWindowNumber"))
			d.bar = num(b, "Height") - h
			d.x, d.y, d.w, d.h = num(b, "X"), num(b, "Y")+d.bar, w, h
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("no window")
}

func (d *macDriver) post(ev uintptr) {
	postEvent(0, ev)
	time.Sleep(15 * time.Millisecond)
}

const (
	leftDown, leftUp, moved, dragged = 1, 2, 5, 6
	clickState                       = 1
)

func (d *macDriver) mouse(kind uint32, x, y float64) {
	ev := mouseEvent(0, kind, cgPoint{d.x + x, d.y + y}, 0)
	setInt(ev, clickState, 1)
	setFlags(ev, 0)
	d.post(ev)
}

func (d *macDriver) click(x, y float64) {
	d.mouse(moved, x, y)
	d.mouse(leftDown, x, y)
	d.mouse(leftUp, x, y)
}

func (d *macDriver) wheel(x, y float64, n int) {
	d.mouse(moved, x, y)
	for range n {
		d.post(scrollEvent(0, 1, 1, -3, 0, 0))
	}
}

func (d *macDriver) tap(code uint16, flags uint64) {
	for _, down := range []bool{true, false} {
		ev := keyEvent(0, code, down)
		setFlags(ev, flags)
		d.post(ev)
	}
}

func (d *macDriver) press(key string, cmd bool) {
	flags := uint64(0)
	if cmd {
		flags = 1 << 20
	}
	d.tap(map[string]uint16{"Backspace": 51, "Enter": 36, "a": 0, "c": 8, "v": 9}[key], flags)
}

func (d *macDriver) text(s string) {
	codes := map[rune]uint16{'h': 4, 'e': 14, 'l': 37, 'o': 31, ' ': 49, 'y': 16, 'u': 32, 'x': 7}
	for _, r := range s {
		flags := uint64(0)
		if r >= 'A' && r <= 'Z' {
			r, flags = r+'a'-'A', 1<<17
		}
		d.tap(codes[r], flags)
	}
}

// resize drags the bottom right corner.
func (d *macDriver) resize(dw, dh float64) {
	x, y := d.w-1, d.h-1
	d.mouse(moved, x, y)
	d.mouse(leftDown, x, y)
	for i := 1; i <= 10; i++ {
		d.mouse(dragged, x+dw*float64(i)/10, y+dh*float64(i)/10)
	}
	d.mouse(leftUp, x+dw, y+dh)
	d.w, d.h = d.w+dw, d.h+dh
}

func (d *macDriver) shot(file string) error {
	out, err := exec.Command("screencapture", "-x", "-R", fmt.Sprintf("%g,%g,%g,%g", d.x-20, d.y-d.bar-20, d.w+40, d.h+d.bar+50), file).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

func (d *macDriver) close() { d.tap(12, 1<<20) } // ⌘Q
