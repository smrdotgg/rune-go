//go:build js && wasm

package window

// A canvas in a web page. The page may provide <canvas id="rune">; otherwise one fills the page.

import (
	"math"
	"strconv"
	"strings"
	"syscall/js"
	"time"
	"unicode/utf8"
)

type webWindow struct {
	client Client
	canvas js.Value
	ctx    js.Value
	field  js.Value // a hidden text field, which brings the keyboard and input methods
	safe   js.Value // padded by the safe area
	image  js.Value
	bytes  js.Value
	iw, ih int

	w, h, scale float64
	pw, ph      int
	fixed       float64 // a scale the app asked for
	insets      [4]float64
	clip        string
	input       Input
	composing   bool
	pasting     bool     // clip holds what the user is pasting
	copyKey     bool     // a copy shortcut is being handled
	copying     bool     // clip is for the coming copy event
	touch       js.Value // identifier of the finger being followed

	step    js.Func
	raf     bool
	timer   js.Value
	timeout js.Func
	done    bool
	quit    chan struct{}
}

var (
	global   = js.Global()
	document = global.Get("document")
)

// MacKeys reports whether shortcuts use Command, as on a Mac.
func MacKeys() bool {
	nav := global.Get("navigator")
	if nav.IsUndefined() || nav.Get("platform").IsUndefined() {
		return false
	}
	p := nav.Get("platform").String()
	return strings.HasPrefix(p, "Mac") || strings.HasPrefix(p, "iP")
}

func style(el js.Value, css string) { el.Get("style").Set("cssText", css) }

// Run shows the client in the page. It returns when the client is done.
func Run(o Options, c Client) error {
	x := &webWindow{client: c, fixed: o.Scale, quit: make(chan struct{}), touch: js.Null()}
	x.canvas = document.Call("getElementById", "rune")
	if x.canvas.IsNull() {
		body := document.Get("body")
		x.canvas = document.Call("createElement", "canvas")
		style(x.canvas, "position:fixed;inset:0;width:100%;height:100%")
		body.Call("appendChild", x.canvas)
		x.safe = document.Call("createElement", "div")
		style(x.safe, "position:fixed;visibility:hidden;pointer-events:none;padding:env(safe-area-inset-top) "+
			"env(safe-area-inset-right) env(safe-area-inset-bottom) env(safe-area-inset-left)")
		body.Call("appendChild", x.safe)
	}
	s := x.canvas.Get("style")
	s.Set("touchAction", "none")
	s.Set("outline", "none")
	s.Set("webkitUserSelect", "none")
	s.Set("userSelect", "none")
	x.canvas.Set("tabIndex", 0)
	x.ctx = x.canvas.Call("getContext", "2d", map[string]any{"alpha": false})
	x.SetTitle(o.Title)
	x.makeField()

	x.step = js.FuncOf(func(js.Value, []js.Value) any { x.raf = false; x.frame(); return nil })
	x.timeout = js.FuncOf(func(js.Value, []js.Value) any { x.timer = js.Undefined(); x.frame(); return nil })
	x.measure()
	c.Open(x)
	x.listen()
	x.canvas.Call("focus", map[string]any{"preventScroll": true})
	x.frame()
	<-x.quit
	return nil
}

func (x *webWindow) frame() {
	if x.done {
		return
	}
	if x.timer.Truthy() {
		global.Call("clearTimeout", x.timer)
		x.timer = js.Undefined()
	}
	wait, done := x.client.Frame()
	switch {
	case done:
		x.done = true
		close(x.quit)
	case wait < 0:
	case wait < 20*time.Millisecond:
		x.Wake()
	default:
		x.timer = global.Call("setTimeout", x.timeout, int(wait/time.Millisecond)+1)
	}
}

// Wake implements [Window].
func (x *webWindow) Wake() {
	if !x.raf && !x.done {
		x.raf = true
		global.Call("requestAnimationFrame", x.step)
	}
}

func (x *webWindow) send(ev Event) bool {
	if x.done {
		return false
	}
	used := x.client.Event(ev)
	x.Wake()
	return used
}

