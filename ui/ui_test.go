package ui

import (
	"fmt"
	"math"
	"testing"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/motion"
)

type world struct {
	edit    TextEdit
	pressed int
	n       int
	open    bool
	changes int
}

func run(view func(*world, *Cx) *El) *Runtime[world] {
	rt := NewRuntime(&world{}, view, 200, 200, Env{Scale: 1})
	rt.Frame(0)
	return rt
}

func click(rt *Runtime[world], x, y float64) {
	rt.PointerDown(x, y)
	rt.PointerUp(x, y)
	rt.Frame(0)
}

func TestNothingAnimatesOnTheFirstFrame(t *testing.T) {
	rt := run(func(*world, *Cx) *El { return Col(Box().Size(10, 10).Fill(color.White).Transition(Fade())) })
	if rt.Animating() {
		t.Error("the first frame should be at rest")
	}
}

func TestReorderingSlidesKeyedRows(t *testing.T) {
	rt := run(func(w *world, _ *Cx) *El {
		order := []string{"a", "b"}
		if w.open {
			order = []string{"b", "a"}
		}
		return Col(Map(order, func(_ int, k string) *El { return Box().Key(k).H(20) })...).WFull()
	})
	rt.Update(func(w *world, _ *Tx) { w.open = true })
	rt.Frame(0)
	if _, y, _, _, _ := rt.Presented("b"); y != 20 {
		t.Errorf("b jumped to %v", y)
	}
	rt.Frame(0.1)
	if _, y, _, _, _ := rt.Presented("b"); y <= 0 || y >= 20 {
		t.Errorf("b should be on its way, not at %v", y)
	}
	rt.Frame(5)
	if _, y, _, _, _ := rt.Presented("b"); y != 0 || rt.Animating() {
		t.Errorf("b ended at %v", y)
	}
}

func TestExitsFinishBeforeLeaving(t *testing.T) {
	rt := run(func(w *world, _ *Cx) *El {
		return Col(If(w.n == 0, func() *El {
			return Box().Key("note").Size(20, 20).Fill(color.White).Transition(Fade()).OnPress(func(*Tx) { w.pressed++ })
		}))
	})
	rt.Update(func(w *world, _ *Tx) { w.n = 1 })
	rt.Frame(0)
	rt.Frame(0.05)
	if len(rt.Tree()) != 2 {
		t.Fatal("the note should still be fading")
	}
	click(rt, 10, 10)
	if rt.State.pressed != 0 {
		t.Error("a leaving element took a click")
	}
	rt.Frame(5)
	rt.Frame(0)
	if len(rt.Tree()) != 1 {
		t.Error("the note never left")
	}
}

func TestReduceMotionLandsAtOnce(t *testing.T) {
	rt := run(func(w *world, cx *Cx) *El {
		cx.ReducedMotion(true)
		return Box(Box().Key("k").Size(10, 10).Absolute(float64(w.n), 0)).Motion(motion.Slow)
	})
	rt.Update(func(w *world, _ *Tx) { w.n = 100 })
	rt.Frame(0)
	if x, _, _, _, _ := rt.Presented("k"); x != 100 {
		t.Errorf("at %v", x)
	}
}

func TestPressNeedsReleaseInside(t *testing.T) {
	rt := run(func(w *world, _ *Cx) *El {
		return Col(Box().Size(50, 50).OnPress(func(*Tx) { w.pressed++ }))
	})
	rt.PointerDown(10, 10)
	rt.PointerUp(150, 150)
	if rt.State.pressed != 0 {
		t.Error("letting go outside should not press")
	}
	click(rt, 10, 10)
	if rt.State.pressed != 1 {
		t.Error("the click was lost")
	}
}

func field(w *world, _ *Cx) *El {
	return Col(TextInput(&w.edit).Key("in").W(150).H(20).OnChange(func(*Tx) { w.changes++ }))
}

// cmd is the shortcut modifier here.
var cmd = Mods{Ctrl: !macKeys, Super: macKeys}

func TestTextEditing(t *testing.T) {
	rt := run(field)
	click(rt, 5, 10)
	rt.TypeText("hello wörld 👩‍👩‍👧")
	key := func(k string, m Mods) { rt.Key(KeyEvent{Key: k, Mods: m}) }
	want := func(s string) {
		t.Helper()
		if got := rt.State.edit.Text(); got != s {
			t.Errorf("text is %q, want %q", got, s)
		}
	}
	key("Backspace", Mods{}) // a family emoji is one character to a person
	want("hello wörld ")
	key("Backspace", Mods{Ctrl: !macKeys, Alt: macKeys})
	want("hello ")
	key("z", cmd)
	want("hello wörld ")
	key("a", cmd)
	key("x", cmd)
	want("")
	key("v", cmd)
	key("v", cmd)
	want("hello wörld hello wörld ")
	key("Home", Mods{})
	key("ArrowRight", Mods{Shift: true})
	rt.TypeText("J")
	want("Jello wörld hello wörld ")
	if rt.State.changes == 0 {
		t.Error("OnChange never ran")
	}
}

