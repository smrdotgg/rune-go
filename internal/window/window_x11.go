//go:build (linux && !android) || freebsd || netbsd || openbsd || dragonfly

package window

// An X11 window, without cgo.

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// x11Window implements Window.
type x11Window struct {
	events chan Event // closes when the connection does
	wake   chan struct{}

	c     *xgb.Conn
	setup *xproto.SetupInfo
	win   xproto.Window
	root  xproto.Window
	gc    xproto.Gcontext
	depth byte
	scale float64
	atoms map[string]xproto.Atom
	keys  keymap
	chunk int // most payload bytes in one request
	buf   []byte
	curs  map[uint8]xproto.Cursor

	in    chan Event
	shut  sync.RWMutex // held to close in
	ended bool
	desk  *desktop
	input Input
	paste chan string
	incr  *strings.Builder

	mu     sync.Mutex
	w, h   int
	clip   string
	owned  bool
	closed bool
	err    error
}

var atomNames = []string{"WM_PROTOCOLS", "WM_DELETE_WINDOW", "_NET_WM_PING", "_NET_WM_NAME", "UTF8_STRING",
	"_NET_WM_STATE", "_NET_WM_STATE_MAXIMIZED_VERT", "_NET_WM_STATE_MAXIMIZED_HORZ", "_NET_WM_STATE_FULLSCREEN",
	"_NET_WM_PID", "CLIPBOARD", "TARGETS", "INCR", "RUNE_PASTE"}

func openX11(title string, w, h, scale float64) (*x11Window, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, errors.New("no display: DISPLAY is not set (use --snap to render without a window)")
	}
	xgb.Logger.SetOutput(io.Discard) // it reports harmless things such as a missing .Xauthority
	c, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("cannot reach the X server at %s: %w", os.Getenv("DISPLAY"), err)
	}
	win, err := newX11(c, title, w, h, scale)
	if err != nil {
		c.Close()
		return nil, err
	}
	return win, nil
}

func newX11(c *xgb.Conn, title string, w, h, scale float64) (*x11Window, error) {
	setup := xproto.Setup(c)
	screen := setup.DefaultScreen(c)
	x := &x11Window{events: make(chan Event), wake: make(chan struct{}, 1), c: c, setup: setup, root: screen.Root, depth: screen.RootDepth,
		atoms: map[string]xproto.Atom{}, curs: map[uint8]xproto.Cursor{}, in: make(chan Event, 64), paste: make(chan string, 1)}
	if err := x.checkVisual(screen); err != nil {
		return nil, err
	}
	x.chunk = int(setup.MaximumRequestLength)*4 - 64
	x.scale = scale
	if x.scale <= 0 {
		x.scale = displayScale(c, screen.Root)
	}
	x.w, x.h = max(int(math.Round(w*x.scale)), 1), max(int(math.Round(h*x.scale)), 1)
	if x.w > math.MaxUint16 || x.h > math.MaxUint16 {
		return nil, fmt.Errorf("window %gx%g is too large", w, h)
	}

	cookies := make([]xproto.InternAtomCookie, len(atomNames))
	for i, n := range atomNames {
		cookies[i] = xproto.InternAtom(c, false, uint16(len(n)), n)
	}
	for i, n := range atomNames {
		r, err := cookies[i].Reply()
		if err != nil {
			return nil, err
		}
		x.atoms[n] = r.Atom
	}
	if err := x.keys.load(c, setup); err != nil {
		return nil, err
	}
	var err error
	if x.win, err = xproto.NewWindowId(c); err != nil {
		return nil, err
	}
	if x.gc, err = xproto.NewGcontextId(c); err != nil {
		return nil, err
	}
	events := uint32(xproto.EventMaskExposure | xproto.EventMaskStructureNotify | xproto.EventMaskPropertyChange |
		xproto.EventMaskKeyPress | xproto.EventMaskKeyRelease | xproto.EventMaskFocusChange | xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease |
		xproto.EventMaskPointerMotion | xproto.EventMaskLeaveWindow)
	// No background, and contents kept on resize, so resizing does not flash.
	err = xproto.CreateWindowChecked(c, x.depth, x.win, x.root, 0, 0, uint16(x.w), uint16(x.h), 0,
		xproto.WindowClassInputOutput, screen.RootVisual, xproto.CwBackPixmap|xproto.CwBitGravity|xproto.CwEventMask,
		[]uint32{0, xproto.GravityNorthWest, events}).Check()
	if err != nil {
		return nil, fmt.Errorf("cannot create a window: %w", err)
	}
	xproto.CreateGC(c, x.gc, xproto.Drawable(x.win), 0, nil)
	x.setAtoms("WM_PROTOCOLS", "WM_DELETE_WINDOW", "_NET_WM_PING")
	class := filepath.Base(os.Args[0])
	x.setProp(xproto.AtomWmClass, xproto.AtomString, 8, []byte(class+"\x00"+class+"\x00"))
	pid := make([]byte, 4)
	xgb.Put32(pid, uint32(os.Getpid()))
	x.setProp(x.atoms["_NET_WM_PID"], xproto.AtomCardinal, 32, pid)
	x.SetTitle(title)
	if err := xproto.MapWindowChecked(c, x.win).Check(); err != nil {
		return nil, err
	}
	go x.pump()
	x.desk = openDesktop(x.post)
	go x.read()
	return x, nil
}

