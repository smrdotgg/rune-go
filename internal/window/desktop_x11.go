//go:build (linux && !android) || freebsd || netbsd || openbsd || dragonfly

package window

import (
	"context"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"
)

// desktop talks to the user's session over D-Bus, for its appearance and its input method. Without
// one, nothing here does anything.
type desktop struct {
	post  func(Event)
	ready chan struct{} // closes once the appearance is known, or cannot be

	turn sync.Mutex // held while telling the input method something

	mu          sync.Mutex // never held while waiting for the bus
	bus         *dbus.Conn
	dark, known bool
	ctx         dbus.BusObject // the input method's side of this window
	joining     bool
	wanted, has bool // whether a field wants input, and the window the keyboard
	on          bool // what the input method was last told
	muted       bool
	preedit     string
	caret       [4]int32 // on the screen, in pixels
}

const (
	settings   = "org.freedesktop.portal.Settings"
	appearance = "org.freedesktop.appearance"
	// IBus's portal needs no permission or address, and Fcitx offers it too.
	ibus        = "org.freedesktop.portal.IBus"
	ibusContext = "org.freedesktop.IBus.InputContext"
)

func openDesktop(post func(Event)) *desktop {
	d := &desktop{post: post, ready: make(chan struct{}), has: true}
	go d.connect()
	select {
	case <-d.ready:
	case <-time.After(300 * time.Millisecond): // an answer after this arrives as an event
	}
	return d
}

func (d *desktop) connect() {
	defer close(d.ready)
	bus, err := dbus.SessionBusPrivateNoAutoStartup(dbus.WithSignalHandler(d))
	if err != nil {
		return
	}
	if bus.Auth(nil) != nil || bus.Hello() != nil {
		bus.Close()
		return
	}
	d.mu.Lock()
	d.bus = bus
	d.mu.Unlock()
	go d.update()
	_ = bus.AddMatchSignal(dbus.WithMatchInterface(settings), dbus.WithMatchMember("SettingChanged"))
	portal := bus.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	var v dbus.Variant
	if portal.Call(settings+".ReadOne", 0, appearance, "color-scheme").Store(&v) != nil &&
		portal.Call(settings+".Read", 0, appearance, "color-scheme").Store(&v) != nil {
		return
	}
	d.scheme(v)
}

func (d *desktop) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.bus != nil {
		d.bus.Close()
	}
}

// scheme takes the setting: 1 for dark, 2 for light, 0 for no preference, which desktops show light.
func (d *desktop) scheme(v dbus.Variant) {
	for {
		inner, ok := v.Value().(dbus.Variant)
		if !ok {
			break
		}
		v = inner
	}
	n, ok := v.Value().(uint32)
	if !ok {
		return
	}
	d.mu.Lock()
	d.dark, d.known = n == 1, true
	d.mu.Unlock()
	d.post(Event{Kind: Scheme, Dark: n == 1})
}

func (d *desktop) appearance() (dark, known bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dark, d.known
}

// DeliverSignal implements [dbus.SignalHandler]. It runs in the order messages arrive, so what a
// key commits lands before the answer about that key.
func (d *desktop) DeliverSignal(iface, name string, s *dbus.Signal) {
	if iface == settings && name == "SettingChanged" && len(s.Body) == 3 {
		v, ok := s.Body[2].(dbus.Variant)
		if s.Body[0] == appearance && s.Body[1] == "color-scheme" && ok {
			d.scheme(v)
		}
		return
	}
	if iface != ibusContext {
		return
	}
	d.mu.Lock()
	skip := d.muted || d.ctx == nil || d.ctx.Path() != s.Path
	d.mu.Unlock()
	if skip {
		return
	}
	compose := func(s string, visible bool) {
		d.mu.Lock()
		d.preedit = s
		d.mu.Unlock()
		if !visible {
			s = ""
		}
		d.post(Event{Kind: Compose, Text: s})
	}
	switch name {
	case "CommitText":
		if len(s.Body) > 0 {
			d.post(Event{Kind: Insert, Text: ibusText(s.Body[0])})
		}
	case "UpdatePreeditText", "UpdatePreeditTextWithMode":
		if len(s.Body) >= 3 {
			visible, _ := s.Body[2].(bool)
			compose(ibusText(s.Body[0]), visible)
		}
	case "ShowPreeditText", "HidePreeditText":
		d.mu.Lock()
		text := d.preedit
		d.mu.Unlock()
		compose(text, name == "ShowPreeditText")
	case "ForwardKeyEvent":
		if len(s.Body) >= 3 {
			sym, _ := s.Body[0].(uint32)
			state, _ := s.Body[2].(uint32)
			if key, text := keyOf(xproto.Keysym(sym), uint16(state)); key != "" && state&released == 0 {
				d.post(Event{Kind: Key, Key: key, Text: text, Mods: modsOf(uint16(state))})
			}
		}
	}
}

