package motion

import "math"

// Easing is a CSS cubic-bezier() timing function. The zero value is linear.
type Easing struct{ X1, Y1, X2, Y2 float64 }

var (
	Linear    = Easing{}
	Ease      = Easing{0.25, 0.1, 0.25, 1}
	EaseIn    = Easing{0.42, 0, 1, 1}
	EaseOut   = Easing{0, 0, 0.58, 1}
	EaseInOut = Easing{0.42, 0, 0.58, 1}
	Enter     = Easing{0.2, 0.8, 0.2, 1}
	Exit      = Easing{0.4, 0, 1, 1}
	Overshoot = Easing{0.34, 1.45, 0.64, 1}
)

// At returns eased progress and its slope at x in [0, 1].
func (e Easing) At(x float64) (y, slope float64) {
	if e == Linear {
		return x, 1
	}
	if x <= 0 {
		x = 0
	} else if x >= 1 {
		x = 1
	}
	cx, bx, ax := coeffs(e.X1, e.X2)
	cy, by, ay := coeffs(e.Y1, e.Y2)
	fx := func(t float64) float64 { return ((ax*t+bx)*t + cx) * t }
	dfx := func(t float64) float64 { return (3*ax*t+2*bx)*t + cx }
	lo, hi, t := 0.0, 1.0, x
	for range 60 {
		d := fx(t) - x
		if math.Abs(d) < 1e-9 {
			break
		}
		if d > 0 {
			hi = t
		} else {
			lo = t
		}
		// Newton while it stays bracketed, bisection where the curve is flat.
		if s := dfx(t); math.Abs(s) > 1e-6 && t-d/s > lo && t-d/s < hi {
			t -= d / s
		} else {
			t = (lo + hi) / 2
		}
	}
	dy, dx := (3*ay*t+2*by)*t+cy, dfx(t)
	if math.Abs(dx) > 1e-9 {
		slope = dy / dx
	}
	return ((ay*t+by)*t + cy) * t, slope
}

func coeffs(a1, a2 float64) (c, b, a float64) {
	c = 3 * a1
	b = 3*(a2-a1) - c
	return c, b, 1 - c - b
}
