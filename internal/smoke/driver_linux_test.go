package main

import (
	"errors"
	"image"
	"image/png"
	"os"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

type x11Driver struct {
	c          *xgb.Conn
	root, win  xproto.Window
	x, y       int16
	w, h       uint16
	codes      map[xproto.Keysym]xproto.Keycode
	shiftCodes map[xproto.Keysym]xproto.Keycode
}

func newDriver() driver { return &x11Driver{} }

func (d *x11Driver) find(_ int, w, h float64) (err error) {
	if d.c, err = xgb.NewConn(); err != nil {
		return err
	}
	if err = xtest.Init(d.c); err != nil {
		return err
	}
	setup := xproto.Setup(d.c)
	d.root = setup.DefaultScreen(d.c).Root
	tree, err := xproto.QueryTree(d.c, d.root).Reply()
	if err != nil {
		return err
	}
	for _, win := range tree.Children {
		if g, err := xproto.GetGeometry(d.c, xproto.Drawable(win)).Reply(); err == nil && g.Width == uint16(w) && g.Height == uint16(h) {
			d.win, d.x, d.y, d.w, d.h = win, g.X, g.Y, g.Width, g.Height
		}
	}
	if d.win == 0 {
		return errors.New("no window")
	}
	first := setup.MinKeycode
	m, err := xproto.GetKeyboardMapping(d.c, first, byte(setup.MaxKeycode-first+1)).Reply()
	if err != nil {
		return err
	}
	d.codes, d.shiftCodes = map[xproto.Keysym]xproto.Keycode{}, map[xproto.Keysym]xproto.Keycode{}
	for i := len(m.Keysyms) - int(m.KeysymsPerKeycode); i >= 0; i -= int(m.KeysymsPerKeycode) {
		code := first + xproto.Keycode(i/int(m.KeysymsPerKeycode))
		d.codes[m.Keysyms[i]], d.shiftCodes[m.Keysyms[i+1]] = code, code
	}
	return nil
}

func (d *x11Driver) fake(kind, detail byte, x, y int16) {
	xtest.FakeInput(d.c, kind, detail, 0, d.root, x, y, 0)
	d.c.Sync()
	time.Sleep(8 * time.Millisecond)
}

func (d *x11Driver) move(x, y float64) {
	d.fake(xproto.MotionNotify, 0, d.x+int16(x), d.y+int16(y))
}

func (d *x11Driver) button(b byte) {
	d.fake(xproto.ButtonPress, b, 0, 0)
	d.fake(xproto.ButtonRelease, b, 0, 0)
}

func (d *x11Driver) click(x, y float64) { d.move(x, y); d.button(1) }

func (d *x11Driver) wheel(x, y float64, n int) {
	d.move(x, y)
	for range n {
		d.button(5)
	}
}

func (d *x11Driver) tap(sym xproto.Keysym, mod xproto.Keysym) {
	code := d.codes[sym]
	if code == 0 {
		code, mod = d.shiftCodes[sym], 0xffe1
	}
	if mod != 0 {
		d.fake(xproto.KeyPress, byte(d.codes[mod]), 0, 0)
	}
	d.fake(xproto.KeyPress, byte(code), 0, 0)
	d.fake(xproto.KeyRelease, byte(code), 0, 0)
	if mod != 0 {
		d.fake(xproto.KeyRelease, byte(d.codes[mod]), 0, 0)
	}
}

func (d *x11Driver) press(key string, cmd bool) {
	sym := map[string]xproto.Keysym{"Backspace": 0xff08, "Enter": 0xff0d}[key]
	if sym == 0 {
		sym = xproto.Keysym(key[0])
	}
	if cmd {
		d.tap(sym, 0xffe3)
	} else {
		d.tap(sym, 0)
	}
}

func (d *x11Driver) text(s string) {
	for _, r := range s {
		d.tap(xproto.Keysym(r), 0)
	}
}

func (d *x11Driver) resize(dw, dh float64) {
	d.w, d.h = d.w+uint16(dw), d.h+uint16(dh)
	xproto.ConfigureWindow(d.c, d.win, xproto.ConfigWindowWidth|xproto.ConfigWindowHeight, []uint32{uint32(d.w), uint32(d.h)})
	d.c.Sync()
}

func (d *x11Driver) shot(file string) error {
	r, err := xproto.GetImage(d.c, xproto.ImageFormatZPixmap, xproto.Drawable(d.win), 0, 0, d.w, d.h, 0xffffffff).Reply()
	if err != nil {
		return err
	}
	return savePNG(file, r.Data, int(d.w), int(d.h))
}

func (d *x11Driver) close() {
	atom := func(n string) xproto.Atom {
		r, _ := xproto.InternAtom(d.c, false, uint16(len(n)), n).Reply()
		return r.Atom
	}
	ev := xproto.ClientMessageEvent{Format: 32, Window: d.win, Type: atom("WM_PROTOCOLS"),
		Data: xproto.ClientMessageDataUnionData32New([]uint32{uint32(atom("WM_DELETE_WINDOW")), 0, 0, 0, 0})}
	xproto.SendEvent(d.c, false, d.win, 0, string(ev.Bytes()))
	d.c.Sync()
}

func savePNG(file string, bgra []byte, w, h int) error {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i+3 < len(bgra) && i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bgra[i+2], bgra[i+1], bgra[i], 255
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
