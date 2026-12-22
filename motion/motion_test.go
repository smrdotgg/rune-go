package motion

import (
	"math"
	"testing"
)

// integrate steps the spring's equation numerically, as an independent check.
func integrate(s Spring, x, v, t float64) (float64, float64) {
	w, z := s.Omega(), s.Zeta()
	const dt = 1e-5
	for range int(math.Round(t / dt)) {
		v += (-w*w*x - 2*z*w*v) * dt
		x += v * dt
	}
	return x, v
}

func TestSpringsSolveTheirEquation(t *testing.T) {
	for _, s := range []Spring{New(0.3, 0), New(0.4, 0.3), New(0.5, -0.4)} {
		for _, at := range []float64{0.02, 0.1, 0.25} {
			x, v := s.Sample(1, 3, 0, at)
			wx, wv := integrate(s, 1, 3, at)
			if math.Abs(x-wx) > 2e-3 || math.Abs(v-wv) > 4e-2 {
				t.Errorf("%+v at %v: (%v, %v), integrated (%v, %v)", s, at, x, v, wx, wv)
			}
		}
	}
}

func TestRetargetKeepsPositionAndVelocity(t *testing.T) {
	eps := PixelEps(2)
	tr := At(0)
	tr.Retarget(0, 100, Default, eps)
	x0, v0 := tr.Sample(0.08)
	tr.Retarget(0.08, -50, New(0.5, 0.2), eps)
	x1, v1 := tr.Sample(0.08)
	if math.Abs(x0-x1) > 1e-9 || math.Abs(v0-v1) > 1e-6 {
		t.Errorf("(%v, %v) became (%v, %v)", x0, v0, x1, v1)
	}
	if !tr.Moving(0.1) || tr.Moving(20) || tr.Value(20) != -50 {
		t.Errorf("should be moving now and exactly at rest later: %v", tr.Value(20))
	}
}

func TestNilCurveSnaps(t *testing.T) {
	tr := At(0)
	tr.Retarget(1, 10, nil, PixelEps(1))
	if tr.Moving(1) || tr.Value(1) != 10 {
		t.Error("a nil curve should land at once")
	}
}
