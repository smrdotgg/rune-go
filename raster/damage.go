package raster

import "hash/maphash"

// Damage finds what changed between consecutive display lists.
type Damage struct {
	seed maphash.Seed
	prev []mark
	cur  []mark
	init bool
}

type mark struct {
	sum    uint64
	bounds Rect
}

// Next returns the area to repaint for ops, which is empty when nothing changed.
func (d *Damage) Next(ops []Op) Rect {
	if !d.init {
		d.seed, d.init = maphash.MakeSeed(), true
	}
	d.prev, d.cur = d.cur, d.prev[:0]
	for i := range ops {
		d.cur = append(d.cur, mark{ops[i].sum(d.seed), ops[i].Bounds()})
	}
	a, b := d.prev, d.cur
	for len(a) > 0 && len(b) > 0 && a[0].sum == b[0].sum {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1].sum == b[len(b)-1].sum {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	var out Rect
	if len(a) == len(b) {
		for i := range a {
			if a[i].sum != b[i].sum {
				out = out.Union(a[i].bounds).Union(b[i].bounds)
			}
		}
		return out
	}
	for _, m := range a {
		out = out.Union(m.bounds)
	}
	for _, m := range b {
		out = out.Union(m.bounds)
	}
	return out
}

// Reset forgets the last frame.
func (d *Damage) Reset() { d.cur = d.cur[:0] }

func (o *Op) sum(seed maphash.Seed) uint64 {
	var h maphash.Hash
	h.SetSeed(seed)
	maphash.WriteComparable(&h, struct {
		kind         Kind
		rect, hole   Rect
		radii, hr    Radii
		fill, fill2  any
		gradient     bool
		dir          [2]float64
		border       any
		bw, sig, alp float64
		img          *Pixels
	}{o.Kind, o.Rect, o.Hole, o.Radii, o.HoleRadii, o.Fill, o.Fill2, o.Gradient, o.Dir, o.Border, o.BorderWidth, o.Sigma, o.Alpha, o.Image})
	for _, g := range o.Glyphs {
		maphash.WriteComparable(&h, g)
	}
	for c := o.Clip; c != nil; c = c.Parent {
		maphash.WriteComparable(&h, struct {
			box   Rect
			radii Radii
			fade  [4]float64
		}{c.Box, c.Radii, c.Fade})
	}
	return h.Sum64()
}