func (x *x11Window) checkVisual(screen *xproto.ScreenInfo) error {
	bpp := byte(0)
	for _, f := range x.setup.PixmapFormats {
		if f.Depth == x.depth {
			bpp = f.BitsPerPixel
		}
	}
	for _, d := range screen.AllowedDepths {
		for _, v := range d.Visuals {
			if v.VisualId == screen.RootVisual && v.Class == xproto.VisualClassTrueColor && bpp == 32 &&
				v.RedMask == 0xff0000 && v.GreenMask == 0xff00 && v.BlueMask == 0xff {
				return nil
			}
		}
	}
	return fmt.Errorf("the display must be 24-bit true colour; this one has depth %d", x.depth)
}

// displayScale reads the desktop's text scale.
func displayScale(c *xgb.Conn, root xproto.Window) float64 {
	if s, err := strconv.ParseFloat(os.Getenv("RUNE_SCALE"), 64); err == nil && s > 0 {
		return s
	}
	r, err := xproto.GetProperty(c, false, root, xproto.AtomResourceManager, xproto.AtomString, 0, 1<<20).Reply()
	if err == nil {
		for _, line := range strings.Split(string(r.Value), "\n") {
			if v, ok := strings.CutPrefix(line, "Xft.dpi:"); ok {
				if dpi, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && dpi >= 48 {
					return dpi / 96
				}
			}
		}
	}
	return 1
}

func (x *x11Window) setProp(prop, typ xproto.Atom, format byte, data []byte) {
	xproto.ChangeProperty(x.c, xproto.PropModeReplace, x.win, prop, typ, format, uint32(len(data)/int(format/8)), data)
}

func (x *x11Window) setAtoms(prop string, vals ...string) {
	data := make([]byte, 4*len(vals))
	for i, v := range vals {
		xgb.Put32(data[4*i:], uint32(x.atoms[v]))
	}
	x.setProp(x.atoms[prop], xproto.AtomAtom, 32, data)
}

// Close destroys the window.
func (x *x11Window) Close() {
	x.mu.Lock()
	x.closed = true
	x.mu.Unlock()
	x.desk.close()
	x.c.Close()
}

// Err is why the connection ended, or nil after [x11Window.Close].
func (x *x11Window) Err() error {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.err
}

// Size is the window's size in points and its scale.
func (x *x11Window) Size() (w, h, scale float64) {
	pw, ph := x.Pixels()
	return float64(pw) / x.scale, float64(ph) / x.scale, x.scale
}

