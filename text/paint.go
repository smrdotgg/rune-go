package text

import (
	"image"
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
)

// Colour glyphs whose parts are described by OpenType's COLR table: flat layers in its first
// version, and trees of gradients, transforms and blends in the second.

// affine maps (x, y) to (xx*x + xy*y + dx, yx*x + yy*y + dy).
type affine struct{ xx, yx, xy, yy, dx, dy float64 }

// then returns the map that applies n and after it m.
func (m affine) then(n affine) affine {
	return affine{m.xx*n.xx + m.xy*n.yx, m.yx*n.xx + m.yy*n.yx, m.xx*n.xy + m.xy*n.yy, m.yx*n.xy + m.yy*n.yy,
		m.xx*n.dx + m.xy*n.dy + m.dx, m.yx*n.dx + m.yy*n.dy + m.dy}
}

func (m affine) at(x, y float64) (float64, float64) {
	return m.xx*x + m.xy*y + m.dx, m.yx*x + m.yy*y + m.dy
}

func (m affine) inverse() (affine, bool) {
	d := m.xx*m.yy - m.xy*m.yx
	if math.Abs(d) < 1e-12 {
		return affine{}, false
	}
	n := affine{xx: m.yy / d, yx: -m.yx / d, xy: -m.xy / d, yy: m.xx / d}
	n.dx, n.dy = -(n.xx*m.dx + n.xy*m.dy), -(n.yx*m.dx + n.yy*m.dy)
	return n, true
}

func (m affine) around(x, y int16) affine {
	cx, cy := float64(x), float64(y)
	return affine{1, 0, 0, 1, cx, cy}.then(m).then(affine{1, 0, 0, 1, -cx, -cy})
}

func num(v tables.Fixed214) float64 { return float64(v) / (1 << 14) }

func scaling(x, y tables.Fixed214) affine { return affine{xx: num(x), yy: num(y)} }

func rotation(a tables.Fixed214) affine {
	sin, cos := math.Sincos(num(a) * math.Pi)
	return affine{cos, sin, -sin, cos, 0, 0}
}

func skewing(x, y tables.Fixed214) affine {
	return affine{1, math.Tan(num(y) * math.Pi), -math.Tan(num(x) * math.Pi), 1, 0, 0}
}

func moving(x, y int16) affine { return affine{1, 0, 0, 1, float64(x), float64(y)} }

// transform unwraps a paint that only moves another. Variable fonts get their default shape.
func transform(p tables.PaintTable) (inner tables.PaintTable, m affine, ok bool) {
	of := func(xx, yx, xy, yy, dx, dy tables.Float1616) affine {
		return affine{float64(xx), float64(yx), float64(xy), float64(yy), float64(dx), float64(dy)}
	}
	switch p := p.(type) {
	case tables.PaintTransform:
		t := p.Transform
		return p.Paint, of(t.Xx, t.Yx, t.Xy, t.Yy, t.Dx, t.Dy), true
	case tables.PaintVarTransform:
		t := p.Transform
		return p.Paint, of(t.Xx, t.Yx, t.Xy, t.Yy, t.Dx, t.Dy), true
	case tables.PaintTranslate:
		return p.Paint, moving(p.Dx, p.Dy), true
	case tables.PaintVarTranslate:
		return p.Paint, moving(p.Dx, p.Dy), true
	case tables.PaintScale:
		return p.Paint, scaling(p.ScaleX, p.ScaleY), true
	case tables.PaintVarScale:
		return p.Paint, scaling(p.ScaleX, p.ScaleY), true
	case tables.PaintScaleAroundCenter:
		return p.Paint, scaling(p.ScaleX, p.ScaleY).around(p.CenterX, p.CenterY), true
	case tables.PaintVarScaleAroundCenter:
		return p.Paint, scaling(p.ScaleX, p.ScaleY).around(p.CenterX, p.CenterY), true
	case tables.PaintScaleUniform:
		return p.Paint, scaling(p.Scale, p.Scale), true
	case tables.PaintVarScaleUniform:
		return p.Paint, scaling(p.Scale, p.Scale), true
	case tables.PaintScaleUniformAroundCenter:
		return p.Paint, scaling(p.Scale, p.Scale).around(p.CenterX, p.CenterY), true
	case tables.PaintVarScaleUniformAroundCenter:
		return p.Paint, scaling(p.Scale, p.Scale).around(p.CenterX, p.CenterY), true
	case tables.PaintRotate:
		return p.Paint, rotation(p.Angle), true
	case tables.PaintVarRotate:
		return p.Paint, rotation(p.Angle), true
	case tables.PaintRotateAroundCenter:
		return p.Paint, rotation(p.Angle).around(p.CenterX, p.CenterY), true
	case tables.PaintVarRotateAroundCenter:
		return p.Paint, rotation(p.Angle).around(p.CenterX, p.CenterY), true
	case tables.PaintSkew:
		return p.Paint, skewing(p.XSkewAngle, p.YSkewAngle), true
	case tables.PaintVarSkew:
		return p.Paint, skewing(p.XSkewAngle, p.YSkewAngle), true
	case tables.PaintSkewAroundCenter:
		return p.Paint, skewing(p.XSkewAngle, p.YSkewAngle).around(p.CenterX, p.CenterY), true
	case tables.PaintVarSkewAroundCenter:
		return p.Paint, skewing(p.XSkewAngle, p.YSkewAngle).around(p.CenterX, p.CenterY), true
	}
	return nil, affine{}, false
}

