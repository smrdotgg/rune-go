// Package ui is Rune in Go: a view function turns state into a tree of elements, and a retained
// runtime lays it out, springs every change and paints it.
//
//	func view(s *State, cx *ui.Cx) *ui.El {
//		return ui.Col(
//			ui.Text(s.Name),
//			ui.Box(ui.Text("Reset")).OnPress(func(*ui.Tx) { s.Name = "" }),
//		)
//	}
//
// Handlers close over the state pointer the view received and run between frames; the view then
// runs again and whatever changed animates from where it was drawn.
package ui

import (
	"image"
	"strconv"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/layout"
	"github.com/smrdotgg/rune-go/motion"
	"github.com/smrdotgg/rune-go/tok"
)

// El describes one element. Builder methods modify it in place and return it.
type El struct {
	key, role, label string
	style            layout.Style
	children         []*El

	text  *textSpec
	input *inputSpec
	image image.Image
	path  *pathSpec

	fill, fill2    color.Color
	gradient       bool
	gradientDir    [2]float64
	border         color.Color
	borderWidth    float64
	radii          [4]float64
	shadows        []Shadow
	hover, press   color.Color
	opacity, scale float64
	offset         [2]float64

	motion     *motion.Spring
	lead       *[2]motion.Spring
	transition *Transition

	clip        bool
	fade        [4]float64
	scroll      *ScrollSpec
	virtual     *virtualSpec
	anchor      *anchorSpec
	raise       bool
	a11yHidden  bool
	disabled    bool
	focusable   bool
	noFocusRing bool
	focusRing   *Ring
	checked     *bool
	expanded    *bool
	value       string
	cursor      Cursor

	onPress  func(*Tx)
	onDrag   func(*Drag, *Tx)
	onKey    func(KeyEvent, *Tx) bool
	onHover  func(bool, *Tx)
	onFocus  func(bool, *Tx)
	onLayout func(w, h float64, tx *Tx)
	dismiss  *dismissSpec
}

type textSpec struct {
	s        string
	style    tok.TextStyle
	color    color.Color
	align    TextAlign
	wrap     bool
	truncate bool
	maxLines int
}

type pathSpec struct {
	d       string
	viewBox float64
	color   color.Color
}

type dismissSpec struct {
	modal, outside bool
	fn             func(*Tx)
}

type virtualSpec struct {
	n     int
	rowH  float64
	key   func(int) string
	build func(int) *El
}

type anchorSpec struct {
	key  string
	side Side
	end  bool
	gap  float64
}

// Shadow is a CSS box shadow; Blur is twice the Gaussian's sigma.
type Shadow struct {
	Y, Blur, Spread float64
	Color           color.Color
}

// Ring is a focus ring drawn Offset points outside the box.
type Ring struct {
	Width, Offset float64
	Color         color.Color
}

// ScrollSpec configures a scroll viewport. The zero value scrolls vertically.
type ScrollSpec struct {
	Horizontal bool
	// StickBottom keeps the end in view as content grows, until the user scrolls away.
	StickBottom bool
}

// Transition is how an element enters and leaves. It describes the element when fully absent.
type Transition struct {
	Enter, Exit motion.Spring
	Opacity     float64
	Scale       float64
	Offset      [2]float64
}

// Fade enters and leaves by opacity alone.
func Fade() Transition { return Transition{Enter: motion.Snappy, Exit: motion.Lead, Scale: 1} }

// Pop fades while scaling up slightly.
func Pop() Transition {
	return Transition{Enter: motion.Playful, Exit: motion.Lead, Scale: 0.96}
}

// Slide fades while travelling from (dx, dy).
func Slide(dx, dy float64) Transition {
	return Transition{Enter: motion.Default, Exit: motion.Snappy, Scale: 1, Offset: [2]float64{dx, dy}}
}

// TextAlign aligns text inside its own box.
type TextAlign uint8

const (
	AlignStart TextAlign = iota
	AlignCenter
	AlignEnd
)

// Side is where an anchored element opens.
type Side uint8

