// Package window puts pixels on each platform's screen and brings its input back.
package window

import "time"

// Kind is what an [Event] reports.
type Kind uint8

const (
	Close  Kind = iota
	Expose      // the window's contents were lost
	Resize      // its size, scale or insets changed
	State       // it was maximized, restored or made full screen
	Scheme      // the system went dark or light
	Move
	Leave
	Down
	Up
	Cancel // the system took the pointer away
	Wheel
	Key
	Insert  // Text was committed by an input method
	Compose // Text is being composed; empty when that ends
)

// Mods are held modifier keys.
type Mods struct{ Shift, Ctrl, Alt, Super bool }

// Event is something that happened to the window. Coordinates are in points.
type Event struct {
	Kind         Kind
	X, Y, DX, DY float64
	// Touch marks a finger. Precise marks scrolling that already moves smoothly, as a trackpad's.
	Touch, Precise bool
	Key, Text      string // Key is a DOM-style name
	Mods           Mods

	Maximized, FullScreen, Dark bool
}

// Input says where typing goes, so the system can offer its input method or keyboard there.
type Input struct {
	Active, Secure, Multiline bool
	X, Y, H                   float64 // the caret
	// Epoch changes when the app has kept or dropped what was being composed, so the system must not
	// send it again.
	Epoch int
}

// Window is an open window. Except for Wake, its methods belong to the goroutine that runs the
// [Client].
type Window interface {
	Size() (w, h, scale float64) // in points
	Pixels() (w, h int)
	// Insets are the edges covered by system bars or a keyboard: left, top, right, bottom.
	Insets() [4]float64
	// Dark is the system's appearance, where it has one.
	Dark() (dark, known bool)
	SetTitle(string)
	SetMaximized(bool)
	SetFullScreen(bool)
	// SetCursor takes a shape: automatic, arrow, hand, text, horizontal or vertical resize.
	SetCursor(uint8)
	SetInput(Input)
	Copy(string)
	Paste() string
	// Present shows an area of a w × h image of opaque RGBA pixels.
	Present(rgba []byte, w, h, x0, y0, x1, y1 int)
	// Wake makes the client's Frame run soon. Any goroutine may call it.
	Wake()
}

// Options describe a window to open. A zero Scale follows the display.
type Options struct {
	Title       string
	W, H, Scale float64
}

// Client is the app behind a window. [Run] calls it from a single goroutine.
type Client interface {
	Open(Window)
	// Event reports whether the app used the event, so the system need not.
	Event(Event) bool
	// Frame draws, and returns how long the app can then sleep: forever if negative.
	Frame() (wait time.Duration, done bool)
}

// wheelStep is how far one notch of a mouse wheel scrolls, in points.
const wheelStep = 48