// ink is a premultiplied colour, 0 to 1.
type ink [4]float32

func (a ink) scale(k float32) ink { return ink{a[0] * k, a[1] * k, a[2] * k, a[3] * k} }

func (a ink) plus(b ink) ink { return ink{a[0] + b[0], a[1] + b[1], a[2] + b[2], a[3] + b[3]} }

// layer is a canvas in device pixels, y down.
type layer struct {
	image.Rectangle
	px []ink
}

func newLayer(r image.Rectangle) *layer { return &layer{r, make([]ink, r.Dx()*r.Dy())} }

type glyphPainter struct {
	face  *font.Face
	masks map[maskAt]*Mask
	left  int // how many more steps to take, against fonts that refer to themselves
}

type maskAt struct {
	id font.GID
	m  affine
}

// paintedGlyph draws a glyph described by a COLR table, or returns nil if the font has none.
func paintedGlyph(face *font.Face, id font.GID, k float64) *Mask {
	col, ok := face.GlyphDataColor(id)
	if !ok || len(face.CPAL) == 0 {
		return nil
	}
	g := &glyphPainter{face: face, masks: map[maskAt]*Mask{}, left: 20_000}
	m := affine{xx: k, yy: k}
	box := g.bounds(col.Paint, m, 0)
	if c, ok := face.COLR.ClipList.Search(tables.GlyphID(id)); ok {
		box = box.Intersect(clip(c, k))
	}
	if box.Empty() || box.Dx() > 2048 || box.Dy() > 2048 {
		return nil
	}
	dst := newLayer(box)
	g.paint(dst, col.Paint, m, 0)
	out := &Mask{X: box.Min.X, Y: box.Min.Y, W: box.Dx(), H: box.Dy(), RGBA: make([]uint8, len(dst.px)*4)}
	for i, c := range dst.px {
		for j, v := range c {
			out.RGBA[i*4+j] = uint8(min(max(v, 0), 1)*255 + 0.5)
		}
	}
	return out
}

func clip(c tables.ClipBox, k float64) image.Rectangle {
	of := func(x0, y0, x1, y1 int16) image.Rectangle {
		return image.Rect(int(math.Floor(float64(x0)*k)), int(math.Floor(-float64(y1)*k)), int(math.Ceil(float64(x1)*k)), int(math.Ceil(-float64(y0)*k)))
	}
	switch c := c.(type) {
	case tables.ClipBoxFormat1:
		return of(c.XMin, c.YMin, c.XMax, c.YMax)
	case tables.ClipBoxFormat2:
		return of(c.XMin, c.YMin, c.XMax, c.YMax)
	}
	return image.Rectangle{}
}

