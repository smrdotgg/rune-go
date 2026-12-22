// Rune creates apps and runs them with live rebuilds.
//
//	rune new myapp         start an app in ./myapp
//	rune dev [package]     run it, rebuilding and restarting on every save
//	rune dev -web          the same in a browser
//	rune build -target T   package it for linux, windows, macos, web, android or ios
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	case "build":
		err = build(args[1:])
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
  rune new [-local dir] <name>             start an app in ./<name>
  rune dev [-web] [package] [-- app flags] run it, rebuilding on every save
  rune build [-target name] [package]      package it; see rune build -h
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
