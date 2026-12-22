// Settings is a port of Rune's settings example: a themed window of switches, swatches, a slider,
// font menus and two sheets.
package main

import (
	"fmt"
	"math"

	"github.com/smrdotgg/rune-go/color"
	"github.com/smrdotgg/rune-go/kit"
	"github.com/smrdotgg/rune-go/motion"
	"github.com/smrdotgg/rune-go/text"
	"github.com/smrdotgg/rune-go/tok"
	"github.com/smrdotgg/rune-go/ui"
)

type appearance int

const (
	system appearance = iota
	light
	dark
)

type settings struct {
	appearance                     appearance
	accent                         int
	launchAtLogin, menuBar, sounds bool
	speed                          float64 // 0 to 1; animations run at 2^(2v-1)
	reduceMotion                   bool
	sans, mono                     string // installed family, or "" for the default
	sansMenu, monoMenu             kit.SelectState
	families                       []text.Family
	about, quit                    bool
}

func initial() *settings { return &settings{launchAtLogin: true, menuBar: true, speed: 0.5} }

func speedOf(v float64) float64 { return math.Pow(2, 2*v-1) }

func view(s *settings, cx *ui.Cx) *ui.El {
	isDark := s.appearance == dark || s.appearance == system && cx.SystemDark()
	cx.ReducedMotion(s.reduceMotion)
	cx.TimeScale(speedOf(s.speed))
	k := kit.New(cx, isDark, s.accent)

	return ui.Col(
		titlebar(k, cx),
		ui.Col(
			section(k, "appearance", "Appearance",
				row(k, "theme", "Theme", kit.Segmented{Key: "segmented", Label: "Theme", Width: 205,
					Options: []string{"System", "Light", "Dark"}, Index: int(s.appearance),
					OnChange: func(i int, tx *ui.Tx) {
						s.appearance = appearance(i)
						tx.ColorMotion(motion.Calm)
					}}.El(k)),
				row(k, "accent", "Accent colour", swatches(s, k)),
			),
			section(k, "general", "General",
				toggle(k, "login", "Launch at login", &s.launchAtLogin),
				toggle(k, "menubar", "Show in menu bar", &s.menuBar),
				toggle(k, "sounds", "Play sounds", &s.sounds),
			),
			section(k, "motion", "Motion",
				row(k, "speed", "Animation speed", speed(s, k)),
				toggle(k, "reduce", "Reduce motion", &s.reduceMotion),
			),
			section(k, "fonts", "Fonts",
				row(k, "sans-font-row", "Interface font", fontMenu(s, k, "sans-font", "Default (Inter)", &s.sans, &s.sansMenu, false)),
				row(k, "mono-font-row", "Monospace font", fontMenu(s, k, "mono-font", "Default (IBM Plex Mono)", &s.mono, &s.monoMenu, true)),
			),
		).Key("content").Grow(1).MinH(0).Scroll(ui.ScrollSpec{}).Px(tok.S6).Pt(tok.S1).Pb(tok.S6).Gap(tok.S6).
			ClipFade(0, tok.S1, 0, tok.S6),
		ui.If(s.about, func() *ui.El {
			done := func(*ui.Tx) { s.about = false }
			return kit.Dialog{Key: "about-dialog", Title: "About Settings", OnDismiss: done,
				Body:    "A port of Rune's settings example to Go: the same tokens, springs and layout, drawn in software.",
				Actions: []*ui.El{kit.Button{Key: "about-done", Label: "Done", Style: kit.Primary, OnPress: done}.El(k)},
			}.El(k)
		}),
		ui.If(s.quit, func() *ui.El {
			cancel := func(*ui.Tx) { s.quit = false }
			return kit.Dialog{Key: "quit-dialog", Title: "Quit Settings?", OnDismiss: cancel,
				Body: "Ctrl+Q asks first. Press it again, or choose Quit, to close the window.",
				Actions: []*ui.El{
					kit.Button{Key: "quit-cancel", Label: "Cancel", OnPress: cancel}.El(k),
					kit.Button{Key: "quit-confirm", Label: "Quit", Style: kit.Primary, OnPress: (*ui.Tx).Quit}.El(k),
				},
			}.El(k)
		}),
	).Key("window").Role("window").WFull().HFull().Fill(k.Bg)
}