const maxDepth = 32

func (g *glyphPainter) spent(depth int) bool {
	g.left--
	return depth > maxDepth || g.left < 0
}

// layers returns what a paint is made of, if that is several others drawn in turn.
func (g *glyphPainter) layers(p tables.PaintTable) []tables.PaintTable {
	switch p := p.(type) {
	case tables.PaintColrLayersResolved:
		var out []tables.PaintTable
		for _, l := range p {
			out = append(out, tables.PaintGlyph{GlyphID: l.GlyphID, Paint: tables.PaintSolid{PaletteIndex: l.PaletteIndex, Alpha: 1 << 14}})
		}
		return out
	case tables.PaintColrLayers:
		out, _ := g.face.COLR.LayerList.Resolve(p)
		return out
	case tables.PaintColrGlyph:
		if c, ok := g.face.GlyphDataColor(font.GID(p.GlyphID)); ok {
			return []tables.PaintTable{c.Paint}
		}
	}
	return nil
}

func (g *glyphPainter) bounds(p tables.PaintTable, m affine, depth int) (r image.Rectangle) {
	if g.spent(depth) {
		return r
	}
	if inner, n, ok := transform(p); ok {
		return g.bounds(inner, m.then(n), depth+1)
	}
	switch p := p.(type) {
	case tables.PaintGlyph:
		s := g.shape(p.GlyphID, m)
		return image.Rect(s.X, s.Y, s.X+s.W, s.Y+s.H)
	case tables.PaintComposite:
		return g.bounds(p.SourcePaint, m, depth+1).Union(g.bounds(p.BackdropPaint, m, depth+1))
	}
	for _, l := range g.layers(p) {
		r = r.Union(g.bounds(l, m, depth+1))
	}
	return r
}

func (g *glyphPainter) shape(id tables.GlyphID, m affine) *Mask {
	key := maskAt{font.GID(id), m}
	if s := g.masks[key]; s != nil {
		return s
	}
	s := &Mask{}
	if out, ok := g.face.GlyphDataOutline(key.id); ok && len(out.Segments) > 0 {
		segs := append([]ot.Segment(nil), out.Segments...)
		for i := range segs {
			for j, a := range segs[i].ArgsSlice() {
				x, y := m.at(float64(a.X), float64(a.Y))
				segs[i].Args[j] = ot.SegmentPoint{X: float32(x), Y: float32(y)}
			}
		}
		s = fill(segs, 1, 0)
	}
	g.masks[key] = s
	return s
}

func (g *glyphPainter) paint(dst *layer, p tables.PaintTable, m affine, depth int) {
	if g.spent(depth) {
		return
	}
	if at := g.shader(p, m); at != nil {
		for i := range dst.px {
			s := at(dst.Min.X+i%dst.Dx(), dst.Min.Y+i/dst.Dx())
			dst.px[i] = s.plus(dst.px[i].scale(1 - s[3]))
		}
		return
	}
	if inner, n, ok := transform(p); ok {
		g.paint(dst, inner, m.then(n), depth+1)
		return
	}
	switch p := p.(type) {
	case tables.PaintGlyph:
		s := g.shape(p.GlyphID, m)
		box := image.Rect(s.X, s.Y, s.X+s.W, s.Y+s.H).Intersect(dst.Rectangle)
		at := g.shader(p.Paint, m)
		if at == nil && !box.Empty() {
			sub := newLayer(box)
			g.paint(sub, p.Paint, m, depth+1)
			at = func(x, y int) ink { return sub.px[(y-box.Min.Y)*box.Dx()+x-box.Min.X] }
		}
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				if a := s.Cover[(y-s.Y)*s.W+x-s.X]; a != 0 {
					c := at(x, y).scale(float32(a) / 255)
					d := &dst.px[(y-dst.Min.Y)*dst.Dx()+x-dst.Min.X]
					*d = c.plus(d.scale(1 - c[3]))
				}
			}
		}
		return
	case tables.PaintComposite:
		back, src := newLayer(dst.Rectangle), newLayer(dst.Rectangle)
		g.paint(back, p.BackdropPaint, m, depth+1)
		g.paint(src, p.SourcePaint, m, depth+1)
		for i, d := range dst.px {
			c := composite(p.CompositeMode, src.px[i], back.px[i])
			dst.px[i] = c.plus(d.scale(1 - c[3]))
		}
		return
	}
	for _, l := range g.layers(p) {
		g.paint(dst, l, m, depth+1)
	}
}

