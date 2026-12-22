package raster

import (
	"bytes"
	"testing"

	"github.com/smrdotgg/rune-go/color"
)

func all(p *Pixels) Rect { return Rect{X1: float64(p.W), Y1: float64(p.H)} }

func TestBoxFillsItsPixelsAndNoOthers(t *testing.T) {
	p := New(8, 8)
	red := color.MustHex("#ff0000")
	Paint(p, []Op{{Rect: Rect{2, 2, 6, 6}, Fill: red}}, all(p))
	at := func(x, y int) [4]uint8 { return [4]uint8(p.Pix[(y*8+x)*4:]) }
	if at(3, 3) != [4]uint8{255, 0, 0, 255} || at(1, 3)[0] != 0 || at(6, 6)[0] != 0 {
		t.Errorf("inside %v, outside %v %v", at(3, 3), at(1, 3), at(6, 6))
	}
}

// Repainting only what changed must give the same picture as painting it all.
func TestDamageRepaintsExactlyWhatChanged(t *testing.T) {
	scene := func(x float64) []Op {
		r := Radii{6, 6, 6, 6}
		return []Op{
			{Rect: Rect{0, 0, 200, 120}, Fill: color.MustHex("#202428")},
			{Kind: Shadow, Rect: Rect{x, 30, x + 40, 70}, Radii: r, Sigma: 6, Fill: color.Black.Alpha(0.5)},
			{Rect: Rect{x, 30, x + 40, 70}, Radii: r, Fill: color.MustHex("#4392f7")},
			{Rect: Rect{150, 80, 190, 110}, Radii: r, Fill: color.White.Alpha(0.3)},
		}
	}
	var d Damage
	part := New(200, 120)
	Paint(part, scene(20), all(part))
	d.Next(scene(20))
	if r := d.Next(scene(20)); !r.Empty() {
		t.Errorf("nothing changed, yet %v needs painting", r)
	}
	area := d.Next(scene(27.5))
	if area.Empty() || area.X1-area.X0 > 120 {
		t.Errorf("damage %v", area)
	}
	Paint(part, scene(27.5), area)
	full := New(200, 120)
	Paint(full, scene(27.5), all(full))
	if !bytes.Equal(part.Pix, full.Pix) {
		t.Error("partial and full repaints differ")
	}
}
