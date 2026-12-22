// Hello is the smallest Rune app: one piece of state, a view of it, and a switch that flips it on
// a spring. Run it with go run ./examples/hello, or render it headless with
// go run ./examples/hello --snap hello.png --scene on.
package main

import (
	"github.com/smrdotgg/rune-go/motion"
	"github.com/smrdotgg/rune-go/tok"
	"github.com/smrdotgg/rune-go/ui"
)

type state struct{ on bool }

func view(s *state, cx *ui.Cx) *ui.El {
	t := tok.For(true)
	label, knobX, track := "Lights off", 2.0, t.ControlOff
	if s.on {
		label, knobX, track = "Lights on", 18, tok.Accent(0, true)
	}
	return ui.Col(
		ui.Text(label).Font(tok.Title).Color(t.Text),
		ui.Box(
			ui.Box().Key("knob").Size(18, 18).Radius(9).Fill(t.Knob).Absolute(knobX, 2),
		).Key("switch").Role("switch").Label("Lights").Checked(s.on).Focusable().Size(38, 22).Radius(11).
			Fill(track).
			Motion(motion.Snappy).
			OnPress(func(*ui.Tx) { s.on = !s.on }),
	).WFull().HFull().Center().Gap(16).Fill(t.Bg)
}

var app = ui.App[state]{
	Title: "Hello", Width: 320, Height: 200,
	View:   view,
	Scenes: []ui.Scene[state]{{Name: "on", Apply: func(s *state) { s.on = true }}},
}

func main() { app.Run() }