const (
	Below Side = iota
	Above
	RightOf
	LeftOf
)

// Cursor is a pointer shape.
type Cursor uint8

const (
	CursorAuto Cursor = iota
	CursorArrow
	CursorPointer
	CursorText
	CursorResizeX
	CursorResizeY
)

func newEl(kids []*El) *El {
	return (&El{opacity: 1, scale: 1}).Child(kids...)
}

// Box is a plain element. Like Row, it lays children out horizontally.
func Box(kids ...*El) *El { return newEl(kids) }

// Row lays children out horizontally.
func Row(kids ...*El) *El { return newEl(kids) }

// Col lays children out vertically.
func Col(kids ...*El) *El {
	e := newEl(kids)
	e.style.Column = true
	return e
}

// Text is a run of text: one line unless [El.Wrap] is set.
func Text(s string) *El {
	e := newEl(nil)
	e.role = "text"
	e.text = &textSpec{s: s, style: tok.Body, color: color.White}
	return e
}

// Image draws img scaled to the element's box. Its natural size is one point per pixel.
func Image(img image.Image) *El {
	e := newEl(nil)
	e.role, e.image = "image", img
	return e
}

// Path fills an SVG path drawn in a square viewBox, tinted by [El.Color].
func Path(d string, viewBox float64) *El {
	e := newEl(nil)
	e.role = "icon"
	e.path = &pathSpec{d, viewBox, color.White}
	return e.Size(viewBox, viewBox)
}

// If returns e when cond holds and nothing otherwise.
func If(cond bool, build func() *El) *El {
	if cond {
		return build()
	}
	return nil
}

// Map builds one element per item.
func Map[T any](items []T, build func(i int, item T) *El) []*El {
	out := make([]*El, len(items))
	for i, it := range items {
		out[i] = build(i, it)
	}
	return out
}

// VirtualRows builds only the rows in view of the enclosing scroll viewport. key must identify
// row i across reorders.
func VirtualRows(n int, rowHeight float64, key func(i int) string, build func(i int) *El) *El {
	e := newEl(nil)
	e.virtual = &virtualSpec{n, rowHeight, key, build}
	return e.H(float64(n) * rowHeight).WFull()
}

// Child appends children, skipping nil ones.
func (e *El) Child(kids ...*El) *El {
	for _, k := range kids {
		if k != nil {
			e.children = append(e.children, k)
		}
	}
	return e
}

// Key names the element among its siblings, so it keeps its identity, motion and focus when they
// change. Keys also form the paths tests and scripts use.
func (e *El) Key(k string) *El { e.key = k; return e }

// Keyf numbers a key.
func (e *El) Keyf(prefix string, i int) *El { return e.Key(prefix + strconv.Itoa(i)) }

// Role sets the accessibility role.
func (e *El) Role(r string) *El { e.role = r; return e }

// Label sets the accessible name.
func (e *El) Label(s string) *El { e.label = s; return e }

// Checked exposes a toggle's state.
func (e *El) Checked(on bool) *El { e.checked = &on; return e }

// Expanded exposes whether a disclosure is open.
func (e *El) Expanded(on bool) *El { e.expanded = &on; return e }

// Value exposes a control's value as text.
func (e *El) Value(s string) *El { e.value = s; return e }

// A11yHidden leaves the subtree out of the accessibility tree.
func (e *El) A11yHidden() *El { e.a11yHidden = true; return e }

// W sets the width in points.
func (e *El) W(w float64) *El { e.style.W = layout.Pt(w); return e }

// H sets the height in points.
func (e *El) H(h float64) *El { e.style.H = layout.Pt(h); return e }

// Size sets both dimensions in points.
func (e *El) Size(w, h float64) *El { return e.W(w).H(h) }

// WFull takes the parent's whole width.
func (e *El) WFull() *El { return e.WFrac(1) }

// HFull takes the parent's whole height.
func (e *El) HFull() *El { return e.HFrac(1) }

// WFrac takes a fraction of the parent's width.
func (e *El) WFrac(f float64) *El { e.style.W = layout.Frac(f); return e }

