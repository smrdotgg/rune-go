package ui

import (
	"math"
	"strings"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/layout"
	"github.com/smrdotgg/rune-go/motion"
	"github.com/smrdotgg/rune-go/raster"
	"github.com/smrdotgg/rune-go/text"
)

// Runtime drives an app's state and view without a window, as tests and headless tools do.
type Runtime[S any] struct {
	*Core
	State *S
}

// NewRuntime returns a runtime over state in a w × h point viewport.
func NewRuntime[S any](state *S, view func(*S, *Cx) *El, w, h float64, env Env) *Runtime[S] {
	if env.Scale <= 0 {
		env.Scale = 1
	}
	c := &Core{env: env, w: w, h: h, timeScale: 1, dirty: true, text: text.NewEngine(), byPath: map[string]*node{}}
	c.view = func(cx *Cx) *El { return view(state, cx) }
	return &Runtime[S]{c, state}
}

// Update runs f on the state as a handler would.
func (r *Runtime[S]) Update(f func(*S, *Tx)) { r.do(func(tx *Tx) { f(r.State, tx) }) }

// Core is the part of a runtime that does not depend on the state's type. It belongs to one
// goroutine; see [Handle] for reaching it from others.
type Core struct {
	env            Env
	w, h           float64
	view           func(*Cx) *El
	onKey          func(KeyEvent, *Tx) bool
	text           *text.Engine
	root           *node
	byPath         map[string]*node
	now, wall      float64 // the animation clock, scaled by timeScale, and the real one
	timeScale      float64
	reduced        bool
	dirty, resized bool
	pendInstant    *bool
	pendMotion     *motion.Spring
	pendTint       *motion.Spring
	mounted        bool
	timers         []timer
	ring           Ring
	host           hostState
	ops            []raster.Op
	raised         []raisedNode
	images         map[imageKey]*raster.Pixels
	pointer        pointerState
	focus          *node
	focusVisible   bool
	wantFocus      string
	wantReveal     string
	caretFrom      float64 // when the caret last moved, so it stays lit while typing
	animating      bool
	insets         [4]float64 // see setInsets
	inputEpoch     int        // see window.Input
	touch          touchState
	menu           editMenu
}

type hostState struct {
	quit                  bool
	title                 *string
	maximized, fullScreen bool
	wantMax, wantFull     *bool
	clipboard             string
	copyOut               func(string)
	pasteIn               func() string
}

func (h *hostState) setClipboard(s string) {
	h.clipboard = s
	if h.copyOut != nil {
		h.copyOut(s)
	}
}

func (h *hostState) getClipboard() string {
	if h.pasteIn != nil {
		return h.pasteIn()
	}
	return h.clipboard
}

type timer struct {
	at float64
	f  func(*Tx)
}

type colorTrack [4]motion.Track

func (t *colorTrack) at(now float64) color.Color {
	return color.FromLanes([4]float64{t[0].Value(now), t[1].Value(now), t[2].Value(now), t[3].Value(now)})
}

func (t *colorTrack) moving(now float64) bool {
	return t[0].Moving(now) || t[1].Moving(now) || t[2].Moving(now) || t[3].Moving(now)
}

type shadowTrack struct {
	y, blur, spread motion.Track
	color           colorTrack
}

type scrollState struct {
	pos    [2]motion.Track
	max    [2]float64
	bar    motion.Track
	barOff float64 // when the scroll bar fades
	stuck  bool    // following the end under StickBottom
}

// node is a retained element: what the view last said about it and where its motion is.
type node struct {
	id, path string
	el       *El
	parent   *node
	kids     []*node
	lay      layout.Node
	para     *text.Paragraph
	spring   motion.Spring

	edges                    [4]motion.Track // left, top, right, bottom in the parent's space
	fill, fill2, border, ink colorTrack
	radii                    [4]motion.Track
	borderW, opacity, scale  motion.Track
	offset                   [2]motion.Track
	hover, press, presence   motion.Track
	shadows                  []shadowTrack
	scroll                   *scrollState
	exiting                  bool
	placed                   bool
	seenW, seenH             float64
	rows                     [2]int // built for a virtual list
}

func (n *node) text() string {
	if n.el.text != nil {
		return n.el.text.s
	}
	return ""
}

func (c *Core) do(f func(*Tx)) {
	tx := &Tx{c: c}
	f(tx)
	c.apply(tx)
}

