package ui

import (
	"math"
	"strings"

	"github.com/smrdotgg/rune-go/motion"
)

type pointerState struct {
	x, y     float64
	inside   bool
	hits     []hit
	over     []*node // the element under the pointer and its ancestors
	pressed  *node
	drag     *node
	data     any
	x0, y0   float64
	mods     Mods
	clicks   int
	clickAt  float64
	clickPos [2]float64
	selects  *node // the text field a drag is selecting in
}

// refresh makes the hit list match the state before an event is routed.
func (c *Core) refresh() {
	if c.dirty {
		c.flush()
		c.paint()
	}
}

func (c *Core) live(n *node) bool { return n != nil && c.byPath[n.path] == n && !n.exiting }

func within(n, root *node) bool {
	for ; n != nil; n = n.parent {
		if n == root {
			return true
		}
	}
	return false
}

func (n *node) isDisabled() bool {
	for ; n != nil; n = n.parent {
		if n.el.disabled {
			return true
		}
	}
	return false
}

// nearest is the closest ancestor, n included, that satisfies ok.
func (n *node) nearest(ok func(*El) bool) *node {
	for ; n != nil; n = n.parent {
		if ok(n.el) {
			return n
		}
	}
	return nil
}

// surface is the frontmost element that can be dismissed, if any. It counts from the moment it
// opens, before it has faded in.
func (c *Core) surface() (top *node) {
	if c.root == nil {
		return nil
	}
	c.root.walk(func(n *node) {
		if n.el.dismiss != nil && c.live(n) && (top == nil || n.el.raise || !top.el.raise) {
			top = n
		}
	})
	return top
}

func (c *Core) hitTest(x, y float64) *node {
	x, y = x*c.env.Scale, y*c.env.Scale
	for i := len(c.pointer.hits) - 1; i >= 0; i-- {
		if h := &c.pointer.hits[i]; h.rect.Contains(x, y) && c.live(h.n) {
			return h.n
		}
	}
	return nil
}

// target is what the pointer can reach: nothing behind an open dialog or menu.
func (c *Core) target(x, y float64) *node {
	n := c.hitTest(x, y)
	if s := c.surface(); s != nil && !within(n, s) {
		return nil
	}
	return n
}

func (c *Core) rehover() {
	p := &c.pointer
	var top *node
	if p.inside {
		top = c.target(p.x, p.y)
	}
	if p.drag != nil {
		top = p.drag // a drag keeps its element lit
	}
	var over []*node
	for n := top; n != nil; n = n.parent {
		over = append(over, n)
	}
	was := p.over
	p.over = over
	for _, n := range was {
		if !contains(over, n) {
			n.hover.Retarget(c.now, 0, c.fadeCurve(motion.Snappy), motion.ColorEps)
			if n.el.onHover != nil && c.live(n) {
				c.do(func(tx *Tx) { n.el.onHover(false, tx) })
			}
		}
	}
	for _, n := range over {
		if !contains(was, n) && !n.isDisabled() {
			n.hover.Retarget(c.now, 1, c.fadeCurve(motion.Instant), motion.ColorEps)
			if n.el.onHover != nil {
				c.do(func(tx *Tx) { n.el.onHover(true, tx) })
			}
		}
	}
}

func contains(l []*node, n *node) bool {
	for _, m := range l {
		if m == n {
			return true
		}
	}
	return false
}

// CursorShape is the shape the pointer should have.
func (c *Core) CursorShape() Cursor {
	for _, n := range c.pointer.over {
		if n.el.cursor != CursorAuto {
			return n.el.cursor
		}
		if n.el.input != nil {
			return CursorText
		}
	}
	return CursorArrow
}

// PointerMove moves the pointer to (x, y) in window points.
func (c *Core) PointerMove(x, y float64) {
	c.refresh()
	p := &c.pointer
	p.x, p.y, p.inside = x, y, true
	if p.drag != nil {
		c.sendDrag(DragMove)
	} else if p.selects != nil && c.live(p.selects) {
		c.selectTo(p.selects, x, y, true)
	}
	c.rehover()
}

