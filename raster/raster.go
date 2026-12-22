// Package raster paints a display list in software: anti-aliased rounded boxes, Gaussian shadows,
// glyph masks, images and isolated layers, blended in sRGB. Bands render in parallel.
package raster

import (
	"math"
	"runtime"
	"sync"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/text"
)

// Rect is an axis-aligned rectangle in device pixels.
type Rect struct{ X0, Y0, X1, Y1 float64 }

// Intersect returns the overlap of r and s.
func (r Rect) Intersect(s Rect) Rect {
	return Rect{max(r.X0, s.X0), max(r.Y0, s.Y0), min(r.X1, s.X1), min(r.Y1, s.Y1)}
}

// Union returns the smallest rectangle holding both.
func (r Rect) Union(s Rect) Rect {
	if r.Empty() {
		return s
	}
	if s.Empty() {
		return r
	}
	return Rect{min(r.X0, s.X0), min(r.Y0, s.Y0), max(r.X1, s.X1), max(r.Y1, s.Y1)}
}

// Empty reports whether r has no area.
func (r Rect) Empty() bool { return r.X1 <= r.X0 || r.Y1 <= r.Y0 }

// Contains reports whether (x, y) lies in r.
func (r Rect) Contains(x, y float64) bool { return x >= r.X0 && x < r.X1 && y >= r.Y0 && y < r.Y1 }

// Expand grows r by d on every side.
func (r Rect) Expand(d float64) Rect { return Rect{r.X0 - d, r.Y0 - d, r.X1 + d, r.Y1 + d} }

// Radii are corner radii: top-left, top-right, bottom-right, bottom-left.
type Radii [4]float64

func (r Radii) max() float64 { return max(r[0], r[1], r[2], r[3]) }

// Clip limits painting to a box, optionally with rounded corners and faded edges, inside Parent.
type Clip struct {
	Parent *Clip
	Box    Rect
	Radii  Radii
	// Fade is the width of the ramp inside each edge: left, top, right, bottom.
	Fade   [4]float64
	bounds Rect
}

// Bounds is the area outside which nothing shows.
func (c *Clip) Bounds() Rect {
	if c == nil {
		return Rect{math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)}
	}
	return c.bounds
}

// NewClip nests a clip in parent, which may be nil.
func NewClip(parent *Clip, box Rect, radii Radii, fade [4]float64) *Clip {
	return &Clip{parent, box, radii, fade, box.Intersect(parent.Bounds())}
}

// Kind selects what an [Op] draws.
type Kind uint8

const (
	Box Kind = iota
	Shadow
	Glyphs
	Image
	PushLayer // paint until the matching PopLayer separately, then composite at Alpha
	PopLayer
)

// GlyphAt is a mask and the device pixel its origin lands on.
type GlyphAt struct {
	Mask *text.Mask
	X, Y int
}

// Pixels is premultiplied RGBA.
type Pixels struct {
	W, H int
	Pix  []uint8
}

// Op is one display-list entry.
type Op struct {
	Kind  Kind
	Rect  Rect
	Radii Radii
	Fill  color.Color
	// Fill2 ends a linear gradient from Fill, running along the unit vector Dir.
	Gradient    bool
	Fill2       color.Color
	Dir         [2]float64
	Border      color.Color
	BorderWidth float64
	// Sigma blurs a Shadow. Hole keeps the box casting it clear, with HoleRadii.
	Sigma     float64
	Hole      Rect
	HoleRadii Radii
	Glyphs    []GlyphAt
	Image     *Pixels
	Alpha     float64
	Clip      *Clip
}

// Bounds is the area the op can touch.
func (o *Op) Bounds() Rect {
	b := o.Rect
	if o.Kind == Shadow {
		b = b.Expand(3*o.Sigma + 1)
	}
	return b.Expand(1).Intersect(o.Clip.Bounds())
}

// New allocates a transparent image.
func New(w, h int) *Pixels { return &Pixels{w, h, make([]uint8, w*h*4)} }

const bandRows = 48

