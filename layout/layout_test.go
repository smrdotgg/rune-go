package layout

import (
	"math"
	"testing"
)

func leaf(w, h float64) *Node { return &Node{Style: Style{W: Pt(w), H: Pt(h)}} }

func check(t *testing.T, name string, n *Node, x, y, w, h float64) {
	t.Helper()
	for _, d := range []float64{n.X - x, n.Y - y, n.W - w, n.H - h} {
		if math.Abs(d) > 1e-6 {
			t.Errorf("%s: [%v %v %v %v], want [%v %v %v %v]", name, n.X, n.Y, n.W, n.H, x, y, w, h)
			return
		}
	}
}

func TestRowGrowGapAndPadding(t *testing.T) {
	a, b := leaf(20, 10), leaf(20, 10)
	g := &Node{Style: Style{Grow: 1, Basis: Pt(0)}}
	root := &Node{Style: Style{Pad: [4]float64{10, 5, 10, 5}, Gap: 4}, Children: []*Node{a, g, b}}
	root.Compute(200, 60)
	check(t, "a", a, 10, 5, 20, 10)
	check(t, "grow", g, 34, 5, 132, 50)
	check(t, "b", b, 170, 5, 20, 10)
}

func TestColumnCentersAndJustifies(t *testing.T) {
	a, b := leaf(20, 10), leaf(40, 10)
	root := &Node{Style: Style{Column: true, Items: Center, Justify: Between}, Children: []*Node{a, b}}
	root.Compute(100, 100)
	check(t, "a", a, 40, 0, 20, 10)
	check(t, "b", b, 30, 90, 40, 10)
}

func TestAbsoluteAndFractions(t *testing.T) {
	a := &Node{Style: Style{Absolute: true, W: Frac(0.5), H: Pt(10)}}
	a.Style.Inset[Right], a.Style.Inset[Bottom] = Pt(4), Pt(6)
	root := &Node{Children: []*Node{a}}
	root.Compute(100, 50)
	check(t, "a", a, 46, 34, 50, 10)
}

func TestWrapStartsNewLines(t *testing.T) {
	kids := []*Node{leaf(40, 10), leaf(40, 10), leaf(40, 10)}
	root := &Node{Style: Style{Wrap: true, Gap: 5, Items: Start}, Children: kids}
	root.Compute(100, math.NaN())
	if kids[1].Y != kids[0].Y || kids[2].Y <= kids[0].Y || kids[2].X != 0 {
		t.Errorf("third child at (%v, %v)", kids[2].X, kids[2].Y)
	}
}