func (c *Core) apply(tx *Tx) {
	c.dirty = true
	if tx.instant != nil {
		c.pendInstant = tx.instant
	}
	if tx.motion != nil {
		c.pendMotion = tx.motion
	}
	if tx.tint != nil {
		c.pendTint = tx.tint
	}
}

// Resize changes the viewport. Layout follows at once, without springs.
func (c *Core) Resize(w, h, scale float64) {
	if w != c.w || h != c.h || scale != c.env.Scale {
		c.w, c.h, c.env.Scale = w, h, scale
		c.dirty, c.resized = true, true
		c.revealInput()
	}
}

// setInsets pads the root clear of system bars and keyboards, which its background still reaches
// under. The order is left, top, right, bottom.
func (c *Core) setInsets(in [4]float64) {
	if in != c.insets {
		c.insets = in
		c.dirty, c.resized = true, true
		c.revealInput()
	}
}

// revealInput keeps the field being typed in on screen when the room for it changes.
func (c *Core) revealInput() {
	if c.focus != nil && c.focus.el.input != nil {
		c.wantReveal = c.focus.path
	}
}

// Frame advances the clock by dt seconds, runs whatever is due and repaints.
func (c *Core) Frame(dt float64) {
	c.advance(dt)
	c.paintFrame()
}

func (c *Core) advance(dt float64) {
	c.wall += dt
	c.now += dt * c.timeScale
	due := c.timers
	c.timers = nil
	for _, t := range due {
		if t.at <= c.wall+1e-9 {
			c.do(t.f)
		} else {
			c.timers = append(c.timers, t)
		}
	}
}

func (c *Core) paintFrame() {
	c.flush()
	c.glide()
	c.flush()
	c.paint()
}

// flush brings the tree up to date with the state.
func (c *Core) flush() {
	// A layout callback may change state; let that settle, but never loop forever.
	for i := 0; c.dirty && i < 4; i++ {
		c.commit()
	}
}

// Animating reports whether the next frame would differ without further input.
func (c *Core) Animating() bool { return c.dirty || c.animating }

func (c *Core) nextTimer() (float64, bool) {
	at := math.Inf(1)
	for _, t := range c.timers {
		at = min(at, t.at)
	}
	if c.focus != nil && c.focus.el.input != nil {
		at = min(at, c.wall+caretPeriod-math.Mod(c.wall-c.caretFrom, caretPeriod)+1e-4)
	}
	if c.root != nil {
		c.root.walk(func(n *node) {
			if n.scroll != nil && n.scroll.bar.Target() > 0 {
				at = min(at, max(n.scroll.barOff, c.wall))
			}
		})
	}
	return max(at-c.wall, 0), !math.IsInf(at, 1)
}

func (n *node) walk(f func(*node)) {
	f(n)
	for _, k := range n.kids {
		k.walk(f)
	}
}

func (c *Core) commit() {
	c.dirty = false
	el := c.view(&Cx{c})
	if el == nil {
		el = Box()
	}
	if c.insets != ([4]float64{}) {
		inner := *el
		for i, d := range c.insets {
			inner.style.Pad[i] += d
		}
		el = &inner
	}
	instant := !c.mounted || c.resized
	if c.pendInstant != nil {
		instant = instant || *c.pendInstant
	}
	p := &commitPass{c: c, instant: instant, seen: map[string]*node{}}
	var old []*node
	if c.root != nil {
		old = []*node{c.root}
	}
	kids := p.sync(nil, old, []*El{el}, motion.Default)
	c.root = kids[0]
	c.byPath = p.seen

	c.buildLayout(c.root)
	c.root.lay.Compute(c.w, c.h)
	c.placeAnchored()
	p.settle(c.root, true)
	c.pendInstant, c.pendMotion, c.pendTint, c.resized, c.mounted = nil, nil, nil, false, true

	c.fixFocus()
	if c.wantReveal != "" {
		if n := c.lookup(c.wantReveal); n != nil {
			c.reveal(n)
		}
		c.wantReveal = ""
	}
	for _, n := range p.layouts {
		if n.lay.W != n.seenW || n.lay.H != n.seenH {
			n.seenW, n.seenH = n.lay.W, n.lay.H
			w, h := n.lay.W, n.lay.H
			c.do(func(tx *Tx) { n.el.onLayout(w, h, tx) })
		}
	}
	if c.pointer.inside {
		c.rehover()
	}
}

