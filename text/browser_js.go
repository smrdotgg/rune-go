package text

import (
	"fmt"
	"math"
	"strings"
	"syscall/js"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/segmenter"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// browser has the page draw what the bundled fonts lack, since it cannot reach installed ones.
// Such pieces of text get glyph IDs of their own, from firstPiece up.
type browser struct {
	ids    map[piece]font.GID
	pieces []piece
	widths []float64 // at refSize
	ctx    js.Value
	font   string
	w, h   int
}

type piece struct {
	s      string
	weight float64
}

const firstPiece = 1 << 24 // itself blank

// joins reports whether r belongs to a script whose letters change with their neighbours, so that
// words must be drawn whole.
func joins(r rune) bool {
	return r >= 0x590 && r < 0x1100 || r >= 0x1200 && r < 0x2000 || r >= 0xa800 && r < 0xac00 || r >= 0xfb1d && r < 0xfe00
}

// patch replaces a run's missing glyphs.
func (b *browser) patch(run *shaping.Output, text []rune, weight float64) {
	missing := false
	for i := range run.Glyphs {
		g := &run.Glyphs[i]
		missing = missing || g.GlyphID == 0 && text[g.TextIndex()] >= 0x20
	}
	if !missing {
		return
	}
	end := run.Runes.Offset + run.Runes.Count
	// Where each rune's piece starts.
	starts := map[int]int{}
	var seg segmenter.Segmenter
	seg.Init(text[run.Runes.Offset:end])
	word := -1
	for it := seg.GraphemeIterator(); it.Next(); {
		g := it.Grapheme()
		at := run.Runes.Offset + g.Offset
		start := at
		if joins(text[at]) {
			if word < 0 {
				word = at
			}
			start = word
		} else {
			word = -1
		}
		for i := range g.Text {
			starts[at+i] = start
		}
	}
	bad := map[int]bool{}
	for i := range run.Glyphs {
		if g := &run.Glyphs[i]; g.GlyphID == 0 {
			bad[starts[g.TextIndex()]] = true
		}
	}
	size := map[int]int{}
	for _, s := range starts {
		size[s]++
	}
	var out []shaping.Glyph
	done := map[int]bool{}
	run.Advance = 0
	for _, g := range run.Glyphs {
		s := starts[g.TextIndex()]
		if bad[s] {
			if done[s] {
				continue
			}
			done[s] = true
			p := piece{string(text[s : s+size[s]]), weight}
			id := b.id(p)
			adv := fixed.Int26_6(math.Round(b.widths[id-firstPiece] * 64))
			g = shaping.Glyph{ClusterIndex: s, RuneCount: size[s], GlyphCount: 1, GlyphID: id, Advance: adv, XAdvance: adv, Width: adv}
		}
		run.Advance += g.Advance
		out = append(out, g)
	}
	run.Glyphs = out
}

func (b *browser) id(p piece) font.GID {
	if id, ok := b.ids[p]; ok {
		return id
	}
	if b.ids == nil {
		b.ids = map[piece]font.GID{}
	}
	id := font.GID(firstPiece + len(b.pieces))
	b.ids[p] = id
	b.pieces = append(b.pieces, p)
	b.use(p, refSize, 1, 1)
	b.widths = append(b.widths, b.ctx.Call("measureText", p.s).Get("width").Float())
	return id
}

// use readies a canvas of at least w × h pixels and the font to draw p with.
func (b *browser) use(p piece, size float64, w, h int) {
	if w > b.w || h > b.h || b.ctx.IsUndefined() {
		b.w, b.h = max(w, b.w, 64), max(h, b.h, 64)
		canvas := js.Global().Get("document").Call("createElement", "canvas")
		canvas.Set("width", b.w)
		canvas.Set("height", b.h)
		b.ctx = canvas.Call("getContext", "2d", map[string]any{"willReadFrequently": true})
		b.ctx.Set("fillStyle", "#fff")
		b.font = ""
	}
	family := "system-ui, sans-serif"
	if strings.ContainsFunc(p.s, func(r rune) bool { return r >= 0x1f000 || r == 0xfe0f }) {
		family = "Apple Color Emoji, Segoe UI Emoji, Noto Color Emoji, " + family
	}
	if f := fmt.Sprintf("%g %gpx %s", p.weight, size, family); f != b.font {
		b.font = f
		b.ctx.Set("font", f)
	}
}

// draw rasterizes a piece at size device pixels per em, sub of a pixel to the right.
func (b *browser) draw(id uint32, size, sub float64) (*Mask, bool) {
	if id < firstPiece || int(id-firstPiece) >= len(b.pieces) {
		return nil, false
	}
	p := b.pieces[id-firstPiece]
	b.use(p, size, 1, 1)
	m := b.ctx.Call("measureText", p.s)
	left := int(math.Floor(-m.Get("actualBoundingBoxLeft").Float())) - 1
	top := int(math.Floor(-m.Get("actualBoundingBoxAscent").Float())) - 1
	w := int(math.Ceil(m.Get("actualBoundingBoxRight").Float()+sub)) + 1 - left
	h := int(math.Ceil(m.Get("actualBoundingBoxDescent").Float())) + 1 - top
	if w <= 2 || h <= 2 || w > 4096 || h > 4096 {
		return &Mask{}, true
	}
	b.use(p, size, w, h)
	b.ctx.Call("clearRect", 0, 0, w, h)
	b.ctx.Call("fillText", p.s, float64(-left)+sub, -top)
	data := b.ctx.Call("getImageData", 0, 0, w, h).Get("data")
	px := make([]byte, w*h*4)
	js.CopyBytesToGo(px, data)
	out := &Mask{X: left, Y: top, W: w, H: h}
	colored := false
	for i := 0; i < len(px); i += 4 {
		// Faint pixels lose precision, so only clear ones tell white from colour.
		if px[i+3] > 64 && (px[i] < 250 || px[i+1] < 250 || px[i+2] < 250) {
			colored = true
			break
		}
	}
	if colored {
		for i := 0; i < len(px); i += 4 {
			a := uint16(px[i+3])
			for c := range 3 {
				px[i+c] = uint8((uint16(px[i+c])*a + 127) / 255)
			}
		}
		out.RGBA = px
		return out, true
	}
	out.Cover = make([]uint8, w*h)
	for i := range out.Cover {
		out.Cover[i] = px[i*4+3]
	}
	return out, true
}
