package text

import (
	"encoding/json"
	"math"
	"os"
	"testing"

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
