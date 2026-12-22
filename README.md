# Rune for Go

A Go port of the core of [Rune](https://github.com/anomalyco/rune), Anomaly's native UI framework
for Rust. You keep one piece of state and write a function from it to a tree of elements. Rune lays
the tree out, springs whatever changed to its new place, and draws it.

The point of the port is build time: about a second from save to a running window. The same code
runs on Linux, Windows, macOS, the web, Android and iOS.

![The settings example](docs/settings.png)

This is the core, not all of Rune, and it draws on the CPU. [PORTING.md](PORTING.md) lists what is
here and what is not.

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

You need Go 1.27 or newer. There is nothing else to install for desktop and web apps.

```sh
go install github.com/smrdotgg/rune-go/cmd/rune@latest
rune new myapp && cd myapp
rune dev                       # rebuild and restart on every save
rune dev -web                  # the same in a browser
```

A restart begins from the app's initial state. If a build fails, the last good version stays up.
`-web` prints the address to open; add `-addr :8080` to reach it from another device.

In a checkout of this repository, try `go run ./examples/settings`, `hello` or `todo`.

## Packaging

```sh
rune build -target windows -icon icon.png -id com.example.myapp -version 1.2.0
```

| Target | Makes | Build it on | Also needs |
| --- | --- | --- | --- |
| `linux` | A program | Anything | |
| `windows` | An `.exe` with its icon | Anything | |
| `macos` | An `.app` for Intel and Apple silicon | Anything | |
| `web` | A folder for any static host | Anything | |
| `android` | A signed `.apk` | Anything the SDK runs on | A JDK, and `ANDROID_HOME` with a platform, build-tools and an NDK |
| `ios` | An `.app` | A Mac | Xcode, and `-simulator`, or `-sign` and `-profile` for a device |

`rune build -h` lists the options. Code signing for other people's machines is yours to do: macOS
and Windows warn about downloaded apps that are not signed and, on a Mac, notarized. An APK is signed
with a debug key unless you pass `-keystore`; Google Play wants an app bundle, which this does not
make.

A web app is about 12 MB, or 3.5 MB compressed, so serve it with gzip.

What differs between platforms is mostly handled for you: Command or Control, touch, safe areas,
on-screen keyboards. Anything else you can put in files named `_windows.go`, `_js.go` and so on, as
in any Go program.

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
- Apps draw edge to edge on phones. Rune pads the root element to keep clear of notches and the
  keyboard; `cx.SafeArea()` says by how much.
- `RUNE_COLOR_SCHEME=light` or `dark` overrides the system's appearance, and on Linux `RUNE_SCALE`
  the display's scale.

## Licence

MIT, like Rune itself; see [LICENSE](LICENSE). The bundled fonts, Inter and IBM Plex Mono, are under
the [SIL Open Font License](text/fonts/OFL.txt). Mac and iOS apps include
[purego](https://github.com/ebitengine/purego), under the Apache License 2.0. Portions of this software are copyright The FreeType
Project (www.freetype.org), by way of `golang/freetype`.
