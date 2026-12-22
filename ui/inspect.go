package ui

import (
	"encoding/json"
	"math"
)

// Element is one entry of the inspected tree.
type Element struct {
	Path     string     `json:"path"`
	Role     string     `json:"role"`
	Label    string     `json:"label,omitempty"`
	Text     string     `json:"text,omitempty"`
	Value    string     `json:"value,omitempty"`
	Rect     [4]float64 `json:"rect"`  // layout: x, y, width, height in points
	Drawn    [4]float64 `json:"drawn"` // where it is on screen right now
	Fill     string     `json:"fill,omitempty"`
	Color    string     `json:"color,omitempty"`
	Radius   float64    `json:"radius,omitempty"`
	Opacity  float64    `json:"opacity"`
	Focused  bool       `json:"focused,omitempty"`
	Disabled bool       `json:"disabled,omitempty"`
	Checked  *bool      `json:"checked,omitempty"`
	Expanded *bool      `json:"expanded,omitempty"`
	Hidden   bool       `json:"a11yHidden,omitempty"`
	Exiting  bool       `json:"exiting,omitempty"`
	Moving   bool       `json:"moving,omitempty"`
}

// Tree describes every element in tree order.
func (c *Core) Tree() []Element {
	c.flush()
	var out []Element
	if c.root == nil {
		return out
	}
	c.root.walk(func(n *node) {
		e := n.el
		x, y := n.origin()
		d := c.drawn(n)
		role := e.role
		if role == "" {
			role = "group"
			if e.onPress != nil {
				role = "button"
			}
		}
		el := Element{Path: n.path, Role: role, Label: e.label, Text: n.text(), Value: e.value, Radius: e.radii[0],
			Rect:    [4]float64{r2(x), r2(y), r2(n.lay.W), r2(n.lay.H)},
			Drawn:   [4]float64{r2(d.X0), r2(d.Y0), r2(d.X1 - d.X0), r2(d.Y1 - d.Y0)},
			Opacity: r2(n.opacity.Value(c.now) * n.presence.Value(c.now)), Focused: c.focus == n, Disabled: n.isDisabled(),
			Checked: e.checked, Expanded: e.expanded, Hidden: e.a11yHidden, Exiting: n.exiting, Moving: n.moving(c.now)}
		if f := n.fill.at(c.now); f.A > 0 {
			el.Fill = f.String()
		}
		if e.text != nil || e.path != nil || e.input != nil {
			el.Color = n.ink.at(c.now).String()
		}
		if e.input != nil && !e.input.secure {
			el.Value = e.input.edit.Text()
		}
		out = append(out, el)
	})
	return out
}

func r2(x float64) float64 { return math.Round(x*100) / 100 }

func (c *Core) treeJSON() ([]byte, error) {
	return json.MarshalIndent(struct {
		T         float64    `json:"t"`
		Viewport  [2]float64 `json:"viewport"`
		Scale     float64    `json:"scale"`
		Animating bool       `json:"animating"`
		Elements  []Element  `json:"elements"`
	}{r2(c.wall), [2]float64{c.w, c.h}, c.env.Scale, c.Animating(), c.Tree()}, "", "  ")
}