type commitPass struct {
	c       *Core
	instant bool
	seen    map[string]*node
	layouts []*node
}

// sync matches elements to the nodes that showed them before.
func (p *commitPass) sync(parent *node, old []*node, els []*El, spring motion.Spring) []*node {
	byID := make(map[string]*node, len(old))
	for _, n := range old {
		byID[n.id] = n
	}
	out := make([]*node, 0, len(els))
	used := make(map[string]bool, len(els))
	for i, el := range els {
		id := el.key
		if id == "" {
			id = "#" + itoa(i)
		}
		for used[id] { // duplicate keys still get distinct nodes
			id += "'"
		}
		used[id] = true
		n := byID[id]
		fresh := n == nil
		if fresh {
			n = &node{id: id, path: id}
			if parent != nil {
				n.path = parent.path + "/" + id
			}
			n.scale.Snap(1)
			n.presence.Snap(1)
		}
		entering := fresh && el.transition != nil && !p.instant && p.c.mounted && (parent == nil || parent.placed)
		if entering {
			n.presence.Snap(0)
		}
		if (entering || n.exiting) && el.transition != nil {
			n.presence.Retarget(p.c.now, 1, p.c.fadeCurve(el.transition.Enter), motion.ScaleEps)
		} else if n.exiting {
			n.presence.Snap(1)
		}
		n.exiting, n.parent, n.el = false, parent, el
		n.spring = spring
		if el.motion != nil {
			n.spring = *el.motion
		}
		if el.scroll != nil && n.scroll == nil {
			n.scroll = &scrollState{stuck: el.scroll.StickBottom}
		} else if el.scroll == nil {
			n.scroll = nil
		}
		if el.onLayout != nil {
			p.layouts = append(p.layouts, n)
		}
		p.seen[n.path] = n
		kids := el.children
		if el.virtual != nil {
			kids = p.c.virtualRows(n)
		}
		n.kids = p.sync(n, n.kids, kids, n.spring)
		out = append(out, n)
	}
	return p.keepExits(old, out, used)
}

// keepExits leaves removed elements with a transition in place until they have left.
func (p *commitPass) keepExits(old, out []*node, used map[string]bool) []*node {
	for i, n := range old {
		if used[n.id] {
			continue
		}
		t := n.el.transition
		if t == nil || p.instant && !n.exiting {
			continue
		}
		if !n.exiting {
			n.exiting = true
			n.presence.Retarget(p.c.now, 0, p.c.fadeCurve(t.Exit), motion.ScaleEps)
		}
		if !n.presence.Moving(p.c.now) {
			continue
		}
		at := 0
		for j := i - 1; j >= 0 && at == 0; j-- {
			for k, m := range out {
				if m == old[j] {
					at = k + 1
				}
			}
		}
		out = append(out[:at], append([]*node{n}, out[at:]...)...)
	}
	return out
}

func (c *Core) buildLayout(n *node) {
	n.lay = layout.Node{Style: n.el.style, Children: n.lay.Children[:0]}
	for _, k := range n.kids {
		if !k.exiting {
			c.buildLayout(k)
			n.lay.Children = append(n.lay.Children, &k.lay)
		}
	}
	e := n.el
	switch {
	case e.text != nil:
		n.lay.Measure = func(w float64) (float64, float64) {
			p := c.text.Layout(e.text.s, e.text.style, e.text.options(w), c.env.Scale)
			return p.W, p.H
		}
	case e.input != nil:
		n.lay.Measure = func(w float64) (float64, float64) { return c.measureInput(e.input, w) }
	case e.image != nil:
		b := e.image.Bounds()
		n.lay.Measure = func(float64) (float64, float64) { return float64(b.Dx()), float64(b.Dy()) }
	}
}

func (t *textSpec) options(w float64) text.Options {
	return text.Options{Width: w, Wrap: t.wrap, Truncate: t.truncate, MaxLines: t.maxLines}
}

// origin is where n's box lands in the window at the target state, including scrolling.
func (n *node) origin() (x, y float64) {
	for p := n; p != nil; p = p.parent {
		x, y = x+p.lay.X, y+p.lay.Y
		if q := p.parent; q != nil && q.scroll != nil {
			x, y = x-q.scroll.pos[0].Target(), y-q.scroll.pos[1].Target()
		}
	}
	return x, y
}

