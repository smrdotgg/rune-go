// Package text shapes, wraps and rasterizes type. It bundles Inter and IBM Plex Mono and falls
// back to installed fonts for characters they lack.
package text

import (
	"bytes"
	"embed"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"
	"github.com/golang/freetype/truetype"

	"github.com/smrdotgg/rune-go/tok"
)

//go:embed fonts/*.ttf
var bundled embed.FS

type faceKey struct {
	family tok.Family
	weight int
}

// fonts resolves styles to faces and characters to fallbacks.
type fonts struct {
	faces    map[faceKey]*font.Face
	system   *fontscan.FontMap
	fallback map[rune]*font.Face
	override [2]string                     // installed family per slot
	programs map[*font.Face]*truetype.Font // for hinting

	emoji uintptr // Apple's emoji font, once used

	arrived  func()        // set to index in the background
	scanning chan struct{} // closes when that ends
	late     atomic.Bool   // whether arrived should be called
}

func (f *fonts) face(st tok.TextStyle) *font.Face {
	k := faceKey{st.Family, 400}
	name := "IBMPlexMono-Regular"
	if st.Family == tok.Sans {
		switch {
		case st.Weight >= 550:
			k.weight, name = 600, "Inter-SemiBold"
		case st.Weight >= 450:
			k.weight, name = 500, "Inter-Medium"
		default:
			name = "Inter-Regular"
		}
	}
	if face := f.faces[k]; face != nil {
		return face
	}
	if o := f.override[st.Family]; o != "" {
		if face := f.installed(o, st.Weight); face != nil {
			f.keep(k, face)
			return face
		}
	}
	data, err := bundled.ReadFile("fonts/" + name + ".ttf")
	if err != nil {
		panic(err)
	}
	face, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		panic(err)
	}
	f.keep(k, face)
	if tt, err := truetype.Parse(data); err == nil {
		f.programs[face] = tt
	}
	return face
}

func (f *fonts) keep(k faceKey, face *font.Face) {
	if f.faces == nil {
		f.faces = map[faceKey]*font.Face{}
		f.programs = map[*font.Face]*truetype.Font{}
	}
	f.faces[k] = face
}

// SetFamily shows a slot in an installed family. An empty name restores the bundled font.
func (e *Engine) SetFamily(slot tok.Family, name string) {
	if e.fonts.override[slot] == name {
		return
	}
	e.fonts.override[slot] = name
	e.Refresh()
}

// resolver picks a face per character for the shaper.
type resolver struct {
	f       *fonts
	primary *font.Face
}

func (r resolver) ResolveFace(c rune) *font.Face {
	if _, ok := r.primary.NominalGlyph(c); ok || c < 0x20 || (c >= 0x2000 && c <= 0x200f) || (c >= 0xfe00 && c <= 0xfe0f) {
		return r.primary
	}
	if face, ok := r.f.fallback[c]; ok {
		if face == nil {
			return r.primary
		}
		return face
	}
	face := r.f.find(c)
	if r.f.pending() {
		return r.primary
	}
	if r.f.fallback == nil {
		r.f.fallback = map[rune]*font.Face{}
	}
	r.f.fallback[c] = face
	if face == nil {
		return r.primary
	}
	return face
}

// find looks an unusual character up in the installed fonts.
func (f *fonts) find(c rune) *font.Face {
	if runtime.GOOS == "js" {
		return nil // the browser draws it
	}
	m := f.scan()
	if m == nil {
		return nil
	}
	if isEmoji(c) {
		m.SetQuery(emojiQuery)
		defer m.SetQuery(fallbackQuery)
	}
	m.SetScript(language.LookupScript(c))
	face := m.ResolveFace(c)
	if face == nil {
		return nil
	}
	if _, ok := face.NominalGlyph(c); !ok {
		return nil
	}
	return face
}

var (
	fallbackQuery = fontscan.Query{Families: []string{"sans-serif", "emoji"}}
	emojiQuery    = fontscan.Query{Families: []string{"Apple Color Emoji", "Segoe UI Emoji", "Noto Color Emoji", "emoji"}}
)

// isEmoji reports whether c is shown in colour unless asked otherwise.
func isEmoji(c rune) bool {
	return c >= 0x1f000 && c < 0x20000 || strings.ContainsRune("⌚⌛⏩⏪⏫⏬⏰⏳◽◾☔☕♈♉♊♋♌♍♎♏♐♑♒♓♿⚓⚡⚪⚫⚽⚾⛄⛅⛎⛔⛪⛲⛳⛵⛺⛽✅✊✋✨❌❎❓❔❕❗➕➖➗➰➿⬛⬜⭐⭕", c)
}

