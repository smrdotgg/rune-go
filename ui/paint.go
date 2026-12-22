package ui

import (
	"image"
	"math"

	"golang.org/x/image/draw"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/motion"
	"github.com/smrdotgg/rune-go/raster"
	"github.com/smrdotgg/rune-go/text"
	"github.com/smrdotgg/rune-go/tok"
)

// xf maps points in an element's space to device pixels: p·k + (x, y). moving says an ancestor is
// in motion, so its contents must not snap to whole pixels.
type xf struct {
	k, x, y float64
	moving  bool
}

type raisedNode struct {
	n    *node
	t    xf
	fade float64
}

// hit is an element that can take the pointer, in paint order.
type hit struct {
	n    *node
	rect raster.Rect
}

type imageKey struct {
	img  image.Image
	w, h int
}

// place returns n's box in device pixels and the space its children draw in.
func (c *Core) place(n *node, t xf) (box raster.Rect, in xf) {
	now := c.now
	x0, y0 := n.edges[0].Value(now), n.edges[1].Value(now)
	x1, y1 := n.edges[2].Value(now), n.edges[3].Value(now)
	dx, dy, sc := n.offset[0].Value(now), n.offset[1].Value(now), n.scale.Value(now)
	if tr := n.el.transition; tr != nil && !c.reduced {
		gone := 1 - n.presence.Value(now)
		dx, dy = dx+tr.Offset[0]*gone, dy+tr.Offset[1]*gone
		sc *= 1 + (tr.Scale-1)*gone
	}
	k := t.k * sc
	w, h := max(x1-x0, 0), max(y1-y0, 0)
	in = xf{k: k, x: t.x + t.k*((x0+x1)/2+dx) - k*w/2, y: t.y + t.k*((y0+y1)/2+dy) - k*h/2}
	in.moving = t.moving || n.travelling(now)
	return raster.Rect{X0: in.x, Y0: in.y, X1: in.x + k*w, Y1: in.y + k*h}, in
}

func (n *node) travelling(now float64) bool {
	for i := range n.edges {
		if n.edges[i].Moving(now) {
			return true
		}
	}
	return n.offset[0].Moving(now) || n.offset[1].Moving(now) || n.scale.Moving(now) || n.presence.Moving(now)
}

func (n *node) moving(now float64) bool {
	if n.travelling(now) || n.fill.moving(now) || n.fill2.moving(now) || n.border.moving(now) || n.ink.moving(now) ||
		n.opacity.Moving(now) || n.borderW.Moving(now) || n.hover.Moving(now) || n.press.Moving(now) || n.radii[0].Moving(now) ||
		n.radii[1].Moving(now) || n.radii[2].Moving(now) || n.radii[3].Moving(now) {
		return true
	}
	for i := range n.shadows {
		s := &n.shadows[i]
		if s.y.Moving(now) || s.blur.Moving(now) || s.spread.Moving(now) || s.color.moving(now) {
			return true
		}
	}
	return n.scroll != nil && (n.scroll.pos[0].Moving(now) || n.scroll.pos[1].Moving(now) || n.scroll.bar.Moving(now))
}

// scrolled shifts t by a viewport's offset for its children.
func (c *Core) scrolled(n *node, t xf) xf {
	if s := n.scroll; s != nil {
		x, y := s.pos[0].Value(c.now)*t.k, s.pos[1].Value(c.now)*t.k
		if s.pos[0].Moving(c.now) || s.pos[1].Moving(c.now) {
			t.moving = true
		} else {
			x, y = math.Round(x), math.Round(y)
		}
		t.x, t.y = t.x-x, t.y-y
	}
	return t
}

// drawn is where n appears right now, in window points.
func (c *Core) drawn(n *node) raster.Rect {
	var at func(n *node) (raster.Rect, xf)
	at = func(n *node) (raster.Rect, xf) {
		t := xf{k: c.env.Scale}
		if n.parent != nil {
			_, t = at(n.parent)
			t = c.scrolled(n.parent, t)
		}
		return c.place(n, t)
	}
	r, _ := at(n)
	s := c.env.Scale
	return raster.Rect{X0: r.X0 / s, Y0: r.Y0 / s, X1: r.X1 / s, Y1: r.Y1 / s}
}

