package main

import (
	"math"
	"testing"

	"github.com/smrdotgg/rune-go/ui"
)

// The same test upstream's hello example has.
func TestTapFlipsTheSwitchAndTheKnobSpringsAcross(t *testing.T) {
	rt := app.NewRuntime(ui.Env{SystemDark: true, Scale: 2})
	rt.Frame(0)
	knob := func() float64 { x, _, _, _, _ := rt.Presented("knob"); return x }
	off := knob()
	x, y, ok := rt.Find("switch")
	if !ok {
		t.Fatal("no switch")
	}
	rt.PointerDown(x, y)
	rt.PointerUp(x, y)
	for range 6 {
		rt.Frame(1. / 60)
	}
	if !rt.State.on {
		t.Fatal("the tap did nothing")
	}
	mid := knob()
	for range 60 {
		rt.Frame(1. / 60)
	}
	on := knob()
	if !(off < mid && mid < on) {
		t.Errorf("the knob should travel: %v, %v, %v", off, mid, on)
	}
	if math.Abs(on-off-16) > 0.01 {
		t.Errorf("the knob moved %v points, want 16", on-off)
	}
}
