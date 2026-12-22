package ui

import (
	"fmt"
	"testing"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/raster"
	"github.com/smrdotgg/rune-go/tok"
)

// BenchmarkScrollFrame is a frame of a 1200 × 800 pixel list on the move.
func BenchmarkScrollFrame(b *testing.B) {
	rt := NewRuntime(new(int), func(*int, *Cx) *El {
		return Col(VirtualRows(100000, 32, func(i int) string { return fmt.Sprint("r", i) }, func(i int) *El {
			return Text(fmt.Sprintf("Row %d of the list, with some words in it", i)).Font(tok.Body).Color(color.Black)
		})).Key("list").WFull().HFull().Scroll(ScrollSpec{}).Fill(color.White)
	}, 600, 400, Env{Scale: 2})
	rt.Frame(0)
	px := raster.New(1200, 800)
	for b.Loop() {
		rt.Scroll(100, 100, 0, 7)
		rt.Frame(1.0 / 60)
		raster.Paint(px, rt.ops, raster.Rect{X1: 1200, Y1: 800})
	}
}

func BenchmarkFill(b *testing.B) {
	px := raster.New(1200, 800)
	ops := []raster.Op{{Kind: raster.Box, Rect: raster.Rect{X1: 1200, Y1: 800}, Fill: color.White}}
	for b.Loop() {
		raster.Paint(px, ops, raster.Rect{X1: 1200, Y1: 800})
	}
}
