//go:build (linux && !android) || freebsd || netbsd || openbsd || dragonfly

package window

import (
	"unicode"
	"unicode/utf8"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"golang.org/x/text/unicode/norm"
)

// keymap turns key codes into names and text using the server's own layout.
type keymap struct {
	first byte
	per   int
	syms  []xproto.Keysym
	dead  rune // a dead key waiting for its letter, as a combining mark
}

func (k *keymap) load(c *xgb.Conn, setup *xproto.SetupInfo) error {
	n := byte(setup.MaxKeycode - setup.MinKeycode + 1)
	r, err := xproto.GetKeyboardMapping(c, setup.MinKeycode, n).Reply()
	if err != nil {
		return err
	}
	k.first, k.per, k.syms = byte(setup.MinKeycode), int(r.KeysymsPerKeycode), r.Keysyms
	return nil
}

func (k *keymap) sym(code byte, col int) xproto.Keysym {
	i := (int(code) - int(k.first)) * k.per
	if col >= k.per || i < 0 || i+col >= len(k.syms) {
		return 0
	}
	return k.syms[i+col]
}

// pick returns the symbol a key gives with the modifiers in state, and the one it gives alone.
func (k *keymap) pick(code byte, state uint16) (s, base xproto.Keysym) {
	shift := state&xproto.ModMaskShift != 0
	base = k.sym(code, 0)
	col := 0
	if state&xproto.ModMask5 != 0 && k.sym(code, 4) != 0 {
		col = 4 // AltGr
	}
	// The keypad types digits under Num Lock, and Shift inverts it.
	if up := k.sym(code, 1); up >= 0xff80 && up <= 0xffbd {
		shift = (state&xproto.ModMask2 != 0) != shift
	}
	s = k.sym(code, col)
	if shift {
		if up := k.sym(code, col+1); up != 0 {
			s = up
		}
	}
	if r := symRune(s); state&xproto.ModMaskLock != 0 && unicode.IsLetter(r) {
		if shift {
			r = unicode.ToLower(r)
		} else {
			r = unicode.ToUpper(r)
		}
		s = runeSym(r)
	}
	return s, base
}

// lookup returns the key's DOM-style name and the text it types, which is empty for shortcuts.
func (k *keymap) lookup(code byte, state uint16) (key, text string) {
	s, base := k.pick(code, state)
	if mark := deadKeys[s]; mark != 0 {
		k.dead = mark
		return "", ""
	}
	dead := k.dead
	if s < 0xffe1 || s > 0xffee { // Shift and the like may come in between
		k.dead = 0
	}
	// A shortcut goes by the key's unshifted letter, whatever Shift or Caps Lock make of it.
	if state&shortcut != 0 && named[s] == "" && symRune(s) != 0 && symRune(base) != 0 {
		s = base
	}
	key, text = keyOf(s, state)
	if dead != 0 && text != "" {
		if both := norm.NFC.String(text + string(dead)); utf8.RuneCountInString(both) == 1 {
			return both, both
		}
	}
	return key, text
}

const shortcut = xproto.ModMaskControl | xproto.ModMask1 | xproto.ModMask4

// keyOf returns a symbol's DOM-style name and the text it types.
func keyOf(s xproto.Keysym, state uint16) (key, text string) {
	key = named[s]
	if r := symRune(s); key == "" && r != 0 {
		if state&shortcut != 0 {
			r = unicode.ToLower(r)
		}
		key = string(r)
	}
	if utf8.RuneCountInString(key) == 1 && state&shortcut == 0 {
		text = key
	}
	return key, text
}

// deadKeys are the accents that wait for a letter.
var deadKeys = map[xproto.Keysym]rune{
	0xfe50: 0x300, 0xfe51: 0x301, 0xfe52: 0x302, 0xfe53: 0x303, 0xfe54: 0x304, 0xfe55: 0x306, 0xfe56: 0x307,
	0xfe57: 0x308, 0xfe58: 0x30a, 0xfe59: 0x30b, 0xfe5a: 0x30c, 0xfe5b: 0x327, 0xfe5c: 0x328, 0xfe60: 0x323,
}

// runeSym is the symbol of a character that has one of its own.
func runeSym(r rune) xproto.Keysym {
	if r <= 0xff {
		return xproto.Keysym(r)
	}
	return 0x01000000 | xproto.Keysym(r)
}

func symRune(s xproto.Keysym) rune {
	switch {
	case s >= 0x20 && s <= 0x7e, s >= 0xa0 && s <= 0xff:
		return rune(s)
	case s&0xff000000 == 0x01000000:
		return rune(s & 0xffffff)
	case s == 0x20ac:
		return '€'
	case s >= 0xffaa && s <= 0xffb9: // keypad digits and operators
		return rune(s - 0xff80)
	case s == 0xffbd:
		return '='
	}
	return 0
}

var named = map[xproto.Keysym]string{
	0x20: " ", 0xff08: "Backspace", 0xff09: "Tab", 0xfe20: "Tab", 0xff0d: "Enter", 0xff8d: "Enter",
	0xff1b: "Escape", 0xffff: "Delete", 0xff9f: "Delete", 0xff63: "Insert",
	0xff50: "Home", 0xff95: "Home", 0xff57: "End", 0xff9c: "End",
	0xff51: "ArrowLeft", 0xff96: "ArrowLeft", 0xff52: "ArrowUp", 0xff97: "ArrowUp",
	0xff53: "ArrowRight", 0xff98: "ArrowRight", 0xff54: "ArrowDown", 0xff99: "ArrowDown",
	0xff55: "PageUp", 0xff9a: "PageUp", 0xff56: "PageDown", 0xff9b: "PageDown",
	0xffbe: "F1", 0xffbf: "F2", 0xffc0: "F3", 0xffc1: "F4", 0xffc2: "F5", 0xffc3: "F6",
	0xffc4: "F7", 0xffc5: "F8", 0xffc6: "F9", 0xffc7: "F10", 0xffc8: "F11", 0xffc9: "F12",
}
