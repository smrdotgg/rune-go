package text

import (
	"math"
	"sort"
	"strings"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"

	"github.com/smrdotgg/rune-go/tok"
)

// Text is shaped once at refSize and scaled, so resizing or zooming never reshapes.
const refSize = 512

// Options controls line breaking.
type Options struct {
	// Width available, in points; +Inf or 0 with Wrap unset means one unbroken line per "\n".
	Width float64
	// Wrap breaks lines at Width.
	Wrap bool
	// Truncate ends the last permitted line with an ellipsis when text is cut.
	Truncate bool
	// MaxLines limits wrapped text; 0 is unlimited.
	MaxLines int
	// KeepSpaces lets trailing spaces take up room, as an editor needs.
	KeepSpaces bool
}

// Glyph is a positioned glyph. X and Y are points from the line's left edge and baseline.
type Glyph struct {
	Face *font.Face
	ID   font.GID
	X, Y float64
}

// Line is one laid-out line.
type Line struct {
	// Top and Baseline are offsets from the paragraph's top, Width the advance, all in points.
	Top, Baseline, Width float64
	// Start and End delimit the line's runes, excluding a trailing newline.
	Start, End int
	Glyphs     []Glyph
	spans      []span
}

// span is the horizontal extent of one cluster.
type span struct {
	start, end int
	x0, x1     float64
	rtl        bool
}

// Paragraph is laid-out text.
type Paragraph struct {
	Style     tok.TextStyle
	W, H      float64
	Lines     []Line
	Truncated bool
}

type shapeKey struct {
	s        string
	family   tok.Family
	weight   float64
	tracking float64 // per em
}

type layoutKey struct {
	shapeKey
	size, line, scale float64
	opt               Options
}

type shaped struct {
	runes []rune
	runs  []shaping.Output
}

// Engine shapes and caches text. It is not safe for concurrent use.
type Engine struct {
	browser browser
	fonts   fonts
	shaper  shaping.HarfbuzzShaper
	seg     shaping.Segmenter
	wrapper shaping.LineWrapper
	shapes  cache[shapeKey, *shaped]
	layouts cache[layoutKey, *Paragraph]
	masks   cache[maskKey, *Mask]
	paths   cache[pathKey, *Mask]
}

// NewEngine returns an engine with the bundled fonts.
func NewEngine() *Engine { return &Engine{} }

// Layout lays s out in style st. scale is device pixels per point: line boxes and baselines land
// on whole device pixels.
func (e *Engine) Layout(s string, st tok.TextStyle, opt Options, scale float64) *Paragraph {
	if !opt.Wrap && !opt.Truncate || math.IsInf(opt.Width, 1) {
		opt.Width, opt.Wrap, opt.Truncate, opt.MaxLines = 0, false, false, 0
	}
	sk := shapeKey{family: st.Family, weight: st.Weight, tracking: st.Tracking / st.Size}
	key := layoutKey{shapeKey: sk, size: st.Size, line: st.Line(), scale: scale, opt: opt}
	key.s = s
	if p, ok := e.layouts.get(key); ok {
		return p
	}
	p := &Paragraph{Style: st}
	k := st.Size / refSize
	face := e.fonts.face(st)
	ext, _ := face.FontHExtents()
	em := st.Size * scale / float64(face.Upem())
	asc, desc := math.Round(float64(ext.Ascender)*em), math.Round(-float64(ext.Descender)*em)
	line := st.Line() * scale
	over := asc + math.Floor((line-asc-desc)/2)

	at := 0
	paras := strings.Split(s, "\n")
	for i, para := range paras {
		sk.s = para
		sh := e.shape(sk, face)
		left := 0
		if opt.MaxLines > 0 {
			if left = opt.MaxLines - len(p.Lines); left <= 0 {
				p.Truncated = true
				break
			}
		}
		for _, runs := range e.breakLines(sh, sk, face, opt, st, left, i < len(paras)-1, p) {
			top := float64(len(p.Lines)) * line
			p.Lines = append(p.Lines, buildLine(runs, at, k, top/scale, (top+over)/scale))
		}
		last := &p.Lines[len(p.Lines)-1]
		if len(sh.runes) == 0 {
			last.Start, last.End = at, at
		}
		at += len(sh.runes) + 1
	}
	for i := range p.Lines {
		p.W = max(p.W, p.Lines[i].Width)
	}
	p.H = float64(len(p.Lines)) * st.Line()
	e.layouts.put(key, p)
	return p
}