func TestTabCyclesFocus(t *testing.T) {
	rt := run(func(*world, *Cx) *El {
		return Col(Box().Key("a").Size(9, 9).Focusable(), Box().Key("b").Size(9, 9).Focusable().Disabled(true), Box().Key("c").Size(9, 9).Focusable())
	})
	var got string
	for range 3 {
		rt.Key(KeyEvent{Key: "Tab"})
		got += rt.Focused() + " "
	}
	if got != "#0/a #0/c #0/a " && got != "a c a " {
		t.Errorf("focus went %q", got)
	}
}

func TestVirtualRowsBuildOnlyWhatShows(t *testing.T) {
	built := 0
	rt := run(func(*world, *Cx) *El {
		return Col(VirtualRows(100_000, 20, func(i int) string { return fmt.Sprint(i) }, func(i int) *El {
			built++
			return Text(fmt.Sprint("row ", i))
		})).HFull().Scroll(ScrollSpec{})
	})
	if built == 0 || built > 200 {
		t.Errorf("built %d rows", built)
	}
	rt.Wheel(100, 100, 0, 50_000*20)
	for range 60 {
		rt.Frame(1. / 60)
	}
	if _, _, ok := rt.Find("50003"); !ok {
		t.Error("scrolling did not bring row 50003 in")
	}
}

func TestScripts(t *testing.T) {
	steps, err := parseScript([]byte(`{"events":[{"t":0.2,"type":"type","text":"hi","every":0.1},{"t":0,"type":"tap","key":"in","hold":0.05}]}`))
	if err != nil || len(steps) != 4 || steps[0].t != 0 || math.Abs(steps[3].t-0.3) > 1e-9 {
		t.Fatalf("%v %v", steps, err)
	}
	rt := run(field)
	for _, s := range steps {
		if err := s.run(rt.Core); err != nil {
			t.Fatal(err)
		}
	}
	if rt.State.edit.Text() != "hi" {
		t.Errorf("typed %q", rt.State.edit.Text())
	}
	if _, err := parseScript([]byte(`[{"t":0,"type":"dance"}]`)); err == nil {
		t.Error("an unknown step should be an error")
	}
}

func BenchmarkFrame(b *testing.B) {
	rt := run(func(*world, *Cx) *El {
		return Col(Map(make([]int, 60), func(i, _ int) *El {
			return Row(Text(fmt.Sprint("Row number ", i)), Box().Size(20, 10).Radius(5).Fill(color.White)).Keyf("r", i).JustifyBetween()
		})...).WFull()
	})
	for b.Loop() {
		rt.Update(func(*world, *Tx) {})
		rt.Frame(1. / 60)
	}
}

func TestSwipeScrollsAndGlides(t *testing.T) {
	pressed := 0
	rt := NewRuntime(new(int), func(*int, *Cx) *El {
		return Col(VirtualRows(200, 40, func(i int) string { return fmt.Sprint("r", i) }, func(i int) *El {
			return Box().Focusable().OnPress(func(*Tx) { pressed++ }).WFull().HFull()
		})).Key("list").WFull().HFull().Scroll(ScrollSpec{})
	}, 200, 300, Env{})
	rt.Frame(0)
	at := func() float64 { return rt.lookup("list").scroll.pos[1].Value(rt.now) }

	rt.TouchDown(100, 250)
	for y := 240.0; y >= 100; y -= 10 {
		rt.Frame(1.0 / 120)
		rt.TouchMove(100, y+5)
		rt.TouchMove(100, y) // two in one frame
	}
	dragged := at()
	if dragged < 120 || dragged > 150 {
		t.Errorf("a 150-point swipe scrolled %.0f", dragged)
	}
	rt.TouchUp(100, 100)
	for range 30 {
		rt.Frame(1.0 / 60)
	}
	if at() < dragged+100 {
		t.Errorf("the list stopped dead at %.0f", at())
	}
	if !rt.Animating() {
		t.Fatal("the glide ended too soon")
	}
	caught := at()
	rt.TouchDown(100, 100)
	rt.TouchUp(100, 100)
	for range 30 {
		rt.Frame(1.0 / 60)
	}
	if at() != caught || pressed != 0 {
		t.Errorf("a tap should only stop the glide: moved %.1f, pressed %d", at()-caught, pressed)
	}
	rt.TouchDown(100, 100)
	rt.TouchUp(100, 100)
	if pressed != 1 {
		t.Errorf("a tap at rest pressed %d times", pressed)
	}
}