// PointerLeave tells the runtime the pointer left the window.
func (c *Core) PointerLeave() {
	c.pointer.inside = false
	c.rehover()
}

func (c *Core) sendDrag(phase DragPhase) {
	p := &c.pointer
	n := p.drag
	if !c.live(n) {
		p.drag = nil
		return
	}
	r := c.drawn(n)
	d := &Drag{Phase: phase, X: p.x - r.X0, Y: p.y - r.Y0, DX: p.x - p.x0, DY: p.y - p.y0,
		W: r.X1 - r.X0, H: r.Y1 - r.Y0, Mods: p.mods, Data: p.data}
	c.do(func(tx *Tx) {
		if phase == DragMove {
			tx.Instant()
		}
		n.el.onDrag(d, tx)
	})
	p.data = d.Data
}

// PointerDown presses the primary button at (x, y).
func (c *Core) PointerDown(x, y float64) { c.PointerDownMods(x, y, Mods{}) }

// PointerDownMods is [Core.PointerDown] with modifier keys held.
func (c *Core) PointerDownMods(x, y float64, mods Mods) {
	c.PointerMove(x, y)
	c.refresh()
	p := &c.pointer
	p.x0, p.y0, p.mods, p.data = x, y, mods, nil
	if c.wall-p.clickAt < 0.4 && math.Hypot(x-p.clickPos[0], y-p.clickPos[1]) < 4 {
		p.clicks++
	} else {
		p.clicks = 1
	}
	p.clickAt, p.clickPos = c.wall, [2]float64{x, y}

	n := c.target(x, y)
	if s := c.surface(); s != nil && (n == nil || (n == s && s.el.dismiss.modal && !c.drawn(s).Contains(x, y))) {
		if s.el.dismiss.outside {
			c.do(s.el.dismiss.fn)
		}
		return
	}
	if n == nil || n.isDisabled() {
		c.setFocus(nil, false)
		return
	}
	if field := n.nearest(func(e *El) bool { return e.input != nil }); field != nil {
		c.setFocus(field, true)
		c.pressField(field, x, y, p.clicks, mods.Shift)
		p.selects = field
		return
	}
	c.setFocus(n.nearest(func(e *El) bool { return e.focusable }), false)
	press := n.nearest(func(e *El) bool { return e.onPress != nil })
	drag := n.nearest(func(e *El) bool { return e.onDrag != nil })
	if press != nil && drag != nil {
		if within(press, drag) && press != drag {
			drag = nil // the inner control wins
		} else {
			press = nil
		}
	}
	if press != nil {
		p.pressed = press
	}
	for m := n; m != nil; m = m.parent {
		if m.el.press.A > 0 {
			m.press.Retarget(c.now, 1, c.fadeCurve(motion.Instant), motion.ColorEps)
			if p.pressed == nil {
				p.pressed = m
			}
		}
		if m == press {
			break
		}
	}
	if drag != nil {
		p.drag = drag
		c.sendDrag(DragStart)
	}
}

// PointerUp releases the primary button.
func (c *Core) PointerUp(x, y float64) {
	c.PointerMove(x, y)
	c.refresh()
	p := &c.pointer
	p.selects = nil
	if p.drag != nil {
		c.sendDrag(DragEnd)
		p.drag, p.data = nil, nil
	}
	n := p.pressed
	c.release()
	if c.live(n) && n.el.onPress != nil && !n.isDisabled() && within(c.target(x, y), n) {
		c.do(n.el.onPress)
	}
	c.rehover()
}

func (c *Core) release() {
	c.pointer.pressed = nil
	if c.root != nil {
		c.root.walk(func(n *node) {
			if n.press.Target() != 0 {
				n.press.Retarget(c.now, 0, c.fadeCurve(motion.Snappy), motion.ColorEps)
			}
		})
	}
}

// CancelPointer abandons a press or drag.
func (c *Core) CancelPointer() {
	if c.pointer.drag != nil {
		c.sendDrag(DragCancel)
	}
	c.pointer.drag, c.pointer.data, c.pointer.selects = nil, nil, nil
	c.release()
}

