package ui

import (
	"math"

	"github.com/smrdotgg/rune-go/raster"
	"github.com/smrdotgg/rune-go/text"
	"github.com/smrdotgg/rune-go/tok"
)

// editMenu offers cut, copy and paste over a text field to people without a keyboard.
type editMenu struct {
	field *node // nil while closed
	items []menuItem
}

type menuItem struct {
	label string
	key   string // the shortcut it stands for
	rect  raster.Rect
}

const (
	menuHeight = 40
	menuPad    = 14
)

// openMenu shows the menu for the focused field.
func (c *Core) openMenu() {
	n := c.focus
	if n == nil || n.el.input == nil {
		return
	}
	in := n.el.input
	a, b := in.edit.Selection()
	c.menu = editMenu{field: n}
	add := func(label, key string) { c.menu.items = append(c.menu.items, menuItem{label: label, key: key}) }
	if a != b && !in.secure {
		add("Cut", "x")
		add("Copy", "c")
	}
	add("Paste", "v")
	if b-a < len(in.edit.text) {
		add("Select All", "a")
	}
	c.dirty = true
}

func (c *Core) closeMenu() {
	if c.menu.field != nil {
		c.menu, c.dirty = editMenu{}, true
	}
}

// menuTap runs the item at (x, y). It reports whether the tap was the menu's.
func (c *Core) menuTap(x, y float64) bool {
	if c.menu.field == nil || c.menu.field != c.focus {
		c.closeMenu()
		return false
	}
	for _, it := range c.menu.items {
		if it.rect.Contains(x, y) {
			c.closeMenu()
			c.Key(KeyEvent{Key: it.key, Mods: Mods{Ctrl: !macKeys, Super: macKeys}})
			if it.key == "a" {
				c.openMenu()
			}
			return true
		}
	}
	return false
}

func (c *Core) paintMenu(view *raster.Clip) {
	n := c.menu.field
	if n == nil {
		return
	}
	if n != c.focus || !c.live(n) {
		c.menu = editMenu{}
		return
	}
	s := c.env.Scale
	labels := make([]*text.Paragraph, len(c.menu.items))
	width := 0.0
	for i, it := range c.menu.items {
		labels[i] = c.text.Layout(it.label, tok.Label, text.Options{}, s)
		width += labels[i].W + 2*menuPad
	}
	in, _, caretY, lineH := c.typing()
	if in == nil {
		return
	}
	// Centre it over what is selected, on that line.
	p, ox, _ := c.field(n)
	a, b := in.edit.Selection()
	la, xa := p.Caret(a)
	lb, xb := p.Caret(b)
	if la != lb {
		xa, xb = 0, p.W
	}
	box := c.drawn(n)
	mid := box.X0 + ox + (xa+xb)/2
	left, top := c.insets[0]+4, c.insets[1]+4
	x := math.Round(max(min(mid-width/2, c.w-c.insets[2]-width-4), left))
	y := math.Round(max(caretY, box.Y0) - menuHeight - 10)
	if y < top {
		y = math.Round(min(caretY+lineH, box.Y1) + 10)
	}

	theme := tok.For(c.env.SystemDark)
	r := raster.Rect{X0: x * s, Y0: y * s, X1: (x + width) * s, Y1: (y + menuHeight) * s}
	round := raster.Radii{10 * s, 10 * s, 10 * s, 10 * s}
	shade := raster.Rect{X0: r.X0, Y0: r.Y0 + 3*s, X1: r.X1, Y1: r.Y1 + 3*s}
	c.ops = append(c.ops,
		raster.Op{Kind: raster.Shadow, Rect: shade, Radii: round, Sigma: 8 * s, Fill: theme.Shadow, Clip: view},
		raster.Op{Rect: r, Radii: round, Fill: theme.Card, Clip: view},
		raster.Op{Rect: r, Radii: round, Border: theme.CardBorder, BorderWidth: max(1, math.Round(s/2)), Clip: view})
	at := x
	for i, p := range labels {
		w := p.W + 2*menuPad
		c.menu.items[i].rect = raster.Rect{X0: at, Y0: y, X1: at + w, Y1: y + menuHeight}
		if i > 0 {
			line := math.Round(at * s)
			c.ops = append(c.ops, raster.Op{Rect: raster.Rect{X0: line, Y0: r.Y0 + 10*s, X1: line + max(1, math.Round(s/2)), Y1: r.Y1 - 10*s}, Fill: theme.Separator, Clip: view})
		}
		c.glyphRun(p, xf{k: s, x: (at + menuPad) * s, y: (y + (menuHeight-p.H)/2) * s}, func(*text.Line) float64 { return 0 }, theme.Text, view)
		at += w
	}
}