func (c *Core) placeAnchored() {
	for _, n := range c.byPath {
		a := n.el.anchor
		if a == nil || n.parent == nil {
			continue
		}
		at := c.lookup(a.key)
		if at == nil {
			continue
		}
		ax, ay := at.origin()
		aw, ah, w, h := at.lay.W, at.lay.H, n.lay.W, n.lay.H
		const margin = 8
		x, y := ax, ay
		if a.side == Below || a.side == Above {
			if a.end {
				x = ax + aw - w
			}
			below, above := ay+ah+a.gap, ay-a.gap-h
			y = below
			if (a.side == Above && above >= margin) || (a.side == Below && below+h > c.h-margin && above >= margin) {
				y = above
			}
		} else {
			if a.end {
				y = ay + ah - h
			}
			right, left := ax+aw+a.gap, ax-a.gap-w
			x = right
			if (a.side == LeftOf && left >= margin) || (a.side == RightOf && right+w > c.w-margin && left >= margin) {
				x = left
			}
		}
		x = max(min(x, c.w-margin-w), margin)
		y = max(min(y, c.h-margin-h), margin)
		px, py := n.parent.origin()
		n.lay.X, n.lay.Y = x-px, y-py
	}
}

// settle points every track at the new layout and style.
func (p *commitPass) settle(n *node, parentPlaced bool) {
	c, e := p.c, n.el
	snap := p.instant || !n.placed
	var space, tint motion.Curve
	if !snap {
		sp := n.spring
		if c.pendMotion != nil {
			sp = *c.pendMotion
		}
		tint = c.fadeCurve(sp)
		if c.pendTint != nil {
			tint = c.fadeCurve(*c.pendTint)
		}
		if !c.reduced && sp != motion.None {
			space = sp
		}
	}
	px := motion.PixelEps(c.env.Scale)
	l := &n.lay
	frame := [4]float64{l.X, l.Y, l.X + l.W, l.Y + l.H}
	if e.anchor != nil && c.pendMotion == nil {
		// A popover rides its anchor instead of trailing it.
		for i := range n.edges {
			n.edges[i].Snap(frame[i])
		}
	}
	for axis := range 2 {
		lo, hi := &n.edges[axis], &n.edges[axis+2]
		cl, ch := space, space
		if e.lead != nil && space != nil && c.pendMotion == nil {
			travel := frame[axis] + frame[axis+2] - lo.Target() - hi.Target()
			if travel > 0 {
				cl, ch = e.lead[1], e.lead[0]
			} else if travel < 0 {
				cl, ch = e.lead[0], e.lead[1]
			}
		}
		lo.Retarget(c.now, frame[axis], cl, px)
		hi.Retarget(c.now, frame[axis+2], ch, px)
		n.offset[axis].Retarget(c.now, e.offset[axis], space, px)
	}
	for i := range n.radii {
		n.radii[i].Retarget(c.now, e.radii[i], space, px)
	}
	n.borderW.Retarget(c.now, e.borderWidth, space, px)
	n.scale.Retarget(c.now, e.scale, space, motion.ScaleEps)
	n.opacity.Retarget(c.now, e.opacity, tint, motion.ColorEps)
	setColor := func(t *colorTrack, col color.Color) {
		for i, v := range col.Lanes() {
			t[i].Retarget(c.now, v, tint, motion.ColorEps)
		}
	}
	setColor(&n.fill, e.fill)
	setColor(&n.fill2, e.fill2)
	setColor(&n.border, e.border)
	switch {
	case e.text != nil:
		setColor(&n.ink, e.text.color)
		n.para = c.text.Layout(e.text.s, e.text.style, e.text.options(l.W-e.style.Pad[0]-e.style.Pad[2]), c.env.Scale)
	case e.path != nil:
		setColor(&n.ink, e.path.color)
	case e.input != nil:
		setColor(&n.ink, e.input.color)
	}
	if len(n.shadows) != len(e.shadows) {
		n.shadows = make([]shadowTrack, len(e.shadows))
	}
	for i := range e.shadows {
		s, t := &e.shadows[i], &n.shadows[i]
		t.y.Retarget(c.now, s.Y, space, px)
		t.blur.Retarget(c.now, s.Blur, space, px)
		t.spread.Retarget(c.now, s.Spread, space, px)
		setColor(&t.color, s.Color)
	}
	if n.scroll != nil {
		p.settleScroll(n)
	}
	first := !n.placed
	n.placed = true
	for _, k := range n.kids {
		if !k.exiting {
			p.settle(k, !first)
		}
	}
}