func (e *Engine) breakLines(sh *shaped, sk shapeKey, face *font.Face, opt Options, st tok.TextStyle, left int, more bool, p *Paragraph) []shaping.Line {
	if len(sh.runes) == 0 {
		return []shaping.Line{nil}
	}
	width := 1 << 24
	if opt.Wrap || opt.Truncate {
		width = min(width, int(math.Ceil(opt.Width/st.Size*refSize+0.5)))
	}
	cfg := shaping.WrapConfig{Direction: direction(sh), DisableTrailingWhitespaceTrim: opt.KeepSpaces}
	if !opt.Wrap {
		left = 1
	}
	if opt.Truncate && left > 0 {
		cfg.TruncateAfterLines, cfg.TextContinues = left, more && left == 1
		if !opt.Wrap {
			cfg.BreakPolicy, cfg.TextContinues = shaping.Always, false
		}
		dots := sk
		dots.s = "…"
		cfg.Truncator = e.shape(dots, face).runs[0]
	} else if opt.Wrap && left > 0 {
		cfg.TruncateAfterLines = left
	}
	// The wrapper trims advances in place, so it works on copies.
	runs := make([]shaping.Output, len(sh.runs))
	for i, r := range sh.runs {
		runs[i] = r
		runs[i].Glyphs = append([]shaping.Glyph(nil), r.Glyphs...)
	}
	lines, cut := e.wrapper.WrapParagraph(cfg, width, sh.runes, shaping.NewSliceIterator(runs))
	p.Truncated = p.Truncated || cut > 0
	// The result aliases the wrapper's scratch space.
	out := make([]shaping.Line, len(lines))
	for i, l := range lines {
		out[i] = append(shaping.Line(nil), l...)
	}
	return out
}

func direction(sh *shaped) di.Direction {
	if len(sh.runs) > 0 {
		return sh.runs[0].Direction
	}
	return di.DirectionLTR
}

func (e *Engine) shape(k shapeKey, face *font.Face) *shaped {
	if sh, ok := e.shapes.get(k); ok {
		return sh
	}
	sh := &shaped{runes: []rune(k.s)}
	if len(sh.runes) > 0 {
		dir := di.DirectionLTR
		for _, r := range sh.runes {
			if (r >= 0x590 && r < 0x900) || (r >= 0xfb1d && r < 0xfeff) {
				dir = di.DirectionRTL
				break
			} else if r > 0x40 {
				break
			}
		}
		in := shaping.Input{Text: sh.runes, RunEnd: len(sh.runes), Direction: dir, Face: face,
			Size: fixed.I(refSize), Language: language.NewLanguage("en")}
		for _, part := range splitSpaces(e.seg.Split(in, resolver{&e.fonts, face}), face) {
			run := e.shaper.Shape(part)
			e.browser.patch(&run, sh.runes, k.weight)
			if k.tracking != 0 {
				run.AddLetterSpacing(fixed.Int26_6(k.tracking*refSize*64), false, false)
			}
			sh.runs = append(sh.runs, run)
		}
	}
	e.shapes.put(k, sh)
	return sh
}

