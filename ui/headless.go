package ui

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"sort"
)

type options struct {
	snap, tree, script, strip, trace, scene, size string
	scale, at, fps                                float64
	frames, every, cols                           int
	settle, listScenes, light                     bool
}

func (o *options) register(fs *flag.FlagSet) {
	fs.StringVar(&o.snap, "snap", "", "render the last frame to a PNG `file` without opening a window")
	fs.StringVar(&o.tree, "tree", "", "write the element tree as JSON to `file`, or - for stdout")
	fs.StringVar(&o.script, "script", "", "replay timed input from a JSON `file`")
	fs.StringVar(&o.strip, "strip", "", "write a contact sheet of frames to a PNG `file`")
	fs.StringVar(&o.trace, "trace", "", "write every moving element per frame as JSON lines to `file`")
	fs.StringVar(&o.scene, "scene", "", "start from a named `scene`")
	fs.BoolVar(&o.listScenes, "list-scenes", false, "print the scenes and exit")
	fs.StringVar(&o.size, "size", "", "window size in points, as `WxH`")
	fs.Float64Var(&o.scale, "scale", 0, "device pixels per point (default: the display's, or 1 headless)")
	fs.Float64Var(&o.at, "at", 0, "run for this many `seconds` first")
	fs.BoolVar(&o.settle, "settle", false, "run until input and motion have finished")
	fs.IntVar(&o.frames, "frames", 0, "run exactly this many frames")
	fs.IntVar(&o.every, "every", 1, "put every `N`th frame in the strip")
	fs.IntVar(&o.cols, "cols", 6, "strip `columns`")
	fs.Float64Var(&o.fps, "fps", 60, "virtual frame rate")
	fs.BoolVar(&o.light, "light", false, "report a light system appearance")
}

func (o *options) headless() bool {
	return o.snap != "" || o.tree != "" || o.script != "" || o.strip != "" || o.trace != ""
}

const maxHeadlessSeconds = 60

func (c *Core) headless(o *options) error {
	if o.fps <= 0 || o.every <= 0 || o.cols <= 0 {
		return errors.New("--fps, --every and --cols must be positive")
	}
	var events []scripted
	if o.script != "" {
		data, err := os.ReadFile(o.script)
		if err != nil {
			return err
		}
		if events, err = parseScript(data); err != nil {
			return fmt.Errorf("%s: %w", o.script, err)
		}
	}
	var trace *json.Encoder
	if o.trace != "" {
		f, err := os.Create(o.trace)
		if err != nil {
			return err
		}
		defer f.Close()
		w := bufio.NewWriter(f)
		defer w.Flush()
		trace = json.NewEncoder(w)
	}
	var sheet []*image.RGBA
	for n := 0; ; n++ {
		// Input lands before the clock moves, so its motion shows on the very next frame.
		dt := 0.0
		if n > 0 {
			dt = 1 / o.fps
		}
		for len(events) > 0 && events[0].t <= c.wall+dt+1e-9 {
			if err := events[0].run(c); err != nil {
				return fmt.Errorf("at %gs: %w", events[0].t, err)
			}
			events = events[1:]
		}
		c.flush()
		c.advance(dt)
		c.paintFrame()
		if trace != nil {
			moving := []Element{}
			for _, e := range c.Tree() {
				if e.Moving {
					moving = append(moving, e)
				}
			}
			if err := trace.Encode(map[string]any{"t": c.wall, "moving": moving}); err != nil {
				return err
			}
		}
		if o.strip != "" && n%o.every == 0 {
			sheet = append(sheet, c.Render())
		}
		done := true
		switch {
		case o.frames > 0:
			done = n+1 >= o.frames
		case c.wall < o.at-1e-9:
			done = false
		case o.settle || o.script != "" || o.strip != "" || o.trace != "":
			done = len(events) == 0 && !c.Animating()
		}
		if done {
			break
		}
		if o.frames == 0 && c.wall > max(o.at, maxHeadlessSeconds) {
			return errors.New("still moving after a minute; use --frames or --at")
		}
	}
	if o.strip != "" {
		if err := writePNG(o.strip, contactSheet(sheet, o.cols)); err != nil {
			return err
		}
	}
	if o.snap != "" {
		if err := writePNG(o.snap, c.Render()); err != nil {
			return err
		}
	}
	if o.tree != "" {
		data, err := c.treeJSON()
		if err != nil {
			return err
		}
		data = append(data, '\n')
		if o.tree == "-" {
			_, err = os.Stdout.Write(data)
			return err
		}
		return os.WriteFile(o.tree, data, 0o644)
	}
	return nil
}

func contactSheet(frames []*image.RGBA, cols int) *image.RGBA {
	cols = min(cols, len(frames))
	size := frames[0].Rect.Size()
	out := image.NewRGBA(image.Rect(0, 0, cols*size.X, (len(frames)+cols-1)/cols*size.Y))
	for i, f := range frames {
		at := image.Pt(i%cols*size.X, i/cols*size.Y)
		draw.Draw(out, image.Rectangle{Min: at, Max: at.Add(size)}, f, image.Point{}, draw.Src)
	}
	return out
}