type stop struct {
	at float64
	c  ink
}

// color looks a palette entry up. The entry 0xffff is for the text's own colour, taken as black.
func (g *glyphPainter) color(index uint16, alpha tables.Fixed214) ink {
	c := tables.ColorRecord{Alpha: 255}
	if int(index) < len(g.face.CPAL[0]) {
		c = g.face.CPAL[0][index]
	}
	a := float32(c.Alpha) / 255 * float32(min(max(num(alpha), 0), 1))
	return ink{float32(c.Red) / 255 * a, float32(c.Green) / 255 * a, float32(c.Blue) / 255 * a, a}
}

func (g *glyphPainter) line(l tables.ColorLine) (out []stop) {
	for _, s := range l.ColorStops {
		out = append(out, stop{num(s.StopOffset), g.color(s.PaletteIndex, s.Alpha)})
	}
	return out
}

func steady(l tables.VarColorLine) tables.ColorLine {
	out := tables.ColorLine{Extend: l.Extend}
	for _, s := range l.ColorStops {
		out.ColorStops = append(out.ColorStops, tables.ColorStop{StopOffset: s.StopOffset, PaletteIndex: s.PaletteIndex, Alpha: s.Alpha})
	}
	return out
}

// shader returns the colour a flat or gradient paint gives each pixel, or nil for other paints.
func (g *glyphPainter) shader(p tables.PaintTable, m affine) func(x, y int) ink {
	for range maxDepth {
		inner, n, ok := transform(p)
		if !ok {
			break
		}
		p, m = inner, m.then(n)
	}
	none := func(int, int) ink { return ink{} }
	// where finds a point's place along the gradient; ok is false outside it.
	gradient := func(l tables.ColorLine, where func(x, y float64) (t float64, ok bool)) func(x, y int) ink {
		stops := g.line(l)
		back, ok := m.inverse()
		if !ok || len(stops) == 0 || l.Extend != tables.ExtendPad && stops[0].at == stops[len(stops)-1].at {
			return none
		}
		return func(x, y int) ink {
			t, ok := where(back.at(float64(x)+0.5, -float64(y)-0.5))
			if !ok {
				return ink{}
			}
			return along(stops, l.Extend, t)
		}
	}
	switch p := p.(type) {
	case tables.PaintSolid:
		c := g.color(p.PaletteIndex, p.Alpha)
		return func(int, int) ink { return c }
	case tables.PaintVarSolid:
		c := g.color(p.PaletteIndex, p.Alpha)
		return func(int, int) ink { return c }
	case tables.PaintVarLinearGradient:
		return g.shader(tables.PaintLinearGradient{ColorLine: steady(p.ColorLine), X0: p.X0, Y0: p.Y0, X1: p.X1, Y1: p.Y1, X2: p.X2, Y2: p.Y2}, m)
	case tables.PaintVarRadialGradient:
		return g.shader(tables.PaintRadialGradient{ColorLine: steady(p.ColorLine), X0: p.X0, Y0: p.Y0, Radius0: p.Radius0, X1: p.X1, Y1: p.Y1, Radius1: p.Radius1}, m)
	case tables.PaintVarSweepGradient:
		return g.shader(tables.PaintSweepGradient{ColorLine: steady(p.ColorLine), CenterX: p.CenterX, CenterY: p.CenterY, StartAngle: p.StartAngle, EndAngle: p.EndAngle}, m)
	case tables.PaintLinearGradient:
		x0, y0 := float64(p.X0), float64(p.Y0)
		dx, dy := float64(p.X1)-x0, float64(p.Y1)-y0
		// Colours run at right angles to the line from the first point to the third.
		nx, ny := float64(p.Y2)-y0, x0-float64(p.X2)
		d := dx*nx + dy*ny
		if d == 0 {
			return none
		}
		return gradient(p.ColorLine, func(x, y float64) (float64, bool) { return ((x-x0)*nx + (y-y0)*ny) / d, true })
	case tables.PaintRadialGradient:
		x0, y0, r0 := float64(p.X0), float64(p.Y0), float64(p.Radius0)
		dx, dy, dr := float64(p.X1)-x0, float64(p.Y1)-y0, float64(p.Radius1)-r0
		a := dx*dx + dy*dy - dr*dr
		return gradient(p.ColorLine, func(x, y float64) (float64, bool) {
			// The largest t whose circle, between the two given ones or beyond, passes through here.
			px, py := x-x0, y-y0
			b, c := px*dx+py*dy+r0*dr, px*px+py*py-r0*r0
			if math.Abs(a) < 1e-9 {
				if b == 0 {
					return 0, false
				}
				t := c / (2 * b)
				return t, r0+t*dr >= 0
			}
			d := b*b - a*c
			if d < 0 {
				return 0, false
			}
			d = math.Sqrt(d)
			hi, lo := (b+d)/a, (b-d)/a
			if hi < lo {
				hi, lo = lo, hi
			}
			if r0+hi*dr >= 0 {
				return hi, true
			}
			return lo, r0+lo*dr >= 0
		})
	case tables.PaintSweepGradient:
		from, to := (num(p.StartAngle)+1)/2, (num(p.EndAngle)+1)/2 // in turns
		if from == to && p.ColorLine.Extend != tables.ExtendPad {
			return none
		}
		return gradient(p.ColorLine, func(x, y float64) (float64, bool) {
			a := math.Atan2(y-float64(p.CenterY), x-float64(p.CenterX)) / (2 * math.Pi)
			if a < 0 {
				a++
			}
			if from == to {
				return math.Copysign(math.Inf(1), a-from), true
			}
			return (a - from) / (to - from), true
		})
	}
	return nil
}

