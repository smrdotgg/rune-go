package window

// A full-screen surface owned by a small Java activity. The C half is in host_android.c.

/*
#cgo LDFLAGS: -landroid -llog
#include <stdlib.h>
#include "host_android.h"
*/
import "C"

import (
	"os"
	"unsafe"
)

// The library's main function does not run by itself, so the activity asks for it.
//
//go:linkname mainMain main.main
func mainMain()

type androidWindow struct {
	client Client
	fixed  float64
	quit   chan struct{}
}

var (
	opening = make(chan *androidWindow, 1) // from Run to Android's main thread, which owns the rest

	theWindow   *androidWindow
	layout      struct{ w, h, scale float64 }
	insets      [4]float64
	darkSystem  bool
	inputActive Input
)

// MacKeys reports whether shortcuts use Command, as on a Mac.
func MacKeys() bool { return false }

// Run shows the client full screen. The client's methods are called on Android's main thread.
func Run(o Options, c Client) error {
	x := &androidWindow{client: c, fixed: o.Scale, quit: make(chan struct{})}
	opening <- x
	<-x.quit
	return nil
}

//export runeStart
func runeStart(files, cache *C.char) {
	os.Setenv("HOME", C.GoString(files))
	os.Setenv("TMPDIR", C.GoString(cache))
	os.Setenv("XDG_CACHE_HOME", C.GoString(cache))
	go mainMain()
}

//export runeLayout
func runeLayout(w, h, scale, left, top, right, bottom C.double, dark C.int) {
	was, wasIn, wasDark := layout, insets, darkSystem
	layout.w, layout.h, layout.scale = float64(w), float64(h), float64(scale)
	insets = [4]float64{float64(left), float64(top), float64(right), float64(bottom)}
	darkSystem = dark != 0
	if x := theWindow; x != nil {
		if was != layout || wasIn != insets {
			x.client.Event(Event{Kind: Resize})
		}
		if wasDark != darkSystem {
			x.client.Event(Event{Kind: Scheme, Dark: darkSystem})
		}
	}
}

// runeFrame returns the seconds until the next frame is due, or -1.
//
//export runeFrame
func runeFrame() C.double {
	if theWindow == nil {
		select {
		case x := <-opening:
			if layout.w == 0 {
				opening <- x
				return 0
			}
			theWindow = x
			x.client.Open(x)
		default:
			return 0 // main has yet to open its window
		}
	}
	wait, done := theWindow.client.Frame()
	if done {
		close(theWindow.quit)
		theWindow = nil
		C.runeCall(C.RUNE_QUIT, 0, 0, 0, 0)
		return -1
	}
	if wait < 0 {
		return -1
	}
	return C.double(wait.Seconds())
}

func send(ev Event) bool { return theWindow != nil && theWindow.client.Event(ev) }

//export runeExpose
func runeExpose() { send(Event{Kind: Expose}) }

//export runePointer
func runePointer(kind C.int, px, py, dx, dy C.double, touch C.int) {
	r := 1.0
	if theWindow != nil {
		r = theWindow.ratio()
	}
	send(Event{Kind: Kind(kind), X: float64(px) * r, Y: float64(py) * r, DX: float64(dx) * wheelStep, DY: float64(dy) * wheelStep, Touch: touch != 0})
}

//export runeKey
func runeKey(name, text *C.char, shift, ctrl, alt, super C.int) C.int {
	if send(Event{Kind: Key, Key: C.GoString(name), Text: C.GoString(text), Mods: Mods{shift != 0, ctrl != 0, alt != 0, super != 0}}) {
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
	send(Event{Kind: kind, Text: C.GoString(s)})
}

// ratio is our points per Android's, which differ only when the app fixes its scale.
func (x *androidWindow) ratio() float64 {
	if x.fixed > 0 {
		return layout.scale / x.fixed
	}
	return 1
}

// Size implements [Window].
func (x *androidWindow) Size() (w, h, scale float64) {
	r := x.ratio()
	return layout.w * r, layout.h * r, layout.scale / r
}

// Pixels implements [Window].
func (x *androidWindow) Pixels() (w, h int) {
	return int(layout.w*layout.scale + 0.5), int(layout.h*layout.scale + 0.5)
}

// Insets implements [Window].
func (x *androidWindow) Insets() [4]float64 {
	in := insets
	for i := range in {
		in[i] *= x.ratio()
	}
	return in
}

// Dark implements [Window].
func (x *androidWindow) Dark() (dark, known bool) { return darkSystem, true }

// SetTitle implements [Window]. There is nowhere to show one.
func (x *androidWindow) SetTitle(string) {}

// SetMaximized implements [Window].
func (x *androidWindow) SetMaximized(bool) {}

// SetFullScreen implements [Window].
func (x *androidWindow) SetFullScreen(bool) {}

// SetCursor implements [Window].
func (x *androidWindow) SetCursor(uint8) {}

func cBool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// SetInput implements [Window].
func (x *androidWindow) SetInput(in Input) {
	was := inputActive
	inputActive = in
	if in.Active != was.Active || in.Epoch != was.Epoch || in.Secure != was.Secure || in.Multiline != was.Multiline {
		C.runeCall(C.RUNE_INPUT, cBool(in.Active), cBool(in.Secure), cBool(in.Multiline), cBool(in.Epoch != was.Epoch))
	}
}

// Copy implements [Window].
func (x *androidWindow) Copy(s string) {
	c := C.CString(s)
	defer C.free(unsafe.Pointer(c))
	C.runeCopy(c, C.int(len(s)))
}

// Paste implements [Window].
func (x *androidWindow) Paste() string {
	c := C.runePaste()
	defer C.free(unsafe.Pointer(c))
	return C.GoString(c)
}

// Present implements [Window].
func (x *androidWindow) Present(rgba []byte, w, h, x0, y0, x1, y1 int) {
	C.runePresent((*C.uchar)(&rgba[0]), C.int(w), C.int(h), C.int(x0), C.int(y0), C.int(x1), C.int(y1))
}

// Wake implements [Window].
func (x *androidWindow) Wake() { C.runeCall(C.RUNE_WAKE, 0, 0, 0, 0) }
