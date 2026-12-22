// Package color holds linear-sRGB colours with straight alpha, authored in OKLCH and animated in
// premultiplied Oklab.
package color

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Color is linear sRGB with straight alpha.
type Color struct{ R, G, B, A float64 }

var (
	Transparent = Color{}
	White       = Color{1, 1, 1, 1}
	Black       = Color{0, 0, 0, 1}
)

// OKLCH returns an opaque colour; h is in degrees.
func OKLCH(l, c, h float64) Color { return OKLCHA(l, c, h, 1) }

// OKLCHA is [OKLCH] with alpha.
func OKLCHA(l, c, h, a float64) Color {
	s, co := math.Sincos(h * math.Pi / 180)
	return fromOklab(l, c*co, c*s, a)
}

// Hex parses #rgb, #rrggbb or #rrggbbaa.
func Hex(s string) (Color, error) {
	h := strings.TrimPrefix(s, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) == 6 {
		h += "ff"
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if err != nil || len(h) != 8 {
		return Color{}, fmt.Errorf("color: bad hex %q", s)
	}
	return RGBA8(uint8(n>>24), uint8(n>>16), uint8(n>>8), uint8(n)), nil
}

// MustHex is [Hex] for constants.
func MustHex(s string) Color {
	c, err := Hex(s)
	if err != nil {
		panic(err)
	}
	return c
}

// RGBA8 decodes 8-bit sRGB channels with straight alpha.
func RGBA8(r, g, b, a uint8) Color {
	return Color{Decode(float64(r) / 255), Decode(float64(g) / 255), Decode(float64(b) / 255), float64(a) / 255}
}

// Alpha returns c with alpha a.
func (c Color) Alpha(a float64) Color { c.A = a; return c }

// SRGB returns gamma-encoded channels and alpha.
func (c Color) SRGB() (r, g, b, a float64) {
	return Encode(clamp(c.R)), Encode(clamp(c.G)), Encode(clamp(c.B)), clamp(c.A)
}

// String formats c as #rrggbbaa.
func (c Color) String() string {
	r, g, b, a := c.SRGB()
	q := func(x float64) int { return int(x*255 + 0.5) }
	return fmt.Sprintf("#%02x%02x%02x%02x", q(r), q(g), q(b), q(a))
}

// Decode converts one sRGB-encoded channel to linear light.
func Decode(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// Encode converts one linear channel to sRGB.
func Encode(c float64) float64 {
	if c <= 0.0031308 {
		return c * 12.92
	}
	return 1.055*math.Pow(c, 1/2.4) - 0.055
}

// Lanes returns premultiplied Oklab [L·α, a·α, b·α, α], the space colours animate in.
func (c Color) Lanes() [4]float64 {
	l := math.Cbrt(0.41222147*c.R + 0.53633255*c.G + 0.051445995*c.B)
	m := math.Cbrt(0.2119035*c.R + 0.6806995*c.G + 0.10739696*c.B)
	s := math.Cbrt(0.08830246*c.R + 0.28171885*c.G + 0.6299787*c.B)
	return [4]float64{
		(0.21045426*l + 0.7936178*m - 0.004072047*s) * c.A,
		(1.9779985*l - 2.4285922*m + 0.4505937*s) * c.A,
		(0.025904037*l + 0.78277177*m - 0.80867577*s) * c.A,
		c.A,
	}
}

// FromLanes inverts [Color.Lanes].
func FromLanes(v [4]float64) Color {
	if !(v[3] > 1e-6) {
		return Transparent
	}
	// Dividing by the raw alpha keeps lightness steady when a bouncy spring overshoots 1.
	return fromOklab(v[0]/v[3], v[1]/v[3], v[2]/v[3], clamp(v[3]))
}

// Mix interpolates from c to d in premultiplied Oklab.
func (c Color) Mix(d Color, t float64) Color {
	a, b := c.Lanes(), d.Lanes()
	for i := range a {
		a[i] += (b[i] - a[i]) * t
	}
	return FromLanes(a)
}

func fromOklab(ll, a, b, alpha float64) Color {
	l := ll + 0.39633778*a + 0.21580376*b
	m := ll - 0.105561346*a - 0.06385417*b
	s := ll - 0.08948418*a - 1.2914855*b
	l, m, s = l*l*l, m*m*m, s*s*s
	return Color{
		clamp(4.0767417*l - 3.3077116*m + 0.23096994*s),
		clamp(-1.268438*l + 2.6097574*m - 0.34131938*s),
		clamp(-0.0041960863*l - 0.7034186*m + 1.7076147*s),
		alpha,
	}
}

func clamp(x float64) float64 { return min(max(x, 0), 1) }