// paint rebuilds the display list and the hit list from the tracks at the current time.
func (c *Core) paint() {
	c.ops, c.pointer.hits, c.raised = c.ops[:0], c.pointer.hits[:0], c.raised[:0]
	c.animating = false
	if c.root == nil {
		return
	}
	c.prune(c.root)
	s := c.env.Scale
	view := raster.NewClip(nil, raster.Rect{X1: math.Round(c.w * s), Y1: math.Round(c.h * s)}, raster.Radii{}, [4]float64{})
	c.paintNode(c.root, xf{k: s}, view, false, 1)
	for i := 0; i < len(c.raised); i++ { // a raised element may hold others
		r := c.raised[i]
		c.paintNode(r.n, r.t, view, true, r.fade)
	}
	c.paintMenu(view)
}

func (c *Core) prune(n *node) {
	kept := n.kids[:0]
	for _, k := range n.kids {
		if k.exiting && !k.presence.Moving(c.now) {
			continue
		}
		c.prune(k)
		kept = append(kept, k)
	}
	clear(n.kids[len(kept):])
	n.kids = kept
}

func (c *Core) paintNode(n *node, t xf, clip *raster.Clip, raisedPass bool, fade float64) {
	if n.el.raise && !raisedPass {
		c.raised = append(c.raised, raisedNode{n, t, fade})
		return
	}
	e, now := n.el, c.now
	if n.moving(now) {
		c.animating = true
	}
	alpha := min(max(n.opacity.Value(now), 0), 1) * fade
	if e.transition != nil {
		p := min(max(n.presence.Value(now), 0), 1)
		alpha *= e.transition.Opacity + (1-e.transition.Opacity)*p
	}
	box, in := c.place(n, t)
	if alpha <= 0.001 {
		return
	}
	drawBox := box
	if !in.moving {
		drawBox = snap(box)
	}
	if !n.exiting && e.solid() {
		if r := box.Intersect(clip.Bounds()); !r.Empty() {
			c.pointer.hits = append(c.pointer.hits, hit{n, r})
		}
	}
	// A leaf wholly outside the clip draws nothing.
	if len(n.kids) == 0 && len(e.shadows) == 0 && box.Expand(4*in.k).Intersect(clip.Bounds()).Empty() {
		return
	}
	layer := -1
	if alpha < 0.999 {
		layer = len(c.ops)
		c.ops = append(c.ops, raster.Op{Kind: raster.PushLayer, Alpha: alpha})
	}

	radii := raster.Radii{}
	for i := range radii {
		radii[i] = max(n.radii[i].Value(now), 0) * in.k
	}
	c.paintBox(n, drawBox, radii, in, clip)

	inner := clip
	if e.clip {
		f := e.fade
		for i := range f {
			f[i] *= in.k
		}
		inner = raster.NewClip(clip, drawBox, radii, f)
	}
	switch {
	case e.text != nil:
		c.paintText(n, in, inner)
	case e.input != nil:
		c.paintInput(n, in, inner)
	case e.image != nil:
		c.paintImage(n, drawBox, radii, clip)
	case e.path != nil:
		c.paintPath(n, drawBox, clip)
	}
	kt := c.scrolled(n, in)
	for _, k := range n.kids {
		c.paintNode(k, kt, inner, false, 1)
	}
	if n.scroll != nil {
		c.paintScrollBar(n, drawBox, in, clip)
	}
	c.paintFocusRing(n, drawBox, radii, in, clip)
	if layer >= 0 {
		// Composite only what was drawn.
		area := raster.Rect{}
		for i := layer + 1; i < len(c.ops); i++ {
			if k := c.ops[i].Kind; k != raster.PushLayer && k != raster.PopLayer {
				area = area.Union(c.ops[i].Bounds())
			}
		}
		c.ops[layer].Clip = raster.NewClip(nil, area, raster.Radii{}, [4]float64{})
		c.ops = append(c.ops, raster.Op{Kind: raster.PopLayer})
	}
}

// solid reports whether the element takes the pointer rather than letting it through.
func (e *El) solid() bool {
	return e.fill.A > 0 || e.gradient || e.onPress != nil || e.onDrag != nil || e.onHover != nil || e.focusable ||
		e.hover.A > 0 || e.scroll != nil || e.text != nil || e.input != nil || e.image != nil || e.dismiss != nil ||
		e.cursor != CursorAuto
}

// snap rounds a box to whole pixels, never to nothing.
func snap(r raster.Rect) raster.Rect {
	s := raster.Rect{X0: math.Round(r.X0), Y0: math.Round(r.Y0), X1: math.Round(r.X1), Y1: math.Round(r.Y1)}
	if s.X1 <= s.X0 && r.X1 > r.X0 {
		s.X1 = s.X0 + 1
	}
	if s.Y1 <= s.Y0 && r.Y1 > r.Y0 {
		s.Y1 = s.Y0 + 1
	}
	return s
}

