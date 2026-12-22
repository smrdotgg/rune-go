// Todo is a small list app: typing, filtering, and rows that spring as they come, go and move.
package main

import (
	"fmt"
	"strings"

	"github.com/smrdotgg/rune-go/kit"
	"github.com/smrdotgg/rune-go/tok"
	"github.com/smrdotgg/rune-go/ui"
)

type item struct {
	id    int
	title string
	done  bool
}

type state struct {
	draft  ui.TextEdit
	items  []*item
	nextID int
	filter int
}

func initial() *state {
	s := &state{}
	for _, t := range []string{"Port the springs", "Match the text, pixel for pixel", "Stop waiting for the compiler"} {
		s.add(t)
	}
	s.items[0].done, s.items[1].done = true, true
	return s
}

func (s *state) add(title string) {
	s.items = append(s.items, &item{id: s.nextID, title: title})
	s.nextID++
}

func (s *state) remove(id int) {
	for i, it := range s.items {
		if it.id == id {
			s.items = append(s.items[:i], s.items[i+1:]...)
			return
		}
	}
}

func (s *state) left() (n int) {
	for _, it := range s.items {
		if !it.done {
			n++
		}
	}
	return n
}

func view(s *state, cx *ui.Cx) *ui.El {
	k := kit.New(cx, cx.SystemDark(), 0)
	submit := func(tx *ui.Tx) {
		if t := strings.TrimSpace(s.draft.Text()); t != "" {
			s.add(t)
			s.draft.Set("")
			s.filter = min(s.filter, 1)
			tx.ScrollTo(fmt.Sprint("item", s.nextID-1))
		}
	}
	var shown []*item
	for _, it := range s.items {
		if s.filter == 0 || it.done == (s.filter == 2) {
			shown = append(shown, it)
		}
	}
	count := fmt.Sprintf("%d left", s.left())
	return ui.Col(
		ui.Row(
			kit.TextField{Key: "draft", Label: "New task", Placeholder: "What needs doing?", Edit: &s.draft, OnSubmit: submit}.El(k).Grow(1),
			kit.Button{Key: "add", Label: "Add", Style: kit.Primary, Disabled: s.draft.Text() == "", OnPress: submit}.El(k),
		).Key("entry").Gap(tok.S2),
		ui.Col(ui.Map(shown, func(_ int, it *item) *ui.El {
			ink := k.Text
			if it.done {
				ink = k.TextSecondary
			}
			return ui.Row(
				kit.Checkbox{Key: "done", Label: it.title, HideLabel: true, On: it.done, OnChange: func(on bool, _ *ui.Tx) { it.done = on }}.El(k),
				ui.Text(it.title).Key("title").Font(tok.Body).Color(ink).Wrap().Grow(1),
				kit.Button{Key: "remove", Label: "Remove " + it.title, Icon: kit.Cross, Style: kit.Ghost,
					OnPress: func(*ui.Tx) { s.remove(it.id) }}.El(k),
			).Keyf("item", it.id).MinH(44).Px(tok.S3).Py(tok.S2).Gap(tok.S3).ItemsCenter().Radius(tok.RadiusMD).
				Fill(k.Card).Border(k.Hair, k.CardBorder).Shadow(1, 2, k.Shadow).Transition(ui.Slide(0, -8))
		})...).Key("list").Grow(1).MinH(0).Gap(tok.S2).Py(tok.S1).Scroll(ui.ScrollSpec{}).ClipFade(0, tok.S1, 0, tok.S3),
		ui.Row(
			ui.Text(count).Font(tok.Label).Color(k.TextSecondary),
			kit.Segmented{Key: "filter", Label: "Show", Width: 205, Options: []string{"All", "Active", "Done"},
				Index: s.filter, OnChange: func(i int, _ *ui.Tx) { s.filter = i }}.El(k),
		).Key("footer").ItemsCenter().JustifyBetween(),
	).WFull().HFull().Padding(tok.S6).Gap(tok.S3).Fill(k.Bg)
}

var app = ui.App[state]{
	Title: "Todo", Width: 420, Height: 480,
	Init: initial,
	View: view,
	Scenes: []ui.Scene[state]{
		{Name: "empty", Apply: func(s *state) { s.items = nil }},
		{Name: "many", Apply: func(s *state) {
			for i := range 40 {
				s.add(fmt.Sprintf("Task number %d", i+1))
			}
		}},
	},
}

func main() { app.Run() }