// Wheel scrolls whatever is under (x, y) by a distance in points, on a spring.
func (c *Core) Wheel(x, y, dx, dy float64) {
	c.PointerMove(x, y)
	c.refresh()
	c.pan(c.target(x, y), dx, dy, false)
}

// Scroll is [Core.Wheel] for a device whose own movement is already smooth, such as a trackpad.
func (c *Core) Scroll(x, y, dx, dy float64) {
	c.PointerMove(x, y)
	c.refresh()
	c.pan(c.target(x, y), dx, dy, true)
}

// pan scrolls the nearest viewport around n that has room to move.
func (c *Core) pan(n *node, dx, dy float64, direct bool) {
	for ; n != nil; n = n.parent {
		s := n.scroll
		if s == nil {
			continue
		}
		axis, d := 1, dy
		if n.el.scroll.Horizontal {
			axis = 0
			if d = dx; d == 0 && !direct {
				d = dy
			}
		}
		at := s.pos[axis].Target()
		if to := min(max(at+d, 0), s.max[axis]); to != at {
			c.scrollTo(n, axis, to)
			if direct {
				s.pos[axis].Snap(to)
			}
			return
		}
	}
}

func (c *Core) scrollTo(n *node, axis int, to float64) {
	s := n.scroll
	var curve motion.Curve = motion.Snappy
	if c.reduced {
		curve = nil
	}
	s.pos[axis].Retarget(c.now, to, curve, motion.PixelEps(c.env.Scale))
	s.stuck = to >= s.max[axis]-1
	s.bar.Retarget(c.now, 1, motion.Instant, motion.ColorEps)
	s.barOff = c.wall + 1
	// Rows a virtual list does not hold yet must be built.
	n.walk(func(m *node) {
		if m.el.virtual != nil {
			c.dirty = true
		}
	})
	c.animating = true
}

// reveal scrolls n's viewports so it shows.
func (c *Core) reveal(n *node) {
	for p := n.parent; p != nil; p = p.parent {
		if p.scroll == nil {
			continue
		}
		axis := 1
		size, view := n.lay.H, p.lay.H
		if p.el.scroll.Horizontal {
			axis, size, view = 0, n.lay.W, p.lay.W
		}
		nx, ny := n.origin()
		px, py := p.origin()
		at := [2]float64{nx - px, ny - py}[axis]
		const pad = 8
		pos := p.scroll.pos[axis].Target()
		to := pos
		if at-pad < 0 {
			to = pos + at - pad
		} else if at+size+pad > view {
			to = pos + min(at-pad, at+size+pad-view)
		}
		if to = min(max(to, 0), p.scroll.max[axis]); to != pos {
			c.scrollTo(p, axis, to)
		}
	}
}

func (c *Core) canFocus(n *node) bool {
	return c.live(n) && (n.el.focusable || n.el.input != nil) && !n.isDisabled()
}

func (c *Core) setFocus(n *node, visible bool) {
	was := c.focus
	if was != n {
		c.settle(was)
	}
	c.focus, c.focusVisible = n, visible
	c.caretFrom = c.wall
	if was == n {
		return
	}
	if was != nil && was.el.onFocus != nil && c.live(was) {
		c.do(func(tx *Tx) { was.el.onFocus(false, tx) })
	}
	if n != nil && n.el.onFocus != nil {
		c.do(func(tx *Tx) { n.el.onFocus(true, tx) })
	}
}

// fixFocus drops focus from elements that have gone and honours Tx.Focus.
func (c *Core) fixFocus() {
	if c.focus != nil && !c.canFocus(c.focus) {
		c.focus = nil
	}
	if c.wantFocus != "" {
		if n := c.lookup(c.wantFocus); n != nil {
			c.wantFocus = ""
			if !c.canFocus(n) { // the first control inside
				inner := n
				n = nil
				inner.walk(func(m *node) {
					if n == nil && c.canFocus(m) {
						n = m
					}
				})
			}
			if n != nil {
				c.setFocus(n, true)
				c.reveal(n)
			}
		}
	}
}

// Focused is the key path of the focused element, or "".
func (c *Core) Focused() string {
	if c.focus == nil {
		return ""
	}
	return c.focus.path
}