func (c *Core) paintBox(n *node, box raster.Rect, radii raster.Radii, t xf, clip *raster.Clip) {
	now, e := c.now, n.el
	fill := n.fill.at(now)
	for i := range n.shadows {
		s := &n.shadows[i]
		col := s.color.at(now)
		if col.A <= 0 {
			continue
		}
		spread, dy := s.spread.Value(now)*t.k, s.y.Value(now)*t.k
		op := raster.Op{Kind: raster.Shadow, Rect: box.Expand(spread), Fill: col, Sigma: max(s.blur.Value(now), 0) * t.k / 2, Clip: clip}
		op.Rect.Y0, op.Rect.Y1 = op.Rect.Y0+dy, op.Rect.Y1+dy
		for j, r := range radii {
			if r > 0 {
				op.Radii[j] = max(r+spread, 0)
			}
		}
		if fill.A > 0 || e.gradient {
			op.Hole, op.HoleRadii = box, radii
		}
		c.ops = append(c.ops, op)
	}
	main := raster.Op{Rect: box, Radii: radii, Fill: fill, Gradient: e.gradient, Fill2: n.fill2.at(now), Dir: e.gradientDir, Clip: clip}
	edge := raster.Op{Rect: box, Radii: radii, Border: n.border.at(now), BorderWidth: n.borderW.Value(now) * t.k, Clip: clip}
	if edge.BorderWidth > 0 && !n.borderW.Moving(now) {
		edge.BorderWidth = max(math.Round(edge.BorderWidth), 1)
	}
	washes := [2]color.Color{e.hover.Alpha(e.hover.A * n.hover.Value(now)), e.press.Alpha(e.press.A * n.press.Value(now))}
	if washes[0].A <= 0 && washes[1].A <= 0 {
		main.Border, main.BorderWidth = edge.Border, edge.BorderWidth
		edge.BorderWidth = 0
	}
	if main.Fill.A > 0 || main.Gradient || (main.BorderWidth > 0 && main.Border.A > 0) {
		c.ops = append(c.ops, main)
	}
	for _, w := range washes {
		if w.A > 0.0005 {
			c.ops = append(c.ops, raster.Op{Rect: box, Radii: radii, Fill: w, Clip: clip})
		}
	}
	if edge.BorderWidth > 0 && edge.Border.A > 0 {
		c.ops = append(c.ops, edge)
	}
}

func (c *Core) paintFocusRing(n *node, box raster.Rect, radii raster.Radii, t xf, clip *raster.Clip) {
	if c.focus != n || !c.focusVisible || n.el.noFocusRing || n.exiting {
		return
	}
	r := c.ring
	if n.el.focusRing != nil {
		r = *n.el.focusRing
	} else if r.Width == 0 {
		r = Ring{Width: 3, Color: tok.Accent(0, c.env.SystemDark).Alpha(0.55)}
	}
	out := (r.Offset + r.Width) * t.k
	op := raster.Op{Rect: box.Expand(out), Border: r.Color, BorderWidth: r.Width * t.k, Clip: clip}
	for i := range radii {
		op.Radii[i] = radii[i] + out
	}
	c.ops = append(c.ops, op)
}

// glyphRun draws lines of p with the paragraph's origin at t.
func (c *Core) glyphRun(p *text.Paragraph, t xf, shift func(*text.Line) float64, ink color.Color, clip *raster.Clip) {
	if ink.A <= 0 {
		return
	}
	size := p.Style.Size * t.k
	view := clip.Bounds()
	for i := range p.Lines {
		l := &p.Lines[i]
		top := t.y + l.Top*t.k
		if top > view.Y1 || top+2*p.Style.Line()*t.k < view.Y0 {
			continue
		}
		x0, base := t.x+shift(l)*t.k, t.y+l.Baseline*t.k
		if !t.moving {
			base = math.Round(base)
		}
		y := int(math.Round(base))
		op := raster.Op{Kind: raster.Glyphs, Fill: ink, Clip: clip, Glyphs: make([]raster.GlyphAt, 0, len(l.Glyphs))}
		for _, g := range l.Glyphs {
			m, px := c.text.Mask(g.Face, g.ID, size, x0+g.X*t.k, t.k == c.env.Scale)
			if m.W == 0 {
				continue
			}
			gy := y + int(math.Round(g.Y*t.k))
			op.Glyphs = append(op.Glyphs, raster.GlyphAt{Mask: m, X: px, Y: gy})
			op.Rect = op.Rect.Union(raster.Rect{X0: float64(px + m.X), Y0: float64(gy + m.Y), X1: float64(px + m.X + m.W), Y1: float64(gy + m.Y + m.H)})
		}
		if len(op.Glyphs) > 0 {
			c.ops = append(c.ops, op)
		}
	}
}

