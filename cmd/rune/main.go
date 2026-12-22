// Rune creates apps and runs them with live rebuilds.
//
//	rune new myapp         start an app in ./myapp
//	rune dev [package]     run it, rebuilding and restarting on every save
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const module = "github.com/smrdotgg/rune-go"

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
	}
	var err error
	switch args[0] {
	case "new":
		err = create(args[1:])
	case "dev":
		err = dev(args[1:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "rune:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage:
  rune new [-local dir] <name>       start an app in ./<name>
  rune dev [package] [-- app flags]  run it, rebuilding on every save
`)
	os.Exit(2)
}

const starter = `package main

import (
	"fmt"

	"github.com/smrdotgg/rune-go/kit"
	"github.com/smrdotgg/rune-go/tok"
	"github.com/smrdotgg/rune-go/ui"
)

type state struct{ count int }

func view(s *state, cx *ui.Cx) *ui.El {
	k := kit.New(cx, cx.SystemDark(), 0)
	return ui.Col(
		ui.Text(fmt.Sprint(s.count)).Font(tok.Style(48, 600)).Color(k.Text),
		kit.Button{Key: "more", Label: "Count", Style: kit.Primary, OnPress: func(*ui.Tx) { s.count++ }}.El(k),
	).WFull().HFull().Center().Gap(tok.S3).Fill(k.Bg)
}

func main() {
	ui.App[state]{Title: %q, Width: 360, Height: 240, View: view}.Run()
}
`

func create(args []string) error {
	fl := flag.NewFlagSet("new", flag.ExitOnError)
	local := fl.String("local", "", "use the rune-go checkout in `dir` instead of the published module")
	_ = fl.Parse(args)
	if fl.NArg() != 1 {
		usage()
	}
	dir := fl.Arg(0)
	name := filepath.Base(dir)
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), fmt.Appendf(nil, starter, name), 0o644); err != nil {
		return err
	}
	steps := [][]string{{"mod", "init", name}}
	if *local != "" {
		abs, err := filepath.Abs(*local)
		if err != nil {
			return err
		}
		steps = append(steps, []string{"mod", "edit", "-require=" + module + "@v0.0.0", "-replace=" + module + "=" + abs})
	}
	steps = append(steps, []string{"mod", "tidy"})
	for _, s := range steps {
		cmd := exec.Command("go", s...)
		cmd.Dir, cmd.Stdout, cmd.Stderr = dir, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("go %s: %w", strings.Join(s, " "), err)
		}
	}
	fmt.Printf("Created %s. Next:\n  cd %s && rune dev\n", dir, dir)
	return nil
}

func dev(args []string) error {
	pkg := "."
	if len(args) > 0 && args[0] != "--" {
		pkg, args = args[0], args[1:]
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	root, err := moduleRoot()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "rune-dev-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	var app *exec.Cmd
	exited := make(chan *exec.Cmd, 8)
	kill := func() {
		if app != nil {
			_ = app.Process.Kill()
			for <-exited != app {
			}
			app = nil
		}
	}
	defer kill()
	built := ""
	for n := 0; ; {
		if now := fingerprint(root); now != built {
			built = now
			n++
			start := time.Now()
			bin := filepath.Join(tmp, fmt.Sprintf("app%d", n%2)) // never over the one running
			out, err := exec.Command("go", "build", "-o", bin, pkg).CombinedOutput()
			if err != nil {
				fmt.Fprintf(os.Stderr, "%sbuild failed; still running the last good version\n", out)
			} else {
				fmt.Fprintf(os.Stderr, "built in %.2fs\n", time.Since(start).Seconds())
				kill()
				cmd := exec.Command(bin, args...)
				cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
				if err := cmd.Start(); err != nil {
					return err
				}
				app = cmd
				go func() { _ = cmd.Wait(); exited <- cmd }()
			}
		}
		select {
		case <-stop:
			return nil
		case cmd := <-exited:
			if cmd == app {
				app = nil
				if cmd.ProcessState.Success() {
					return nil // the window was closed
				}
				fmt.Fprintln(os.Stderr, "the app exited; save a change to run it again")
			}
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func moduleRoot() (string, error) {
	out, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return "", err
	}
	mod := strings.TrimSpace(string(out))
	if mod == "" || mod == os.DevNull {
		return "", fmt.Errorf("not inside a Go module")
	}
	return filepath.Dir(mod), nil
}

// fingerprint changes when a source file is saved, added or removed.
func fingerprint(root string) string {
	var b strings.Builder
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~") {
			return nil
		}
		switch filepath.Ext(name) {
		case ".go", ".mod", ".png", ".jpg", ".svg", ".ttf", ".json":
			if info, err := d.Info(); err == nil {
				fmt.Fprint(&b, path, info.ModTime().UnixNano(), info.Size(), ";")
			}
		}
		return nil
	})
	return b.String()
}