// on listens for DOM events. A handler that returns true prevents the browser's own response.
func (x *webWindow) on(target js.Value, names string, f func(e js.Value) bool) {
	h := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if f(args[0]) {
			args[0].Call("preventDefault")
		}
		return nil
	})
	for _, n := range strings.Fields(names) {
		target.Call("addEventListener", n, h, map[string]any{"passive": false})
	}
}

// safeArea is what a phone's notch and home bar cover.
func (x *webWindow) safeArea() (in [4]float64) {
	if !x.safe.Truthy() {
		return in
	}
	s := global.Call("getComputedStyle", x.safe)
	for i, side := range [...]string{"paddingLeft", "paddingTop", "paddingRight", "paddingBottom"} {
		in[i], _ = strconv.ParseFloat(strings.TrimSuffix(s.Get(side).String(), "px"), 64)
	}
	return in
}

func (x *webWindow) measure() bool {
	scale := x.fixed
	if scale <= 0 {
		scale = max(global.Get("devicePixelRatio").Float(), 0.5)
	}
	w, h := x.canvas.Get("clientWidth").Float(), x.canvas.Get("clientHeight").Float()
	pw, ph := max(int(math.Round(w*scale)), 1), max(int(math.Round(h*scale)), 1)
	insets := x.safeArea()
	// A phone's keyboard shrinks the visual viewport but not the page.
	if v := global.Get("visualViewport"); v.Truthy() && x.input.Active && v.Get("scale").Float() == 1 {
		box := x.canvas.Call("getBoundingClientRect")
		insets[3] = max(insets[3], box.Get("bottom").Float()-v.Get("height").Float()-v.Get("offsetTop").Float())
	}
	if pw == x.pw && ph == x.ph && scale == x.scale && insets == x.insets {
		return false
	}
	if pw != x.pw || ph != x.ph {
		x.canvas.Set("width", pw)
		x.canvas.Set("height", ph)
	}
	x.w, x.h, x.scale, x.pw, x.ph, x.insets = w, h, scale, pw, ph, insets
	return true
}