func (c *Core) paintText(n *node, t xf, clip *raster.Clip) {
	if n.para == nil {
		return
	}
	pad := n.el.style.Pad
	room := n.edges[2].Value(c.now) - n.edges[0].Value(c.now) - pad[0] - pad[2]
	t.x, t.y = t.x+pad[0]*t.k, t.y+pad[1]*t.k
	align := n.el.text.align
	c.glyphRun(n.para, t, func(l *text.Line) float64 { return align.shift(room - l.Width) }, n.ink.at(c.now), clip)
}

func (a TextAlign) shift(room float64) float64 {
	switch a {
	case AlignCenter:
		return room / 2
	case AlignEnd:
		return room
	}
	return 0
}

func (c *Core) paintImage(n *node, box raster.Rect, radii raster.Radii, clip *raster.Clip) {
	w, h := int(math.Ceil(box.X1-box.X0)), int(math.Ceil(box.Y1-box.Y0))
	if w <= 0 || h <= 0 {
		return
	}
	src := n.el.image
	b := src.Bounds()
	key := imageKey{src, min(w, b.Dx()), min(h, b.Dy())} // the rasterizer scales up
	px := c.images[key]
	if px == nil {
		dst := image.NewRGBA(image.Rect(0, 0, key.w, key.h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
		px = &raster.Pixels{W: key.w, H: key.h, Pix: dst.Pix}
		if c.images == nil || len(c.images) >= 256 {
			c.images = map[imageKey]*raster.Pixels{}
		}
		c.images[key] = px
	}
	c.ops = append(c.ops, raster.Op{Kind: raster.Image, Rect: box, Radii: radii, Image: px, Clip: clip})
}

func (c *Core) paintPath(n *node, box raster.Rect, clip *raster.Clip) {
	p := n.el.path
	m := c.text.PathMask(p.d, (box.X1-box.X0)/p.viewBox)
	ink := n.ink.at(c.now)
	if m.W == 0 || ink.A <= 0 {
		return
	}
	x, y := int(math.Round(box.X0)), int(math.Round(box.Y0))
	c.ops = append(c.ops, raster.Op{Kind: raster.Glyphs, Fill: ink, Clip: clip, Glyphs: []raster.GlyphAt{{Mask: m, X: x, Y: y}},
		Rect: raster.Rect{X0: float64(x + m.X), Y0: float64(y + m.Y), X1: float64(x + m.X + m.W), Y1: float64(y + m.Y + m.H)}})
}

func (c *Core) paintScrollBar(n *node, box raster.Rect, t xf, clip *raster.Clip) {
	s := n.scroll
	if s.bar.Target() > 0 && c.wall >= s.barOff {
		s.bar.Retarget(c.now, 0, motion.Calm, motion.ColorEps)
		c.animating = true
	}
	a := s.bar.Value(c.now)
	axis := 1
	if n.el.scroll.Horizontal {
		axis = 0
	}
	if a <= 0.01 || s.max[axis] <= 0 {
		return
	}
	lo, hi := box.Y0, box.Y1
	if axis == 0 {
		lo, hi = box.X0, box.X1
	}
	inset, thick := 3*t.k, 6*t.k
	track := hi - lo - 2*inset
	view := hi - lo
	length := max(track*view/(view+s.max[axis]*t.k), 24*t.k)
	at := lo + inset + (track-length)*min(max(s.pos[axis].Value(c.now)/s.max[axis], 0), 1)
	r := raster.Rect{X0: box.X1 - inset - thick, X1: box.X1 - inset, Y0: at, Y1: at + length}
	if axis == 0 {
		r = raster.Rect{Y0: box.Y1 - inset - thick, Y1: box.Y1 - inset, X0: at, X1: at + length}
	}
	rad := thick / 2
	c.ops = append(c.ops, raster.Op{Rect: r, Radii: raster.Radii{rad, rad, rad, rad}, Fill: color.OKLCHA(0.6, 0, 0, 0.55*a), Clip: clip})
}

// Render rasterizes the last frame.
func (c *Core) Render() *image.RGBA {
	w, h := int(math.Round(c.w*c.env.Scale)), int(math.Round(c.h*c.env.Scale))
	px := raster.New(w, h)
	raster.Paint(px, c.ops, raster.Rect{X1: float64(w), Y1: float64(h)})
	return &image.RGBA{Pix: px.Pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
}
