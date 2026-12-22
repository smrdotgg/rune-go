package text

import (
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"

	"github.com/go-text/typesetting/font/opentype/tables"

	"github.com/smrdotgg/rune-go/tok"
)

// The widths come from upstream Rune's --tree output for its own hello and settings examples.
func TestWidthsMatchUpstream(t *testing.T) {
	data, err := os.ReadFile("testdata/widths.json")
	if err != nil {
		t.Fatal(err)
	}
	var want []struct {
		Text                     string
		Size, Weight, Line, W, H float64
	}
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	e := NewEngine()
	for _, w := range want {
		if w.H > 1.5*w.Line {
			continue // wrapped; TestWrapping covers it
		}
		p := e.Layout(w.Text, tok.Style(w.Size, w.Weight), Options{}, 2)
		if math.Abs(p.W-w.W) > 0.02 {
			t.Errorf("%q %g/%g: width %.2f, upstream %.2f", w.Text, w.Size, w.Weight, p.W, w.W)
		}
	}
}

func TestWrapping(t *testing.T) {
	e := NewEngine()
	// Upstream breaks this into these lines at 312 points.
	p := e.Layout("Custom macOS app-menu About item (MenuItem::about), replacing AppKit's standard About panel.",
		tok.Body, Options{Wrap: true, Width: 312}, 2)
	if len(p.Lines) != 3 || math.Abs(p.W-291.09) > 0.02 {
		t.Errorf("%d lines, %.2f wide; upstream has 3 and 291.09", len(p.Lines), p.W)
	}
	p = e.Layout("a long label that cannot fit", tok.Body, Options{Truncate: true, Width: 60}, 1)
	if !p.Truncated || p.W > 60 {
		t.Errorf("truncated %v, width %v", p.Truncated, p.W)
	}
}

func TestCaretAndIndexAgree(t *testing.T) {
	e := NewEngine()
	p := e.Layout("héllo wörld", tok.Body, Options{}, 1)
	for i := range 12 {
		if _, x := p.Caret(i); p.Index(x, 5) != i {
			t.Errorf("caret %d is at %.2f, which maps back to %d", i, x, p.Index(x, 5))
		}
	}
}

func TestEmojiAreDrawn(t *testing.T) {
	e := NewEngine()
	if face := e.fonts.find('😀'); face == nil {
		t.Skip("no emoji font here")
	}
	line := e.Layout("😀", tok.Body, Options{}, 1).Lines[0]
	m, _ := e.Mask(line.Glyphs[0].Face, line.Glyphs[0].ID, 40, 0, false)
	seen := 0
	for i := 0; i+3 < len(m.RGBA); i += 4 {
		if m.RGBA[i+3] > 200 && m.RGBA[i] > m.RGBA[i+2]+60 { // yellow
			seen++
		}
	}
	if m.W < 20 || m.H < 20 || seen < m.W*m.H/4 {
		t.Errorf("%s draws a %d×%d emoji with %d yellow pixels", line.Glyphs[0].Face.Describe().Family, m.W, m.H, seen)
	}
	for _, size := range []float64{14, 28, 64} {
		m, _ := e.Mask(line.Glyphs[0].Face, line.Glyphs[0].ID, size, 0, false)
		if room := line.Width / tok.Body.Size * size; float64(m.X) < -2 || float64(m.X+m.W) > room+2 {
			t.Errorf("at %v an emoji covers %d to %d of its %.1f pixels", size, m.X, m.X+m.W, room)
		}
	}
}

func TestFontsArriveLater(t *testing.T) {
	if NewEngine().fonts.find('你') == nil {
		t.Skip("no Chinese font here")
	}
	defer func(d time.Duration) { patience = d }(patience)
	patience = -1
	e, arrived := NewEngine(), make(chan bool, 1)
	e.InBackground(func() { arrived <- true })
	first := e.Layout("你", tok.Body, Options{}, 1).Lines[0].Glyphs[0]
	if first.ID == 0 { // the index was not ready
		if m, _ := e.Mask(first.Face, first.ID, 20, 0, false); m.W != 0 {
			t.Error("a box shows while fonts load")
		}
		<-arrived
		e.Refresh()
		first = e.Layout("你", tok.Body, Options{}, 1).Lines[0].Glyphs[0]
	}
	if m, _ := e.Mask(first.Face, first.ID, 20, 0, false); first.ID == 0 || m.W == 0 {
		t.Error("the character never showed")
	}
}

func TestColourLines(t *testing.T) {
	red, blue := ink{1, 0, 0, 1}, ink{0, 0, 1, 1}
	line := []stop{{0.25, red}, {0.75, blue}}
	for _, c := range []struct {
		extend tables.Extend
		at     float64
		want   ink
	}{
		{tables.ExtendPad, 0, red}, {tables.ExtendPad, 0.5, ink{0.5, 0, 0.5, 1}}, {tables.ExtendPad, 9, blue},
		{tables.ExtendRepeat, 0.75, red}, {tables.ExtendRepeat, 0, ink{0.5, 0, 0.5, 1}},
		{tables.ExtendReflect, 0.75, blue}, {tables.ExtendReflect, 1.25, red},
	} {
		if got := along(line, c.extend, c.at); got != c.want {
			t.Errorf("extend %d at %v: %v, want %v", c.extend, c.at, got, c.want)
		}
	}
	half := ink{0.5, 0, 0, 0.5}
	if got := composite(tables.CompositeSrcOver, half, blue); got != (ink{0.5, 0, 0.5, 1}) {
		t.Errorf("half red over blue is %v", got)
	}
	if got := composite(tables.CompositeMultiply, red, blue); got != (ink{0, 0, 0, 1}) {
		t.Errorf("red multiplied by blue is %v", got)
	}
}