func (x *webWindow) listen() {
	resized := func(js.Value) bool {
		if x.measure() {
			x.client.Event(Event{Kind: Resize})
			x.client.Event(Event{Kind: Expose}) // resizing clears a canvas
			x.frame()                           // now, so it does not flash
		}
		return false
	}
	if ro := global.Get("ResizeObserver"); ro.Truthy() {
		ro.New(js.FuncOf(func(js.Value, []js.Value) any { resized(js.Null()); return nil })).Call("observe", x.canvas)
	}
	x.on(global, "resize", resized)
	if v := global.Get("visualViewport"); v.Truthy() {
		x.on(v, "resize scroll", resized)
	}
	if dark := global.Call("matchMedia", "(prefers-color-scheme: dark)"); dark.Get("addEventListener").Truthy() {
		x.on(dark, "change", func(e js.Value) bool {
			x.send(Event{Kind: Scheme, Dark: e.Get("matches").Bool()})
			return false
		})
	}
	x.on(document, "fullscreenchange", func(js.Value) bool {
		x.send(Event{Kind: State, FullScreen: document.Get("fullscreenElement").Truthy()})
		return false
	})

	x.on(x.canvas, "contextmenu", func(js.Value) bool { return true })
	x.on(x.canvas, "pointerdown", func(e js.Value) bool {
		ev := x.pointer(Down, e)
		if ev.Touch {
			if !x.touch.IsNull() {
				return true
			}
			x.touch = e.Get("pointerId")
		} else if e.Get("button").Int() != 0 {
			return false
		}
		x.canvas.Call("setPointerCapture", e.Get("pointerId"))
		x.send(ev)
		x.frame() // focus must move while the browser still counts this as the user's doing
		x.focus()
		return true
	})
	x.on(x.canvas, "pointermove", func(e js.Value) bool {
		if ev := x.pointer(Move, e); !ev.Touch || x.follows(e) {
			x.send(ev)
		}
		return false
	})
	x.on(x.canvas, "pointerup", func(e js.Value) bool {
		ev := x.pointer(Up, e)
		if ev.Touch {
			if !x.follows(e) {
				return false
			}
			x.touch = js.Null()
		} else if e.Get("button").Int() != 0 {
			return false
		}
		x.send(ev)
		x.frame()
		x.focus()
		return true
	})
	x.on(x.canvas, "pointercancel", func(e js.Value) bool {
		if e.Get("pointerType").String() != "touch" || x.follows(e) {
			x.touch = js.Null()
			x.send(Event{Kind: Cancel})
		}
		return false
	})
	x.on(x.canvas, "pointerleave", func(e js.Value) bool {
		if e.Get("pointerType").String() != "touch" {
			x.send(Event{Kind: Leave})
		}
		return false
	})
	x.on(x.canvas, "wheel", func(e js.Value) bool {
		if e.Get("ctrlKey").Bool() {
			return false // the browser's zoom
		}
		ev := x.pointer(Wheel, e)
		ev.DX, ev.DY = e.Get("deltaX").Float(), e.Get("deltaY").Float()
		switch e.Get("deltaMode").Int() {
		case 1:
			ev.DX, ev.DY = ev.DX*40, ev.DY*40
		case 2:
			ev.DX, ev.DY = ev.DX*x.w, ev.DY*x.h
		default:
			// A mouse wheel moves in large whole steps, a trackpad in small ones.
			ev.Precise = math.Abs(ev.DY) < 50 && math.Abs(ev.DX) < 50 || ev.DY != math.Trunc(ev.DY)
		}
		if e.Get("shiftKey").Bool() && ev.DX == 0 {
			ev.DX, ev.DY = ev.DY, 0
		}
		x.send(ev)
		return true
	})

	for _, target := range []js.Value{x.canvas, x.field} {
		x.on(target, "keydown", x.keydown)
		x.on(target, "copy cut", func(e js.Value) bool {
			if !x.copying {
				return false
			}
			x.copying = false
			e.Get("clipboardData").Call("setData", "text/plain", x.clip)
			return true
		})
		x.on(target, "paste", func(e js.Value) bool {
			x.clip = strings.ReplaceAll(e.Get("clipboardData").Call("getData", "text/plain").String(), "\r\n", "\n")
			mods := Mods{Ctrl: true}
			if MacKeys() {
				mods = Mods{Super: true}
			}
			x.pasting = true
			x.send(Event{Kind: Key, Key: "v", Mods: mods})
			x.pasting = false
			return true
		})
	}
	x.on(x.field, "compositionstart", func(js.Value) bool { x.composing = true; return false })
	x.on(x.field, "compositionupdate", func(e js.Value) bool {
		x.send(Event{Kind: Compose, Text: e.Get("data").String()})
		return false
	})
	x.on(x.field, "compositionend", func(e js.Value) bool {
		if x.composing { // rather than cut short by SetInput
			x.composing = false
			x.send(Event{Kind: Insert, Text: e.Get("data").String()})
		}
		x.clearField()
		return false
	})
	x.on(x.field, "beforeinput", func(e js.Value) bool {
		if x.composing || e.Get("isComposing").Bool() {
			return false
		}
		data := ""
		if d := e.Get("data"); d.Type() == js.TypeString {
			data = d.String()
		}
		// Phone keyboards say what they mean here rather than with keys.
		switch t := e.Get("inputType").String(); t {
		case "insertText", "insertReplacementText":
			x.send(Event{Kind: Insert, Text: data})
		case "insertLineBreak", "insertParagraph":
			x.send(Event{Kind: Key, Key: "Enter"})
		case "deleteContentBackward":
			x.send(Event{Kind: Key, Key: "Backspace"})
		case "deleteWordBackward":
			x.send(Event{Kind: Key, Key: "Backspace", Mods: Mods{Ctrl: !MacKeys(), Alt: MacKeys()}})
		case "deleteContentForward":
			x.send(Event{Kind: Key, Key: "Delete"})
		default:
			return strings.HasPrefix(t, "history") || strings.HasPrefix(t, "delete")
		}
		return true
	})
}

