// Package layout is a flexbox engine with Rune's defaults: every box is a flex container, sizes
// include padding, and items do not shrink unless asked to.
package layout

import "math"

// Unit says how to read a [Dim].
type Unit uint8

const (
	Auto Unit = iota
	Points
	Fraction
)

// Dim is a length: automatic, in points, or a fraction of the parent's content box.
type Dim struct {
	Unit Unit
	V    float64
}

// Pt is a length in points.
func Pt(v float64) Dim { return Dim{Points, v} }

// Frac is a fraction of the parent.
func Frac(v float64) Dim { return Dim{Fraction, v} }

// Align places items on the cross axis.
type Align uint8

const (
	AlignAuto Align = iota // inherit the container's alignment; stretch for a container
	Stretch
	Start
	Center
	End
)

// Justify distributes items on the main axis.
type Justify uint8

const (
	JustifyStart Justify = iota
	JustifyCenter
	JustifyEnd
	Between
	Around
	Evenly
)

// Sides indexes insets, padding and margins.
const (
	Left = iota
	Top
	Right
	Bottom
)

// Style is a box's layout input.
type Style struct {
	Column                 bool
	W, H                   Dim
	MinW, MinH, MaxW, MaxH Dim
	Basis                  Dim
	Grow, Shrink           float64
	Pad, Margin            [4]float64
	Gap                    float64
	Items, Self            Align
	Justify                Justify
	Wrap                   bool
	// Absolute takes the box out of flow, placed by Inset from its parent's edges.
	Absolute bool
	Inset    [4]Dim
	// Scroll lets children overflow and drops the automatic minimum size.
	Scroll bool
	// Truncates drops the automatic minimum size without scrolling.
	Truncates bool
}

// Node is a box. Set Style, Children and Measure, call [Node.Compute], then read the frame.
type Node struct {
	Style    Style
	Children []*Node
	// Measure sizes a leaf's content for an available width, which may be +Inf.
	Measure func(availW float64) (w, h float64)

	// Frame relative to the parent's border box.
	X, Y, W, H float64
	// Extent of the children, including padding.
	ContentW, ContentH float64

	cache []cached
}

type cached struct{ kw, kh, aw, ah, pw, ph, w, h float64 }

var (
	inf  = math.Inf(1)
	none = math.NaN()
)

func known(x float64) bool { return !math.IsNaN(x) }

// Compute lays the tree out in a w × h viewport.
func (n *Node) Compute(w, h float64) {
	n.reset()
	n.X, n.Y = 0, 0
	n.place(w, h)
}

func (n *Node) reset() {
	n.cache = n.cache[:0]
	for _, c := range n.Children {
		c.reset()
	}
}

func resolve(d Dim, parent float64) float64 {
	switch d.Unit {
	case Points:
		return d.V
	case Fraction:
		return d.V * parent // NaN when the parent's size is not known yet
	}
	return none
}

func clampTo(v float64, lo, hi Dim, parent float64) float64 {
	if m := resolve(hi, parent); known(m) {
		v = min(v, m)
	}
	if m := resolve(lo, parent); known(m) {
		v = max(v, m)
	}
	return v
}

func (n *Node) inFlow() []*Node {
	for i, c := range n.Children {
		if c.Style.Absolute {
			out := append([]*Node(nil), n.Children[:i]...)
			for _, c := range n.Children[i+1:] {
				if !c.Style.Absolute {
					out = append(out, c)
				}
			}
			return out
		}
	}
	return n.Children
}

