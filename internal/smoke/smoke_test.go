//go:build linux || windows || darwin

package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"
)

// driver works a window from outside, as a person would. Positions are points in its contents.
type driver interface {
	// find waits for the window of a process whose contents are w × h points.
	find(pid int, w, h float64) error
	click(x, y float64)
	// press presses a key by its DOM name, with the shortcut modifier if cmd is set.
	press(key string, cmd bool)
	text(s string)
	wheel(x, y float64, notches int) // down
	resize(dw, dh float64)
	shot(file string) error
	close()
}

// watcher follows what the app prints.
type watcher struct {
	mu    sync.Mutex
	seen  map[string]string
	ready bool
}

var line = regexp.MustCompile(`^smoke (\w+)=(.*)$`)

func (w *watcher) read(t *testing.T, f *bufio.Scanner) {
	for f.Scan() {
		w.mu.Lock()
		if m := line.FindStringSubmatch(f.Text()); m != nil {
			w.seen[m[1]], _ = strconv.Unquote(m[2])
		} else if f.Text() == "smoke ready" {
			w.ready = true
		} else {
			t.Log("app:", f.Text())
		}
		w.mu.Unlock()
	}
}

func (w *watcher) get(name string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.seen[name]
}

func (w *watcher) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 100 {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	t.Errorf("%s failed; the app has %q", what, w.seen)
}

// launch starts the app in a real window and returns once it is up, with a way to wait for its end.
func launch(t *testing.T) (*watcher, driver, func() error) {
	bin := filepath.Join(t.TempDir(), "smoke")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	w := &watcher{seen: map[string]string{}}
	read := make(chan struct{})
	go func() { w.read(t, bufio.NewScanner(out)); close(read) }()
	w.until(t, "starting", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.ready })
	if got := w.get("size"); got != "420x480" {
		t.Errorf("the window opened at %s", got)
	}
	d := newDriver()
	if err := d.find(cmd.Process.Pid, 420, 480); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond) // for the system's opening animation
	return w, d, func() error { <-read; return cmd.Wait() }
}

// TestWindow takes over the mouse and keyboard, so it only runs when asked: RUNE_SMOKE names a
// directory for screenshots.
func TestWindow(t *testing.T) {
	shots := os.Getenv("RUNE_SMOKE")
	if shots == "" {
		t.Skip("set RUNE_SMOKE to a directory to drive a real window")
	}
	if err := os.MkdirAll(shots, 0o755); err != nil {
		t.Fatal(err)
	}
	w, d, wait := launch(t)
	shot := func(name string) {
		time.Sleep(400 * time.Millisecond)
		if err := d.shot(filepath.Join(shots, runtime.GOOS+"-"+name+".png")); err != nil {
			t.Log("no screenshot:", err)
		}
	}
	shot("start")

	d.click(200, 28)
	w.until(t, "a click", func() bool { return w.get("clicks") == "1" })
	d.click(200, 72)
	d.text("Hello You")
	w.until(t, "typing", func() bool { return w.get("one") == "Hello You" })
	d.press("Backspace", false)
	w.until(t, "backspace", func() bool { return w.get("one") == "Hello Yo" })
	d.press("a", true)
	d.press("c", true)
	d.click(200, 125)
	d.press("v", true)
	w.until(t, "copy and paste", func() bool { return w.get("many") == "Hello Yo" })
	d.press("Enter", false)
	d.text("x")
	w.until(t, "a new line", func() bool { return w.get("many") == "Hello Yo\nx" })
	d.wheel(200, 330, 12)
	w.until(t, "the wheel", func() bool { n, _ := strconv.Atoi(w.get("top")); return n > 0 })
	shot("typed")
	d.resize(80, 60)
	w.until(t, "resizing", func() bool { return w.get("size") == "500x540" })
	shot("resized")
	d.close()
	done := make(chan error, 1)
	go func() { done <- wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Error("closing:", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the app is still running after its window was closed")
	}
}