func (x *webWindow) follows(e js.Value) bool {
	return !x.touch.IsNull() && x.touch.Equal(e.Get("pointerId"))
}

func (x *webWindow) pointer(k Kind, e js.Value) Event {
	return Event{Kind: k, X: e.Get("offsetX").Float(), Y: e.Get("offsetY").Float(), Mods: modsOf(e),
		Touch: e.Get("pointerType").Type() == js.TypeString && e.Get("pointerType").String() == "touch"}
}

func modsOf(e js.Value) Mods {
	return Mods{Shift: e.Get("shiftKey").Bool(), Ctrl: e.Get("ctrlKey").Bool(),
		Alt: e.Get("altKey").Bool(), Super: e.Get("metaKey").Bool()}
}

func (x *webWindow) keydown(e js.Value) bool {
	if e.Get("isComposing").Bool() || e.Get("keyCode").Int() == 229 {
		return false
	}
	ev := Event{Kind: Key, Key: e.Get("key").String(), Mods: modsOf(e)}
	m := &ev.Mods
	switch ev.Key {
	case "Unidentified", "Dead", "Process", "Shift", "Control", "Alt", "AltGraph", "Meta", "CapsLock":
		return false
	}
	if e.Call("getModifierState", "AltGraph").Bool() {
		m.Ctrl, m.Alt = false, false
	}
	cmd := m.Ctrl
	if MacKeys() {
		cmd = m.Super
	}
	if utf8.RuneCountInString(ev.Key) == 1 {
		if cmd && strings.EqualFold(ev.Key, "v") {
			return false // the paste event brings the text
		}
		if !m.Ctrl && !m.Super && (!m.Alt || MacKeys()) {
			ev.Text = ev.Key
		}
		if cmd {
			ev.Key = strings.ToLower(ev.Key)
		}
	}
	if cmd && (ev.Key == "c" || ev.Key == "x") {
		x.copyKey = true
		used := x.send(ev)
		x.copyKey = false
		return used && !x.copying
	}
	return x.send(ev)
}

// makeField adds the hidden field. It sits at the caret, where input methods open their lists.
func (x *webWindow) makeField() {
	x.field = document.Call("createElement", "textarea")
	for k, v := range map[string]string{"autocapitalize": "off", "autocomplete": "off", "autocorrect": "off",
		"spellcheck": "false", "aria-hidden": "true", "tabindex": "-1"} {
		x.field.Call("setAttribute", k, v)
	}
	// 16px stops iOS from zooming in on it.
	style(x.field, "position:fixed;left:0;top:0;width:1px;height:1em;font-size:16px;padding:0;border:0;"+
		"opacity:0;outline:none;resize:none;overflow:hidden;pointer-events:none;caret-color:transparent")
	document.Get("body").Call("appendChild", x.field)
	x.clearField()
}

// clearField leaves one character, so a phone's delete key has something to delete.
func (x *webWindow) clearField() {
	x.field.Set("value", " ")
	x.field.Call("setSelectionRange", 1, 1)
}

func (x *webWindow) focus() {
	want := x.canvas
	if x.input.Active {
		want = x.field
	}
	if !document.Get("activeElement").Equal(want) {
		want.Call("focus", map[string]any{"preventScroll": true})
	}
}

func px(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) + "px" }

// SetInput implements [Window].
func (x *webWindow) SetInput(in Input) {
	was := x.input
	x.input = in
	if in.Active {
		box := x.canvas.Call("getBoundingClientRect")
		s := x.field.Get("style")
		s.Set("left", px(box.Get("left").Float()+in.X))
		s.Set("top", px(box.Get("top").Float()+in.Y))
		hint := "enter"
		if !in.Multiline {
			hint = "done"
		}
		x.field.Set("enterKeyHint", hint)
	}
	if in.Active != was.Active || in.Epoch != was.Epoch {
		if x.composing {
			x.composing = false
			x.canvas.Call("focus", map[string]any{"preventScroll": true}) // ends the composition
		}
		x.clearField()
		// Leave the page's other controls alone unless the app has the keyboard.
		if at := document.Get("activeElement"); at.IsNull() || at.Equal(x.canvas) || at.Equal(x.field) || at.Equal(document.Get("body")) {
			x.focus()
		}
	}
}