// size measures the border box. kw/kh are sizes imposed by the parent (NaN if free), aw/ah the
// space on offer (+Inf for max-content, 0 for min-content), pw/ph the base for percentages.
func (n *Node) size(kw, kh, aw, ah, pw, ph float64) (float64, float64) {
	for _, c := range n.cache {
		if same(c.kw, kw) && same(c.kh, kh) && same(c.aw, aw) && same(c.ah, ah) && same(c.pw, pw) && same(c.ph, ph) {
			return c.w, c.h
		}
	}
	key := cached{kw: kw, kh: kh, aw: aw, ah: ah, pw: pw, ph: ph}
	s := &n.Style
	if !known(kw) {
		if kw = resolve(s.W, pw); known(kw) {
			kw = clampTo(kw, s.MinW, s.MaxW, pw)
		}
	}
	if !known(kh) {
		if kh = resolve(s.H, ph); known(kh) {
			kh = clampTo(kh, s.MinH, s.MaxH, ph)
		}
	}
	if m := resolve(s.MaxW, pw); known(m) {
		aw = min(aw, m)
	}
	w, h := kw, kh
	if !known(w) || !known(h) {
		if n.Measure != nil {
			w, h = n.measureLeaf(kw, kh, aw)
		} else {
			w, h = n.flex(kw, kh, aw, ah, false)
		}
	}
	if !known(kw) {
		w = max(clampTo(w, s.MinW, s.MaxW, pw), s.Pad[Left]+s.Pad[Right])
	}
	if !known(kh) {
		h = max(clampTo(h, s.MinH, s.MaxH, ph), s.Pad[Top]+s.Pad[Bottom])
	}
	key.w, key.h = w, h
	n.cache = append(n.cache, key)
	return w, h
}

func same(a, b float64) bool { return a == b || (a != a && b != b) }

func (n *Node) measureLeaf(kw, kh, aw float64) (float64, float64) {
	p := n.Style.Pad
	avail := aw
	if known(kw) {
		avail = kw
	}
	w, h := n.Measure(max(avail-p[Left]-p[Right], 0))
	w, h = w+p[Left]+p[Right], h+p[Top]+p[Bottom]
	if known(kw) {
		w = kw
	}
	if known(kh) {
		h = kh
	}
	return w, h
}

// place fixes the border box at w × h and lays out the children.
func (n *Node) place(w, h float64) {
	n.W, n.H = w, h
	n.ContentW, n.ContentH = w, h
	if len(n.Children) > 0 {
		n.flex(w, h, w, h, true)
	}
}

type item struct {
	n                    *Node
	main, cross          float64 // border-box sizes
	base, hypo           float64
	minMain, maxMain     float64
	mStart, mEnd, cS, cE float64 // margins
	frozen               bool
	align                Align
}