// along is the colour at t on a colour line.
func along(s []stop, extend tables.Extend, t float64) ink {
	first, last := s[0].at, s[len(s)-1].at
	if span := last - first; span > 0 {
		switch extend {
		case tables.ExtendRepeat:
			t = first + math.Mod(math.Mod(t-first, span)+span, span)
		case tables.ExtendReflect:
			u := math.Mod(math.Mod(t-first, 2*span)+2*span, 2*span)
			t = first + min(u, 2*span-u)
		}
	}
	if t <= first {
		return s[0].c
	}
	for i := 1; i < len(s); i++ {
		if a, b := s[i-1], s[i]; t < b.at {
			k := float32((t - a.at) / (b.at - a.at))
			return a.c.scale(1 - k).plus(b.c.scale(k))
		}
	}
	return s[len(s)-1].c
}

// composite puts s over or into b, as the W3C's Compositing and Blending describes.
func composite(mode tables.CompositeMode, s, b ink) ink {
	as, ab := s[3], b[3]
	mix := func(fs, fb float32) ink { return s.scale(fs).plus(b.scale(fb)) }
	switch mode {
	case tables.CompositeClear:
		return ink{}
	case tables.CompositeSrc:
		return s
	case tables.CompositeDest:
		return b
	case tables.CompositeSrcOver:
		return mix(1, 1-as)
	case tables.CompositeDestOver:
		return mix(1-ab, 1)
	case tables.CompositeSrcIn:
		return mix(ab, 0)
	case tables.CompositeDestIn:
		return mix(0, as)
	case tables.CompositeSrcOut:
		return mix(1-ab, 0)
	case tables.CompositeDestOut:
		return mix(0, 1-as)
	case tables.CompositeSrcAtop:
		return mix(ab, 1-as)
	case tables.CompositeDestAtop:
		return mix(1-ab, as)
	case tables.CompositeXor:
		return mix(1-ab, 1-as)
	case tables.CompositePlus:
		c := mix(1, 1)
		for i := range c {
			c[i] = min(c[i], 1)
		}
		return c
	}
	if as == 0 || ab == 0 {
		return mix(1, 1)
	}
	cs, cb := [3]float32{s[0] / as, s[1] / as, s[2] / as}, [3]float32{b[0] / ab, b[1] / ab, b[2] / ab}
	var c [3]float32
	switch mode {
	case tables.CompositeHslHue:
		c = withLum(withSat(cs, sat(cb)), lum(cb))
	case tables.CompositeHslSaturation:
		c = withLum(withSat(cb, sat(cs)), lum(cb))
	case tables.CompositeHslColor:
		c = withLum(cs, lum(cb))
	case tables.CompositeHslLuminosity:
		c = withLum(cb, lum(cs))
	default:
		for i := range c {
			c[i] = blend(mode, cs[i], cb[i])
		}
	}
	out := mix(1-ab, 1-as)
	for i, v := range c {
		out[i] += as * ab * v
	}
	out[3] = as + ab - as*ab
	return out
}