// Pixels is the window's size in device pixels.
func (x *x11Window) Pixels() (w, h int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.w, x.h
}

// SetTitle renames the window.
func (x *x11Window) SetTitle(s string) {
	x.setProp(x.atoms["_NET_WM_NAME"], x.atoms["UTF8_STRING"], 8, []byte(s))
	x.setProp(xproto.AtomWmName, xproto.AtomString, 8, []byte(s))
}

func (x *x11Window) wmState(on bool, a, b xproto.Atom) {
	op := uint32(0)
	if on {
		op = 1
	}
	ev := xproto.ClientMessageEvent{Format: 32, Window: x.win, Type: x.atoms["_NET_WM_STATE"],
		Data: xproto.ClientMessageDataUnionData32New([]uint32{op, uint32(a), uint32(b), 1, 0})}
	xproto.SendEvent(x.c, false, x.root, xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect, string(ev.Bytes()))
}

// SetMaximized asks the window manager to maximize or restore the window.
func (x *x11Window) SetMaximized(on bool) {
	x.wmState(on, x.atoms["_NET_WM_STATE_MAXIMIZED_VERT"], x.atoms["_NET_WM_STATE_MAXIMIZED_HORZ"])
}

// SetFullScreen asks the window manager to enter or leave full screen.
func (x *x11Window) SetFullScreen(on bool) { x.wmState(on, x.atoms["_NET_WM_STATE_FULLSCREEN"], 0) }

// Glyphs in the standard X cursor font, by [x11Window.SetCursor] shape: arrow, arrow, hand, text,
// horizontal resize, vertical resize.
var cursorGlyphs = [...]uint16{68, 68, 60, 152, 108, 116}

// SetCursor changes the pointer's shape.
func (x *x11Window) SetCursor(shape uint8) {
	if int(shape) >= len(cursorGlyphs) {
		shape = 0
	}
	cur, ok := x.curs[shape]
	if !ok {
		font, err := xproto.NewFontId(x.c)
		if err != nil {
			return
		}
		if cur, err = xproto.NewCursorId(x.c); err != nil {
			return
		}
		const name = "cursor"
		xproto.OpenFont(x.c, font, uint16(len(name)), name)
		g := cursorGlyphs[shape]
		xproto.CreateGlyphCursor(x.c, cur, font, font, g, g+1, 0, 0, 0, 0xffff, 0xffff, 0xffff)
		xproto.CloseFont(x.c, font)
		x.curs[shape] = cur
	}
	xproto.ChangeWindowAttributes(x.c, x.win, xproto.CwCursor, []uint32{uint32(cur)})
}

// Present shows the given area of a w × h RGBA image, and returns once the server has it.
func (x *x11Window) Present(rgba []byte, w, h, x0, y0, x1, y1 int) {
	x0, y0, x1, y1 = max(x0, 0), max(y0, 0), min(x1, w), min(y1, h)
	cw := x1 - x0
	if cw <= 0 || y1 <= y0 {
		return
	}
	rows := max(x.chunk/(cw*4), 1)
	msb := x.setup.ImageByteOrder == xproto.ImageOrderMSBFirst
	for y := y0; y < y1; y += rows {
		n := min(rows, y1-y)
		if cap(x.buf) < n*cw*4 {
			x.buf = make([]byte, n*cw*4)
		}
		out := x.buf[:n*cw*4]
		for r := range n {
			src := rgba[((y+r)*w+x0)*4:][:cw*4]
			dst := out[r*cw*4:][:cw*4]
			for i := 0; i < len(src); i += 4 {
				if msb {
					dst[i], dst[i+1], dst[i+2], dst[i+3] = 0, src[i], src[i+1], src[i+2]
				} else {
					dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 0
				}
			}
		}
		xproto.PutImage(x.c, xproto.ImageFormatZPixmap, xproto.Drawable(x.win), x.gc, uint16(cw), uint16(n), int16(x0), int16(y), 0, x.depth, out)
	}
	x.c.Sync()
}

