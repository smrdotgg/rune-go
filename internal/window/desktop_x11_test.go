//go:build (linux && !android) || freebsd || netbsd || openbsd || dragonfly

package window

import (
	"bufio"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

// session starts a private bus and joins it, or skips the test where there is none to start.
func session(t *testing.T) *dbus.Conn {
	path, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("needs dbus-daemon")
	}
	cmd := exec.Command(path, "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Skip("the bus did not start")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))
	bus, err := dbus.Connect(strings.TrimSpace(addr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bus.Close() })
	return bus
}

type portal struct{ scheme uint32 }

func (p portal) ReadOne(ns, key string) (dbus.Variant, *dbus.Error) {
	return dbus.MakeVariant(p.scheme), nil
}

func TestFollowsTheDesktopsAppearance(t *testing.T) {
	bus := session(t)
	const path = "/org/freedesktop/portal/desktop"
	_ = bus.Export(portal{1}, path, settings)
	if _, err := bus.RequestName("org.freedesktop.portal.Desktop", 0); err != nil {
		t.Fatal(err)
	}
	events := make(chan Event, 8)
	d := openDesktop(func(e Event) { events <- e })
	defer d.close()
	if dark, known := d.appearance(); !dark || !known {
		t.Errorf("dark %v, known %v", dark, known)
	}
	<-events
	_ = bus.Emit(path, settings+".SettingChanged", appearance, "color-scheme", dbus.MakeVariant(uint32(2)))
	select {
	case e := <-events:
		if e.Kind != Scheme || e.Dark {
			t.Errorf("got %+v", e)
		}
	case <-time.After(5 * time.Second):
		t.Error("heard nothing of the change")
	}
}

// ime is an input method that takes letters until a space, then commits them in capitals.
type ime struct {
	bus   *dbus.Conn
	mu    sync.Mutex
	typed string
	calls []string
}

const imePath = "/org/freedesktop/IBus/InputContext_1"

func (m *ime) CreateInputContext(string) (dbus.ObjectPath, *dbus.Error) { return imePath, nil }

func (m *ime) note(s string) *dbus.Error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, s)
	return nil
}

func (m *ime) SetCapabilities(uint32) *dbus.Error             { return nil }
func (m *ime) SetCursorLocation(_, _, _, _ int32) *dbus.Error { return nil }
func (m *ime) FocusIn() *dbus.Error                           { return m.note("in") }
func (m *ime) FocusOut() *dbus.Error                          { m.commit("late"); return m.note("out") }
func (m *ime) Reset() *dbus.Error                             { m.commit("late"); return m.note("reset") }
func text(s string) dbus.Variant {
	type ibusText struct {
		Name  string
		Extra map[string]dbus.Variant
		Text  string
		Attrs dbus.Variant
	}
	return dbus.MakeVariant(ibusText{"IBusText", map[string]dbus.Variant{}, s, dbus.MakeVariant("")})
}

func (m *ime) commit(s string) { _ = m.bus.Emit(imePath, ibusContext+".CommitText", text(s)) }

func (m *ime) ProcessKeyEvent(sym, code, state uint32) (bool, *dbus.Error) {
	if state&released != 0 {
		return false, nil
	}
	switch {
	case sym >= 'a' && sym <= 'z':
		m.typed += string(rune(sym))
	case sym == ' ' && m.typed != "":
		m.commit(strings.ToUpper(m.typed))
		m.typed = ""
	default:
		return false, nil
	}
	_ = m.bus.Emit(imePath, ibusContext+".UpdatePreeditText", text(m.typed), uint32(len(m.typed)), m.typed != "")
	return true, nil
}

func TestTypesThroughTheInputMethod(t *testing.T) {
	display(t)
	m := &ime{bus: session(t)}
	_ = m.bus.Export(m, "/org/freedesktop/IBus", "org.freedesktop.IBus.Portal")
	_ = m.bus.Export(m, imePath, ibusContext)
	if _, err := m.bus.RequestName(ibus, 0); err != nil {
		t.Fatal(err)
	}
	x, err := openX11("test", 100, 80, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	if err := xtest.Init(x.c); err != nil {
		t.Fatal(err)
	}
	xproto.SetInputFocus(x.c, xproto.InputFocusParent, x.win, xproto.TimeCurrentTime)
	press := func(sym xproto.Keysym) {
		for code := 8; code < 256; code++ {
			if x.keys.sym(byte(code), 0) == sym {
				xtest.FakeInput(x.c, xproto.KeyPress, byte(code), 0, x.root, 0, 0, 0)
				xtest.FakeInput(x.c, xproto.KeyRelease, byte(code), 0, x.root, 0, 0, 0)
				x.c.Sync()
				return
			}
		}
		t.Fatalf("no key for %#x", sym)
	}
	called := func(s string) {
		t.Helper()
		for range 200 {
			m.mu.Lock()
			n := len(m.calls)
			ok := n > 0 && m.calls[n-1] == s
			m.mu.Unlock()
			if ok {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("the input method was not told %q", s)
	}
	expect := func(want ...Event) {
		t.Helper()
		var got []Event
		for len(got) < len(want) {
			select {
			case e := <-x.events:
				if e.Kind == Key || e.Kind == Insert || e.Kind == Compose {
					got = append(got, Event{Kind: e.Kind, Key: e.Key, Text: e.Text})
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("got %+v, want %+v", got, want)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
	press('a') // no field has focus yet
	expect(Event{Kind: Key, Key: "a", Text: "a"})
	x.SetInput(Input{Active: true})
	called("in")
	press('h')
	press('i')
	press(' ')
	press('1')
	expect(Event{Kind: Compose, Text: "h"}, Event{Kind: Compose, Text: "hi"}, Event{Kind: Insert, Text: "HI"}, Event{Kind: Compose}, Event{Kind: Key, Key: "1", Text: "1"})
	// What it commits because the app moved on would land in the wrong place.
	x.SetInput(Input{Active: true, Epoch: 1})
	called("reset")
	x.SetInput(Input{Active: true, Secure: true, Epoch: 1})
	called("out")
	press('b')
	expect(Event{Kind: Key, Key: "b", Text: "b"})
}
