package kit

import (
	"math"

	"github.com/smrdotgg/rune-go/motion"
	"github.com/smrdotgg/rune-go/ui"
)

// Slider picks a number. Dragging, clicking the track, the arrow keys, Page Up and Down, Home
// and End all move it, and Escape puts a drag back where it began.
type Slider struct {
	Key, Label      string
	Value, Min, Max float64 // Max 0 with Min 0 means 0 to 1
	// Step rounds values; 0 is continuous, with keys moving a twentieth of the range.
	Step  float64
	Width float64
	// ValueText is what assistive technology reads, such as "50%".
	ValueText string
	Disabled  bool
	// OnChange runs for every move; done is false while a drag is still under way.
	OnChange func(v float64, done bool, tx *ui.Tx)
}

type sliderDrag struct{ start, grab float64 }

func (s Slider) El(k *Kit) *ui.El {
	const h, knob, bar = 24, 18, 4
	if s.Max == s.Min {
		s.Max = s.Min + 1
	}
	if s.Width == 0 {
		s.Width = 180
	}
	fit := func(v float64) float64 {
		if s.Step > 0 {
			v = s.Min + math.Round((v-s.Min)/s.Step)*s.Step
		}
		return min(max(v, s.Min), s.Max)
	}
	travel := s.Width - knob
	x := (fit(s.Value) - s.Min) / (s.Max - s.Min) * travel

	e := ui.Box(
		ui.Box().Key("track").Absolute(0, (h-bar)/2).Size(s.Width, bar).Radius(bar/2).Fill(k.ControlOff).A11yHidden(),
		ui.Box().Key("fill").Absolute(0, (h-bar)/2).Size(x+knob/2, bar).Radius(bar/2).Fill(k.Accent).A11yHidden(),
		ui.Box().Key("knob").Absolute(x, (h-knob)/2).Size(knob, knob).Radius(knob/2).Fill(k.Knob).
			Border(1, k.CardBorder).Shadow(1, 3, k.KnobShadow).A11yHidden(),
	).Key(s.Key).Role("slider").Label(s.Label).Value(s.ValueText).Focusable().Size(s.Width, h).
		Radius(h / 2).Motion(motion.Snappy)

	e.OnDrag(func(d *ui.Drag, tx *ui.Tx) {
		if d.Phase == ui.DragStart {
			st := sliderDrag{start: s.Value, grab: knob / 2}
			if d.X >= x && d.X <= x+knob {
				st.grab = d.X - x // hold the knob where it was picked up
			}
			d.Data = st
		}
		st, ok := d.Data.(sliderDrag)
		if !ok {
			return
		}
		if d.Phase == ui.DragCancel {
			s.OnChange(st.start, true, tx)
			return
		}
		s.OnChange(fit(s.Min+(d.X-st.grab)/travel*(s.Max-s.Min)), d.Phase == ui.DragEnd, tx)
	})
	e.OnKey(func(ev ui.KeyEvent, tx *ui.Tx) bool {
		step := s.Step
		if step <= 0 {
			step = (s.Max - s.Min) / 20
		}
		v := s.Value
		switch ev.Key {
		case "ArrowRight", "ArrowUp":
			v += step
		case "ArrowLeft", "ArrowDown":
			v -= step
		case "PageUp":
			v += 10 * step
		case "PageDown":
			v -= 10 * step
		case "Home":
			v = s.Min
		case "End":
			v = s.Max
		default:
			return false
		}
		s.OnChange(fit(v), true, tx)
		return true
	})
	return dim(e, s.Disabled)
}
