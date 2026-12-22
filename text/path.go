package text

import (
	"image"
	"math"
	"strconv"

	"golang.org/x/image/vector"
)

type pathKey struct {
	d     string
	scale float32
}

// PathMask rasterizes a filled SVG path at scale pixels per unit.
func (e *Engine) PathMask(d string, scale float64) *Mask {
	key := pathKey{d, float32(scale)}
	if m, ok := e.paths.get(key); ok {
		return m
	}
	m := rasterizePath(parsePath(d), scale)
	e.paths.put(key, m)
	return m
}

type pathSeg struct {
	op byte // M, L, C or Z
	p  [6]float64
}

// parsePath reads the M, L, H, V, C, S, Q, T and Z commands, absolute or relative. It stops at
// anything else, elliptical arcs included.
func parsePath(d string) []pathSeg {
	var out []pathSeg
	var x, y, sx, sy, cx, cy float64
	i := 0
	number := func() (float64, bool) {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t') {
			i++
		}
		start, dot := i, false
		for i < len(d) {
			ch := d[i]
			switch {
			case ch >= '0' && ch <= '9':
			case ch == '.' && !dot:
				dot = true
			case (ch == '-' || ch == '+') && (i == start || d[i-1] == 'e'):
			case ch == 'e':
			default:
				goto done
			}
			i++
		}
	done:
		v, err := strconv.ParseFloat(d[start:i], 64)
		return v, err == nil
	}
	cmd, prev := byte(0), byte(0)
	for {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t') {
			i++
		}
		if i >= len(d) {
			return out
		}
		if ch := d[i]; (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') {
			cmd = ch
			i++
		} else if cmd == 'M' || cmd == 'm' {
			cmd-- // further pairs after a move are lines
		} else if cmd == 0 || cmd|0x20 == 'z' {
			return out
		}
		rel := cmd >= 'a'
		up := cmd &^ 0x20
		n := map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'T': 2, 'Z': 0}
		count, ok := n[up]
		if !ok {
			return out
		}
		var a [6]float64
		for k := range count {
			v, ok := number()
			if !ok {
				return out
			}
			if rel {
				if up == 'V' || (up != 'H' && k%2 == 1) {
					v += y
				} else {
					v += x
				}
			}
			a[k] = v
		}
		quad := func(qx, qy, ex, ey float64) {
			out = append(out, pathSeg{'C', [6]float64{x + 2*(qx-x)/3, y + 2*(qy-y)/3, ex + 2*(qx-ex)/3, ey + 2*(qy-ey)/3, ex, ey}})
			cx, cy, x, y = qx, qy, ex, ey
		}
		switch up {
		case 'M':
			x, y, sx, sy = a[0], a[1], a[0], a[1]
			out = append(out, pathSeg{'M', a})
		case 'L', 'H', 'V':
			if up == 'H' {
				a[1] = y
			} else if up == 'V' {
				a[0], a[1] = x, a[0]
			}
			x, y = a[0], a[1]
			out = append(out, pathSeg{'L', a})
		case 'C':
			out = append(out, pathSeg{'C', a})
			cx, cy, x, y = a[2], a[3], a[4], a[5]
		case 'S':
			hx, hy := x, y
			if prev == 'C' || prev == 'S' {
				hx, hy = 2*x-cx, 2*y-cy
			}
			out = append(out, pathSeg{'C', [6]float64{hx, hy, a[0], a[1], a[2], a[3]}})
			cx, cy, x, y = a[0], a[1], a[2], a[3]
		case 'Q':
			quad(a[0], a[1], a[2], a[3])
		case 'T':
			hx, hy := x, y
			if prev == 'Q' || prev == 'T' {
				hx, hy = 2*x-cx, 2*y-cy
			}
			quad(hx, hy, a[0], a[1])
		case 'Z':
			x, y = sx, sy
			out = append(out, pathSeg{op: 'Z'})
		}
		prev = up
	}
}

func rasterizePath(segs []pathSeg, k float64) *Mask {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range segs {
		n := map[byte]int{'M': 2, 'L': 2, 'C': 6}[s.op]
		for i := 0; i < n; i += 2 {
			x0, x1 = min(x0, s.p[i]*k), max(x1, s.p[i]*k)
			y0, y1 = min(y0, s.p[i+1]*k), max(y1, s.p[i+1]*k)
		}
	}
	left, top := math.Floor(x0), math.Floor(y0)
	w, h := math.Ceil(x1)-left, math.Ceil(y1)-top
	if !(w > 0 && h > 0 && w <= 4096 && h <= 4096) {
		return &Mask{}
	}
	r := vector.NewRasterizer(int(w), int(h))
	x := func(v float64) float32 { return float32(v*k - left) }
	y := func(v float64) float32 { return float32(v*k - top) }
	for _, s := range segs {
		p := &s.p
		switch s.op {
		case 'M':
			r.ClosePath()
			r.MoveTo(x(p[0]), y(p[1]))
		case 'L':
			r.LineTo(x(p[0]), y(p[1]))
		case 'C':
			r.CubeTo(x(p[0]), y(p[1]), x(p[2]), y(p[3]), x(p[4]), y(p[5]))
		case 'Z':
			r.ClosePath()
		}
	}
	r.ClosePath()
	img := image.NewAlpha(image.Rect(0, 0, int(w), int(h)))
	r.Draw(img, img.Bounds(), image.Opaque, image.Point{})
	return &Mask{X: int(left), Y: int(top), W: int(w), H: int(h), Cover: img.Pix}
}
