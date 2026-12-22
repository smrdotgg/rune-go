package main

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/smrdotgg/rune-go/ui"
)

func start(t *testing.T) *ui.Runtime[settings] {
	t.Helper()
	rt := app.NewRuntime(ui.Env{SystemDark: true, Scale: 2})
	rt.Frame(0)
	return rt
}

func tap(t *testing.T, rt *ui.Runtime[settings], key string) {
	t.Helper()
	x, y, ok := rt.Find(key)
	if !ok {
		t.Fatalf("no element %q", key)
	}
	rt.PointerDown(x, y)
	rt.PointerUp(x, y)
	rt.Frame(0)
}

func press(rt *ui.Runtime[settings], key string) {
	rt.Key(ui.KeyEvent{Key: key})
	rt.Frame(0)
}

// testdata/upstream.json is what Rune itself lays out and colours for the same window.
func TestMatchesUpstream(t *testing.T) {
	data, err := os.ReadFile("testdata/upstream.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string][]ui.Element
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	for _, scene := range app.Scenes {
		elements, ok := want[scene.Name]
		if !ok {
			continue
		}
		rt := app.NewRuntime(ui.Env{SystemDark: true, Scale: 2})
		scene.Apply(rt.State)
		rt.Frame(0)
		got := map[string]ui.Element{}
		for _, e := range rt.Tree() {
			got[e.Path] = e
		}
		for _, w := range elements {
			g, ok := got[w.Path]
			if !ok {
				t.Errorf("%s: no %s", scene.Name, w.Path)
				continue
			}
			for i := range w.Rect {
				if math.Abs(g.Rect[i]-w.Rect[i]) > 0.02 {
					t.Errorf("%s: %s at %v, upstream %v", scene.Name, w.Path, g.Rect, w.Rect)
					break
				}
			}
			if g.Fill != w.Fill || w.Color != "" && g.Color != w.Color {
				t.Errorf("%s: %s is %s %s, upstream %s %s", scene.Name, w.Path, g.Fill, g.Color, w.Fill, w.Color)
			}
		}
	}
}

func TestEscapeRestoresTheSlider(t *testing.T) {
	rt := start(t)
	x, y, _ := rt.Find("slider")
	rt.PointerDown(x+60, y)
	rt.PointerMove(x+70, y)
	rt.Frame(1. / 60)
	if rt.State.speed <= 0.5 {
		t.Fatalf("the drag did nothing: %v", rt.State.speed)
	}
	press(rt, "Escape")
	if rt.State.speed != 0.5 {
		t.Errorf("Escape left the slider at %v", rt.State.speed)
	}
	rt.PointerUp(x+70, y)
	rt.Frame(0)
	if rt.State.speed != 0.5 {
		t.Errorf("letting go moved the slider to %v", rt.State.speed)
	}
}

func TestSheetsDismissOnEscapeAndOutsideClicks(t *testing.T) {
	rt := start(t)
	rt.Update(func(s *settings, _ *ui.Tx) { s.about = true })
	rt.Frame(0)
	press(rt, "Escape")
	if rt.State.about {
		t.Error("Escape left the About sheet open")
	}
	rt.Update(func(s *settings, _ *ui.Tx) { s.quit = true })
	rt.Frame(1)
	rt.PointerDown(5, 5)
	rt.PointerUp(5, 5)
	if rt.State.quit {
		t.Error("a click outside left the Quit sheet open")
	}
	// While a sheet is up, the window behind it is out of reach.
	rt.Update(func(s *settings, _ *ui.Tx) { s.about = true })
	rt.Frame(1)
	x, y, _ := rt.Find("menubar")
	rt.PointerDown(40, y)
	rt.PointerUp(40, y)
	_ = x
	if !rt.State.menuBar {
		t.Error("the click went through the sheet")
	}
}

func TestSegmentsAndKeyboard(t *testing.T) {
	rt := start(t)
	tap(t, rt, "Light")
	if rt.State.appearance != light {
		t.Fatalf("appearance %v", rt.State.appearance)
	}
	press(rt, "Tab")
	press(rt, "Enter")
	if rt.State.appearance != dark {
		t.Errorf("Tab then Enter chose %v, focus on %q", rt.State.appearance, rt.Focused())
	}
}

func TestFontMenu(t *testing.T) {
	rt := start(t)
	tap(t, rt, "sans-font")
	if !rt.State.sansMenu.Open() {
		t.Fatal("the menu did not open")
	}
	if _, _, w, h, ok := rt.Presented("sans-font-menu"); !ok || w < 200 || h < 20 {
		t.Fatalf("menu %vx%v, %v", w, h, ok)
	}
	press(rt, "Enter")
	if rt.State.sansMenu.Open() {
		t.Error("choosing left the menu open")
	}
}