func (p *commitPass) settleScroll(n *node) {
	s, l := n.scroll, &n.lay
	s.max = [2]float64{0, max(l.ContentH-l.H, 0)}
	if n.el.scroll.Horizontal {
		s.max = [2]float64{max(l.ContentW-l.W, 0), 0}
	}
	for i := range s.pos {
		if t := s.pos[i].Target(); t > s.max[i] {
			s.pos[i].Retarget(p.c.now, s.max[i], nil, motion.Eps{})
		}
	}
	if n.el.scroll.StickBottom && s.stuck {
		axis := 1
		if n.el.scroll.Horizontal {
			axis = 0
		}
		s.pos[axis].Retarget(p.c.now, s.max[axis], nil, motion.Eps{})
	}
}

// fadeCurve is the curve for colour, opacity and presence.
func (c *Core) fadeCurve(s motion.Spring) motion.Curve {
	if s == motion.None {
		return nil
	}
	if c.reduced {
		return motion.ReducedFade
	}
	return s
}

// overscan is how many rows a virtual list keeps ready past each edge.
const overscan = 4

// virtualWindow is the rows of n in view: first where its viewport is now, then where it is going.
func (c *Core) virtualWindow(n *node) (now, to [2]int) {
	v := n.el.virtual
	height, y := c.h, 0.0
	at, going := 0.0, 0.0
	for p := n; p.parent != nil; p = p.parent {
		y += p.lay.Y
		if s := p.parent.scroll; s != nil {
			at, going = s.pos[1].Value(c.now)-y, s.pos[1].Target()-y
			if p.parent.lay.H > 0 {
				height = p.parent.lay.H
			}
			break
		}
	}
	rows := func(top float64) [2]int {
		first := min(max(int(top/v.rowH)-overscan, 0), v.n)
		return [2]int{first, max(min(int(math.Ceil((top+height)/v.rowH))+overscan, v.n), first)}
	}
	return rows(at), rows(going)
}

func (c *Core) virtualRows(n *node) []*El {
	v := n.el.virtual
	now, to := c.virtualWindow(n)
	n.rows = now
	var rows []*El
	for i := min(now[0], to[0]); i < max(now[1], to[1]); i++ {
		if (i < now[0] || i >= now[1]) && (i < to[0] || i >= to[1]) {
			i = max(now[0], to[0]) - 1 // skip what the scroll will fly past
			continue
		}
		row := v.build(i)
		if row == nil {
			continue
		}
		rows = append(rows, Box(row.Grow(1)).Key(v.key(i)).Absolute(0, float64(i)*v.rowH).WFull().H(v.rowH))
	}
	return rows
}

// glide asks for the rows that moving lists have reached.
func (c *Core) glide() {
	if c.root == nil || !c.animating || c.dirty {
		return
	}
	c.root.walk(func(n *node) {
		if n.el.virtual != nil && !n.exiting {
			if now, _ := c.virtualWindow(n); now != n.rows {
				c.dirty = true
			}
		}
	})
}

// lookup finds the node whose key path is key or ends in "/"+key, the first in tree order.
func (c *Core) lookup(key string) *node {
	if n := c.byPath[key]; n != nil {
		return n
	}
	if c.root == nil {
		return nil
	}
	var found *node
	c.root.walk(func(n *node) {
		if found == nil && !n.exiting && c.byPath[n.path] == n && (n.path == key || strings.HasSuffix(n.path, "/"+key)) {
			found = n
		}
	})
	return found
}

// Find returns the centre of an element in window points.
func (c *Core) Find(key string) (x, y float64, ok bool) {
	c.flush()
	n := c.lookup(key)
	if n == nil {
		return 0, 0, false
	}
	r := c.drawn(n)
	return (r.X0 + r.X1) / 2, (r.Y0 + r.Y1) / 2, true
}

// Presented returns where an element is drawn right now, in window points.
func (c *Core) Presented(key string) (x, y, w, h float64, ok bool) {
	n := c.lookup(key)
	if n == nil {
		return 0, 0, 0, 0, false
	}
	r := c.drawn(n)
	return r.X0, r.Y0, r.X1 - r.X0, r.Y1 - r.Y0, true
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}
