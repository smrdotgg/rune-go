package text

import (
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/golang/freetype/truetype"
	hinting "golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// hinted returns a glyph's outline in pixels, y up, with heights moved by the font's own hinting
// program: letters line up on whole pixel rows, while widths and spacing stay as designed. It
// covers the bundled fonts; ok is false for the rest.
func (e *Engine) hinted(face *font.Face, id font.GID, size float64) (segs []ot.Segment, ok bool) {
	tt := e.fonts.programs[face]
	if tt == nil || size > 200 {
		return nil, false
	}
	defer func() {
		if recover() != nil { // a hinting program the interpreter cannot run
			segs, ok = nil, false
		}
	}()
	scale := fixed.Int26_6(size*64 + 0.5)
	var fit, plain truetype.GlyphBuf
	if fit.Load(tt, scale, truetype.Index(id), hinting.HintingFull) != nil ||
		plain.Load(tt, scale, truetype.Index(id), hinting.HintingNone) != nil || len(fit.Points) != len(plain.Points) {
		return nil, false
	}
	start := 0
	for _, end := range fit.Ends {
		segs = appendContour(segs, plain.Points[start:end], fit.Points[start:end])
		start = end
	}
	return segs, true
}

// appendContour turns TrueType points, x from xs and y from ys, into quadratic segments.
func appendContour(segs []ot.Segment, xs, ys []truetype.Point) []ot.Segment {
	n := len(xs)
	if n < 2 {
		return segs
	}
	at := func(i int) ot.SegmentPoint {
		return ot.SegmentPoint{X: float32(xs[i%n].X) / 64, Y: float32(ys[i%n].Y) / 64}
	}
	on := func(i int) bool { return xs[i%n].Flags&1 != 0 }
	mid := func(a, b ot.SegmentPoint) ot.SegmentPoint {
		return ot.SegmentPoint{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2}
	}
	// Start on the curve, inventing a point between two controls when there is none.
	first := 0
	for first < n && !on(first) {
		first++
	}
	from := at(first)
	if first == n {
		first, from = 0, mid(at(n-1), at(0))
		first-- // the walk below starts at first+1
	}
	add := func(op ot.SegmentOp, p ...ot.SegmentPoint) {
		s := ot.Segment{Op: op}
		copy(s.Args[:], p)
		segs = append(segs, s)
	}
	add(ot.SegmentOpMoveTo, from)
	var ctrl *ot.SegmentPoint
	for i := first + 1; i <= first+n; i++ {
		p := at(i)
		switch {
		case on(i) && ctrl != nil:
			add(ot.SegmentOpQuadTo, *ctrl, p)
			ctrl = nil
		case on(i):
			add(ot.SegmentOpLineTo, p)
		default:
			if ctrl != nil {
				add(ot.SegmentOpQuadTo, *ctrl, mid(*ctrl, p))
			}
			ctrl = &p
		}
	}
	if ctrl != nil {
		add(ot.SegmentOpQuadTo, *ctrl, from)
	}
	return segs
}
