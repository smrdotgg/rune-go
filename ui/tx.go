package ui

import (
	"math"

	"github.com/smrdotgg/rune-go/internal/window"
	"github.com/smrdotgg/rune-go/motion"
	"github.com/smrdotgg/rune-go/tok"
)

// Tx is passed to handlers. It shapes how the change they make is shown and asks the window for
// things.
type Tx struct {
	c       *Core
	instant *bool
	motion  *motion.Spring
	tint    *motion.Spring
}

// Instant lands this change without animating it.
func (t *Tx) Instant() { on := true; t.instant = &on }

// Animated springs this change even in a drag, whose changes otherwise land at once.
func (t *Tx) Animated() { off := false; t.instant = &off }

// Motion animates this change with s instead of each element's own spring.
func (t *Tx) Motion(s motion.Spring) { t.motion = &s }

// ColorMotion animates this change's colours with s, such as a theme change, leaving travel alone.
func (t *Tx) ColorMotion(s motion.Spring) { t.tint = &s }

// SetFonts changes the font family behind each slot. An empty name restores the bundled font.
func (t *Tx) SetFonts(sans, mono string) {
	t.c.text.SetFamily(tok.Sans, sans)
	t.c.text.SetFamily(tok.Mono, mono)
}

// Focus moves focus to the element whose key path ends in key, once it exists.
func (t *Tx) Focus(key string) { t.c.wantFocus = key }

// Blur drops focus.
func (t *Tx) Blur() { t.c.setFocus(nil, false) }

// ScrollTo brings the element whose key path ends in key into view after this change.
func (t *Tx) ScrollTo(key string) { t.c.wantReveal = key }

// After runs f once, d seconds from now, in window time.
func (t *Tx) After(d float64, f func(*Tx)) {
	t.c.timers = append(t.c.timers, timer{t.c.wall + d, f})
}

// Copy puts s on the clipboard.
func (t *Tx) Copy(s string) { t.c.host.setClipboard(s) }

// Quit closes the app.
func (t *Tx) Quit() { t.c.host.quit = true }

// SetTitle renames the window.
func (t *Tx) SetTitle(s string) { t.c.host.title = &s }

// ToggleMaximized maximizes or restores the window.
func (t *Tx) ToggleMaximized() { t.c.host.wantMax = ptr(!t.c.host.maximized) }

// SetFullScreen enters or leaves full screen.
func (t *Tx) SetFullScreen(on bool) { t.c.host.wantFull = &on }

func ptr[T any](v T) *T { return &v }

// Cx is passed to views.
type Cx struct{ c *Core }

// SystemDark reports whether the system prefers a dark appearance.
func (x *Cx) SystemDark() bool { return x.c.env.SystemDark }

// Scale is device pixels per point.
func (x *Cx) Scale() float64 { return x.c.env.Scale }

// Hairline is one device pixel in points.
func (x *Cx) Hairline() float64 { return 1 / x.c.env.Scale }

// Size is the window's size in points.
func (x *Cx) Size() (w, h float64) { return x.c.w, x.c.h }

// Maximized reports whether the window is maximized.
func (x *Cx) Maximized() bool { return x.c.host.maximized }

// FullScreen reports whether the window is full screen.
func (x *Cx) FullScreen() bool { return x.c.host.fullScreen }

// ReducedMotion replaces travel with short fades.
func (x *Cx) ReducedMotion(on bool) { x.c.reduced = on }

// TimeScale speeds animation up or slows it down.
func (x *Cx) TimeScale(k float64) { x.c.timeScale = min(max(k, 0.01), 100) }

// DefaultFocusRing sets the ring controls without their own draw.
func (x *Cx) DefaultFocusRing(r Ring) { x.c.ring = r }

// SafeArea is how much of each edge system bars, a notch or an on-screen keyboard cover. The root
// element is already padded by it.
func (x *Cx) SafeArea() (left, top, right, bottom float64) {
	in := x.c.insets
	return in[0], in[1], in[2], in[3]
}

// Env describes the surface a runtime draws on.
type Env struct {
	SystemDark bool
	// Scale is device pixels per point.
	Scale float64
}

// Mods are held modifier keys.
type Mods struct{ Shift, Ctrl, Alt, Super bool }

// macKeys follows Apple's shortcuts and text-editing keys.
var macKeys = window.MacKeys()

// Cmd is the platform's shortcut modifier: Command on macOS, Control elsewhere.
func (m Mods) Cmd() bool {
	if macKeys {
		return m.Super
	}
	return m.Ctrl
}

// KeyEvent is a key press. Key is a DOM-style name such as "Enter", "ArrowLeft" or "a"; Text is
// what it types.
type KeyEvent struct {
	Key, Text string
	Mods      Mods
}

// DragPhase is a step in a drag.
type DragPhase uint8

const (
	DragStart DragPhase = iota
	DragMove
	DragEnd
	DragCancel
)

// Drag describes a pointer drag. X and Y are relative to the element, whose size is W × H; DX and
// DY are the total travel since the press.
type Drag struct {
	Phase              DragPhase
	X, Y, DX, DY, W, H float64
	Mods               Mods
	// Data carries whatever DragStart stored through the rest of the drag.
	Data any
}

func unit(x, y float64) [2]float64 {
	if l := math.Hypot(x, y); l > 0 {
		return [2]float64{x / l, y / l}
	}
	return [2]float64{0, 1}
}