// InBackground keeps the first look through the installed fonts, which can take many seconds, from
// holding the caller up. Until it ends, characters the bundled fonts lack are left blank. Then
// arrived is called, from another goroutine, and the engine's owner should call Refresh.
func (e *Engine) InBackground(arrived func()) { e.fonts.arrived = arrived }

// Refresh forgets everything laid out so far.
func (e *Engine) Refresh() {
	e.fonts.faces, e.fonts.fallback = nil, nil
	e.shapes, e.layouts, e.masks = cache[shapeKey, *shaped]{}, cache[layoutKey, *Paragraph]{}, cache[maskKey, *Mask]{}
}

// patience is how long to wait for the index anyway. After the first time it is read from a file.
var patience = 150 * time.Millisecond

func (f *fonts) pending() bool { return f.scanning != nil && f.system == nil }

// scan indexes the installed fonts on first use. It returns nil while that goes on elsewhere.
func (f *fonts) scan() *fontscan.FontMap {
	if f.system == nil && f.arrived != nil {
		if f.scanning == nil {
			done := make(chan struct{})
			f.scanning = done
			go func() {
				_, _ = fontscan.SystemFonts(quiet, cacheDir()) // the font map below shares the result
				close(done)
				if f.late.Load() {
					f.arrived()
				}
			}()
			select {
			case <-done:
			case <-time.After(patience):
				f.late.Store(true)
			}
		}
		select {
		case <-f.scanning:
		default:
			return nil
		}
	}
	if f.system == nil {
		f.system = fontscan.NewFontMap(quiet)
		_ = f.system.UseSystemFonts(cacheDir()) // on failure there are no fallbacks to find
		f.system.SetQuery(fallbackQuery)
	}
	return f.system
}

func (f *fonts) installed(family string, weight float64) *font.Face {
	m := f.scan()
	if m == nil {
		return nil
	}
	if _, ok := m.FindSystemFont(family); !ok {
		return nil
	}
	m.SetQuery(fontscan.Query{Families: []string{family}, Aspect: font.Aspect{Weight: font.Weight(weight)}})
	defer m.SetQuery(fallbackQuery)
	return m.ResolveFace('a')
}

var quiet = log.New(io.Discard, "", 0)

func cacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, "rune-go")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// Family describes an installed font family.
type Family struct {
	Name    string
	Weights int
	Mono    bool
}

// Families lists the installed families by name. The first call reads the fonts, which can take a
// moment, so make it from a goroutine.
var Families = sync.OnceValue(func() []Family {
	prints, err := fontscan.SystemFonts(quiet, cacheDir())
	if err != nil {
		return nil
	}
	type group struct {
		Family
		weights map[font.Weight]bool
	}
	groups := map[string]*group{}
	for _, p := range prints {
		if p.Aspect.Style != font.StyleNormal {
			continue
		}
		g := groups[p.Family]
		if g == nil {
			name, mono, ok := describe(p.Location)
			if !ok {
				continue
			}
			g = &group{Family{Name: name, Mono: mono}, map[font.Weight]bool{}}
			groups[p.Family] = g
		}
		g.weights[p.Aspect.Weight] = true
	}
	out := make([]Family, 0, len(groups))
	for _, g := range groups {
		g.Weights = len(g.weights)
		out = append(out, g.Family)
	}
	slices.SortFunc(out, func(a, b Family) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
})

// describe reads a Latin font's display name; ok is false for fonts that cannot set text.
func describe(at fontscan.Location) (name string, mono, ok bool) {
	file, err := os.Open(at.File)
	if err != nil {
		return "", false, false
	}
	defer file.Close()
	loaders, err := ot.NewLoaders(file)
	if err != nil || int(at.Index) >= len(loaders) {
		return "", false, false
	}
	desc, _ := font.Describe(loaders[at.Index], nil)
	f, err := font.NewFont(loaders[at.Index])
	if err != nil || desc.Family == "" {
		return "", false, false
	}
	face := font.NewFace(f)
	i, ok1 := face.NominalGlyph('i')
	m, ok2 := face.NominalGlyph('M')
	if !ok1 || !ok2 {
		return "", false, false
	}
	return desc.Family, face.HorizontalAdvance(i) == face.HorizontalAdvance(m), true
}