// Copy puts s on the clipboard.
func (x *x11Window) Copy(s string) {
	x.mu.Lock()
	x.clip, x.owned = s, true
	x.mu.Unlock()
	xproto.SetSelectionOwner(x.c, x.win, x.atoms["CLIPBOARD"], xproto.TimeCurrentTime)
}

// Paste returns the clipboard's text.
func (x *x11Window) Paste() string {
	x.mu.Lock()
	s, owned := x.clip, x.owned
	x.mu.Unlock()
	if owned {
		return s
	}
	select {
	case <-x.paste: // a late answer to an earlier request
	default:
	}
	xproto.ConvertSelection(x.c, x.win, x.atoms["CLIPBOARD"], x.atoms["UTF8_STRING"], x.atoms["RUNE_PASTE"], xproto.TimeCurrentTime)
	select {
	case s := <-x.paste:
		return s
	case <-time.After(time.Second):
		return ""
	}
}

// pump queues events without bound, so the reader can keep serving the clipboard while the app
// is busy, and merges runs of pointer moves.
func (x *x11Window) pump() {
	var q []Event
	for {
		var out chan Event
		var head Event
		if len(q) > 0 {
			out, head = x.events, q[0]
		}
		select {
		case ev, ok := <-x.in:
			if !ok {
				close(x.events)
				return
			}
			if n := len(q); n > 0 && ev.Kind == q[n-1].Kind && (ev.Kind == Move || ev.Kind == Expose || ev.Kind == Resize) {
				q[n-1] = ev
				continue
			}
			q = append(q, ev)
		case out <- head:
			q = q[1:]
		}
	}
}

func modsOf(state uint16) Mods {
	return Mods{Shift: state&xproto.ModMaskShift != 0, Ctrl: state&xproto.ModMaskControl != 0,
		Alt: state&xproto.ModMask1 != 0, Super: state&xproto.ModMask4 != 0}
}

// post queues an event from outside the reader.
func (x *x11Window) post(ev Event) {
	x.shut.RLock()
	defer x.shut.RUnlock()
	if !x.ended {
		x.in <- ev
	}
}