// Paint clears area and draws ops there.
func Paint(dst *Pixels, ops []Op, area Rect) {
	x0, y0 := max(int(math.Floor(area.X0)), 0), max(int(math.Floor(area.Y0)), 0)
	x1, y1 := min(int(math.Ceil(area.X1)), dst.W), min(int(math.Ceil(area.Y1)), dst.H)
	if x1 <= x0 || y1 <= y0 {
		return
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for y := y0; y < y1; y += bandRows {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			t := target{pix: dst.Pix, stride: dst.W * 4, x0: x0, x1: x1, y0: y, y1: min(y+bandRows, y1)}
			for row := t.y0; row < t.y1; row++ {
				clear(t.row(row))
			}
			p := painter{cover: make([]float32, x1-x0)}
			p.run(&t, ops)
		}()
	}
	wg.Wait()
}

// target is a window of a premultiplied sRGB buffer; ox, oy is the device position of its origin.
type target struct {
	pix            []uint8
	stride, ox, oy int
	x0, y0, x1, y1 int
}

func (t *target) row(y int) []uint8 {
	o := (y - t.oy) * t.stride
	return t.pix[o+(t.x0-t.ox)*4 : o+(t.x1-t.ox)*4]
}

type painter struct{ cover []float32 }

// run draws ops until the end or an unmatched PopLayer, returning how many it consumed.
func (p *painter) run(t *target, ops []Op) int {
	for i := 0; i < len(ops); i++ {
		o := &ops[i]
		switch o.Kind {
		case PopLayer:
			return i
		case PushLayer:
			i += p.layer(t, o, ops[i+1:]) + 1
			continue
		}
		b := o.Bounds()
		x0, x1 := max(int(math.Floor(b.X0)), t.x0), min(int(math.Ceil(b.X1)), t.x1)
		y0, y1 := max(int(math.Floor(b.Y0)), t.y0), min(int(math.Ceil(b.Y1)), t.y1)
		if x0 >= x1 || y0 >= y1 {
			continue
		}
		switch o.Kind {
		case Glyphs:
			p.glyphs(t, o, x0, y0, x1, y1)
		case Box:
			s := newBoxShader(o)
			for y := y0; y < y1; y++ {
				p.boxRow(t, &s, y, x0, x1)
			}
		case Shadow:
			for y := y0; y < y1; y++ {
				p.shadowRow(t, o, y, x0, x1)
			}
		case Image:
			for y := y0; y < y1; y++ {
				p.imageRow(t, o, y, x0, x1)
			}
		}
	}
	return len(ops)
}

func (p *painter) layer(t *target, o *Op, rest []Op) int {
	b := o.Clip.Bounds()
	x0, x1 := max(int(math.Floor(max(b.X0, -1e9))), t.x0), min(int(math.Ceil(min(b.X1, 1e9))), t.x1)
	y0, y1 := max(int(math.Floor(max(b.Y0, -1e9))), t.y0), min(int(math.Ceil(min(b.Y1, 1e9))), t.y1)
	if x0 >= x1 || y0 >= y1 || o.Alpha <= 0 {
		return skipLayer(rest)
	}
	w, h := x1-x0, y1-y0
	sub := target{pix: make([]uint8, w*h*4), stride: w * 4, ox: x0, oy: y0, x0: x0, y0: y0, x1: x1, y1: y1}
	inner := painter{cover: make([]float32, w)}
	n := inner.run(&sub, rest)
	a := uint32(min(o.Alpha, 1)*256 + 0.5)
	for y := y0; y < y1; y++ {
		src, dst := sub.row(y), t.row(y)[(x0-t.x0)*4:]
		for i := 0; i < len(src); i += 4 {
			sa := uint32(src[i+3]) * a >> 8
			if sa == 0 {
				continue
			}
			for c := range 4 {
				dst[i+c] = uint8(min(uint32(src[i+c])*a>>8+(uint32(dst[i+c])*(255-sa)+127)/255, 255))
			}
		}
	}
	return n
}

