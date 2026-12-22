# Rune for Go

A Go port of the core of [Rune](https://github.com/anomalyco/rune), Anomaly's native UI framework
for Rust. You keep one piece of state and write a function from it to a tree of elements. Rune lays
the tree out, springs whatever changed to its new place, and draws it.

The point of the port is build time: pure Go, no cgo, about a second from save to a running window.

![The settings example](docs/settings.png)

This is the core, not all of Rune. It has one window backend, Linux with X11, and draws on the CPU.
[PORTING.md](PORTING.md) lists what is here and what is not.

## An app

```go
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

func main() {
	ui.App[state]{Title: "Hello", Width: 320, Height: 200, View: view}.Run()
}
```

Nothing there mentions animation frames. The knob's position changed, so it travels; the track's
colour changed, so it fades. Interrupt either and it carries on from where it is, at the speed it
was going.

## Running

You need Go 1.27 or newer, and an X display to open a window.

```sh
go run ./examples/hello
go run ./examples/settings
go run ./examples/todo

go install ./cmd/rune
rune new -local . ../myapp     # start an app against this checkout
cd ../myapp && rune dev        # rebuild and restart on every save
```

A restart begins from the app's initial state. If a build fails, the last good version stays up.

## Without a window

Every app renders headless too, on a virtual clock, so results repeat exactly:

```sh
go run ./examples/settings --snap out.png --scene light --scale 2
go run ./examples/settings --tree -                      # every element, as JSON
go run ./examples/settings --script demo.json --strip strip.png --every 4
```

A script is a list of timed steps such as `{"t": 0.1, "type": "tap", "key": "Dark"}`. Steps are
`tap`, `down`, `up`, `move`, `drag`, `wheel`, `key` and `type`, plus `{"focus_key": "name"}`.
`--help` lists the flags. Tests drive the same runtime directly; see
[examples/hello/main_test.go](examples/hello/main_test.go).

## Packages

| Package | What it is |
| --- | --- |
| `ui` | Elements, the runtime, input, text editing, and running apps |
| `kit` | Buttons, switches, sliders, fields, menus and dialogs |
| `tok` | Colour, space, radius and type tokens |
| `motion` | Closed-form springs and tweens you can retarget mid-flight |
| `layout` | Flexbox |
| `text` | Shaping, wrapping, hinting and glyph rasterizing |
| `raster` | The software renderer |
| `color` | Linear sRGB and Oklab |

## Useful to know

- Give elements that move, repeat or come and go a `Key`. It is how Rune recognises them next time.
- Handlers may change the state directly. From another goroutine, use the `Handle` that `OnReady`
  passes you.
- `RUNE_SCALE` overrides the display's scale, and `RUNE_COLOR_SCHEME=light` the appearance, which
  is otherwise dark.

## Licence

MIT, like Rune itself; see [LICENSE](LICENSE). The bundled fonts, Inter and IBM Plex Mono, are under
the [SIL Open Font License](text/fonts/OFL.txt). Portions of this software are copyright The FreeType
Project (www.freetype.org), by way of `golang/freetype`.
