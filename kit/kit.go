// Package kit is a set of ready-made controls: buttons, switches, sliders, fields, menus and
// dialogs. Each is a struct you fill in and turn into an element with El.
package kit

import (
	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/motion"
	"github.com/smrdotgg/rune-go/tok"
	"github.com/smrdotgg/rune-go/ui"
)

// Kit is the look the controls share.
type Kit struct {
	tok.Theme
	Accent color.Color
	Hair   float64 // one device pixel
	Dark   bool
}

// New returns the look for an appearance and an accent from [tok.Accent]. It also colours the
// focus ring to match.
func New(cx *ui.Cx, dark bool, accent int) *Kit {
	k := &Kit{Theme: tok.For(dark), Accent: tok.Accent(accent, dark), Hair: cx.Hairline(), Dark: dark}
	cx.DefaultFocusRing(ui.Ring{Width: 3, Color: k.Accent.Alpha(0.5)})
	return k
}

const disabledOpacity = 0.45

func dim(e *ui.El, off bool) *ui.El {
	if off {
		return e.Disabled(true).Opacity(disabledOpacity)
	}
	return e
}

// Icons on a 16-point grid, for [Icon].
const (
	Check       = "M3 8.4L3.95 7.45L6.6 10.1L12.05 4.65L13 5.6L6.6 12Z"
	ChevronDown = "M5.1 6L8 8.9L10.9 6L11.8 6.9L8 10.7L4.2 6.9Z"
	Cross       = "M4.4 3.5L12.5 11.6L11.6 12.5L3.5 4.4ZM11.6 3.5L12.5 4.4L4.4 12.5L3.5 11.6Z"
	Plus        = "M7.35 3H8.65V13H7.35ZM3 7.35H13V8.65H3Z"
	Minus       = "M3 7.35H13V8.65H3Z"
)

// Icon draws one of the icons at 16 points.
func Icon(path string, c color.Color) *ui.El {
	return ui.Path(path, 16).Size(16, 16).Color(c).A11yHidden()
}

// Style is a button's prominence.
type Style uint8

const (
	Plain Style = iota
	Primary
	Danger
	Ghost
)

// Button is a push button.
type Button struct {
	Key, Label string
	// Icon replaces the text, which then only names the button for assistive technology.
	Icon     string
	Style    Style
	Disabled bool
	OnPress  func(*ui.Tx)
}

func (b Button) El(k *Kit) *ui.El {
	fill, hover, ink := k.ControlTrack, k.Hover, k.Text
	switch b.Style {
	case Primary:
		fill, hover, ink = k.Accent, color.White.Alpha(0.08), color.White
	case Danger:
		fill, hover, ink = color.OKLCH(0.58, 0.2, 27), color.White.Alpha(0.08), color.White
	case Ghost:
		fill, hover = color.Color{}, k.ControlTrack
	}
	e := ui.Box().Key(b.Key).Role("button").Label(b.Label).Focusable().H(28).Center().
		Radius(tok.RadiusMD).Fill(fill).Hover(hover).Press(k.Press).OnPress(b.OnPress)
	if b.Icon != "" {
		e.W(28).Child(Icon(b.Icon, ink))
	} else {
		e.Px(tok.S3).Child(ui.Text(b.Label).Font(tok.Label).Color(ink).A11yHidden())
	}
	return dim(e, b.Disabled)
}

// Switch turns one thing on or off.
type Switch struct {
	Key, Label string
	On         bool
	Disabled   bool
	OnChange   func(on bool, tx *ui.Tx)
}

func (s Switch) El(k *Kit) *ui.El {
	e := k.Track(s.On).Key(s.Key).Role("switch").Label(s.Label).Checked(s.On).Focusable().
		OnPress(func(tx *ui.Tx) { s.OnChange(!s.On, tx) })
	return dim(e, s.Disabled)
}

// Track is a switch's picture alone, for a row that is itself the control.
func (k *Kit) Track(on bool) *ui.El {
	const w, h, knob, inset = 38, 22, 18, 2
	x, fill := float64(inset), k.ControlOff
	if on {
		x, fill = w-knob-inset, k.Accent
	}
	return ui.Box(
		ui.Box().Key("knob").Size(knob, knob).Absolute(x, inset).Radius(knob/2).Fill(k.Knob).
			Shadow(1, 3, k.KnobShadow).Shadow(0, 0.5, k.Edge),
	).Size(w, h).Radius(h / 2).Fill(fill).Motion(motion.Snappy)
}

// Checkbox is a tick box with its label.
type Checkbox struct {
	Key, Label string
	On         bool
	Disabled   bool
	// HideLabel keeps the label for assistive technology only.
	HideLabel bool
	OnChange  func(on bool, tx *ui.Tx)
}

func (c Checkbox) El(k *Kit) *ui.El {
	fill, edge, show := k.ControlTrack, k.ControlOff, 0.0
	if c.On {
		fill, edge, show = k.Accent, k.Accent, 1
	}
	e := ui.Row(
		ui.Box(Icon(Check, color.White).Key("mark").Opacity(show).Scale(0.6+0.4*show)).Key("box").
			Size(18, 18).Center().Radius(5).Fill(fill).Border(1, edge),
	).Key(c.Key).Role("checkbox").Label(c.Label).Checked(c.On).Focusable().Gap(tok.S2).ItemsCenter().
		Radius(5).Motion(motion.Snappy).OnPress(func(tx *ui.Tx) { c.OnChange(!c.On, tx) })
	if !c.HideLabel {
		e.Child(ui.Text(c.Label).Key("label").Font(tok.Body).Color(k.Text).A11yHidden())
	}
	return dim(e, c.Disabled)
}

// Segmented picks one of a few options.
type Segmented struct {
	Key, Label string
	Options    []string
	Index      int
	Width      float64
	OnChange   func(i int, tx *ui.Tx)
}

func (s Segmented) El(k *Kit) *ui.El {
	const h, pad = 28, 2
	seg := (s.Width - 2*pad) / float64(len(s.Options))
	return ui.Box(
		ui.Box().Key("indicator").Size(seg, h-2*pad).Absolute(pad+float64(s.Index)*seg, pad).
			Radius(tok.RadiusSM).Fill(k.Indicator).Shadow(1, 3, k.Shadow).Shadow(0, 0.5, k.Edge).
			Lead(motion.Lead, motion.Default).A11yHidden(),
		ui.Row(ui.Map(s.Options, func(i int, name string) *ui.El {
			on := i == s.Index
			hover, ink := k.Hover, k.TextSecondary
			if on {
				hover, ink = color.Color{}, k.Text
			}
			return ui.Box(ui.Text(name).Key("label").Font(tok.Label).Color(ink).A11yHidden()).
				Key(name).Role("segment").Label(name).Checked(on).Focusable().Size(seg, h-2*pad).Center().
				Radius(tok.RadiusSM).Hover(hover).OnPress(func(tx *ui.Tx) { s.OnChange(i, tx) })
		})...).Key("segments"),
	).Key(s.Key).Role("radiogroup").Label(s.Label).Size(s.Width, h).Padding(pad).Radius(tok.RadiusMD).
		Fill(k.ControlTrack).Motion(motion.Snappy)
}