func (x *x11Window) read() {
	defer func() {
		x.shut.Lock()
		defer x.shut.Unlock()
		x.ended = true
		close(x.in)
	}()
	for {
		ev, xerr := x.c.WaitForEvent()
		if ev == nil && xerr == nil {
			x.mu.Lock()
			if !x.closed {
				x.err = errors.New("lost the connection to the X server")
			}
			x.mu.Unlock()
			return
		}
		at := func(px, py int16) (float64, float64) { return float64(px) / x.scale, float64(py) / x.scale }
		switch e := ev.(type) {
		case xproto.ExposeEvent:
			if e.Count == 0 {
				x.in <- Event{Kind: Expose}
			}
		case xproto.ConfigureNotifyEvent:
			x.mu.Lock()
			changed := int(e.Width) != x.w || int(e.Height) != x.h
			x.w, x.h = int(e.Width), int(e.Height)
			x.mu.Unlock()
			if changed {
				x.in <- Event{Kind: Resize}
			}
		case xproto.MotionNotifyEvent:
			px, py := at(e.EventX, e.EventY)
			x.in <- Event{Kind: Move, X: px, Y: py, Mods: modsOf(e.State)}
		case xproto.LeaveNotifyEvent:
			if e.Mode == xproto.NotifyModeNormal && e.State&xproto.ButtonMask1 == 0 {
				x.in <- Event{Kind: Leave}
			}
		case xproto.ButtonPressEvent:
			px, py := at(e.EventX, e.EventY)
			out := Event{Kind: Wheel, X: px, Y: py, Mods: modsOf(e.State)}
			switch e.Detail {
			case 1:
				out.Kind = Down
			case 4:
				out.DY = -wheelStep
			case 5:
				out.DY = wheelStep
			case 6:
				out.DX = -wheelStep
			case 7:
				out.DX = wheelStep
			default:
				continue
			}
			if out.Kind == Wheel && out.Mods.Shift {
				out.DX, out.DY = out.DX+out.DY, 0
			}
			x.in <- out
		case xproto.ButtonReleaseEvent:
			if e.Detail == 1 {
				px, py := at(e.EventX, e.EventY)
				x.in <- Event{Kind: Up, X: px, Y: py, Mods: modsOf(e.State)}
			}
		case xproto.FocusInEvent:
			if e.Mode == xproto.NotifyModeNormal && e.Detail != xproto.NotifyDetailPointer {
				x.desk.focus(true)
			}
		case xproto.FocusOutEvent:
			if e.Mode == xproto.NotifyModeNormal && e.Detail != xproto.NotifyDetailPointer {
				x.desk.focus(false)
			}
		case xproto.KeyReleaseEvent:
			// Some input methods switch language when Shift goes up.
			sym, _ := x.keys.pick(byte(e.Detail), e.State)
			x.desk.key(sym, byte(e.Detail), uint32(e.State)|released)
		case xproto.KeyPressEvent:
			if sym, _ := x.keys.pick(byte(e.Detail), e.State); x.desk.key(sym, byte(e.Detail), uint32(e.State)) {
				continue
			}
			key, text := x.keys.lookup(byte(e.Detail), e.State)
			if key != "" {
				x.in <- Event{Kind: Key, Key: key, Text: text, Mods: modsOf(e.State)}
			}
		case xproto.MappingNotifyEvent:
			if e.Request != xproto.MappingPointer {
				_ = x.keys.load(x.c, x.setup) // on failure the old map still works
			}
		case xproto.ClientMessageEvent:
			if e.Type != x.atoms["WM_PROTOCOLS"] || len(e.Data.Data32) == 0 {
				continue
			}
			switch xproto.Atom(e.Data.Data32[0]) {
			case x.atoms["WM_DELETE_WINDOW"]:
				x.in <- Event{Kind: Close}
			case x.atoms["_NET_WM_PING"]:
				e.Window = x.root
				xproto.SendEvent(x.c, false, x.root, xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect, string(e.Bytes()))
			}
		case xproto.PropertyNotifyEvent:
			switch {
			case e.Atom == x.atoms["_NET_WM_STATE"]:
				x.readState()
			case e.Atom == x.atoms["RUNE_PASTE"] && e.State == xproto.PropertyNewValue && x.incr != nil:
				if s, _ := x.takePaste(); s != "" {
					x.incr.WriteString(s)
				} else {
					x.deliver(x.incr.String())
					x.incr = nil
				}
			}
		case xproto.SelectionClearEvent:
			x.mu.Lock()
			x.owned = false
			x.mu.Unlock()
		case xproto.SelectionRequestEvent:
			x.serve(e)
		case xproto.SelectionNotifyEvent:
			if e.Property == xproto.AtomNone {
				x.deliver("")
			} else if s, incremental := x.takePaste(); incremental {
				x.incr = &strings.Builder{}
			} else {
				x.deliver(s)
			}
		}
	}
}

func (x *x11Window) deliver(s string) {
	select {
	case x.paste <- s:
	default:
	}
}

func (x *x11Window) takePaste() (s string, incremental bool) {
	r, err := xproto.GetProperty(x.c, true, x.win, x.atoms["RUNE_PASTE"], xproto.GetPropertyTypeAny, 0, 1<<26).Reply()
	if err != nil {
		return "", false
	}
	if r.Type == x.atoms["INCR"] {
		return "", true
	}
	return string(r.Value), false
}