// splitSpaces gives the spaces between words in other fonts the width they have in the main one.
// Emoji fonts in particular have very wide ones.
func splitSpaces(parts []shaping.Input, face *font.Face) []shaping.Input {
	var out []shaping.Input
	for _, p := range parts {
		for i := p.RunStart; i < p.RunEnd && p.Face != face; i++ {
			if p.Text[i] != ' ' {
				continue
			}
			if i > p.RunStart {
				word := p
				word.RunEnd = i
				out = append(out, word)
			}
			space := p
			space.RunStart, space.RunEnd, space.Face = i, i+1, face
			out = append(out, space)
			p.RunStart = i + 1
		}
		if p.RunStart < p.RunEnd {
			out = append(out, p)
		}
	}
	return out
}

func buildLine(runs shaping.Line, at int, k, top, baseline float64) Line {
	l := Line{Top: top, Baseline: baseline, Start: math.MaxInt}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].VisualIndex < runs[j].VisualIndex })
	pt := func(v fixed.Int26_6) float64 { return float64(v) / 64 * k }
	x := 0.0
	for _, r := range runs {
		rtl := r.Direction.Progression() == di.TowardTopLeft
		for i := 0; i < len(r.Glyphs); {
			n := max(r.Glyphs[i].GlyphsCount(), 1)
			first, x0 := r.Glyphs[i], x
			for _, g := range r.Glyphs[i:min(i+n, len(r.Glyphs))] {
				l.Glyphs = append(l.Glyphs, Glyph{r.Face, g.GlyphID, x + pt(g.XOffset), -pt(g.YOffset)})
				x += pt(g.Advance)
			}
			start := at + first.TextIndex()
			l.spans = append(l.spans, span{start, start + first.RunesCount(), x0, x, rtl})
			i += n
		}
		l.Start, l.End = min(l.Start, at+r.Runes.Offset), max(l.End, at+r.Runes.Offset+r.Runes.Count)
	}
	l.Width = x
	return l
}

// Caret returns the line and x offset of the caret before rune i.
func (p *Paragraph) Caret(i int) (line int, x float64) {
	for n := range p.Lines {
		if i >= p.Lines[n].Start {
			line = n
		}
	}
	return line, p.Lines[line].caret(i)
}

func (l *Line) caret(i int) float64 {
	end := 0.0
	for _, s := range l.spans {
		lead, trail := s.x0, s.x1
		if s.rtl {
			lead, trail = trail, lead
		}
		if i >= s.start && i < s.end {
			return lead + (trail-lead)*float64(i-s.start)/float64(s.end-s.start)
		}
		if i == s.end {
			end = trail
		}
	}
	return end
}

// Index returns the rune position nearest the point (x, y).
func (p *Paragraph) Index(x, y float64) int {
	n := min(max(int(math.Floor(y/p.Style.Line())), 0), len(p.Lines)-1)
	l := &p.Lines[n]
	best, dist := l.Start, math.Inf(1)
	try := func(i int, at float64) {
		if d := math.Abs(at - x); d < dist {
			best, dist = i, d
		}
	}
	for _, s := range l.spans {
		a, b := s.start, s.end
		if s.rtl {
			a, b = b, a
		}
		try(a, s.x0)
		try(b, s.x1)
	}
	return min(max(best, l.Start), l.End)
}

// MinWidth is the width of the widest unbreakable piece of s.
func (e *Engine) MinWidth(s string, st tok.TextStyle, scale float64) float64 {
	return e.Layout(s, st, Options{Wrap: true, Width: 0.01}, scale).W
}

// cache keeps recently used entries in two generations.
type cache[K comparable, V any] struct{ young, old map[K]V }

const cacheLimit = 4096

func (c *cache[K, V]) get(k K) (V, bool) {
	if v, ok := c.young[k]; ok {
		return v, true
	}
	v, ok := c.old[k]
	if ok {
		c.put(k, v)
	}
	return v, ok
}

func (c *cache[K, V]) put(k K, v V) {
	if c.young == nil {
		c.young = map[K]V{}
	}
	if len(c.young) >= cacheLimit {
		c.old, c.young = c.young, map[K]V{}
	}
	c.young[k] = v
}