func titlebar(k *kit.Kit, cx *ui.Cx) *ui.El {
	status, maximize, full := "Windowed", "Maximize", "Full screen"
	pill, ink := k.ControlTrack, k.TextSecondary
	if cx.Maximized() {
		status, maximize = "Maximized", "Restore"
	}
	if cx.FullScreen() {
		status, full = "Full screen", "Exit full screen"
	}
	if cx.Maximized() || cx.FullScreen() {
		pill, ink = k.Accent.Alpha(0.16), k.Accent
	}
	button := func(key, label string, on bool, press func(*ui.Tx)) *ui.El {
		fill, ink := k.ControlTrack, k.Text
		if on {
			fill, ink = k.Accent.Alpha(0.18), k.Accent
		}
		return ui.Box(ui.Text(label).Key("label").Font(tok.Label).Color(ink).A11yHidden()).
			Key(key).Role("button").Label(label).Checked(on).Focusable().H(24).Px(tok.S2).Center().
			Radius(tok.RadiusSM).Fill(fill).Hover(k.Hover).Press(k.Press).OnPress(press)
	}
	isFull := cx.FullScreen()
	return ui.Row(
		ui.Row(
			ui.Box(ui.Text(status).Key("label").Font(tok.Label).Color(ink).A11yHidden()).
				Key("window-state").Role("status").Label("Window state: "+status).H(22).Px(tok.S2).Center().
				Radius(tok.RadiusSM).Fill(pill),
		).Key("titlebar-left").ItemsCenter(),
		ui.Text("Settings").Key("title").Font(tok.Title).Color(k.Text),
		ui.Row(
			button("window-maximize", maximize, cx.Maximized(), (*ui.Tx).ToggleMaximized),
			button("window-full-screen", full, isFull, func(tx *ui.Tx) { tx.SetFullScreen(!isFull) }),
		).Key("titlebar-actions").ItemsCenter().Gap(tok.S1),
	).Key("titlebar").H(40).WFull().Px(tok.S3).ItemsCenter().JustifyBetween()
}

func section(k *kit.Kit, key, title string, rows ...*ui.El) *ui.El {
	card := ui.Col().Key("card").Padding(tok.S1).Fill(k.Card).Radius(tok.RadiusLG).Border(k.Hair, k.CardBorder).
		Shadow(1, 2, k.Shadow).Shadow(8, 24, k.ShadowSoft)
	for i, r := range rows {
		if i > 0 {
			card.Child(ui.Box().Keyf("sep", i-1).H(k.Hair).Mx(tok.S3).Fill(k.Separator).A11yHidden())
		}
		card.Child(r)
	}
	return ui.Col(
		ui.Text(title).Key("header").Font(tok.Section).Color(k.TextSecondary).Ml(tok.S3),
		card,
	).Key(key).Gap(tok.S2)
}

func row(k *kit.Kit, key, label string, control *ui.El) *ui.El {
	return ui.Row(
		ui.Text(label).Key("label").Font(tok.Body).Color(k.Text).A11yHidden(),
		control,
	).Key(key).Label(label).H(44).Px(tok.S3).ItemsCenter().JustifyBetween().Radius(tok.RadiusMD)
}

func toggle(k *kit.Kit, key, label string, on *bool) *ui.El {
	return row(k, key, label, k.Track(*on).Key("switch").A11yHidden()).
		Role("switch").Checked(*on).Hover(k.Hover).Press(k.Press).Focusable().
		OnPress(func(*ui.Tx) { *on = !*on })
}