func TestInputMethodComposes(t *testing.T) {
	edit := NewTextEdit("ab")
	rt := NewRuntime(new(int), func(*int, *Cx) *El { return Col(TextInput(&edit).Key("f")).WFull() }, 200, 100, Env{})
	rt.Frame(0)
	rt.PointerDown(5, 5)
	rt.PointerUp(5, 5)
	rt.Key(KeyEvent{Key: "Home"})
	rt.Key(KeyEvent{Key: "ArrowRight"})
	rt.Compose("にほ")
	rt.Frame(0)
	if got := rt.lookup("f").el.input.shown(); got != "aにほb" || edit.Text() != "ab" {
		t.Errorf("composing shows %q over %q", got, edit.Text())
	}
	rt.Insert("日本")
	if edit.Text() != "a日本b" || edit.preedit != nil {
		t.Errorf("composed %q", edit.Text())
	}
	rt.Compose("語")
	epoch := rt.inputEpoch
	rt.PointerDown(5, 90) // outside the field
	rt.PointerUp(5, 90)
	rt.Frame(0)
	if edit.Text() != "a日本語b" || edit.preedit != nil || rt.inputEpoch == epoch {
		t.Errorf("leaving the field left %q", edit.Text())
	}
}

func TestMacEditingKeys(t *testing.T) {
	was := macKeys
	macKeys = true
	defer func() { macKeys = was }()
	rt := run(field)
	click(rt, 5, 10)
	rt.TypeText("one two")
	for _, step := range []struct {
		key  string
		m    Mods
		want int
	}{
		{"ArrowLeft", Mods{Alt: true}, 4}, {"ArrowLeft", Mods{Super: true}, 0}, {"ArrowRight", Mods{Super: true}, 7},
		{"a", Mods{Ctrl: true}, 0}, {"e", Mods{Ctrl: true}, 7}, {"ArrowUp", Mods{Super: true}, 0},
	} {
		rt.Key(KeyEvent{Key: step.key, Mods: step.m})
		if a, b := rt.State.edit.Selection(); a != step.want || b != step.want {
			t.Errorf("%s with %+v went to %d–%d, want %d", step.key, step.m, a, b, step.want)
		}
	}
	rt.Key(KeyEvent{Key: "End"})
	rt.Key(KeyEvent{Key: "Backspace", Mods: Mods{Super: true}})
	if got := rt.State.edit.Text(); got != "" {
		t.Errorf("⌘⌫ left %q", got)
	}
}

func TestTouchEditMenu(t *testing.T) {
	rt := NewRuntime(&world{edit: NewTextEdit("copy me")}, func(w *world, _ *Cx) *El {
		return Col(TextInput(&w.edit).Key("in").Mt(100).W(200).H(30))
	}, 300, 300, Env{})
	rt.Frame(0)
	hold := func(x, y float64) {
		rt.TouchDown(x, y)
		for range 40 {
			rt.Frame(1.0 / 60)
		}
		rt.TouchUp(x, y)
		rt.Frame(1.0 / 60)
	}
	choose := func(label string) {
		t.Helper()
		for _, it := range rt.menu.items {
			if it.label == label {
				x, y := (it.rect.X0+it.rect.X1)/2, (it.rect.Y0+it.rect.Y1)/2
				rt.TouchDown(x, y)
				rt.TouchUp(x, y)
				rt.Frame(1.0 / 60)
				return
			}
		}
		t.Errorf("no %q in %v", label, rt.menu.items)
	}
	hold(10, 115)
	if got := rt.State.edit.Selected(); got != "copy" {
		t.Errorf("holding selected %q", got)
	}
	choose("Copy")
	if rt.menu.field != nil {
		t.Error("the menu stayed open")
	}
	rt.Key(KeyEvent{Key: "End"})
	hold(190, 115)
	choose("Select All")
	choose("Cut")
	if got := rt.State.edit.Text(); got != "" {
		t.Errorf("cutting left %q", got)
	}
	hold(20, 115)
	choose("Paste")
	if got := rt.State.edit.Text(); got != "copy me" {
		t.Errorf("pasted %q", got)
	}
}

func TestQuickSwipeKeepsItsDistance(t *testing.T) {
	rt := NewRuntime(new(int), func(*int, *Cx) *El {
		return Col(Box().Size(100, 5000)).Key("list").WFull().HFull().Scroll(ScrollSpec{})
	}, 200, 300, Env{})
	rt.Frame(0)
	rt.TouchDown(100, 280)
	rt.Frame(0.05)
	rt.TouchMove(100, 80) // the first the app hears of it
	if got := rt.lookup("list").scroll.pos[1].Value(rt.now); got != 200-touchSlop {
		t.Errorf("a 200-point swipe scrolled %.0f", got)
	}
}
