package ui

import (
	"math"
	"strings"

	"github.com/go-text/typesetting/segmenter"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/raster"
	"github.com/smrdotgg/rune-go/text"
	"github.com/smrdotgg/rune-go/tok"
)

const caretPeriod = 0.5

// TextEdit is the state of a text field: its content, selection and undo history. Keep one in
// your app's state and pass its address to [TextInput].
type TextEdit struct {
	text          []rune
	caret, anchor int
	undo, redo    []editState
	typing        bool // the last edit was typing, which undoes as one step
	scroll        float64
	goalX         float64
	hasGoal       bool
	preedit       []rune // what an input method is composing at the caret
}

type editState struct {
	text          []rune
	caret, anchor int
}

// NewTextEdit returns an editor holding s with the caret at its end.
func NewTextEdit(s string) TextEdit {
	r := []rune(s)
	return TextEdit{text: r, caret: len(r), anchor: len(r)}
}

// Text is the content.
func (e *TextEdit) Text() string { return string(e.text) }

// Set replaces the content and forgets the history.
func (e *TextEdit) Set(s string) { *e = NewTextEdit(s) }

// Selection returns the selected range in runes, with start ≤ end.
func (e *TextEdit) Selection() (start, end int) {
	return min(e.caret, e.anchor), max(e.caret, e.anchor)
}

// Selected is the selected text.
func (e *TextEdit) Selected() string {
	a, b := e.Selection()
	return string(e.text[a:b])
}

// SelectAll selects everything.
func (e *TextEdit) SelectAll() { e.anchor, e.caret = 0, len(e.text) }

// Insert replaces the selection with s.
func (e *TextEdit) Insert(s string) { e.replace([]rune(s), false) }

func (e *TextEdit) save() editState {
	return editState{append([]rune(nil), e.text...), e.caret, e.anchor}
}

func (e *TextEdit) replace(r []rune, typing bool) {
	a, b := e.Selection()
	if a == b && len(r) == 0 {
		return
	}
	if !typing || !e.typing || a != b {
		e.undo = append(e.undo, e.save())
		if len(e.undo) > 200 {
			e.undo = e.undo[1:]
		}
	}
	e.redo, e.typing = nil, typing
	e.text = append(append(append(make([]rune, 0, len(e.text)+len(r)), e.text[:a]...), r...), e.text[b:]...)
	e.caret = a + len(r)
	e.anchor = e.caret
}

// Undo reverts the last edit.
func (e *TextEdit) Undo() { e.swap(&e.undo, &e.redo) }

// Redo reapplies what Undo reverted.
func (e *TextEdit) Redo() { e.swap(&e.redo, &e.undo) }

func (e *TextEdit) swap(from, to *[]editState) {
	if n := len(*from); n > 0 {
		*to = append(*to, e.save())
		s := (*from)[n-1]
		*from = (*from)[:n-1]
		e.text, e.caret, e.anchor, e.typing = s.text, s.caret, s.anchor, false
	}
}

func (e *TextEdit) move(to int, extend bool) {
	e.caret, e.typing, e.hasGoal = min(max(to, 0), len(e.text)), false, false
	if !extend {
		e.anchor = e.caret
	}
}

// step is the next grapheme boundary from i.
func (e *TextEdit) step(i int, back bool) int {
	var seg segmenter.Segmenter
	seg.Init(e.text)
	prev := 0
	for it := seg.GraphemeIterator(); it.Next(); {
		g := it.Grapheme()
		end := g.Offset + len(g.Text)
		if back && end >= i {
			return g.Offset
		}
		if !back && end > i {
			return end
		}
		prev = end
	}
	if back {
		return 0
	}
	return prev
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }

