package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDevRestartsOnSave(t *testing.T) {
	tmp := t.TempDir()
	rune := filepath.Join(tmp, "rune.exe")
	if out, err := exec.Command("go", "build", "-o", rune, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	app := filepath.Join(tmp, "app")
	save := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(app, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	says := func(s string) string {
		return "package main\nimport \"time\"\nfunc main() { println(\"" + s + "\"); time.Sleep(time.Minute) }\n"
	}
	save("go.mod", "module app\n")
	save("main.go", says("one"))
	cmd := exec.Command(rune, "dev")
	cmd.Dir = app
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	stop := func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
	defer stop()
	lines := make(chan string, 100)
	go func() {
		for s := bufio.NewScanner(r); s.Scan(); {
			lines <- s.Text()
		}
	}()
	until := func(want string) {
		t.Helper()
		var got []string
		for limit := time.After(time.Minute); ; {
			select {
			case s := <-lines:
				got = append(got, s)
				if s == want {
					return
				}
			case <-limit:
				t.Fatalf("waited for %q, got %q", want, got)
			}
		}
	}
	until("one")
	save("main.go", "package main\nfunc main() { oops }\n")
	until("build failed; still running the last good version")
	save("main.go", says("two"))
	until("two")
	// An app that ends by itself, as when its window is closed, ends this too.
	save("main.go", "package main\nfunc main() { println(\"three\") }\n")
	until("three")
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("still running after the app ended")
	}
}