func (c *Core) moveFocus(back bool) {
	root := c.root
	if s := c.surface(); s != nil {
		root = s
	}
	var order []*node
	root.walk(func(n *node) {
		if c.canFocus(n) {
			order = append(order, n)
		}
	})
	if len(order) == 0 {
		return
	}
	at := -1
	for i, n := range order {
		if n == c.focus {
			at = i
		}
	}
	switch {
	case back && at <= 0:
		at = len(order) - 1
	case back:
		at--
	default:
		at = (at + 1) % len(order)
	}
	c.setFocus(order[at], true)
	if order[at].el.input != nil {
		order[at].el.input.edit.SelectAll()
	}
	c.reveal(order[at])
}

// Key routes a key press: the focused element and its ancestors, then dialogs and menus, the
// app's own handler, and last the built-in behaviour. It reports whether anything used it.
func (c *Core) Key(ev KeyEvent) bool {
	c.refresh()
	c.closeMenu()
	if ev.Key == "Escape" && (c.pointer.drag != nil || c.pointer.pressed != nil) {
		c.CancelPointer()
		return true
	}
	for n := c.focus; n != nil; n = n.parent {
		if n.el.onKey != nil && !n.isDisabled() && c.offer(n.el.onKey, ev) {
			return true
		}
	}
	if c.focus != nil && c.focus.el.input != nil && c.editKey(c.focus, ev) {
		return true
	}
	surface := c.surface()
	if ev.Key == "Escape" && surface != nil {
		c.do(surface.el.dismiss.fn)
		return true
	}
	if surface != nil && c.focus == nil {
		if surface.el.onKey != nil && c.offer(surface.el.onKey, ev) {
			return true
		}
	}
	if (surface == nil || !surface.el.dismiss.modal) && c.onKey != nil && c.offer(c.onKey, ev) {
		return true
	}
	switch ev.Key {
	case "Tab":
		c.moveFocus(ev.Mods.Shift)
	case "Escape":
		if c.focus == nil {
			return false
		}
		c.setFocus(nil, false)
	case " ", "Enter":
		n := c.focus
		if n == nil || n.el.onPress == nil || n.isDisabled() || ev.Mods.Cmd() || ev.Mods.Alt {
			return false
		}
		c.focusVisible = true
		c.do(n.el.onPress)
	case "PageUp", "PageDown", "Home", "End", "ArrowUp", "ArrowDown":
		if ev.Mods != (Mods{}) {
			return false
		}
		c.keyScroll(ev.Key)
	default:
		return false
	}
	return true
}

func (c *Core) offer(f func(KeyEvent, *Tx) bool, ev KeyEvent) bool {
	tx := &Tx{c: c}
	if !f(ev, tx) {
		return false
	}
	c.apply(tx)
	return true
}

func (c *Core) keyScroll(key string) {
	n := c.focus
	if n == nil && c.pointer.inside {
		n = c.target(c.pointer.x, c.pointer.y)
	}
	scrolls := func(m *node) bool {
		return m.scroll != nil && !m.el.scroll.Horizontal && m.scroll.max[1] > 0
	}
	for n != nil && !scrolls(n) {
		n = n.parent
	}
	if n == nil {
		c.root.walk(func(m *node) {
			if n == nil && scrolls(m) {
				n = m
			}
		})
	}
	if n == nil {
		return
	}
	at, page := n.scroll.pos[1].Target(), n.lay.H*0.9
	switch key {
	case "PageUp":
		at -= page
	case "PageDown":
		at += page
	case "Home":
		at = 0
	case "End":
		at = n.scroll.max[1]
	case "ArrowUp":
		at -= 40
	case "ArrowDown":
		at += 40
	}
	c.scrollTo(n, 1, min(max(at, 0), n.scroll.max[1]))
}

// TypeText types s into the focused field.
func (c *Core) TypeText(s string) {
	for _, r := range s {
		key := string(r)
		if r == '\n' {
			key = "Enter"
		}
		c.Key(KeyEvent{Key: key, Text: strings.TrimSuffix(string(r), "\n")})
	}
}