func isWord(r rune) bool {
	return r == '_' || r > 0x7f || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func (e *TextEdit) word(i int, back bool) int {
	if back {
		for i > 0 && !isWord(e.text[i-1]) {
			i--
		}
		for i > 0 && isWord(e.text[i-1]) {
			i--
		}
		return i
	}
	for i < len(e.text) && !isWord(e.text[i]) {
		i++
	}
	for i < len(e.text) && isWord(e.text[i]) {
		i++
	}
	return i
}

func (e *TextEdit) selectWord(i int) {
	class := func(r rune) int {
		switch {
		case isSpace(r):
			return 0
		case isWord(r):
			return 1
		}
		return 2
	}
	if len(e.text) == 0 {
		return
	}
	k := class(e.text[min(i, len(e.text)-1)])
	a, b := min(i, len(e.text)-1), i
	for a > 0 && class(e.text[a-1]) == k {
		a--
	}
	for b < len(e.text) && class(e.text[b]) == k {
		b++
	}
	e.anchor, e.caret = a, b
}

type inputSpec struct {
	edit        *TextEdit
	style       tok.TextStyle
	color       color.Color
	placeholder string
	dim         color.Color
	selection   color.Color
	multiline   bool
	secure      bool
	onChange    func(*Tx)
	onSubmit    func(*Tx)
}

// TextInput is an editable field over edit. It is one line unless [El.Multiline] is set.
func TextInput(edit *TextEdit) *El {
	e := newEl(nil)
	e.role = "textbox"
	e.input = &inputSpec{edit: edit, style: tok.Body, color: color.White,
		dim: color.OKLCH(0.6, 0, 0), selection: tok.Accent(0, true).Alpha(0.4)}
	e.clip, e.noFocusRing = true, true
	return e
}

func (e *El) onInput(f func(*inputSpec)) *El {
	if e.input != nil {
		f(e.input)
	}
	return e
}

// Placeholder shows s in colour c while the field is empty.
func (e *El) Placeholder(s string, c color.Color) *El {
	return e.onInput(func(i *inputSpec) { i.placeholder, i.dim = s, c })
}

// Multiline wraps text and lets Shift+Enter add lines. Enter adds one too without OnSubmit.
func (e *El) Multiline() *El { return e.onInput(func(i *inputSpec) { i.multiline = true }) }

// Secure shows bullets and keeps the text off the clipboard.
func (e *El) Secure() *El { return e.onInput(func(i *inputSpec) { i.secure = true }) }

// SelectionColor sets the highlight behind selected text.
func (e *El) SelectionColor(c color.Color) *El {
	return e.onInput(func(i *inputSpec) { i.selection = c })
}

// OnChange runs f after each edit.
func (e *El) OnChange(f func(*Tx)) *El { return e.onInput(func(i *inputSpec) { i.onChange = f }) }

// OnSubmit runs f on Enter.
func (e *El) OnSubmit(f func(*Tx)) *El { return e.onInput(func(i *inputSpec) { i.onSubmit = f }) }

// Insert types s, which an input method has finished composing, into the focused field.
func (c *Core) Insert(s string) {
	c.refresh()
	c.closeMenu()
	n := c.focus
	if n == nil || n.el.input == nil || n.isDisabled() {
		c.TypeText(s)
		return
	}
	in := n.el.input
	in.edit.preedit = nil
	if !in.multiline {
		s = strings.ReplaceAll(s, "\n", " ")
	}
	c.caretFrom, c.dirty = c.wall, true
	if s == "" {
		return
	}
	in.edit.replace([]rune(s), false)
	if in.onChange != nil {
		c.do(in.onChange)
	}
}

// Compose shows text an input method is still working on at the caret, or clears it.
func (c *Core) Compose(s string) {
	c.refresh()
	n := c.focus
	if n == nil || n.el.input == nil || n.isDisabled() {
		return
	}
	e := n.el.input.edit
	if a, b := e.Selection(); s != "" && a != b {
		e.replace(nil, false)
	}
	e.preedit = []rune(s)
	c.caretFrom, c.dirty = c.wall, true
}

// typing is where the focused field's caret is, for the system's input method.
func (c *Core) typing() (in *inputSpec, x, y, h float64) {
	n := c.focus
	if n == nil || n.el.input == nil || !c.live(n) || n.isDisabled() {
		return nil, 0, 0, 0
	}
	p, ox, oy := c.field(n)
	l, cx := p.Caret(n.el.input.edit.shownCaret())
	r := c.drawn(n)
	return n.el.input, r.X0 + ox + cx, r.Y0 + oy + p.Lines[l].Top, n.el.input.style.Line()
}

func (e *TextEdit) shownCaret() int { return e.caret + len(e.preedit) }

func (i *inputSpec) shown() string {
	if i.secure {
		return strings.Repeat("•", len(i.edit.text)+len(i.edit.preedit))
	}
	e := i.edit
	if len(e.preedit) == 0 {
		return e.Text()
	}
	return string(e.text[:e.caret]) + string(e.preedit) + string(e.text[e.caret:])
}

func (c *Core) layoutInput(i *inputSpec, w float64) *text.Paragraph {
	return c.text.Layout(i.shown(), i.style, text.Options{Width: w, Wrap: i.multiline, KeepSpaces: true}, c.env.Scale)
}

func (c *Core) measureInput(i *inputSpec, w float64) (float64, float64) {
	p := c.layoutInput(i, w)
	if i.multiline {
		return p.W + 2, p.H
	}
	hint := c.text.Layout(i.placeholder, i.style, text.Options{}, c.env.Scale)
	return max(p.W+2, hint.W), i.style.Line()
}

// field returns a text field's paragraph and its origin in the element, given its drawn size.
func (c *Core) field(n *node) (p *text.Paragraph, x, y float64) {
	pad := n.el.style.Pad
	w, h := n.lay.W-pad[0]-pad[2], n.lay.H-pad[1]-pad[3]
	p = c.layoutInput(n.el.input, w)
	x, y = pad[0], pad[1]
	if e := n.el.input.edit; !n.el.input.multiline {
		// Keep the caret in view.
		_, cx := p.Caret(e.shownCaret())
		if cx-e.scroll > w-2 {
			e.scroll = cx - w + 2
		}
		e.scroll = max(min(e.scroll, cx, p.W+2-w), 0)
		x -= e.scroll
		y += (h - n.el.input.style.Line()) / 2
	}
	return p, x, y
}

// settle keeps what is being composed in n as it stands.
func (c *Core) settle(n *node) {
	if n == nil || n.el.input == nil || len(n.el.input.edit.preedit) == 0 {
		return
	}
	in := n.el.input
	s := in.edit.preedit
	in.edit.preedit = nil
	in.edit.replace(s, false)
	c.inputEpoch++
	c.dirty = true
	if in.onChange != nil {
		c.do(in.onChange)
	}
}

func (c *Core) selectTo(n *node, x, y float64, extend bool) {
	c.settle(n)
	p, ox, oy := c.field(n)
	r := c.drawn(n)
	n.el.input.edit.move(p.Index(x-r.X0-ox, y-r.Y0-oy), extend)
	c.caretFrom = c.wall
	c.animating = true
}

func (c *Core) pressField(n *node, x, y float64, clicks int, extend bool) {
	c.selectTo(n, x, y, extend)
	e := n.el.input.edit
	switch {
	case clicks == 2:
		e.selectWord(e.caret)
	case clicks > 2:
		e.SelectAll()
	}
}

// editKey gives a key to a focused field and reports whether it used it.
func (c *Core) editKey(n *node, ev KeyEvent) bool {
	in := n.el.input
	e, m := in.edit, ev.Mods
	byWord := m.Ctrl || m.Alt
	if macKeys {
		byWord = m.Alt
		if m.Super || m.Ctrl {
			if to := map[string]string{"ArrowLeft": "Home", "ArrowRight": "End", "a": "Home", "e": "End"}[ev.Key]; to != "" && (m.Super == strings.HasPrefix(ev.Key, "Arrow")) {
				ev.Key = to
				m.Super, m.Ctrl = false, false
			} else if to := map[string]string{"ArrowUp": "Home", "ArrowDown": "End"}[ev.Key]; to != "" && m.Super {
				ev.Key = to
				m.Super, m.Ctrl = false, true
			}
		}
	}
	e.preedit = nil
	a, b := e.Selection()
	c.caretFrom, c.animating = c.wall, true
	before := len(e.undo)
	was := e.Text()
	changed := func() {
		if in.onChange != nil && e.Text() != was {
			c.do(in.onChange)
		}
		c.dirty = true
	}
	erase := func(to int) {
		if a == b {
			e.anchor = to
		}
		e.replace(nil, false)
		changed()
	}
	line := func() (*text.Paragraph, int, float64) {
		p, _, _ := c.field(n)
		l, x := p.Caret(e.caret)
		return p, l, x
	}
	vertical := func(d int) {
		p, l, x := line()
		if !e.hasGoal {
			e.goalX = x
		}
		goal := e.goalX
		switch {
		case l+d < 0:
			e.move(0, m.Shift)
		case l+d >= len(p.Lines):
			e.move(len(e.text), m.Shift)
		default:
			e.move(p.Index(goal, (float64(l+d)+0.5)*in.style.Line()), m.Shift)
		}
		e.goalX, e.hasGoal = goal, true
	}
	switch ev.Key {
	case "ArrowLeft", "ArrowRight":
		back := ev.Key == "ArrowLeft"
		switch {
		case byWord:
			e.move(e.word(e.caret, back), m.Shift)
		case a != b && !m.Shift && back:
			e.move(a, false)
		case a != b && !m.Shift:
			e.move(b, false)
		default:
			e.move(e.step(e.caret, back), m.Shift)
		}
	case "ArrowUp", "ArrowDown":
		if !in.multiline {
			return false
		}
		if ev.Key == "ArrowUp" {
			vertical(-1)
		} else {
			vertical(1)
		}
	case "Home":
		p, l, _ := line()
		if m.Ctrl {
			e.move(0, m.Shift)
		} else {
			e.move(p.Lines[l].Start, m.Shift)
		}
	case "End":
		p, l, _ := line()
		if m.Ctrl {
			e.move(len(e.text), m.Shift)
		} else {
			e.move(p.Lines[l].End, m.Shift)
		}
	case "Backspace":
		if byWord {
			erase(e.word(e.caret, true))
		} else if m.Super && macKeys {
			p, l, _ := line()
			erase(p.Lines[l].Start)
		} else {
			erase(e.step(e.caret, true))
		}
	case "Delete":
		if byWord {
			erase(e.word(e.caret, false))
		} else {
			erase(e.step(e.caret, false))
		}
	case "Enter":
		if in.onSubmit != nil && !(in.multiline && m.Shift) {
			c.do(in.onSubmit)
			return true
		}
		if !in.multiline {
			return false
		}
		e.replace([]rune{'\n'}, false)
		changed()
	default:
		if m.Cmd() && !m.Alt {
			switch strings.ToLower(ev.Key) {
			case "a":
				e.SelectAll()
			case "c", "x":
				if a != b && !in.secure {
					c.host.setClipboard(e.Selected())
					if strings.EqualFold(ev.Key, "x") {
						erase(b)
					}
				}
			case "v":
				s := strings.ReplaceAll(c.host.getClipboard(), "\r\n", "\n")
				if s == "" {
					break
				}
				if !in.multiline {
					s = strings.ReplaceAll(s, "\n", " ")
				}
				e.replace([]rune(s), false)
				changed()
			case "z":
				if m.Shift {
					e.Redo()
				} else {
					e.Undo()
				}
				changed()
			case "y":
				e.Redo()
				changed()
			default:
				return false
			}
			break
		}
		if ev.Text == "" || ev.Text[0] < 0x20 || ev.Text == "\x7f" || m.Ctrl || m.Super {
			return false
		}
		e.replace([]rune(ev.Text), !isSpace([]rune(ev.Text)[0]) || before == 0)
		changed()
	}
	return true
}

func (c *Core) paintInput(n *node, t xf, clip *raster.Clip) {
	in := n.el.input
	p, x, y := c.field(n)
	t.x, t.y = t.x+x*t.k, t.y+y*t.k
	left := func(*text.Line) float64 { return 0 }
	if len(in.edit.text)+len(in.edit.preedit) == 0 && in.placeholder != "" {
		hint := c.text.Layout(in.placeholder, in.style, text.Options{}, c.env.Scale)
		c.glyphRun(hint, t, left, in.dim, clip)
	}
	lh := in.style.Line()
	focused := c.focus == n
	if a, b := in.edit.Selection(); focused && a != b {
		for i := range p.Lines {
			l := &p.Lines[i]
			if b <= l.Start && i > 0 || a > l.End {
				continue
			}
			_, x0 := p.Caret(max(a, l.Start))
			x1 := l.Width + 4 // the line break is selected too
			if b <= l.End {
				_, x1 = p.Caret(b)
			}
			r := raster.Rect{X0: t.x + min(x0, x1)*t.k, X1: t.x + max(x0, x1)*t.k, Y0: t.y + l.Top*t.k, Y1: t.y + (l.Top+lh)*t.k}
			c.ops = append(c.ops, raster.Op{Rect: snap(r), Fill: in.selection, Clip: clip})
		}
	}
	c.glyphRun(p, t, left, n.ink.at(c.now), clip)
	if pre := len(in.edit.preedit); pre > 0 {
		// Underline what is not final yet.
		for i := range p.Lines {
			l := &p.Lines[i]
			a, b := max(in.edit.caret, l.Start), min(in.edit.caret+pre, l.End)
			if a >= b {
				continue
			}
			_, x0 := p.Caret(a)
			_, x1 := p.Caret(b)
			y := t.y + (l.Baseline+2)*t.k
			r := raster.Rect{X0: t.x + min(x0, x1)*t.k, X1: t.x + max(x0, x1)*t.k, Y0: y, Y1: y + max(t.k, 1)}
			c.ops = append(c.ops, raster.Op{Rect: snap(r), Fill: n.ink.at(c.now), Clip: clip})
		}
	}
	if focused && math.Mod(c.wall-c.caretFrom, 2*caretPeriod) < caretPeriod {
		l, cx := p.Caret(in.edit.shownCaret())
		w := max(math.Round(1.5*t.k), 1)
		x := math.Round(t.x + cx*t.k)
		r := raster.Rect{X0: x, X1: x + w, Y0: t.y + (p.Lines[l].Top+1)*t.k, Y1: t.y + (p.Lines[l].Top+lh-1)*t.k}
		c.ops = append(c.ops, raster.Op{Rect: snap(r), Fill: n.ink.at(c.now), Clip: clip})
	}
}