func writePNG(name string, img image.Image) error {
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

type scripted struct {
	t   float64
	run func(*Core) error
}

// scriptStep is one entry of a --script file. Pointer steps aim at an element by key path or at
// a point.
type scriptStep struct {
	T        float64  `json:"t"`
	Type     string   `json:"type"`
	Key      string   `json:"key"`
	FocusKey string   `json:"focus_key"`
	X        *float64 `json:"x"`
	Y        *float64 `json:"y"`
	DX       float64  `json:"dx"`
	DY       float64  `json:"dy"`
	Dur      float64  `json:"dur"`
	Hold     float64  `json:"hold"`
	Every    float64  `json:"every"`
	Text     string   `json:"text"`
	Name     string   `json:"name"`
	Cmd      bool     `json:"cmd"`
	Ctrl     bool     `json:"ctrl"`
	Shift    bool     `json:"shift"`
	Alt      bool     `json:"alt"`
	Logo     bool     `json:"logo"`
}

func parseScript(data []byte) ([]scripted, error) {
	var steps []scriptStep
	if err := json.Unmarshal(data, &steps); err != nil {
		var wrapped struct{ Events []scriptStep }
		if json.Unmarshal(data, &wrapped) != nil {
			return nil, err
		}
		steps = wrapped.Events
	}
	var out []scripted
	add := func(t float64, f func(*Core) error) { out = append(out, scripted{t, f}) }
	for _, s := range steps {
		if s.T < 0 || s.T > maxHeadlessSeconds {
			return nil, fmt.Errorf("a step's \"t\" must be between 0 and %d seconds: %g", maxHeadlessSeconds, s.T)
		}
		if s.FocusKey != "" {
			add(s.T, func(c *Core) error {
				if _, _, ok := c.Find(s.FocusKey); !ok {
					return fmt.Errorf("no element %q", s.FocusKey)
				}
				c.do(func(tx *Tx) { tx.Focus(s.FocusKey) })
				c.flush()
				return nil
			})
			continue
		}
		var px, py float64
		aim := func(c *Core) error {
			if s.X != nil && s.Y != nil {
				px, py = *s.X, *s.Y
				return nil
			}
			x, y, ok := c.Find(s.Key)
			if !ok {
				return fmt.Errorf("no element %q", s.Key)
			}
			px, py = x, y
			return nil
		}
		mods := Mods{Shift: s.Shift, Ctrl: s.Ctrl, Alt: s.Alt, Super: s.Logo}
		if s.Cmd {
			mods.Ctrl, mods.Super = !(Mods{Super: true}).Cmd(), (Mods{Super: true}).Cmd()
		}
		down := func(c *Core) error {
			if err := aim(c); err != nil {
				return err
			}
			c.paint()
			c.PointerDownMods(px, py, mods)
			return nil
		}
		up := func(c *Core) error { c.PointerUp(px, py); return nil }
		switch s.Type {
		case "tap", "click":
			add(s.T, down)
			add(s.T+s.Hold, up)
		case "down":
			add(s.T, down)
		case "up":
			add(s.T, func(c *Core) error { c.PointerUp(c.pointer.x, c.pointer.y); return nil })
		case "move", "hover":
			add(s.T, func(c *Core) error {
				err := aim(c)
				if err == nil {
					c.paint()
					c.PointerMove(px, py)
				}
				return err
			})
		case "drag":
			dur := s.Dur
			if dur <= 0 {
				dur = 0.3
			}
			add(s.T, down)
			n := max(int(dur*120), 1)
			for i := 1; i <= n; i++ {
				f := float64(i) / float64(n)
				add(s.T+dur*f, func(c *Core) error { c.PointerMove(px+s.DX*f, py+s.DY*f); return nil })
			}
			add(s.T+dur, func(c *Core) error { c.PointerUp(px+s.DX, py+s.DY); return nil })
		case "wheel", "scroll":
			add(s.T, func(c *Core) error {
				err := aim(c)
				if err == nil {
					c.paint()
					c.Wheel(px, py, s.DX, s.DY)
				}
				return err
			})
		case "key":
			add(s.T, func(c *Core) error {
				ev := KeyEvent{Key: keyName(s.Name), Mods: mods}
				if len([]rune(s.Name)) == 1 {
					ev.Text = s.Name
				}
				c.Key(ev)
				return nil
			})
		case "type":
			for i, r := range []rune(s.Text) {
				add(s.T+float64(i)*s.Every, func(c *Core) error { c.TypeText(string(r)); return nil })
			}
		default:
			return nil, fmt.Errorf("unsupported step type %q", s.Type)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].t < out[j].t })
	return out, nil
}

// keyName accepts the names Rune scripts use as well as DOM ones.
func keyName(s string) string {
	switch s {
	case "enter", "return", "Return":
		return "Enter"
	case "escape", "esc":
		return "Escape"
	case "tab":
		return "Tab"
	case "space", "Space":
		return " "
	case "backspace":
		return "Backspace"
	case "delete":
		return "Delete"
	case "left":
		return "ArrowLeft"
	case "right":
		return "ArrowRight"
	case "up":
		return "ArrowUp"
	case "down":
		return "ArrowDown"
	case "home":
		return "Home"
	case "end":
		return "End"
	case "pageup", "page-up":
		return "PageUp"
	case "pagedown", "page-down":
		return "PageDown"
	}
	return s
}