// flex runs the algorithm on in-flow children and returns the border box. With perform it also
// assigns every child's frame; kw and kh are then both known.
func (n *Node) flex(kw, kh, aw, ah float64, perform bool) (float64, float64) {
	s := &n.Style
	col := s.Column
	padW, padH := s.Pad[Left]+s.Pad[Right], s.Pad[Top]+s.Pad[Bottom]
	innerW, innerH := max(kw-padW, 0), max(kh-padH, 0) // NaN stays NaN
	if !known(kw) {
		innerW = none
	}
	if !known(kh) {
		innerH = none
	}
	availW, availH := innerW, innerH
	if !known(availW) {
		availW = max(aw-padW, 0)
	}
	if !known(availH) {
		availH = max(ah-padH, 0)
	}
	innerMain, innerCross, availMain := innerW, innerH, availW
	if col {
		innerMain, innerCross, availMain = innerH, innerW, availH
	}

	kids := n.inFlow()
	items := make([]item, len(kids))
	for i, c := range kids {
		items[i] = n.newItem(c, innerW, innerH, availW, availH)
	}

	// Lines.
	lines := [][]item{items}
	if s.Wrap && !math.IsInf(availMain, 1) {
		lines = lines[:0]
		start, used := 0, 0.0
		for i := range items {
			need := items[i].hypo + items[i].mStart + items[i].mEnd
			if i > start {
				need += s.Gap
			}
			if i > start && used+need > availMain+1e-6 {
				lines = append(lines, items[start:i])
				start, used, need = i, 0, need-s.Gap
			}
			used += need
		}
		lines = append(lines, items[start:])
	}

	mainSize := innerMain
	if !known(mainSize) {
		mainSize = 0
		for _, l := range lines {
			mainSize = max(mainSize, outer(l, s.Gap, func(it *item) float64 { return it.hypo }))
		}
	}
	// A max-content container that hits its own limit still flexes its items into it.
	lineMain := mainSize
	if known(innerMain) || s.Wrap {
		lineMain = mainSize
	} else {
		lo, hi, ps := s.MinW, s.MaxW, padW
		if col {
			lo, hi, ps = s.MinH, s.MaxH, padH
		}
		lineMain = max(clampTo(mainSize+ps, lo, hi, none)-ps, 0)
		if !col && !math.IsInf(availMain, 1) && availMain > 0 {
			lineMain = min(lineMain, max(availMain, 0))
		}
	}

	crossTotal := 0.0
	lineCross := make([]float64, len(lines))
	for li, l := range lines {
		flexLine(l, lineMain, s.Gap)
		for i := range l {
			it := &l[i]
			stretch := it.align == Stretch && known(innerCross) && len(lines) == 1
			it.cross = it.crossSize(col, stretch, innerCross, innerW, innerH, availW, availH)
			lineCross[li] = max(lineCross[li], it.cross+it.cS+it.cE)
		}
		crossTotal += lineCross[li]
	}
	crossTotal += s.Gap * float64(len(lines)-1)
	if len(lines) == 1 && known(innerCross) {
		lineCross[0], crossTotal = innerCross, innerCross
	}

	outW, outH := mainSize+padW, crossTotal+padH
	if col {
		outW, outH = crossTotal+padW, mainSize+padH
	}
	if known(kw) {
		outW = kw
	}
	if known(kh) {
		outH = kh
	}
	if !perform {
		return outW, outH
	}

	n.ContentW, n.ContentH = s.Pad[Left], s.Pad[Top]
	crossAt := s.Pad[Top]
	mainPad := s.Pad[Left]
	if col {
		crossAt, mainPad = s.Pad[Left], s.Pad[Top]
	}
	for li, l := range lines {
		free := mainSize - outer(l, s.Gap, func(it *item) float64 { return it.main })
		lead, between := distribute(s.Justify, free, len(l))
		at := mainPad + lead
		for i := range l {
			it := &l[i]
			c := it.n
			at += it.mStart
			cross := it.cross
			room := lineCross[li] - cross - it.cS - it.cE
			off := it.cS
			switch it.align {
			case Center:
				off += room / 2
			case End:
				off += room
			case Stretch:
				if it.stretches(col) {
					cross = clampCross(c, col, lineCross[li]-it.cS-it.cE, innerW, innerH)
				}
			}
			if col {
				c.X, c.Y = crossAt+off, at
				c.place(cross, it.main)
			} else {
				c.X, c.Y = at, crossAt+off
				c.place(it.main, cross)
			}
			n.ContentW = max(n.ContentW, c.X+c.W+c.Style.Margin[Right])
			n.ContentH = max(n.ContentH, c.Y+c.H+c.Style.Margin[Bottom])
			at += it.main + it.mEnd + s.Gap + between
		}
		crossAt += lineCross[li] + s.Gap
	}
	n.ContentW += s.Pad[Right]
	n.ContentH += s.Pad[Bottom]
	n.ContentW, n.ContentH = max(n.ContentW, n.W), max(n.ContentH, n.H)
	for _, c := range n.Children {
		if c.Style.Absolute {
			n.placeAbsolute(c)
		}
	}
	return outW, outH
}