func swatches(s *settings, k *kit.Kit) *ui.El {
	const d, gap, ringW = 18, 12, 2
	const ring = d + 2*(ringW+2)
	edge := color.Black.Alpha(0.08)
	if k.Dark {
		edge = color.Color{}
	}
	r := ui.Row(
		ui.Box().Key("ring").Size(ring, ring).Absolute(float64(s.accent)*(d+gap)-(ring-d)/2, -(ring-d)/2).
			Radius(ring/2).Border(ringW, k.Accent).Lead(motion.New(0.22, 0), motion.New(0.28, 0)).A11yHidden(),
	).Key("swatches").Role("radiogroup").Label("Accent colour").Gap(gap).Motion(motion.Snappy)
	for i, name := range tok.AccentNames {
		r.Child(ui.Box().Key(name).Role("radio").Label(name).Checked(i == s.accent).Focusable().Size(d, d).
			Radius(d/2).Fill(tok.Accent(i, k.Dark)).Border(k.Hair, edge).
			OnPress(func(*ui.Tx) { s.accent = i }))
	}
	return r
}

func speed(s *settings, k *kit.Kit) *ui.El {
	value := fmt.Sprintf("%.2f×", speedOf(s.speed))
	return ui.Row(
		kit.Slider{Key: "slider", Label: "Animation speed", Value: s.speed, ValueText: value, Width: 180,
			OnChange: func(v float64, _ bool, _ *ui.Tx) { s.speed = v }}.El(k),
		ui.Text(value).Key("value").W(40).Font(tok.MonoCaption).Color(k.TextSecondary).Align(ui.AlignEnd).A11yHidden(),
	).Key("speed-control").Gap(tok.S3).ItemsCenter()
}

func fontMenu(s *settings, k *kit.Kit, key, fallback string, chosen *string, menu *kit.SelectState, mono bool) *ui.El {
	options := []kit.Option{{Name: fallback}}
	for _, f := range s.families {
		if mono && !f.Mono {
			continue
		}
		detail := fmt.Sprintf("%d weights", f.Weights)
		if f.Weights == 1 {
			detail = "1 weight"
		}
		options = append(options, kit.Option{ID: f.Name, Name: f.Name, Detail: detail})
	}
	return kit.Select{Key: key, Label: fallback, State: menu, Options: options, Current: *chosen, Width: 220,
		OnChoose: func(id string, tx *ui.Tx) {
			*chosen = id
			tx.SetFonts(s.sans, s.mono)
		}}.El(k)
}

var app = ui.App[settings]{
	Title: "Settings", Width: 620, Height: 640,
	Init: initial,
	View: view,
	OnReady: func(h *ui.Handle[settings]) {
		go func() {
			families := text.Families()
			h.Update(func(s *settings, _ *ui.Tx) { s.families = families })
		}()
	},
	OnKey: func(s *settings, ev ui.KeyEvent, tx *ui.Tx) bool {
		if ev.Key != "q" || !ev.Mods.Cmd() {
			return false
		}
		if s.quit {
			tx.Quit()
		}
		s.about, s.quit = false, true
		return true
	},
	Scenes: []ui.Scene[settings]{
		{Name: "default", Apply: func(*settings) {}},
		{Name: "light", Apply: func(s *settings) { s.appearance = light }},
		{Name: "dark", Apply: func(s *settings) { s.appearance = dark }},
		{Name: "reduced-motion", Apply: func(s *settings) { s.reduceMotion = true }},
		{Name: "toggles-off", Apply: func(s *settings) { s.launchAtLogin, s.menuBar, s.sounds = false, false, false }},
		{Name: "accent-pink", Apply: func(s *settings) { s.accent = 2 }},
		{Name: "slow", Apply: func(s *settings) { s.speed = 0 }},
		{Name: "about", Apply: func(s *settings) { s.about = true }},
		{Name: "quit-confirm", Apply: func(s *settings) { s.quit = true }},
	},
}

func main() { app.Run() }