func (x *x11Window) readState() {
	r, err := xproto.GetProperty(x.c, false, x.win, x.atoms["_NET_WM_STATE"], xproto.AtomAtom, 0, 64).Reply()
	if err != nil {
		return
	}
	ev := Event{Kind: State}
	for v := r.Value; len(v) >= 4; v = v[4:] {
		switch xproto.Atom(xgb.Get32(v)) {
		case x.atoms["_NET_WM_STATE_MAXIMIZED_VERT"]:
			ev.Maximized = true
		case x.atoms["_NET_WM_STATE_FULLSCREEN"]:
			ev.FullScreen = true
		}
	}
	x.in <- ev
}

// serve answers another app's request for the clipboard.
func (x *x11Window) serve(e xproto.SelectionRequestEvent) {
	x.mu.Lock()
	text := x.clip
	x.mu.Unlock()
	prop := e.Property
	if prop == xproto.AtomNone {
		prop = e.Target
	}
	reply := xproto.SelectionNotifyEvent{Time: e.Time, Requestor: e.Requestor, Selection: e.Selection, Target: e.Target, Property: prop}
	switch e.Target {
	case x.atoms["TARGETS"]:
		data := make([]byte, 12)
		xgb.Put32(data, uint32(x.atoms["TARGETS"]))
		xgb.Put32(data[4:], uint32(x.atoms["UTF8_STRING"]))
		xgb.Put32(data[8:], xproto.AtomString)
		xproto.ChangeProperty(x.c, xproto.PropModeReplace, e.Requestor, prop, xproto.AtomAtom, 32, 3, data)
	case x.atoms["UTF8_STRING"], xproto.AtomString:
		mode := byte(xproto.PropModeReplace)
		for {
			n := min(len(text), x.chunk)
			xproto.ChangeProperty(x.c, mode, e.Requestor, prop, e.Target, 8, uint32(n), []byte(text[:n]))
			if text = text[n:]; text == "" {
				break
			}
			mode = xproto.PropModeAppend
		}
	default:
		reply.Property = xproto.AtomNone
	}
	xproto.SendEvent(x.c, false, e.Requestor, 0, string(reply.Bytes()))
}

// Insets implements [Window].
func (x *x11Window) Insets() [4]float64 { return [4]float64{} }

// Dark implements [Window].
func (x *x11Window) Dark() (dark, known bool) { return x.desk.appearance() }

// SetInput implements [Window].
func (x *x11Window) SetInput(in Input) {
	was := x.input
	x.input = in
	px := func(v float64) int32 { return int32(math.Round(v * x.scale)) }
	at := [4]int32{px(in.X), px(in.Y), 1, px(in.H)}
	if in.Active {
		if r, err := xproto.TranslateCoordinates(x.c, x.win, x.root, 0, 0).Reply(); err == nil {
			at[0], at[1] = at[0]+int32(r.DstX), at[1]+int32(r.DstY)
		}
	}
	x.desk.input(in.Active && !in.Secure, in.Epoch != was.Epoch, at)
}

// Wake implements [Window].
func (x *x11Window) Wake() {
	select {
	case x.wake <- struct{}{}:
	default:
	}
}

// MacKeys reports whether shortcuts use Command, as on a Mac.
func MacKeys() bool { return false }

// Run opens a window and runs the client in it until either closes.
func Run(o Options, c Client) error {
	x, err := openX11(o.Title, o.W, o.H, o.Scale)
	if err != nil {
		return err
	}
	defer x.Close()
	c.Open(x)
	timer := time.NewTimer(0)
	for {
		wait, done := c.Frame()
		if done {
			return nil
		}
		var tick <-chan time.Time
		if wait >= 0 {
			timer.Reset(wait)
			tick = timer.C
		}
		select {
		case ev, ok := <-x.events:
			for more := true; more; {
				if !ok {
					return x.Err()
				}
				c.Event(ev)
				select {
				case ev, ok = <-x.events:
				default:
					more = false
				}
			}
		case <-x.wake:
		case <-tick:
		}
		timer.Stop()
	}
}
