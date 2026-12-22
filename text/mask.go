package text

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
	"golang.org/x/image/draw"
	"golang.org/x/image/vector"
)

// Mask is a rasterized glyph: 8-bit coverage, or premultiplied RGBA for colour glyphs.
type Mask struct {
	// X and Y place the mask's top-left pixel relative to the glyph's origin.
	X, Y, W, H int
	Cover      []uint8
	RGBA       []uint8
}

type maskKey struct {
	face *font.Face
	id   font.GID
	size float32
	sub  uint8
	hint bool
}

// SubpixelSteps is how many horizontal positions a glyph is rasterized at per pixel.
const SubpixelSteps = 4

// Mask rasterizes a glyph at size device pixels per em with its origin at x, returning the mask
// and the whole pixel to draw it from. Hinted glyphs line up on whole pixel rows; text whose size
// is animating should not be hinted, or it would wobble.
func (e *Engine) Mask(face *font.Face, id font.GID, size, x float64, hint bool) (*Mask, int) {
	q := math.Floor(x*SubpixelSteps + 0.5)
	px := math.Floor(q / SubpixelSteps)
	sub := uint8(q - px*SubpixelSteps)
	key := maskKey{face, id, float32(size), sub, hint}
	m, ok := e.masks.get(key)
	if !ok {
		m = e.rasterize(face, id, size, float64(sub)/SubpixelSteps, hint)
		e.masks.put(key, m)
	}
	return m, int(px)
}

func (e *Engine) rasterize(face *font.Face, id font.GID, size, sub float64, hint bool) *Mask {
	if m, ok := e.browser.draw(uint32(id), size, sub); ok {
		return m
	}
	if m := systemGlyph(face, id, size); m != nil {
		return m
	}
	k := float32(size / float64(face.Upem()))
	if m := layeredGlyph(face, id, k); m != nil {
		return m
	}
	out, ok := face.GlyphDataOutline(id)
	if !ok || len(out.Segments) == 0 {
		if bm, ok := face.GlyphDataBitmap(id); ok && bm.Format == font.PNG {
			return colorGlyph(face, id, bm, size)
		}
		return &Mask{}
	}
	segs := out.Segments
	if hint {
		if fit, ok := e.hinted(face, id, size); ok {
			segs, k = fit, 1
		}
	}
	return fill(segs, k, float32(sub))
}

// fill rasterizes an outline scaled by k, sub of a pixel to the right.
func fill(segs []ot.Segment, k, fsub float32) *Mask {
	x0, y0 := float32(math.Inf(1)), float32(math.Inf(1))
	x1, y1 := -x0, -y0
	for _, s := range segs {
		for _, p := range s.ArgsSlice() {
			x0, x1 = min(x0, p.X*k), max(x1, p.X*k)
			y0, y1 = min(y0, -p.Y*k), max(y1, -p.Y*k)
		}
	}
	left, top := int(math.Floor(float64(x0+fsub))), int(math.Floor(float64(y0)))
	w, h := int(math.Ceil(float64(x1+fsub)))-left, int(math.Ceil(float64(y1)))-top
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return &Mask{}
	}
	r := vector.NewRasterizer(w, h)
	at := func(p ot.SegmentPoint) (float32, float32) {
		return p.X*k + fsub - float32(left), -p.Y*k - float32(top)
	}
	for _, s := range segs {
		a := s.Args
		switch s.Op {
		case ot.SegmentOpMoveTo:
			r.ClosePath()
			r.MoveTo(at(a[0]))
		case ot.SegmentOpLineTo:
			r.LineTo(at(a[0]))
		case ot.SegmentOpQuadTo:
			bx, by := at(a[0])
			cx, cy := at(a[1])
			r.QuadTo(bx, by, cx, cy)
		case ot.SegmentOpCubeTo:
			bx, by := at(a[0])
			cx, cy := at(a[1])
			dx, dy := at(a[2])
			r.CubeTo(bx, by, cx, cy, dx, dy)
		}
	}
	r.ClosePath()
	img := image.NewAlpha(image.Rect(0, 0, w, h))
	r.Draw(img, img.Bounds(), image.Opaque, image.Point{})
	return &Mask{X: left, Y: top, W: w, H: h, Cover: img.Pix}
}

// layeredGlyph draws a colour glyph made of flat layers, as in Windows' emoji font, or returns nil.
func layeredGlyph(face *font.Face, id font.GID, k float32) *Mask {
	col, ok := face.GlyphDataColor(id)
	if !ok {
		return nil
	}
	layers, ok := col.Paint.(tables.PaintColrLayersResolved)
	if !ok || len(face.CPAL) == 0 {
		return nil
	}
	type part struct {
		*Mask
		c tables.ColorRecord
	}
	var parts []part
	var box image.Rectangle
	for _, l := range layers {
		out, ok := face.GlyphDataOutline(font.GID(l.GlyphID))
		if !ok || len(out.Segments) == 0 {
			continue
		}
		p := part{fill(out.Segments, k, 0), tables.ColorRecord{Alpha: 255}}
		if int(l.PaletteIndex) < len(face.CPAL[0]) {
			p.c = face.CPAL[0][l.PaletteIndex]
		}
		if p.Cover != nil {
			parts = append(parts, p)
			box = box.Union(image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	dst := image.NewRGBA(box)
	for _, p := range parts {
		r := image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H)
		mask := &image.Alpha{Pix: p.Cover, Stride: p.W, Rect: r}
		ink := image.NewUniform(color.NRGBA{R: p.c.Red, G: p.c.Green, B: p.c.Blue, A: p.c.Alpha})
		draw.DrawMask(dst, r, ink, image.Point{}, mask, r.Min, draw.Over)
	}
	return &Mask{X: box.Min.X, Y: box.Min.Y, W: box.Dx(), H: box.Dy(), RGBA: dst.Pix}
}

func colorGlyph(face *font.Face, id font.GID, bm font.GlyphBitmap, size float64) *Mask {
	src, err := png.Decode(bytes.NewReader(bm.Data))
	if err != nil {
		return &Mask{}
	}
	ext, _ := face.GlyphExtents(id)
	k := size / float64(face.Upem())
	w, h := int(math.Round(float64(ext.Width)*k)), int(math.Round(-float64(ext.Height)*k))
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return &Mask{}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return &Mask{X: int(math.Round(float64(ext.XBearing) * k)), Y: -int(math.Round(float64(ext.YBearing) * k)), W: w, H: h, RGBA: dst.Pix}
}
