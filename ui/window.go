package ui

import (
	"os"
	"time"

	"github.com/smrdotgg/rune-go/internal/window"
	"github.com/smrdotgg/rune-go/raster"
)

const frameTime = time.Second / 60

// session shows a runtime in a native window until it closes. It sleeps whenever nothing moves.
type session struct {
	*Core
	q     *queue
	ready func()
	win   window.Window

	px           *raster.Pixels
	damage       raster.Damage
	last         time.Time
	lead         time.Duration // how much of the time since the last frame is still to come
	begun        bool          // the clock has moved for the next frame
	full, opened bool
	closed       bool
	fixedScheme  bool
	cursor       Cursor
	input        window.Input
}

func (c *Core) window(o window.Options, q *queue, ready func()) error {
	return window.Run(o, &session{Core: c, q: q, ready: ready, cursor: 255})
}

func (s *session) Open(win window.Window) {
	s.win = win
	s.q.wake = win.Wake
	s.text.InBackground(func() {
		s.q.push(func(*Tx) {
			s.text.Refresh()
			s.full = true
		})
	})
	s.host.copyOut, s.host.pasteIn = win.Copy, win.Paste
	if v := os.Getenv("RUNE_COLOR_SCHEME"); v != "" {
		s.env.SystemDark, s.fixedScheme = v != "light", true
	} else if dark, known := win.Dark(); known {
		s.env.SystemDark = dark
	}
	s.resize()
	s.last = time.Now()
}

func (s *session) resize() {
	w, h, scale := s.win.Size()
	s.setInsets(s.win.Insets())
	s.Resize(w, h, scale)
}

// begin moves the clock before input lands. Input counts as one frame old, so the motion it
// starts shows at once.
func (s *session) begin() {
	if s.begun {
		return
	}
	now := time.Now()
	elapsed := now.Sub(s.last)
	s.begun, s.last, s.lead = true, now, min(elapsed, frameTime)
	s.advance((elapsed - s.lead).Seconds())
}

func (s *session) Event(ev window.Event) bool {
	s.begin()
	switch ev.Kind {
	case window.Close:
		s.closed = true
	case window.Expose:
		s.full = true
	case window.Resize:
		s.resize()
	case window.State:
		if s.host.maximized != ev.Maximized || s.host.fullScreen != ev.FullScreen {
			s.host.maximized, s.host.fullScreen, s.dirty = ev.Maximized, ev.FullScreen, true
		}
	case window.Scheme:
		if !s.fixedScheme && s.env.SystemDark != ev.Dark {
			s.env.SystemDark, s.dirty = ev.Dark, true
		}
	case window.Move:
		if ev.Touch {
			s.TouchMove(ev.X, ev.Y)
		} else {
			s.PointerMove(ev.X, ev.Y)
		}
	case window.Leave:
		s.PointerLeave()
	case window.Down:
		if ev.Touch {
			s.TouchDown(ev.X, ev.Y)
		} else {
			s.PointerDownMods(ev.X, ev.Y, Mods(ev.Mods))
		}
	case window.Up:
		if ev.Touch {
			s.TouchUp(ev.X, ev.Y)
		} else {
			s.PointerUp(ev.X, ev.Y)
		}
	case window.Cancel:
		s.TouchCancel()
	case window.Wheel:
		if ev.Precise {
			s.Scroll(ev.X, ev.Y, ev.DX, ev.DY)
		} else {
			s.Wheel(ev.X, ev.Y, ev.DX, ev.DY)
		}
	case window.Key:
		return s.Key(KeyEvent{Key: ev.Key, Text: ev.Text, Mods: Mods(ev.Mods)})
	case window.Insert:
		s.Insert(ev.Text)
	case window.Compose:
		s.Compose(ev.Text)
	}
	return true
}

func (s *session) Frame() (wait time.Duration, done bool) {
	s.begin()
	s.begun = false
	s.q.drain(s.Core)
	s.flush()
	s.advance(s.lead.Seconds())
	s.paintFrame()
	if s.closed || s.host.quit {
		return 0, true
	}
	s.show()
	if !s.opened {
		s.opened = true
		s.ready()
	}
	if s.Animating() {
		return max(time.Until(s.last.Add(frameTime)), 0), false
	}
	if d, ok := s.nextTimer(); ok {
		return time.Duration(d * float64(time.Second)), false
	}
	return -1, false
}

// show brings the window up to date with the runtime.
func (s *session) show() {
	h, win := &s.host, s.win
	if h.title != nil {
		win.SetTitle(*h.title)
		h.title = nil
	}
	if h.wantMax != nil {
		win.SetMaximized(*h.wantMax)
		h.wantMax = nil
	}
	if h.wantFull != nil {
		win.SetFullScreen(*h.wantFull)
		h.wantFull = nil
	}
	if c := s.CursorShape(); c != s.cursor {
		win.SetCursor(uint8(c))
		s.cursor = c
	}
	in := window.Input{Epoch: s.inputEpoch}
	if spec, x, y, h := s.typing(); spec != nil {
		in.Active, in.Secure, in.Multiline, in.X, in.Y, in.H = true, spec.secure, spec.multiline, x, y, h
	}
	if in != s.input {
		win.SetInput(in)
		s.input = in
	}

	w, ht := win.Pixels()
	if w <= 0 || ht <= 0 {
		return
	}
	if s.px == nil || s.px.W != w || s.px.H != ht {
		s.px, s.full = raster.New(w, ht), true
	}
	area := s.damage.Next(s.ops)
	if s.full {
		area, s.full = raster.Rect{X1: float64(w), Y1: float64(ht)}, false
	}
	if !area.Empty() {
		raster.Paint(s.px, s.ops, area)
		win.Present(s.px.Pix, w, ht, int(area.X0), int(area.Y0), min(int(area.X1)+1, w), min(int(area.Y1)+1, ht))
	}
}
