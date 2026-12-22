// Package tok is Rune's design tokens: the one place for colour, space, radius and type.
package tok

import "github.com/smrdotgg/rune-go/color"

// Spacing steps in points.
const (
	S1 = 4.0
	S2 = 8.0
	S3 = 12.0
	S6 = 24.0
)

// Corner radii in points.
const (
	RadiusSM = 6.0
	RadiusMD = 8.0
	RadiusLG = 12.0
)

// Family picks a font slot.
type Family uint8

const (
	Sans Family = iota
	Mono
)

// TextStyle describes a run of type.
type TextStyle struct {
	Size, Weight float64
	Family       Family
	// LineHeight in points; 0 means 1.25 × Size.
	LineHeight float64
	// Tracking is extra letter spacing in points.
	Tracking float64
}

// Style returns a sans style.
func Style(size, weight float64) TextStyle { return TextStyle{Size: size, Weight: weight} }

// Line is the resolved line height in points.
func (t TextStyle) Line() float64 {
	if t.LineHeight > 0 {
		return t.LineHeight
	}
	return t.Size * 1.25
}

// Mono returns t in the monospaced family.
func (t TextStyle) Mono() TextStyle { t.Family = Mono; return t }

var (
	Body        = Style(13, 400)
	Label       = Style(12, 500)
	Section     = Style(11.5, 600)
	Title       = Style(13, 600)
	MonoCaption = Style(12, 500)
)

// Theme is the semantic colours for one appearance.
type Theme struct {
	Bg, Card, CardBorder, Text, TextSecondary, Separator color.Color
	ControlTrack, ControlOff, Indicator, Knob            color.Color
	Hover, Press, Shadow, ShadowSoft, Edge, KnobShadow   color.Color
}

var dark = Theme{
	Bg:            color.OKLCH(0.185, 0.004, 265),
	Card:          color.OKLCH(0.232, 0.005, 265),
	CardBorder:    color.White.Alpha(0.05),
	Text:          color.OKLCH(0.955, 0.003, 265),
	TextSecondary: color.OKLCH(0.72, 0.008, 265),
	Separator:     color.White.Alpha(0.055),
	ControlTrack:  color.White.Alpha(0.05),
	ControlOff:    color.White.Alpha(0.085),
	Indicator:     color.OKLCH(0.43, 0.006, 265),
	Knob:          color.OKLCH(0.985, 0, 0),
	Hover:         color.White.Alpha(0.016),
	Press:         color.White.Alpha(0.03),
	Shadow:        color.Black.Alpha(0.42),
	ShadowSoft:    color.Black.Alpha(0.28),
	Edge:          color.Black.Alpha(0.3),
	KnobShadow:    color.Black.Alpha(0.3),
}

var light = Theme{
	Bg:            color.OKLCH(0.958, 0.004, 265),
	Card:          color.White,
	CardBorder:    color.Black.Alpha(0.1),
	Text:          color.OKLCH(0.225, 0.006, 265),
	TextSecondary: color.OKLCH(0.5, 0.01, 265),
	Separator:     color.Black.Alpha(0.13),
	ControlTrack:  color.OKLCHA(0.2, 0.01, 265, 0.13),
	ControlOff:    color.OKLCHA(0.2, 0.01, 265, 0.24),
	Indicator:     color.White,
	Knob:          color.White,
	Hover:         color.OKLCHA(0.2, 0.01, 265, 0.07),
	Press:         color.OKLCHA(0.2, 0.01, 265, 0.12),
	Shadow:        color.OKLCHA(0.2, 0.02, 265, 0.16),
	ShadowSoft:    color.OKLCHA(0.2, 0.02, 265, 0.07),
	Edge:          color.OKLCHA(0.2, 0.02, 265, 0.2),
	KnobShadow:    color.OKLCHA(0.2, 0.02, 265, 0.3),
}

// For returns the theme for an appearance.
func For(isDark bool) Theme {
	if isDark {
		return dark
	}
	return light
}

// AccentNames are the names of the colours [Accent] returns, in order.
var AccentNames = [6]string{"blue", "purple", "pink", "orange", "green", "graphite"}

// Accent returns accent colour i, wrapping around [AccentNames].
func Accent(i int, isDark bool) color.Color {
	l := 0.6
	if isDark {
		l = 0.66
	}
	switch i % 6 {
	case 0:
		return color.OKLCH(l, 0.17, 256)
	case 1:
		return color.OKLCH(l, 0.18, 300)
	case 2:
		return color.OKLCH(l+0.02, 0.19, 357)
	case 3:
		return color.OKLCH(l+0.08, 0.16, 58)
	case 4:
		return color.OKLCH(l+0.04, 0.16, 152)
	}
	return color.OKLCH(l-0.02, 0.012, 265)
}