// HFrac takes a fraction of the parent's height.
func (e *El) HFrac(f float64) *El { e.style.H = layout.Frac(f); return e }

// MinW sets a minimum width.
func (e *El) MinW(w float64) *El { e.style.MinW = layout.Pt(w); return e }

// MinH sets a minimum height.
func (e *El) MinH(h float64) *El { e.style.MinH = layout.Pt(h); return e }

// MaxW sets a maximum width.
func (e *El) MaxW(w float64) *El { e.style.MaxW = layout.Pt(w); return e }

// MaxH sets a maximum height.
func (e *El) MaxH(h float64) *El { e.style.MaxH = layout.Pt(h); return e }

// MaxWFull keeps a content-sized element within its parent.
func (e *El) MaxWFull() *El { e.style.MaxW = layout.Frac(1); return e }

// Grow shares free space, as CSS flex: g 1 0.
func (e *El) Grow(g float64) *El {
	e.style.Grow, e.style.Shrink, e.style.Basis = g, 1, layout.Pt(0)
	return e
}

// Shrink lets the element get smaller than its content. Elements do not by default.
func (e *El) Shrink() *El { e.style.Shrink, e.style.Truncates = 1, true; return e }

// Padding sets all four sides.
func (e *El) Padding(p float64) *El { e.style.Pad = [4]float64{p, p, p, p}; return e }

// Px pads left and right.
func (e *El) Px(p float64) *El { return e.Pl(p).Pr(p) }

// Py pads top and bottom.
func (e *El) Py(p float64) *El { return e.Pt(p).Pb(p) }

// Pl pads the left.
func (e *El) Pl(p float64) *El { e.style.Pad[layout.Left] = p; return e }

// Pt pads the top.
func (e *El) Pt(p float64) *El { e.style.Pad[layout.Top] = p; return e }

// Pr pads the right.
func (e *El) Pr(p float64) *El { e.style.Pad[layout.Right] = p; return e }

// Pb pads the bottom.
func (e *El) Pb(p float64) *El { e.style.Pad[layout.Bottom] = p; return e }

// Mx sets left and right margins.
func (e *El) Mx(m float64) *El { return e.Ml(m).Mr(m) }

// Ml sets the left margin.
func (e *El) Ml(m float64) *El { e.style.Margin[layout.Left] = m; return e }

// Mt sets the top margin.
func (e *El) Mt(m float64) *El { e.style.Margin[layout.Top] = m; return e }

// Mr sets the right margin.
func (e *El) Mr(m float64) *El { e.style.Margin[layout.Right] = m; return e }

// Mb sets the bottom margin.
func (e *El) Mb(m float64) *El { e.style.Margin[layout.Bottom] = m; return e }

// Gap spaces children.
func (e *El) Gap(g float64) *El { e.style.Gap = g; return e }

// FlexWrap moves children that do not fit to a new line.
func (e *El) FlexWrap() *El { e.style.Wrap = true; return e }

// Center centres children on both axes.
func (e *El) Center() *El { return e.ItemsCenter().JustifyCenter() }

// ItemsCenter centres children on the cross axis: vertically in a Row, horizontally in a Col.
func (e *El) ItemsCenter() *El { e.style.Items = layout.Center; return e }

// ItemsStart packs children at the cross axis's start instead of stretching them.
func (e *El) ItemsStart() *El { e.style.Items = layout.Start; return e }

// ItemsEnd packs children at the cross axis's end.
func (e *El) ItemsEnd() *El { e.style.Items = layout.End; return e }

// SelfStart, SelfCenter and SelfEnd override the parent's cross-axis alignment.
func (e *El) SelfStart() *El  { e.style.Self = layout.Start; return e }
func (e *El) SelfCenter() *El { e.style.Self = layout.Center; return e }
func (e *El) SelfEnd() *El    { e.style.Self = layout.End; return e }

// JustifyCenter centres children along the main axis.
func (e *El) JustifyCenter() *El { e.style.Justify = layout.JustifyCenter; return e }