func skipLayer(ops []Op) int {
	depth := 0
	for i := range ops {
		switch ops[i].Kind {
		case PushLayer:
			depth++
		case PopLayer:
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return len(ops)
}

// clipRow fills cover with the clip chain's coverage for a row, or reports that it is all ones.
func (p *painter) clipRow(c *Clip, y, x0, x1 int) (cover []float32, partial bool) {
	cy := float64(y) + 0.5
	for ; c != nil; c = c.Parent {
		b := c.Box
		r := c.Radii.max()
		if cy >= b.Y0+max(r, c.Fade[1], 0.5) && cy <= b.Y1-max(r, c.Fade[3], 0.5) &&
			float64(x0) >= b.X0+c.Fade[0] && float64(x1) <= b.X1-c.Fade[2] {
			continue
		}
		if !partial {
			cover, partial = p.cover[:x1-x0], true
			for i := range cover {
				cover[i] = 1
			}
		}
		half := [2]float64{(b.X1 - b.X0) / 2, (b.Y1 - b.Y0) / 2}
		mx, my := (b.X0+b.X1)/2, (b.Y0+b.Y1)/2
		fy := ramp(cy-b.Y0, c.Fade[1]) * ramp(b.Y1-cy, c.Fade[3])
		for i := range cover {
			x := float64(x0+i) + 0.5
			k := clamp01(0.5-sdRounded(x-mx, cy-my, half, c.Radii)) * fy
			if c.Fade[0] > 0 || c.Fade[2] > 0 {
				k *= ramp(x-b.X0, c.Fade[0]) * ramp(b.X1-x, c.Fade[2])
			}
			cover[i] *= float32(k)
		}
	}
	return cover, partial
}

// ramp eases from 0 at the edge to 1 at width in.
func ramp(d, width float64) float64 {
	if width <= 0 {
		return 1
	}
	t := clamp01(d / width)
	return t * t * (3 - 2*t)
}

func clamp01(x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	return x
}

// sdRounded is the signed distance from a point, relative to the centre, to a rounded box.
func sdRounded(x, y float64, half [2]float64, r Radii) float64 {
	i := 0
	if x > 0 {
		i = 1
		if y > 0 {
			i = 2
		}
	} else if y > 0 {
		i = 3
	}
	rr := min(r[i], half[0], half[1])
	qx, qy := math.Abs(x)-half[0]+rr, math.Abs(y)-half[1]+rr
	if qx <= 0 || qy <= 0 {
		return max(qx, qy) - rr
	}
	return math.Sqrt(qx*qx+qy*qy) - rr
}

// boxCover is anti-aliased coverage. Straight edges use exact area, so a box on fractional
// coordinates keeps its weight.
func boxCover(x, y float64, half [2]float64, r Radii) float64 {
	i := 0
	if x > 0 {
		i = 1
		if y > 0 {
			i = 2
		}
	} else if y > 0 {
		i = 3
	}
	rr := min(r[i], half[0], half[1])
	ax, ay := math.Abs(x), math.Abs(y)
	if ax > half[0]-rr && ay > half[1]-rr && rr > 0 {
		dx, dy := ax-half[0]+rr, ay-half[1]+rr
		return clamp01(0.5 - (math.Sqrt(dx*dx+dy*dy) - rr))
	}
	cx := clamp01(min(half[0], x+0.5) - max(-half[0], x-0.5))
	cy := clamp01(min(half[1], y+0.5) - max(-half[1], y-0.5))
	return cx * cy
}

type rgba struct{ r, g, b, a float32 } // premultiplied sRGB, 0..255

func pack(c color.Color) rgba {
	r, g, b, a := c.SRGB()
	k := float32(a * 255)
	return rgba{float32(r) * k, float32(g) * k, float32(b) * k, k}
}

func (c rgba) scale(k float32) rgba { return rgba{c.r * k, c.g * k, c.b * k, c.a * k} }

func (c rgba) over(d rgba) rgba {
	k := 1 - c.a/255
	return rgba{c.r + d.r*k, c.g + d.g*k, c.b + d.b*k, c.a + d.a*k}
}

func blend(d []uint8, c rgba) {
	if c.a >= 254.9 {
		d[0], d[1], d[2], d[3] = uint8(c.r+0.5), uint8(c.g+0.5), uint8(c.b+0.5), 255
		return
	}
	k := 1 - c.a/255
	d[0] = uint8(c.r + float32(d[0])*k + 0.5)
	d[1] = uint8(c.g + float32(d[1])*k + 0.5)
	d[2] = uint8(c.b + float32(d[2])*k + 0.5)
	d[3] = uint8(min(c.a+float32(d[3])*k+0.5, 255))
}

type boxShader struct {
	o            *Op
	mx, my       float64
	half, inner  [2]float64
	innerRadii   Radii
	fill, border rgba
	fill2        rgba
	reach        float64 // half the gradient's length along Dir
	edge         float64 // how far in from the sides coverage can vary
}

func newBoxShader(o *Op) boxShader {
	r := o.Rect
	s := boxShader{o: o, mx: (r.X0 + r.X1) / 2, my: (r.Y0 + r.Y1) / 2,
		half: [2]float64{(r.X1 - r.X0) / 2, (r.Y1 - r.Y0) / 2}, fill: pack(o.Fill), border: pack(o.Border)}
	if o.Gradient {
		s.fill2 = pack(o.Fill2)
		s.reach = max(math.Abs(o.Dir[0])*s.half[0]+math.Abs(o.Dir[1])*s.half[1], 1e-6)
	}
	bw := o.BorderWidth
	s.inner = [2]float64{max(s.half[0]-bw, 0), max(s.half[1]-bw, 0)}
	for i, r := range o.Radii {
		s.innerRadii[i] = max(min(r, s.half[0], s.half[1])-bw, 0)
	}
	s.edge = max(min(o.Radii.max(), s.half[0], s.half[1]), bw) + 1
	return s
}

func (s *boxShader) at(x, y float64) rgba {
	cov := boxCover(x, y, s.half, s.o.Radii)
	if cov == 0 {
		return rgba{}
	}
	c := s.fill
	if s.o.Gradient {
		t := float32(clamp01((x*s.o.Dir[0]+y*s.o.Dir[1])/s.reach/2 + 0.5))
		c = rgba{c.r + (s.fill2.r-c.r)*t, c.g + (s.fill2.g-c.g)*t, c.b + (s.fill2.b-c.b)*t, c.a + (s.fill2.a-c.a)*t}
	}
	c = c.scale(float32(cov))
	if s.o.BorderWidth > 0 && s.border.a > 0 {
		if ring := cov - boxCover(x, y, s.inner, s.innerRadii); ring > 0 {
			c = s.border.scale(float32(ring)).over(c)
		}
	}
	return c
}

func (p *painter) boxRow(t *target, s *boxShader, y, x0, x1 int) {
	row := t.row(y)[(x0-t.x0)*4:]
	cover, partial := p.clipRow(s.o.Clip, y, x0, x1)
	fy := float64(y) + 0.5 - s.my
	// Between the corners a row is one colour, unless a gradient crosses it.
	m0 := min(max(int(math.Ceil(s.mx-s.half[0]+s.edge)), x0), x1)
	m1 := max(min(int(math.Floor(s.mx+s.half[0]-s.edge)), x1), m0)
	if s.o.Gradient && s.o.Dir[0] != 0 {
		m1 = m0
	}
	dot := func(x int, c rgba) {
		if partial {
			c = c.scale(cover[x-x0])
		}
		if c.a > 0 {
			blend(row[(x-x0)*4:], c)
		}
	}
	for x := x0; x < m0; x++ {
		dot(x, s.at(float64(x)+0.5-s.mx, fy))
	}
	if m0 < m1 {
		if c := s.at(float64(m0)+0.5-s.mx, fy); c.a >= 254.9 && !partial {
			px := [4]uint8{uint8(c.r + 0.5), uint8(c.g + 0.5), uint8(c.b + 0.5), 255}
			span := row[(m0-x0)*4 : (m1-x0)*4]
			copy(span, px[:])
			for n := 4; n < len(span); n *= 2 {
				copy(span[n:], span[:n])
			}
		} else if c.a > 0 {
			for x := m0; x < m1; x++ {
				dot(x, c)
			}
		}
	}
	for x := m1; x < x1; x++ {
		dot(x, s.at(float64(x)+0.5-s.mx, fy))
	}
}

// erf is the shader's rational approximation.
func erf(x float64) float64 {
	a := math.Abs(x)
	if a >= 5.5 {
		return math.Copysign(1, x)
	}
	r := 1 + (0.278393+(0.230389+0.078108*(a*a))*a)*a
	r *= r
	return math.Copysign(1-1/(r*r), x)
}

const shadowSamples = 4

// shadowRow draws a rounded box blurred by a Gaussian: exact across x, four samples down y.
func (p *painter) shadowRow(t *target, o *Op, y, x0, x1 int) {
	sigma := max(o.Sigma, 0.01)
	half := [2]float64{(o.Rect.X1 - o.Rect.X0) / 2, (o.Rect.Y1 - o.Rect.Y0) / 2}
	mx, my := (o.Rect.X0+o.Rect.X1)/2, (o.Rect.Y0+o.Rect.Y1)/2
	fy := float64(y) + 0.5 - my
	lo, hi := fy-half[1], fy+half[1]
	start, end := min(max(-3*sigma, lo), hi), min(max(3*sigma, lo), hi)
	step := (end - start) / shadowSamples
	if step <= 0 {
		return
	}
	var left, right, weight [shadowSamples]float64
	k := math.Sqrt(0.5) / sigma
	for i := range shadowSamples {
		at := start + step*(float64(i)+0.5)
		weight[i] = math.Exp(-at*at/(2*sigma*sigma)) / (math.Sqrt(2*math.Pi) * sigma) * step / 2
		yy := fy - at
		cl, cr := o.Radii[0], o.Radii[1]
		if yy > 0 {
			cl, cr = o.Radii[3], o.Radii[2]
		}
		m := min(half[0], half[1])
		left[i], right[i] = reach(yy, min(cl, m), half), reach(yy, min(cr, m), half)
	}
	at := func(x float64) float64 {
		v := 0.0
		for i := range shadowSamples {
			v += (erf((x+left[i])*k) - erf((x-right[i])*k)) * weight[i]
		}
		return v
	}
	row := t.row(y)[(x0-t.x0)*4:]
	cover, partial := p.clipRow(o.Clip, y, x0, x1)
	fill := pack(o.Fill)
	h := o.Hole
	hole := !h.Empty() && float64(y)+0.5 > h.Y0-1 && float64(y)+0.5 < h.Y1+1
	hHalf := [2]float64{(h.X1 - h.X0) / 2, (h.Y1 - h.Y0) / 2}
	hx, hy := (h.X0+h.X1)/2, (h.Y0+h.Y1)/2
	hr := h.Y0 + o.HoleRadii.max()
	skip0, skip1 := x1, x1 // the run fully under the hole
	if hole && float64(y) >= h.Y0+1 && float64(y)+1 <= h.Y1-1 {
		in := 1.0
		if float64(y) < hr+1 || float64(y)+1 > h.Y1-o.HoleRadii.max()-1 {
			in = o.HoleRadii.max() + 1
		}
		skip0, skip1 = int(math.Ceil(h.X0+in)), int(math.Floor(h.X1-in))
	}
	flat0, flat1 := mx-half[0]+o.Radii.max()+3*sigma, mx+half[0]-o.Radii.max()-3*sigma
	mid, haveMid := 0.0, false
	for x := x0; x < x1; x++ {
		if x >= skip0 && x < skip1 {
			x = skip1 - 1
			continue
		}
		fx := float64(x) + 0.5
		var v float64
		if fx > flat0 && fx < flat1 {
			if !haveMid {
				mid, haveMid = at(fx-mx), true
			}
			v = mid
		} else {
			v = at(fx - mx)
		}
		if hole {
			v *= 1 - boxCover(fx-hx, float64(y)+0.5-hy, hHalf, o.HoleRadii)
		}
		if partial {
			v *= float64(cover[x-x0])
		}
		if v > 0.0005 {
			blend(row[(x-x0)*4:], fill.scale(float32(v)))
		}
	}
}

// reach is how far a rounded box extends from its centre line at height y.
func reach(y, r float64, half [2]float64) float64 {
	d := min(half[1]-r-math.Abs(y), 0)
	return half[0] - r + math.Sqrt(max(r*r-d*d, 0))
}

var gammaTables sync.Map // int → *[256]float32

// gammaTable applies the text weight Chromium uses on Linux: light text draws slightly heavier.
func gammaTable(c color.Color) *[256]float32 {
	r, g, b, _ := c.SRGB()
	luma := 0.2126*r + 0.7152*g + 0.0722*b
	key := int(luma*64 + 0.5)
	if t, ok := gammaTables.Load(key); ok {
		return t.(*[256]float32)
	}
	e := 1.02 + (0.83-1.02)*float64(key)/64
	t := new([256]float32)
	for i := range t {
		t[i] = float32(math.Pow(float64(i)/255, e))
	}
	gammaTables.Store(key, t)
	return t
}

func (p *painter) glyphs(t *target, o *Op, x0, y0, x1, y1 int) {
	fill, table := pack(o.Fill), gammaTable(o.Fill)
	for y := y0; y < y1; y++ {
		cover, partial := p.clipRow(o.Clip, y, x0, x1)
		row := t.row(y)
		for _, g := range o.Glyphs {
			m := g.Mask
			my := y - g.Y - m.Y
			if my < 0 || my >= m.H {
				continue
			}
			gx := g.X + m.X
			for x := max(gx, x0); x < min(gx+m.W, x1); x++ {
				var c rgba
				if at := my*m.W + x - gx; m.RGBA != nil {
					px := m.RGBA[at*4:]
					c = rgba{float32(px[0]), float32(px[1]), float32(px[2]), float32(px[3])}.scale(fill.a / 255)
				} else if v := m.Cover[at]; v != 0 {
					c = fill.scale(table[v])
				} else {
					continue
				}
				if partial {
					c = c.scale(cover[x-x0])
				}
				blend(row[(x-t.x0)*4:], c)
			}
		}
	}
}

func (p *painter) imageRow(t *target, o *Op, y, x0, x1 int) {
	img, r := o.Image, o.Rect
	half := [2]float64{(r.X1 - r.X0) / 2, (r.Y1 - r.Y0) / 2}
	cover, partial := p.clipRow(o.Clip, y, x0, x1)
	row := t.row(y)[(x0-t.x0)*4:]
	cy := float64(y) + 0.5
	v := (cy-r.Y0)/(r.Y1-r.Y0)*float64(img.H) - 0.5
	v0 := int(math.Floor(v))
	fv := float32(v - float64(v0))
	texel := func(u, v int) rgba {
		px := img.Pix[(min(max(v, 0), img.H-1)*img.W+min(max(u, 0), img.W-1))*4:]
		return rgba{float32(px[0]), float32(px[1]), float32(px[2]), float32(px[3])}
	}
	lerp := func(a, b rgba, t float32) rgba {
		return rgba{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t, a.a + (b.a-a.a)*t}
	}
	for x := x0; x < x1; x++ {
		cx := float64(x) + 0.5
		k := float32(boxCover(cx-(r.X0+r.X1)/2, cy-(r.Y0+r.Y1)/2, half, o.Radii))
		if partial {
			k *= cover[x-x0]
		}
		if k == 0 {
			continue
		}
		u := (cx-r.X0)/(r.X1-r.X0)*float64(img.W) - 0.5
		u0 := int(math.Floor(u))
		fu := float32(u - float64(u0))
		c := lerp(lerp(texel(u0, v0), texel(u0+1, v0), fu), lerp(texel(u0, v0+1), texel(u0+1, v0+1), fu), fv)
		blend(row[(x-x0)*4:], c.scale(k))
	}
}
