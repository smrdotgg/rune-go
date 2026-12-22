package ui

import (
	"math"

	"github.com/smrdotgg/rune-go/motion"
)

// touchState follows one finger, which presses until it moves far enough to scroll instead.
type touchState struct {
	down     bool
	x0, y0   float64
	x, y     float64
	field    bool // a tap on a text field waits, since the finger may be about to scroll
	hadMenu  bool // it was open when the finger came down
	held     bool // the finger rested on a field, and now selects
	menu     bool // the finger is on the edit menu
	pan      *node
	axis     int
	velocity float64
	at       float64 // when velocity was last measured
	moved    float64 // since then
}

const (
	touchSlop  = 8
	touchHold  = 0.45 // seconds
	flingDecay = 3.2  // per second
)

// TouchDown puts a finger down at (x, y).
func (c *Core) TouchDown(x, y float64) {
	c.refresh()
	t := &c.touch
	*t = touchState{down: true, x0: x, y0: y, x: x, y: y, at: c.wall}
	for _, it := range c.menu.items {
		if c.menu.field != nil && it.rect.Contains(x, y) {
			t.menu = true
			return
		}
	}
	hadMenu := c.menu.field != nil
	c.closeMenu()
	n := c.target(x, y)
	// Catch a list that is still gliding, without pressing what is under the finger.
	for m := n; m != nil; m = m.parent {
		if s := m.scroll; s != nil {
			axis := 1
			if m.el.scroll.Horizontal {
				axis = 0
			}
			if s.pos[axis].Moving(c.now) {
				s.pos[axis].Snap(min(max(s.pos[axis].Value(c.now), 0), s.max[axis]))
				t.pan, t.axis = m, axis
				return
			}
		}
	}
	if t.field = n != nil && n.nearest(func(e *El) bool { return e.input != nil }) != nil; t.field {
		start := c.wall
		c.timers = append(c.timers, timer{at: start + touchHold, f: func(*Tx) {
			if t := &c.touch; t.down && t.field && t.at == start {
				t.field, t.held = false, true
				c.PointerDown(t.x0, t.y0)
				c.focus.el.input.edit.selectWord(c.focus.el.input.edit.caret)
				c.pointer.selects = nil // until the finger moves
				c.openMenu()
			}
		}})
		t.hadMenu = hadMenu
		return
	}
	c.PointerDown(x, y)
}

// TouchMove drags the finger to (x, y).
func (c *Core) TouchMove(x, y float64) {
	t := &c.touch
	if !t.down {
		return
	}
	c.refresh()
	if t.menu {
		return
	}
	if c.pointer.drag != nil {
		c.PointerMove(x, y)
		return
	}
	if t.held {
		if math.Hypot(x-t.x0, y-t.y0) >= touchSlop {
			c.pointer.selects = c.focus
			c.PointerMove(x, y)
			c.pointer.selects = nil
			c.openMenu()
		}
		return
	}
	dx, dy := x-t.x, y-t.y
	if t.pan == nil {
		if math.Hypot(x-t.x0, y-t.y0) < touchSlop {
			return
		}
		axis := 1
		if math.Abs(x-t.x0) > math.Abs(y-t.y0) {
			axis = 0
		}
		for n := c.target(t.x0, t.y0); n != nil; n = n.parent {
			if s := n.scroll; s != nil && s.max[axis] > 0 && n.el.scroll.Horizontal == (axis == 0) {
				t.pan, t.axis = n, axis
				break
			}
		}
		if t.pan == nil {
			return
		}
		c.CancelPointer()
		c.PointerLeave()
		t.field = false
		// Follow from the edge of the slop. A quick finger may already be well past it.
		past := func(d float64) float64 { return math.Copysign(max(math.Abs(d)-touchSlop, 0), d) }
		dx, dy = past(x-t.x0), past(y-t.y0)
	}
	if !c.live(t.pan) {
		t.pan = nil
		return
	}
	d := [2]float64{dx, dy}[t.axis]
	// Several moves can share a frame, and so a time.
	t.moved -= d
	if dt := c.wall - t.at; dt > 0.004 {
		t.velocity += (t.moved/dt - t.velocity) * min(1, dt*25)
		t.at, t.moved = c.wall, 0
	}
	t.x, t.y = x, y
	s := t.pan.scroll
	c.scrollTo(t.pan, t.axis, min(max(s.pos[t.axis].Target()-d, 0), s.max[t.axis]))
	s.pos[t.axis].Snap(s.pos[t.axis].Target())
}

// TouchUp lifts the finger, leaving a list it was throwing to glide on.
func (c *Core) TouchUp(x, y float64) {
	t := &c.touch
	if !t.down {
		return
	}
	if x != t.x || y != t.y { // lifting in place is not slowing down
		c.TouchMove(x, y)
	}
	t.down = false
	switch {
	case t.pan != nil:
		if c.live(t.pan) && c.wall-t.at < 0.08 && math.Abs(t.velocity) > 50 && !c.reduced {
			s := t.pan.scroll
			eps := motion.PixelEps(c.env.Scale)
			pos := &s.pos[t.axis]
			pos.Fling(c.now, t.velocity, flingDecay, eps)
			if end := min(max(pos.Target(), 0), s.max[t.axis]); end != pos.Target() {
				pos.Retarget(c.now, end, motion.New(0.5, 0), eps)
			}
			s.stuck = pos.Target() >= s.max[t.axis]-1
			c.animating = true
		}
	case t.menu:
		c.menuTap(x, y)
	case t.field:
		was, caret := c.focus, -1
		if was != nil && was.el.input != nil {
			caret = was.el.input.edit.caret
		}
		c.PointerDown(x, y)
		c.PointerUp(x, y)
		// A second tap in the same place asks for the menu.
		if n := c.focus; n != nil && n.el.input != nil && !t.hadMenu {
			if a, b := n.el.input.edit.Selection(); a != b || n == was && n.el.input.edit.caret == caret {
				c.openMenu()
			}
		}
	default:
		c.PointerUp(x, y)
	}
	c.PointerLeave()
}

// TouchCancel forgets the finger, because the system took it.
func (c *Core) TouchCancel() {
	c.touch.down = false
	c.CancelPointer()
	c.PointerLeave()
}
