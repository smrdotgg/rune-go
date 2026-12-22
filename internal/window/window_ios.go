package window

// A full-screen UIKit view. The Objective-C half is in host_ios.m.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework UIKit -framework QuartzCore -framework IOSurface -framework CoreGraphics
#include <stdlib.h>
#include "host_ios.h"
*/
import "C"

import (
	"os"
	"runtime"
	"unsafe"
)

func init() {
	runtime.LockOSThread() // UIKit works only on the thread the program started on
}

type iosWindow struct {
	client      Client
	w, h, scale float64
	fixed       float64
	insets      [4]float64
	dark        bool
	open        bool
}

var theWindow *iosWindow

// MacKeys reports whether shortcuts use Command, as on a Mac.
func MacKeys() bool { return true }

// Run shows the client full screen. It must be called from the main goroutine, and does not
// return: iOS apps end when the system says so.
func Run(o Options, c Client) error {
	theWindow = &iosWindow{client: c, fixed: o.Scale}
	C.runeRun()
	return nil
}

//export runeLayout
func runeLayout(w, h, scale, left, top, right, bottom C.double, dark C.int) {
	x := theWindow
	if x.fixed > 0 {
		w, h, scale = w*scale/C.double(x.fixed), h*scale/C.double(x.fixed), C.double(x.fixed)
	}
	insets := [4]float64{float64(left), float64(top), float64(right), float64(bottom)}
	if x.open && x.dark != (dark != 0) {
		x.dark = dark != 0
		x.client.Event(Event{Kind: Scheme, Dark: x.dark})
	}
	resized := x.w != float64(w) || x.h != float64(h) || x.scale != float64(scale) || x.insets != insets
	x.w, x.h, x.scale, x.insets, x.dark = float64(w), float64(h), float64(scale), insets, dark != 0
	if !x.open {
		x.open = true
		x.client.Open(x)
	} else if resized {
		x.client.Event(Event{Kind: Resize})
	}
}

// runeFrame returns the seconds until the next frame is due, or -1.
//
//export runeFrame
func runeFrame() C.double {
	x := theWindow
	if !x.open {
		return -1
	}
	wait, done := x.client.Frame()
	if done {
		os.Exit(0)
	}
	if wait < 0 {
		return -1
	}
	return C.double(wait.Seconds())
}

//export runeTouch
func runeTouch(kind C.int, px, py C.double) {
	theWindow.client.Event(Event{Kind: Kind(kind), X: float64(px), Y: float64(py), Touch: true})
}

//export runeWheel
func runeWheel(px, py, dx, dy C.double) {
	theWindow.client.Event(Event{Kind: Wheel, X: float64(px), Y: float64(py), DX: float64(dx), DY: float64(dy), Precise: true})
}

//export runeKey
func runeKey(name, text *C.char, shift, ctrl, alt, super C.int) C.int {
	ev := Event{Kind: Key, Key: C.GoString(name), Text: C.GoString(text), Mods: Mods{shift != 0, ctrl != 0, alt != 0, super != 0}}
	if theWindow.client.Event(ev) {
		return 1
	}
	return 0
}

//export runeText
func runeText(s *C.char, composing C.int) {
	kind := Insert
	if composing != 0 {
		kind = Compose
	}
	theWindow.client.Event(Event{Kind: kind, Text: C.GoString(s)})
}

// Size implements [Window].
func (x *iosWindow) Size() (w, h, scale float64) { return x.w, x.h, x.scale }

// Pixels implements [Window].
func (x *iosWindow) Pixels() (w, h int) { return int(x.w*x.scale + 0.5), int(x.h*x.scale + 0.5) }

// Insets implements [Window].
func (x *iosWindow) Insets() [4]float64 { return x.insets }

// Dark implements [Window].
func (x *iosWindow) Dark() (dark, known bool) { return x.dark, true }

// SetTitle implements [Window]. There is nowhere to show one.
func (x *iosWindow) SetTitle(string) {}

// SetMaximized implements [Window].
func (x *iosWindow) SetMaximized(bool) {}

// SetFullScreen implements [Window].
func (x *iosWindow) SetFullScreen(bool) {}

// SetCursor implements [Window].
func (x *iosWindow) SetCursor(uint8) {}

func cBool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// SetInput implements [Window].
func (x *iosWindow) SetInput(in Input) {
	C.runeSetInput(cBool(in.Active), cBool(in.Secure), cBool(in.Multiline), C.double(in.X), C.double(in.Y), C.double(in.H), C.int(in.Epoch))
}

// Copy implements [Window].
func (x *iosWindow) Copy(s string) {
	c := C.CString(s)
	defer C.free(unsafe.Pointer(c))
	C.runeCopy(c)
}

// Paste implements [Window].
func (x *iosWindow) Paste() string {
	c := C.runePaste()
	defer C.free(unsafe.Pointer(c))
	return C.GoString(c)
}

// Present implements [Window].
func (x *iosWindow) Present(rgba []byte, w, h, x0, y0, x1, y1 int) {
	C.runePresent((*C.uchar)(&rgba[0]), C.int(w), C.int(h), C.int(x0), C.int(y0), C.int(x1), C.int(y1))
}

// Wake implements [Window].
func (x *iosWindow) Wake() { C.runeWake() }
