package kit

import (
	"slices"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/tok"
	"github.com/smrdotgg/rune-go/ui"
)

// Option is one choice in a [Select].
type Option struct{ ID, Name, Detail string }

// SelectState is an open menu's state; keep one per [Select].
type SelectState struct {
	open   bool
	active int
}

// Open reports whether the menu is showing.
func (s *SelectState) Open() bool { return s.open }

// Select is a drop-down menu.
type Select struct {
	Key, Label string
	State      *SelectState
	Options    []Option
	Current    string // the chosen option's ID
	Width      float64
	Disabled   bool
	OnOpen     func(*ui.Tx)
	OnChoose   func(id string, tx *ui.Tx)
}

func (s Select) El(k *Kit) *ui.El {
	st := s.State
	at := slices.IndexFunc(s.Options, func(o Option) bool { return o.ID == s.Current })
	name := s.Current
	if at >= 0 {
		name = s.Options[at].Name
	}
	menu, row := s.Key+"-menu", s.Key+"-option"
	choose := func(i int, tx *ui.Tx) {
		st.open = false
		if i >= 0 && i < len(s.Options) {
			s.OnChoose(s.Options[i].ID, tx)
		}
	}
	open := func(tx *ui.Tx) {
		st.open, st.active = true, max(at, 0)
		if s.OnOpen != nil {
			s.OnOpen(tx)
		}
		if at >= 0 {
			tx.ScrollTo(row + s.Options[at].ID)
		}
	}
	body := tok.Body
	body.LineHeight = 16
	trigger := ui.Row(
		ui.Text(name).Key("value").Font(body).Color(k.Text).Truncate().Grow(1),
		Icon(ChevronDown, k.TextSecondary).Key("chevron"),
	).Key(s.Key).Role("combobox").Label(s.Label).Value(name).Expanded(st.open).Focusable().
		Size(s.Width, 28).Pl(tok.S2).Pr(tok.S2).Gap(tok.S2).ItemsCenter().Radius(tok.RadiusSM).
		Fill(k.Card).Hover(k.Hover).Press(k.Press).
		BoxShadow(ui.Shadow{Spread: 0.5, Color: k.CardBorder}).Shadow(1, 1.5, k.Shadow).
		OnPress(func(tx *ui.Tx) {
			if st.open {
				st.open = false
			} else {
				open(tx)
			}
		}).
		OnKey(func(ev ui.KeyEvent, tx *ui.Tx) bool {
			if !st.open {
				if ev.Key == "ArrowDown" || ev.Key == "ArrowUp" {
					open(tx)
					return true
				}
				return false
			}
			last := len(s.Options) - 1
			switch ev.Key {
			case "ArrowDown":
				st.active = min(st.active+1, last)
			case "ArrowUp":
				st.active = max(st.active-1, 0)
			case "Home":
				st.active = 0
			case "End":
				st.active = last
			case "Enter", " ":
				choose(st.active, tx)
				return true
			case "Tab":
				st.open = false
				return false
			default:
				return false
			}
			if st.active >= 0 && st.active <= last {
				tx.ScrollTo(row + s.Options[st.active].ID)
			}
			return true
		})

	return dim(ui.Box(trigger, ui.If(st.open, func() *ui.El {
		return ui.Col(ui.Map(s.Options, func(i int, o Option) *ui.El {
			fill := color.Color{}
			if i == st.active {
				fill = k.ControlTrack
			}
			mark := ui.Box().Size(16, 16)
			if i == at {
				mark = Icon(Check, k.Accent)
			}
			r := ui.Row(mark, ui.Text(o.Name).Font(body).Color(k.Text).Truncate().Grow(1)).
				Key(row + o.ID).Role("option").Label(o.Name).Checked(i == at).H(28).Px(tok.S2).Gap(tok.S2).
				ItemsCenter().Radius(tok.RadiusSM).Fill(fill).Hover(k.ControlTrack).
				OnPress(func(tx *ui.Tx) { choose(i, tx) })
			if o.Detail != "" {
				r.Child(ui.Text(o.Detail).Font(tok.Label).Color(k.TextSecondary))
			}
			return r
		})...).Key(menu).Role("listbox").Label(s.Label).W(max(s.Width, 160)).MaxH(260).Padding(tok.S1).
			Fill(k.Card).Radius(tok.RadiusLG).Border(k.Hair, k.CardBorder).Shadow(8, 28, k.Shadow).
			Scroll(ui.ScrollSpec{}).AnchoredTo(s.Key, ui.Below, 4).Transition(ui.Pop()).
			OnDismiss(func(*ui.Tx) { st.open = false })
	})).Key(s.Key+"-select"), s.Disabled)
}

// Dialog is a modal sheet over a dimmed window. Put it last in the root element, inside [ui.If].
type Dialog struct {
	Key, Title, Body string
	Width            float64
	Content          *ui.El
	Actions          []*ui.El
	OnDismiss        func(*ui.Tx)
}

func (d Dialog) El(k *Kit) *ui.El {
	if d.Width == 0 {
		d.Width = 360
	}
	sheet := ui.Col(ui.Text(d.Title).Key("title").Font(tok.Title).Color(k.Text)).
		Key(d.Key).Role("dialog").Label(d.Title).Modal(true, d.OnDismiss).W(d.Width).Padding(tok.S6).
		Gap(tok.S3).Fill(k.Card).Radius(tok.RadiusLG).Border(k.Hair, k.CardBorder).Shadow(8, 28, k.Shadow)
	if d.Body != "" {
		sheet.Child(ui.Text(d.Body).Key("body").WFull().Wrap().Font(tok.Body).Color(k.TextSecondary))
	}
	if d.Content != nil {
		sheet.Child(d.Content)
	}
	if len(d.Actions) > 0 {
		sheet.Child(ui.Row(d.Actions...).Key("actions").JustifyEnd().Gap(tok.S2))
	}
	return ui.Box(sheet).Key(d.Key+"-backdrop").Absolute(0, 0).WFull().HFull().Center().
		Fill(color.Black.Alpha(0.32)).Transition(ui.Fade())
}

// Progress is a bar filled to V, from 0 to 1.
type Progress struct {
	Key, Label string
	V, Width   float64
}

func (p Progress) El(k *Kit) *ui.El {
	v := min(max(p.V, 0), 1)
	return ui.Box(
		ui.Box().Key("fill").Absolute(0, 0).Size(v*p.Width, 6).Radius(3).Fill(k.Accent),
	).Key(p.Key).Role("progressbar").Label(p.Label).Size(p.Width, 6).Radius(3).Fill(k.ControlOff).Clip()
}
