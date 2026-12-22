# What is ported

Ported from [anomalyco/rune](https://github.com/anomalyco/rune) at `cfff2610` (2026-12-22). Upstream
is a much larger project, with its own GPU backends and hosts for macOS, iOS, Windows, Android and
the web. This port covers the part an ordinary desktop window needs.

## How close it is

Checked against upstream's own `hello` and `settings` examples, built from that commit:

| | Result |
| --- | --- |
| Layout and colour | All 78 elements the two `settings` trees share match in 4 scenes, to 0.02 pt and exact colour |
| Text width | Every label within 0.02 pt |
| Motion | Upstream's `demo.json` replayed for 60 frames: positions within 0.01 pt |
| Pixels | `hello` differs by a mean of 0.02 out of 255, `settings` by 0.3 to 0.4 in those 4 scenes |

Layout, colour and text width are tests in this repository. Motion and pixels were compared by hand.

## Here

- State, view, keyed reconciliation, enter and exit transitions, inherited motion, per-edge lead and
  trail springs, Reduce Motion, time scaling
- Flexbox: grow, shrink, wrap, gaps, percentages, minimum and maximum sizes, absolute placement
- Rounded boxes, borders, shadows, linear gradients, clipping with faded edges, images, filled SVG
  paths, group opacity, scale and offset
- Bundled Inter and IBM Plex Mono, installed-font fallback, right-to-left text, colour emoji from
  bitmap fonts, truncation, the fonts' own vertical hinting
- Pointer, wheel and keyboard input, focus and focus rings, dialogs, menus anchored to a control,
  drags that Escape cancels, scrolling, virtualized rows
- Text fields: selection, word movement, clipboard, undo, multiple lines, passwords
- Headless snapshots, element trees, scripts, contact sheets and traces
- A kit of 9 controls, against upstream's far larger one

## Different

- **CPU rendering.** Upstream draws on the GPU. This repaints only what changed, across all cores,
  and sleeps when nothing moves, but a large window animating all over will cost more.
- **Handlers are closures over your state**, not functions that receive it. Go has no way to infer
  the state type through a chain of element methods.
- **`rune dev` restarts the app**, losing its state.
- **Hinting** covers the bundled fonts only. Bold and italic of the bundled fonts do not exist;
  weights above 600 show as 600.

## Not here

- Windows on macOS, Windows, iOS, Android, the web, or Wayland without XWayland
- Assistive technology: elements carry roles and labels, but nothing passes them to a screen reader
- Input methods for Chinese, Japanese and Korean, and dead keys
- CSS Grid, blur and backdrop effects, stroked paths, several styles in one paragraph, selecting
  text outside fields, momentum scrolling and touch
- Markdown, code editing, diffs, charts, node graphs, terminals, Mermaid, maths
- Audio, video, camera, maps, web views, tray icons, native menus, notifications, file dialogs
- More than one window
- Theme packages, the inspector and hot reload