func (n *Node) newItem(c *Node, innerW, innerH, availW, availH float64) item {
	cs := &c.Style
	col := n.Style.Column
	it := item{n: c, align: cs.Self}
	if it.align == AlignAuto {
		it.align = n.Style.Items
	}
	if it.align == AlignAuto {
		it.align = Stretch
	}
	m := cs.Margin
	it.mStart, it.mEnd, it.cS, it.cE = m[Left], m[Right], m[Top], m[Bottom]
	size, lo, hi, inner := cs.W, cs.MinW, cs.MaxW, innerW
	pads := cs.Pad[Left] + cs.Pad[Right]
	if col {
		it.mStart, it.mEnd, it.cS, it.cE = m[Top], m[Bottom], m[Left], m[Right]
		size, lo, hi, inner = cs.H, cs.MinH, cs.MaxH, innerH
		pads = cs.Pad[Top] + cs.Pad[Bottom]
	}
	// The cross size the item will get, which decides how its content wraps.
	kw, kh := none, none
	if col {
		if it.align == Stretch && cs.W.Unit == Auto && known(innerW) {
			kw = clampCross(c, true, innerW-it.cS-it.cE, innerW, innerH)
		}
	} else if it.align == Stretch && cs.H.Unit == Auto && known(innerH) {
		kh = clampCross(c, false, innerH-it.cS-it.cE, innerW, innerH)
	}
	content := func(availMain float64) float64 {
		if col {
			_, h := c.size(kw, none, max(availW-it.cS-it.cE, 0), availMain, innerW, innerH)
			return h
		}
		w, _ := c.size(none, kh, availMain, availH, innerW, innerH)
		return w
	}
	specified := resolve(size, inner)
	basis := resolve(cs.Basis, inner)
	switch {
	case known(basis):
		it.base = max(basis, pads)
	case known(specified):
		it.base = specified
	default:
		it.base = content(inf)
	}
	it.maxMain = inf
	if v := resolve(hi, inner); known(v) {
		it.maxMain = v
	}
	if v := resolve(lo, inner); known(v) {
		it.minMain = v
	} else if lo.Unit == Auto && !cs.Scroll && !cs.Truncates && (cs.Shrink > 0 || known(basis)) {
		// Automatic minimum: never below the smallest size the content fits in.
		if it.minMain = content(0); known(specified) {
			it.minMain = min(it.minMain, specified)
		}
		it.minMain = min(it.minMain, it.maxMain)
	}
	it.minMain = max(it.minMain, 0)
	it.hypo = max(min(it.base, it.maxMain), it.minMain)
	it.main = it.hypo
	return it
}

func (it *item) stretches(col bool) bool {
	if it.align != Stretch {
		return false
	}
	if col {
		return it.n.Style.W.Unit == Auto
	}
	return it.n.Style.H.Unit == Auto
}

func (it *item) crossSize(col, definite bool, innerCross, innerW, innerH, availW, availH float64) float64 {
	c := it.n
	if definite && it.stretches(col) {
		return clampCross(c, col, innerCross-it.cS-it.cE, innerW, innerH)
	}
	if col {
		w, _ := c.size(none, it.main, max(availW-it.cS-it.cE, 0), it.main, innerW, innerH)
		return w
	}
	_, h := c.size(it.main, none, it.main, availH, innerW, innerH)
	return h
}

func clampCross(c *Node, col bool, v, innerW, innerH float64) float64 {
	if col {
		return max(clampTo(v, c.Style.MinW, c.Style.MaxW, innerW), 0)
	}
	return max(clampTo(v, c.Style.MinH, c.Style.MaxH, innerH), 0)
}

func outer(l []item, gap float64, size func(*item) float64) float64 {
	t := gap * float64(max(len(l)-1, 0))
	for i := range l {
		t += size(&l[i]) + l[i].mStart + l[i].mEnd
	}
	return t
}

