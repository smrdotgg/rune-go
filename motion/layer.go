package motion

import "math"

// Eps holds settle thresholds: once the remaining offset and speed stay below them the value
// snaps to its target and costs nothing.
type Eps struct{ Pos, Vel float64 }

// PixelEps is the threshold for positions and sizes, below 1/128 of a device pixel.
func PixelEps(scale float64) Eps {
	p := 1 / (128 * max(scale, 1))
	return Eps{p, p * 10}
}

// Thresholds for unitless lanes.
var (
	ColorEps = Eps{1.0 / 1024, 10.0 / 1024}
	ScaleEps = Eps{1e-5, 1e-4}
)

type kind uint8

const (
	kindRest     kind = iota
	kindUnder         // e^{−στ}(A cos ωd τ + B sin ωd τ)
	kindCritical      // (A + Bτ) e^{−ωτ}
	kindOver          // c1 e^{r1 τ} + c2 e^{r2 τ}
	kindDecay         // A e^{−kτ}
	kindTween
)

const maxSettle = 120.0

// layer is one analytic segment: value(t) = target + offset(t − t0), with offset decaying to 0.
type layer struct {
	t0, end float64
	c       [6]float64
	kind    kind
	easing  Easing
}

func springLayer(s Spring, t0, a, v0 float64) layer {
	if a == 0 && v0 == 0 {
		return layer{}
	}
	w, z := s.Omega(), s.Zeta()
	l := layer{t0: t0}
	switch {
	case math.Abs(z-1) < 1e-4:
		b := v0 + w*a
		l.kind, l.c = kindCritical, [6]float64{a, b, b - w*a, -w * b, w}
	case z < 1:
		sigma, wd := z*w, w*math.Sqrt(1-z*z)
		b := (v0 + sigma*a) / wd
		l.kind, l.c = kindUnder, [6]float64{a, b, b*wd - sigma*a, -a*wd - sigma*b, sigma, wd}
	default:
		sum := z + math.Sqrt(z*z-1)
		r1, r2 := -w/sum, -w*sum
		l.kind, l.c = kindOver, [6]float64{(v0 - r2*a) / (r1 - r2), (r1*a - v0) / (r1 - r2), r1, r2}
	}
	return l
}

func decayLayer(k, t0, v0 float64, eps Eps) layer {
	if v0 == 0 || k <= 0 {
		return layer{}
	}
	a := -v0 / k
	tau := max(math.Log(math.Abs(a)/eps.Pos), math.Log(math.Abs(v0)/eps.Vel)) / k
	return layer{kind: kindDecay, t0: t0, end: t0 + min(max(tau, 0), maxSettle), c: [6]float64{a, k}}
}

func (l *layer) sample(now float64) (x, v float64) {
	if l.kind == kindRest || now >= l.end {
		return 0, 0
	}
	t, c := max(now-l.t0, 0), &l.c
	switch l.kind {
	case kindUnder:
		e := math.Exp(-c[4] * t)
		s, co := math.Sincos(c[5] * t)
		return e * (c[0]*co + c[1]*s), e * (c[2]*co + c[3]*s)
	case kindCritical:
		e := math.Exp(-c[4] * t)
		return (c[0] + c[1]*t) * e, (c[2] + c[3]*t) * e
	case kindOver:
		e1, e2 := math.Exp(c[2]*t), math.Exp(c[3]*t)
		return c[0]*e1 + c[1]*e2, c[0]*c[2]*e1 + c[1]*c[3]*e2
	case kindDecay:
		e := math.Exp(-c[1] * t)
		return c[0] * e, -c[1] * c[0] * e
	default: // kindTween
		u := min(t*c[2], 1)
		y, dy := l.easing.At(u)
		w := 1 - u
		// c[3] is velocity carried in from the previous motion; it fades out by the end.
		return c[0]*(1-y) + c[3]*t*w*w, -c[0]*dy*c[2] + c[3]*w*(1-3*u)
	}
}

// settleAfter is the time after which |offset| ≤ eps.Pos and |velocity| ≤ eps.Vel for good.
func (l *layer) settleAfter(eps Eps) float64 {
	c := &l.c
	var t float64
	switch l.kind {
	case kindUnder:
		t = max(math.Log(math.Hypot(c[0], c[1])/eps.Pos), math.Log(math.Hypot(c[2], c[3])/eps.Vel)) / c[4]
	case kindCritical:
		w := c[4]
		// (a + bτ)e^{−ωτ} has one extremum, so its remaining maximum is there or at τ.
		tail := func(a, b, t float64) float64 {
			at := func(t float64) float64 { return math.Abs((a + b*t) * math.Exp(-w*t)) }
			if b != 0 {
				if ext := 1/w - a/b; ext > t {
					return max(at(t), at(ext))
				}
			}
			return at(t)
		}
		t = bisect(func(t float64) bool { return tail(c[0], c[1], t) <= eps.Pos && tail(c[2], c[3], t) <= eps.Vel }, 1/w)
	case kindOver:
		r1, r2 := c[2], c[3]
		tail := func(a, b, t float64) float64 {
			at := func(t float64) float64 { return math.Abs(a*math.Exp(r1*t) + b*math.Exp(r2*t)) }
			if ratio := -(b * r2) / (a * r1); ratio > 0 && !math.IsInf(ratio, 0) {
				if ext := math.Log(ratio) / (r1 - r2); ext > t {
					return max(at(t), at(ext))
				}
			}
			return at(t)
		}
		t = bisect(func(t float64) bool {
			return tail(c[0], c[1], t) <= eps.Pos && tail(c[0]*r1, c[1]*r2, t) <= eps.Vel
		}, -1/r1)
	}
	if math.IsNaN(t) {
		return maxSettle
	}
	return min(max(t, 0), maxSettle)
}

// bisect finds the smallest t ≥ 0 with ok(t), for a predicate that stays true once true.
func bisect(ok func(float64) bool, scale float64) float64 {
	if ok(0) {
		return 0
	}
	hi := max(scale, 1e-3)
	for !ok(hi) {
		if hi *= 2; hi > maxSettle {
			return maxSettle
		}
	}
	lo := 0.0
	for range 40 {
		if mid := (lo + hi) / 2; ok(mid) {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}
