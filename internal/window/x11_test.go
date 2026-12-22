//go:build (linux && !android) || freebsd || netbsd || openbsd || dragonfly

package window

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// display starts a private X server, or skips the test where there is none to start.
func display(t *testing.T) {
	path, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("needs Xvfb")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "-displayfd", "3", "-screen", "0", "640x480x24")
	cmd.ExtraFiles = []*os.File{w}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); r.Close() })
	n, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Skip("Xvfb did not start")
	}
	t.Setenv("DISPLAY", ":"+strings.TrimSpace(n))
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere") // not the user's own
}

func TestClipboardBetweenApps(t *testing.T) {
	display(t)
	open := func() *x11Window {
		w, err := openX11("test", 100, 80, 2)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(w.Close)
		return w
	}
	a, b := open(), open()
	if w, h := a.Pixels(); w != 200 || h != 160 {
		t.Errorf("%dx%d pixels, want 200x160", w, h)
	}
	// The second is too big for one X request.
	for _, s := range []string{"héllo 👋", strings.Repeat("0123456789", 60_000)} {
		a.Copy(s)
		a.c.Sync()
		time.Sleep(20 * time.Millisecond) // for b to hear it lost the clipboard
		if got := b.Paste(); got != s {
			t.Errorf("pasted %d bytes, copied %d", len(got), len(s))
		}
		if got := a.Paste(); got != s {
			t.Error("an app cannot paste its own copy")
		}
	}
}

func TestShortcutsIgnoreShiftAndCapsLock(t *testing.T) {
	k := keymap{first: 8, per: 2, syms: []xproto.Keysym{'a', 'A', '1', '!', 0xff51, 0}}
	for _, c := range []struct {
		code      byte
		state     uint16
		key, text string
	}{{8, 0, "a", "a"}, {8, 1, "A", "A"}, {8, 2, "A", "A"}, {8, 3, "a", "a"}, {8, 5, "a", ""}, {9, 1, "!", "!"}, {10, 0, "ArrowLeft", ""}} {
		if key, text := k.lookup(c.code, c.state); key != c.key || text != c.text {
			t.Errorf("code %d state %d: %q %q, want %q %q", c.code, c.state, key, text, c.key, c.text)
		}
	}
}

func TestDeadKeysCompose(t *testing.T) {
	k := keymap{first: 8, per: 1, syms: []xproto.Keysym{0xfe51, 'e', 'k'}}
	if key, _ := k.lookup(8, 0); key != "" {
		t.Errorf("the accent alone typed %q", key)
	}
	if _, text := k.lookup(9, 0); text != "é" {
		t.Errorf("accent then e typed %q", text)
	}
	if _, text := k.lookup(9, 0); text != "e" {
		t.Errorf("the accent stuck: %q", text)
	}
}
