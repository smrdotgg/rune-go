package motion

import "math"

// Track animates one scalar. The zero value rests at 0.
type Track struct {
	target float64
	l      layer
}

// At returns a track resting at x.
func At(x float64) Track { return Track{target: x} }

// Target is where the track is heading.
func (t *Track) Target() float64 { return t.target }

// Moving reports whether the track is still in flight at now.
func (t *Track) Moving(now float64) bool { return t.l.kind != kindRest && now < t.l.end }

// Sample returns position and velocity at now.
func (t *Track) Sample(now float64) (x, v float64) {
	o, v := t.l.sample(now)
	return t.target + o, v
}

// Value is the position at now.
func (t *Track) Value(now float64) float64 {
	o, _ := t.l.sample(now)
	return t.target + o
}

// Snap lands on x at once.
func (t *Track) Snap(x float64) { *t = Track{target: x} }

// Retarget heads for x from the exact position and velocity at now. A nil curve snaps.
func (t *Track) Retarget(now, x float64, c Curve, eps Eps) {
	if x == t.target {
		return
	}
	if c == nil || math.IsNaN(x) || math.IsInf(x, 0) {
		t.Snap(x)
		return
	}
	x0, v0 := t.Sample(now)
	t.target = x
	if math.Abs(x0-x) <= eps.Pos && math.Abs(v0) <= eps.Vel {
		t.l = layer{}
		return
	}
	t.l = c.start(now, x0-x, v0, eps)
}

// Shift moves the target by d without disturbing the motion in progress.
func (t *Track) Shift(d float64) { t.target += d }

// Fling decays from the current position at velocity v, with rate k per second.
func (t *Track) Fling(now, v, k float64, eps Eps) {
	x := t.Value(now)
	t.l = decayLayer(k, now, v, eps)
	t.target = x
	if t.l.kind != kindRest {
		t.target = x + v/k
	}
}