func blend(mode tables.CompositeMode, s, b float32) float32 {
	switch mode {
	case tables.CompositeScreen:
		return s + b - s*b
	case tables.CompositeOverlay:
		return blend(tables.CompositeHardLight, b, s)
	case tables.CompositeDarken:
		return min(s, b)
	case tables.CompositeLighten:
		return max(s, b)
	case tables.CompositeColorDodge:
		if b == 0 {
			return 0
		} else if s >= 1 {
			return 1
		}
		return min(1, b/(1-s))
	case tables.CompositeColorBurn:
		if b >= 1 {
			return 1
		} else if s <= 0 {
			return 0
		}
		return 1 - min(1, (1-b)/s)
	case tables.CompositeHardLight:
		if s <= 0.5 {
			return 2 * s * b
		}
		return 1 - 2*(1-s)*(1-b)
	case tables.CompositeSoftLight:
		if s <= 0.5 {
			return b - (1-2*s)*b*(1-b)
		}
		d := float32(math.Sqrt(float64(b)))
		if b <= 0.25 {
			d = ((16*b-12)*b + 4) * b
		}
		return b + (2*s-1)*(d-b)
	case tables.CompositeDifference:
		return max(s-b, b-s)
	case tables.CompositeExclusion:
		return s + b - 2*s*b
	case tables.CompositeMultiply:
		return s * b
	}
	return s
}

func lum(c [3]float32) float32 { return 0.3*c[0] + 0.59*c[1] + 0.11*c[2] }

func sat(c [3]float32) float32 { return max(c[0], c[1], c[2]) - min(c[0], c[1], c[2]) }

func withLum(c [3]float32, l float32) [3]float32 {
	d := l - lum(c)
	for i := range c {
		c[i] += d
	}
	lo, hi := min(c[0], c[1], c[2]), max(c[0], c[1], c[2])
	for i := range c {
		if lo < 0 {
			c[i] = l + (c[i]-l)*l/(l-lo)
		}
		if hi > 1 {
			c[i] = l + (c[i]-l)*(1-l)/(hi-l)
		}
	}
	return c
}

func withSat(c [3]float32, s float32) [3]float32 {
	lo, d := min(c[0], c[1], c[2]), sat(c)
	for i := range c {
		if d == 0 {
			c[i] = 0
		} else {
			c[i] = (c[i] - lo) * s / d
		}
	}
	return c
}
