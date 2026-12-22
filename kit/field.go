package kit

import (
	"github.com/smrdotgg/rune-go/tok"
	"github.com/smrdotgg/rune-go/ui"
)

// TextField is a framed text input. The text lives in Edit, which belongs to your state.
type TextField struct {
	Key, Label  string
	Edit        *ui.TextEdit
	Placeholder string
	Width       float64 // 0 fills a column, or the free space in a row
	Lines       int     // more than 1 makes it multi-line and that tall
	Secure      bool
	Disabled    bool
	OnChange    func(*ui.Tx)
	OnSubmit    func(*ui.Tx)
}

func (f TextField) El(k *Kit) *ui.El {
	e := ui.TextInput(f.Edit).Key(f.Key).Label(f.Label).Placeholder(f.Placeholder, k.TextSecondary).
		Font(tok.Body).Color(k.Text).SelectionColor(k.Accent.Alpha(0.35)).
		Px(tok.S2).Radius(tok.RadiusMD).Fill(k.ControlTrack).Border(k.Hair, k.ControlOff).
		FocusRing(ui.Ring{Width: 2, Color: k.Accent.Alpha(0.6)})
	if f.OnChange != nil {
		e.OnChange(f.OnChange)
	}
	if f.OnSubmit != nil {
		e.OnSubmit(f.OnSubmit)
	}
	if f.Secure {
		e.Secure()
	}
	if f.Lines > 1 {
		e.Multiline().H(float64(f.Lines)*tok.Body.Line() + 12).Py(6)
	} else {
		e.H(28).Py((28 - tok.Body.Line()) / 2)
	}
	if f.Width > 0 {
		e.W(f.Width)
	}
	return dim(e, f.Disabled)
}