// ibusText unpacks a serialized IBusText: its type's name, attachments, the text, and styling.
func ibusText(v any) string {
	if w, ok := v.(dbus.Variant); ok {
		v = w.Value()
	}
	if f, ok := v.([]any); ok && len(f) >= 3 {
		s, _ := f[2].(string)
		return s
	}
	return ""
}

const released = 1 << 30

// key offers a key to the input method, and reports whether it took it.
func (d *desktop) key(sym xproto.Keysym, code byte, state uint32) (taken bool) {
	d.mu.Lock()
	ctx, on := d.ctx, d.on
	d.mu.Unlock()
	if !on || ctx == nil {
		return false
	}
	limit, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ctx.CallWithContext(limit, ibusContext+".ProcessKeyEvent", 0, uint32(sym), uint32(code)-8, state).Store(&taken) != nil {
		// It quit or hung. The next field to take focus tries again.
		d.mu.Lock()
		d.ctx, d.on = nil, false
		d.mu.Unlock()
		return false
	}
	return taken
}

// input follows the focused field. discard drops what is being composed.
func (d *desktop) input(wanted, discard bool, caret [4]int32) {
	d.mu.Lock()
	d.wanted, d.caret = wanted, caret
	on := d.on
	d.mu.Unlock()
	if on && discard {
		d.silently("Reset")
	}
	d.update()
}

// focus follows the window.
func (d *desktop) focus(has bool) {
	d.mu.Lock()
	d.has = has
	d.mu.Unlock()
	d.update()
}

// update tells the input method what changed.
func (d *desktop) update() {
	d.turn.Lock()
	defer d.turn.Unlock()
	d.mu.Lock()
	want, was, ctx, caret := d.wanted && d.has, d.on, d.ctx, d.caret
	join := want && ctx == nil && d.bus != nil && !d.joining
	if join {
		d.joining = true
	}
	if ctx != nil {
		d.on = want
	}
	d.mu.Unlock()
	switch {
	case join:
		go d.join()
	case ctx == nil:
	case want:
		if !was {
			ctx.Go(ibusContext+".FocusIn", dbus.FlagNoReplyExpected, nil)
		}
		ctx.Go(ibusContext+".SetCursorLocation", dbus.FlagNoReplyExpected, nil, caret[0], caret[1], caret[2], caret[3])
	case was:
		d.silently("FocusOut")
	}
}

// silently makes a call and ignores anything typed because of it.
func (d *desktop) silently(method string) {
	d.mu.Lock()
	ctx := d.ctx
	d.muted = true
	d.mu.Unlock()
	if ctx != nil {
		limit, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_ = ctx.CallWithContext(limit, ibusContext+"."+method, 0).Err
		cancel()
	}
	d.mu.Lock()
	d.muted = false
	d.mu.Unlock()
}

// join asks for an input context, which may start the input method.
func (d *desktop) join() {
	d.mu.Lock()
	bus := d.bus
	d.mu.Unlock()
	var path dbus.ObjectPath
	err := bus.Object(ibus, "/org/freedesktop/IBus").Call("org.freedesktop.IBus.Portal.CreateInputContext", 0, "rune").Store(&path)
	var ctx dbus.BusObject
	if err == nil {
		ctx = bus.Object(ibus, path)
		const preedit, focus = 1 << 0, 1 << 3
		ctx.Go(ibusContext+".SetCapabilities", dbus.FlagNoReplyExpected, nil, uint32(preedit|focus))
		_ = bus.AddMatchSignal(dbus.WithMatchInterface(ibusContext), dbus.WithMatchObjectPath(path))
	}
	d.mu.Lock()
	d.ctx, d.joining = ctx, false
	d.mu.Unlock()
	if ctx != nil {
		d.update()
	}
}
