// Smoke is a small app that prints what happens to it, for driving on each platform.
package main

import (
	"fmt"

	"github.com/smrdotgg/rune-go/kit"
	"github.com/smrdotgg/rune-go/tok"
	"github.com/smrdotgg/rune-go/ui"
)

type state struct {
	clicks    int
	one, many ui.TextEdit
}

var last = map[string]string{}

// report prints a value when it changes.
func report(name string, v any) {
	if s := fmt.Sprintf("%q", fmt.Sprint(v)); last[name] != s {
		last[name] = s
		fmt.Printf("smoke %s=%s\n", name, s)
	}
}

const row = 32

func view(s *state, cx *ui.Cx) *ui.El {
	k := kit.New(cx, cx.SystemDark(), 0)
	report("dark", cx.SystemDark())
	left, top, right, bottom := cx.SafeArea()
	report("insets", fmt.Sprintf("%.1f %.1f %.1f %.1f", left, top, right, bottom))
	report("clicks", s.clicks)
	report("one", s.one.Text())
	report("many", s.many.Text())
	first := true
	return ui.Col(
		kit.Button{Key: "count", Label: "Click me", Style: kit.Primary, OnPress: func(*ui.Tx) { s.clicks++ }}.El(k),
		kit.TextField{Key: "one", Label: "One", Placeholder: "One line", Edit: &s.one}.El(k),
		kit.TextField{Key: "many", Label: "Many", Placeholder: "Several lines", Edit: &s.many, Lines: 3}.El(k),
		ui.Col(ui.VirtualRows(500, row, func(i int) string { return fmt.Sprint("row", i) }, func(i int) *ui.El {
			if first {
				report("top", i)
				first = false
			}
			return ui.Text(fmt.Sprintf("%d · 你好 · 😀👨‍👩‍👧 · مرحبا · नमस्ते", i)).Font(tok.Body).Color(k.Text)
		})).Key("list").Grow(1).MinH(0).Scroll(ui.ScrollSpec{}),
	).WFull().HFull().Padding(tok.S3).Gap(tok.S3).Fill(k.Bg).
		OnLayout(func(w, h float64, _ *ui.Tx) { report("size", fmt.Sprintf("%gx%g", w, h)) })
}

func main() {
	ui.App[state]{Title: "Smoke", Width: 420, Height: 480, View: view,
		OnReady: func(*ui.Handle[state]) { fmt.Println("smoke ready") },
	}.Run()
}