// JustifyEnd packs children at the main axis's end.
func (e *El) JustifyEnd() *El { e.style.Justify = layout.JustifyEnd; return e }

// JustifyBetween spreads children to both ends.
func (e *El) JustifyBetween() *El { e.style.Justify = layout.Between; return e }

// Absolute takes the element out of flow, x and y points from its parent's top-left corner.
func (e *El) Absolute(x, y float64) *El {
	e.style.Absolute = true
	e.style.Inset[layout.Left], e.style.Inset[layout.Top] = layout.Pt(x), layout.Pt(y)
	return e
}

// AbsoluteEnd is [El.Absolute] measured from the bottom-right corner.
func (e *El) AbsoluteEnd(right, bottom float64) *El {
	e.style.Absolute = true
	e.style.Inset[layout.Right], e.style.Inset[layout.Bottom] = layout.Pt(right), layout.Pt(bottom)
	return e
}

// AnchoredTo floats the element beside the element whose key path ends in key, above everything
// else, flipping and sliding to stay in the window.
func (e *El) AnchoredTo(key string, side Side, gap float64) *El {
	e.anchor = &anchorSpec{key: key, side: side, gap: gap}
	e.raise = true
	return e.Absolute(0, 0)
}

// AlignAnchorEnd lines an anchored element up with its anchor's far edge.
func (e *El) AlignAnchorEnd() *El {
	if e.anchor != nil {
		e.anchor.end = true
	}
	return e
}

// Raise paints the element above the rest of the window.
func (e *El) Raise() *El { e.raise = true; return e }

// Fill sets the background.
func (e *El) Fill(c color.Color) *El { e.fill = c; return e }

// FillGradient fills from one colour to another along (dx, dy).
func (e *El) FillGradient(from, to color.Color, dx, dy float64) *El {
	e.fill, e.fill2, e.gradient, e.gradientDir = from, to, true, unit(dx, dy)
	return e
}

// Hover washes a colour over the fill while the pointer is over the element.
func (e *El) Hover(c color.Color) *El { e.hover = c; return e }

// Press washes a colour over the fill while pressed.
func (e *El) Press(c color.Color) *El { e.press = c; return e }

// Border draws inside the box without taking up space.
func (e *El) Border(width float64, c color.Color) *El {
	e.borderWidth, e.border = width, c
	return e
}

// Radius rounds every corner.
func (e *El) Radius(r float64) *El { return e.Corners(r, r, r, r) }

// Corners rounds each corner: top-left, top-right, bottom-right, bottom-left.
func (e *El) Corners(tl, tr, br, bl float64) *El { e.radii = [4]float64{tl, tr, br, bl}; return e }

// Shadow adds a drop shadow y points down with a CSS blur radius.
func (e *El) Shadow(y, blur float64, c color.Color) *El {
	return e.BoxShadow(Shadow{Y: y, Blur: blur, Color: c})
}

// BoxShadow adds a shadow. The first four spring when they change.
func (e *El) BoxShadow(s Shadow) *El { e.shadows = append(e.shadows, s); return e }

// Opacity fades the element and its children as a group.
func (e *El) Opacity(o float64) *El { e.opacity = o; return e }

// Scale draws the subtree larger or smaller about its centre without affecting layout.
func (e *El) Scale(k float64) *El { e.scale = k; return e }

// Offset shifts the subtree without affecting layout.
func (e *El) Offset(x, y float64) *El { e.offset = [2]float64{x, y}; return e }

// Motion sets the spring for this subtree's changes.
func (e *El) Motion(s motion.Spring) *El { e.motion = &s; return e }

// Lead makes the edge facing the direction of travel move on lead and the other on trail.
func (e *El) Lead(lead, trail motion.Spring) *El {
	e.lead = &[2]motion.Spring{lead, trail}
	return e
}

// Transition animates the element when it enters or leaves an existing tree. Give it a Key.
func (e *El) Transition(t Transition) *El { e.transition = &t; return e }

// Clip hides children outside the box, following its corners.
func (e *El) Clip() *El { e.clip = true; return e }

