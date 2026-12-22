package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestBuild packages an app for every desktop system and the web, and runs what this one can.
func TestBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles for four systems")
	}
	dir := t.TempDir()
	icon := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range 64 * 64 {
		icon.SetNRGBA(i%64, i/64, color.NRGBA{uint8(i % 64 * 4), 80, 160, 255})
	}
	f, err := os.Create(filepath.Join(dir, "icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, icon); err != nil {
		t.Fatal(err)
	}
	f.Close()
	made := map[string]string{
		"linux": "Hello App", "windows": "Hello App.exe", "macos": "Hello App.app/Contents/MacOS/Hello App", "web": "app.wasm",
	}
	for target, file := range made {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			out := filepath.Join(dir, target)
			args := []string{"-target", target, "-o", out, "-name", "Hello App", "-version", "1.2", "../../examples/hello"}
			if target != "linux" {
				args = append([]string{"-icon", f.Name()}, args...)
			}
			if target == hostTarget() {
				args = append([]string{"-arch", runtime.GOARCH}, args...)
			}
			if err := build(args); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(out, file)
			if _, err := os.Stat(bin); err != nil {
				t.Fatal(err)
			}
			if target != hostTarget() {
				return
			}
			snap := filepath.Join(out, "snap.png")
			if out, err := exec.Command(bin, "--snap", snap).CombinedOutput(); err != nil {
				t.Fatalf("the packaged app fails: %v\n%s", err, out)
			}
			if _, err := os.Stat(snap); err != nil {
				t.Error(err)
			}
			checkIcon(t, bin)
		})
	}
}
