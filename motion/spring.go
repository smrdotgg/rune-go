// Package motion is a port of rune-motion: closed-form springs, tweens and decays that can be
// sampled at any time and retargeted mid-flight without losing position or velocity.
package motion

import "math"

// Spring is a mass-1 spring described the way people tune one, as in SwiftUI's
// Spring(duration:bounce:).
//
//	ω = 2π / Duration
//	ζ = 1 − Bounce        (Bounce ≥ 0)
//	ζ = 1 / (1 + Bounce)  (Bounce < 0, overdamped)
type Spring struct {
	// Duration is the perceptual duration in seconds (the undamped period).
	Duration float64
	// Bounce lies in (−1, 1): 0 is critically damped, > 0 overshoots, < 0 is overdamped.
	Bounce float64
}

const minDuration = 1e-6

// None makes changes land at once.
var None = Spring{Duration: minDuration}

// New returns a spring, panicking when the parameters cannot describe one.
func New(duration, bounce float64) Spring {
	s := Spring{duration, bounce}
	if !s.Valid() {
		panic("motion: spring duration must be in [1e-6, 1e4) and bounce in (-1, 1)")
	}
	return s
}

// Valid reports whether s describes a spring.
func (s Spring) Valid() bool {
	return s.Duration >= minDuration && s.Duration < 1e4 && s.Bounce > -1 && s.Bounce < 1
}

// FromOmegaZeta builds a spring from angular frequency (rad/s) and damping ratio.
func FromOmegaZeta(omega, zeta float64) Spring {
	if !(omega > 0 && zeta > 0) || math.IsInf(omega, 0) || math.IsInf(zeta, 0) {
		panic("motion: omega and zeta must be positive")
	}
	bounce := 1 - zeta
	if zeta > 1 {
		bounce = 1/zeta - 1
	}
	return New(2*math.Pi/omega, min(max(bounce, -0.999), 0.999))
}

// FromResponse is SwiftUI's .spring(response:dampingFraction:).
func FromResponse(response, dampingFraction float64) Spring {
	return FromOmegaZeta(2*math.Pi/response, dampingFraction)
}

// FromStiffness is the {stiffness, damping, mass} form used by CSS physics and motion.dev.
func FromStiffness(stiffness, damping, mass float64) Spring {
	return FromOmegaZeta(math.Sqrt(stiffness/mass), damping/(2*math.Sqrt(stiffness*mass)))
}

// Omega is the angular frequency in rad/s.
func (s Spring) Omega() float64 { return 2 * math.Pi / s.Duration }

// Zeta is the damping ratio.
func (s Spring) Zeta() float64 {
	if s.Bounce >= 0 {
		return 1 - s.Bounce
	}
	return 1 / (1 + s.Bounce)
}

// Sample returns position and velocity t seconds after leaving x0 at velocity v0 toward target.
func (s Spring) Sample(x0, v0, target, t float64) (x, v float64) {
	l := springLayer(s, 0, x0-target, v0)
	l.end = math.Inf(1)
	o, v := l.sample(t)
	return target + o, v
}

// SettlingDuration is the time until a unit step stays within eps of its target in position and
// 10·eps per second in velocity.
func (s Spring) SettlingDuration(eps float64) float64 {
	l := springLayer(s, 0, -1, 0)
	return l.settleAfter(Eps{eps, eps * 10})
}

// Curve implements [Curve].
func (s Spring) start(t0, offset, v0 float64, eps Eps) layer {
	if s.Duration <= minDuration {
		return layer{}
	}
	l := springLayer(s, t0, offset, v0)
	if l.kind != kindRest {
		l.end = t0 + l.settleAfter(eps)
	}
	return l
}

// Tween is a timed curve.
type Tween struct {
	Duration float64
	Easing   Easing
}

func (w Tween) start(t0, offset, v0 float64, _ Eps) layer {
	if w.Duration <= 0 || (offset == 0 && v0 == 0) {
		return layer{}
	}
	d := min(w.Duration, maxSettle)
	return layer{kind: kindTween, t0: t0, end: t0 + d, c: [6]float64{offset, d, 1 / d, v0}, easing: w.Easing}
}

// Curve is how a value travels to a new target: a [Spring] or a [Tween].
type Curve interface {
	start(t0, offset, v0 float64, eps Eps) layer
}