// ClipFade clips, fading out over a width inside each side.
func (e *El) ClipFade(left, top, right, bottom float64) *El {
	e.clip, e.fade = true, [4]float64{left, top, right, bottom}
	return e
}

// Scroll makes the element a viewport over its children. Give it a bounded size, for example
// with Grow, and set MinH(0) on growing columns above it.
func (e *El) Scroll(s ScrollSpec) *El {
	e.scroll, e.clip, e.style.Scroll = &s, true, true
	return e
}

// Font sets the text style.
func (e *El) Font(st tok.TextStyle) *El {
	if e.text != nil {
		e.text.style = st
	}
	if e.input != nil {
		e.input.style = st
	}
	return e
}

// Color sets the text or icon colour.
func (e *El) Color(c color.Color) *El {
	if e.text != nil {
		e.text.color = c
	}
	if e.input != nil {
		e.input.color = c
	}
	if e.path != nil {
		e.path.color = c
	}
	return e
}

// Align aligns text within a box wider than it.
func (e *El) Align(a TextAlign) *El {
	if e.text != nil {
		e.text.align = a
	}
	return e
}

// Wrap breaks text over as many lines as it needs.
func (e *El) Wrap() *El {
	if e.text != nil {
		e.text.wrap = true
		e.style.Shrink = 1
	}
	return e
}

// Truncate ends text that does not fit with an ellipsis.
func (e *El) Truncate() *El {
	if e.text != nil {
		e.text.truncate = true
	}
	return e.Shrink()
}

// MaxLines limits wrapped text, ending it with an ellipsis.
func (e *El) MaxLines(n int) *El {
	if e.text != nil {
		e.text.wrap, e.text.truncate, e.text.maxLines = true, true, n
	}
	return e.Shrink()
}

// Focusable puts the element in the Tab order.
func (e *El) Focusable() *El { e.focusable = true; return e }

// FocusRing replaces the default ring keyboard focus draws.
func (e *El) FocusRing(r Ring) *El { e.focusRing, e.noFocusRing = &r, false; return e }

// NoFocusRing leaves focus to the element's own styling.
func (e *El) NoFocusRing() *El { e.noFocusRing = true; return e }

// Disabled stops the subtree from taking input or focus.
func (e *El) Disabled(on bool) *El { e.disabled = on; return e }

// Cursor sets the pointer shape over the element.
func (e *El) Cursor(c Cursor) *El { e.cursor = c; return e }

// OnPress runs f on a click, a tap, or Space or Enter while focused.
func (e *El) OnPress(f func(*Tx)) *El { e.onPress = f; return e }

// OnDrag runs f as the pointer goes down, moves and comes up, or the drag is cancelled.
func (e *El) OnDrag(f func(*Drag, *Tx)) *El { e.onDrag = f; return e }

// OnKey sees keys while the element or a descendant is focused; return true to consume one.
func (e *El) OnKey(f func(KeyEvent, *Tx) bool) *El { e.onKey = f; return e }

// OnHover runs f as the pointer enters and leaves.
func (e *El) OnHover(f func(bool, *Tx)) *El { e.onHover = f; return e }

// OnFocusChange runs f as the element gains and loses focus.
func (e *El) OnFocusChange(f func(bool, *Tx)) *El { e.onFocus = f; return e }

// OnLayout runs f with the element's size when it first appears and whenever it changes.
func (e *El) OnLayout(f func(w, h float64, tx *Tx)) *El { e.onLayout = f; return e }

// Modal blocks everything behind the element and keeps focus inside it. Escape runs dismiss, and
// so does a click outside when clickOutside is set.
func (e *El) Modal(clickOutside bool, dismiss func(*Tx)) *El {
	e.dismiss = &dismissSpec{true, clickOutside, dismiss}
	return e
}

// OnDismiss runs f on Escape or a press outside, for menus and popovers.
func (e *El) OnDismiss(f func(*Tx)) *El {
	e.dismiss = &dismissSpec{false, true, f}
	return e
}
