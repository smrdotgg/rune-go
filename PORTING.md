# What is ported

Ported from [anomalyco/rune](https://github.com/anomalyco/rune) at `cfff2610` (2026-12-22). Upstream
is a much larger project, with GPU rendering and far more controls. This port covers the part an
ordinary app with one window needs, on the same platforms.

## How close it is

Checked against upstream's own `hello` and `settings` examples, built from that commit:

| | Result |
| --- | --- |
| Layout and colour | All 78 elements the two `settings` trees share match in 4 scenes, to 0.02 pt and exact colour |
| Text width | Every label within 0.02 pt |
| Motion | Upstream's `demo.json` replayed for 60 frames: positions within 0.01 pt |
| Pixels | `hello` differs by a mean of 0.02 out of 255, `settings` by 0.3 to 0.4 in those 4 scenes |

Layout, colour and text width are tests in this repository. Motion and pixels were compared by hand.

## Platforms

| | Window | Needs | Tested on every push by |
| --- | --- | --- | --- |
| Linux | X11, or Wayland through XWayland | | Real input in a real window, and Korean through IBus |
| Windows | Win32 | Windows 10 | The same, on Intel and Arm |
| macOS | AppKit, without cgo | macOS 13 | The same, on Intel and Apple silicon |
| Web | A canvas | A current browser | Mouse, keys, touch and input methods in Chromium |
| Android | A native surface | Android 8 | Touch, keyboard and rotation in an emulator |
| iOS | UIKit | iOS 15 | Touch, keyboard and rotation in a simulator |

`internal/smoke` is the app those tests drive. They click, type, copy, paste, scroll, resize and
close it, and check what it reports.

Not tested: physical phones and tablets, touchscreens on Windows, input methods on macOS and Windows,
and Safari and Firefox.

## Here

- State, view, keyed reconciliation, enter and exit transitions, inherited motion, per-edge lead and
  trail springs, Reduce Motion, time scaling
- Flexbox: grow, shrink, wrap, gaps, percentages, minimum and maximum sizes, absolute placement
- Rounded boxes, borders, shadows, linear gradients, clipping with faded edges, images, filled SVG
  paths, group opacity, scale and offset
- Bundled Inter and IBM Plex Mono, installed-font fallback, right-to-left text, colour emoji
  in each system's own style, truncation, the fonts' own vertical hinting
- Touch: taps, flicks with momentum, and holding a word for a menu to cut, copy and paste
- Input methods for Chinese, Japanese and Korean (IBus or Fcitx on Linux), dead keys, and on-screen
  keyboards
- Pointer, wheel and keyboard input, focus and focus rings, dialogs, menus anchored to a control,
  drags that Escape cancels, scrolling, virtualized rows
- Text fields: selection, word movement, clipboard, undo, multiple lines, passwords
- Headless snapshots, element trees, scripts, contact sheets and traces
- A kit of 9 controls, against upstream's far larger one

## Different

- **CPU rendering.** Upstream draws on the GPU. This repaints only what changed, across all cores,
  and sleeps when nothing moves, but a large window animating all over will cost more. The web has one
  core to draw with.
- **Handlers are closures over your state**, not functions that receive it. Go has no way to infer
  the state type through a chain of element methods.
- **`rune dev` restarts the app**, losing its state. It covers desktop and web; for a phone, build and
  install.
- **Hinting** covers the bundled fonts only. Bold and italic of the bundled fonts do not exist;
  weights above 600 show as 600.

## Not here

- Wayland without XWayland
- Assistive technology: elements carry roles and labels, but nothing passes them to a screen reader
- CSS Grid, blur and backdrop effects, stroked paths, several styles in one paragraph, selecting
  text outside fields, pinching and other gestures of several fingers
- Markdown, code editing, diffs, charts, node graphs, terminals, Mermaid, maths
- Audio, video, camera, maps, web views, tray icons, native menus, notifications, file dialogs
- More than one window
- App Store and Google Play packages, and installers
- Theme packages, the inspector and hot reload