// flexLine resolves flexible lengths (CSS Flexbox §9.7).
func flexLine(l []item, space, gap float64) {
	free := space - outer(l, gap, func(it *item) float64 { return it.hypo })
	grow := free > 0
	for i := range l {
		it := &l[i]
		f := it.n.Style.Shrink
		if grow {
			f = it.n.Style.Grow
		}
		it.frozen = f == 0 || (grow && it.base > it.hypo) || (!grow && it.base < it.hypo)
	}
	for range l {
		left := space - gap*float64(max(len(l)-1, 0))
		sum, scaled, open := 0.0, 0.0, 0
		for i := range l {
			it := &l[i]
			left -= it.mStart + it.mEnd
			if it.frozen {
				left -= it.main
				continue
			}
			open++
			left -= it.base
			if grow {
				sum += it.n.Style.Grow
			} else {
				sum += it.n.Style.Shrink
				scaled += it.n.Style.Shrink * it.base
			}
		}
		if open == 0 {
			return
		}
		if sum < 1 && grow {
			left *= sum
		}
		violation := 0.0
		for i := range l {
			it := &l[i]
			if it.frozen {
				continue
			}
			want := it.base
			if grow {
				want += left * it.n.Style.Grow / sum
			} else if scaled > 0 {
				want += left * it.n.Style.Shrink * it.base / scaled
			}
			it.main = max(min(want, it.maxMain), it.minMain)
			violation += it.main - want
		}
		for i := range l {
			it := &l[i]
			if it.frozen {
				continue
			}
			switch {
			case math.Abs(violation) < 1e-9:
				it.frozen = true
			case violation > 0:
				it.frozen = it.main <= it.minMain
			default:
				it.frozen = it.main >= it.maxMain
			}
		}
	}
}

func distribute(j Justify, free float64, n int) (lead, between float64) {
	if n == 0 {
		return 0, 0
	}
	switch j {
	case JustifyCenter:
		return free / 2, 0
	case JustifyEnd:
		return free, 0
	}
	if free <= 0 {
		return 0, 0
	}
	switch j {
	case Between:
		if n > 1 {
			return 0, free / float64(n-1)
		}
	case Around:
		return free / float64(n) / 2, free / float64(n)
	case Evenly:
		return free / float64(n+1), free / float64(n+1)
	}
	return 0, 0
}

func (n *Node) placeAbsolute(c *Node) {
	cs := &c.Style
	in := [4]float64{resolve(cs.Inset[Left], n.W), resolve(cs.Inset[Top], n.H), resolve(cs.Inset[Right], n.W), resolve(cs.Inset[Bottom], n.H)}
	m := cs.Margin
	kw, kh := none, none
	if known(in[Left]) && known(in[Right]) && cs.W.Unit == Auto {
		kw = max(n.W-in[Left]-in[Right]-m[Left]-m[Right], 0)
	}
	if known(in[Top]) && known(in[Bottom]) && cs.H.Unit == Auto {
		kh = max(n.H-in[Top]-in[Bottom]-m[Top]-m[Bottom], 0)
	}
	w, h := c.size(kw, kh, n.W, n.H, n.W, n.H)
	p := n.Style.Pad
	jx, jy := justifyAlign(n.Style.Justify), itemAlign(c, n)
	if n.Style.Column {
		jx, jy = jy, jx
	}
	c.X = pin(in[Left], in[Right], m[Left], m[Right], w, n.W, p[Left], p[Right], jx)
	c.Y = pin(in[Top], in[Bottom], m[Top], m[Bottom], h, n.H, p[Top], p[Bottom], jy)
	c.place(w, h)
}

func pin(lo, hi, mLo, mHi, size, parent, padLo, padHi float64, a Align) float64 {
	switch {
	case known(lo):
		return lo + mLo
	case known(hi):
		return parent - hi - mHi - size
	}
	room := parent - padLo - padHi - size - mLo - mHi
	switch a {
	case Center:
		return padLo + mLo + room/2
	case End:
		return padLo + mLo + room
	}
	return padLo + mLo
}

func justifyAlign(j Justify) Align {
	switch j {
	case JustifyCenter, Around, Evenly:
		return Center
	case JustifyEnd:
		return End
	}
	return Start
}

func itemAlign(c, parent *Node) Align {
	if c.Style.Self != AlignAuto {
		return c.Style.Self
	}
	return parent.Style.Items
}