// Size implements [Window].
func (x *webWindow) Size() (w, h, scale float64) { return x.w, x.h, x.scale }

// Pixels implements [Window].
func (x *webWindow) Pixels() (w, h int) { return x.pw, x.ph }

// Insets implements [Window].
func (x *webWindow) Insets() [4]float64 { return x.insets }

// Dark implements [Window].
func (x *webWindow) Dark() (dark, known bool) {
	return global.Call("matchMedia", "(prefers-color-scheme: dark)").Get("matches").Bool(), true
}

// SetTitle implements [Window].
func (x *webWindow) SetTitle(s string) {
	if s != "" {
		document.Set("title", s)
	}
}

// SetMaximized implements [Window]. Pages cannot size their window.
func (x *webWindow) SetMaximized(bool) {}

// SetFullScreen implements [Window].
func (x *webWindow) SetFullScreen(on bool) {
	var p js.Value
	switch el := document.Get("documentElement"); {
	case on && el.Get("requestFullscreen").Truthy():
		p = el.Call("requestFullscreen")
	case !on && document.Get("fullscreenElement").Truthy():
		p = document.Call("exitFullscreen")
	}
	ignoreFailure(p)
}

// ignoreFailure keeps a refused promise from being reported as an error in the page.
func ignoreFailure(p js.Value) {
	if p.Truthy() && p.Get("catch").Truthy() {
		p.Call("catch", js.Global().Get("Function").New())
	}
}

// SetCursor implements [Window].
func (x *webWindow) SetCursor(c uint8) {
	names := [...]string{"default", "default", "pointer", "text", "ew-resize", "ns-resize"}
	x.canvas.Get("style").Set("cursor", names[min(int(c), len(names)-1)])
}

// Copy implements [Window].
func (x *webWindow) Copy(s string) {
	x.clip = s
	if x.copyKey {
		x.copying = true // the browser's copy event follows
		return
	}
	if c := global.Get("navigator").Get("clipboard"); c.Truthy() {
		ignoreFailure(c.Call("writeText", s))
		return
	}
	// Pages not served over HTTPS lack that.
	x.copying = true
	document.Call("execCommand", "copy")
	x.copying = false
}

// Paste implements [Window]. After the browser's own paste event the text is here already;
// otherwise the browser must be asked, and the text arrives later as if typed.
func (x *webWindow) Paste() string {
	if x.pasting {
		return x.clip
	}
	c := global.Get("navigator").Get("clipboard")
	if !c.Truthy() || !c.Get("readText").Truthy() {
		return x.clip
	}
	var got js.Func
	got = js.FuncOf(func(_ js.Value, args []js.Value) any {
		got.Release()
		if len(args) > 0 && args[0].Type() == js.TypeString && args[0].String() != "" {
			x.send(Event{Kind: Insert, Text: strings.ReplaceAll(args[0].String(), "\r\n", "\n")})
		}
		return nil
	})
	ignoreFailure(c.Call("readText").Call("then", got))
	return ""
}

// Present implements [Window].
func (x *webWindow) Present(rgba []byte, w, h, x0, y0, x1, y1 int) {
	if w != x.pw || h != x.ph {
		return
	}
	if w != x.iw || h != x.ih {
		x.iw, x.ih = w, h
		buf := global.Get("ArrayBuffer").New(w * h * 4)
		x.bytes = global.Get("Uint8Array").New(buf)
		x.image = global.Get("ImageData").New(global.Get("Uint8ClampedArray").New(buf), w, h)
	}
	a, b := y0*w*4, y1*w*4
	js.CopyBytesToJS(x.bytes.Call("subarray", a, b), rgba[a:b])
	x.ctx.Call("putImageData", x.image, 0, 0, x0, y0, x1-x0, y1-y0)
}
