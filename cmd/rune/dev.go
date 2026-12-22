package main

import (
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

func dev(args []string) error {
	fl := flag.NewFlagSet("dev", flag.ExitOnError)
	web := fl.Bool("web", false, "run in a browser")
	addr := fl.String("addr", "localhost:8080", "where -web serves the app, as `host:port`")
	var rest []string
	for i, a := range args {
		if a == "--" {
			args, rest = args[:i], args[i+1:]
			break
		}
	}
	_ = fl.Parse(args)
	pkg, args := ".", rest
	if fl.NArg() > 0 {
		pkg = fl.Arg(0)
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
	if *web {
		return devWeb(pkg, root, tmp, *addr)
	}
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
			start := time.Now()
			bin := filepath.Join(tmp, fmt.Sprintf("app%d%s", n%2, exeSuffix(runtime.GOOS))) // never over the one running
			out, err := exec.Command("go", "build", "-o", bin, pkg).CombinedOutput()
			if err != nil {
				fmt.Fprintf(os.Stderr, "%sbuild failed; still running the last good version\n", out)
			} else {
				fmt.Fprintf(os.Stderr, "built in %.2fs\n", time.Since(start).Seconds())
				kill()
				n++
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

// devWeb serves the app and reloads open pages after each rebuild.
func devWeb(pkg, root, tmp, addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	var (
		mu      sync.Mutex
		failure string
		changed = make(chan struct{}) // closed at each build
	)
	name := appName(pkg)
	if err := webFiles(tmp, name, reloadScript); err != nil {
		return err
	}
	go func() {
		built := ""
		for {
			if now := fingerprint(root); now != built {
				built = now
				start := time.Now()
				wasm := filepath.Join(tmp, "next.wasm")
				err := goBuild(pkg, wasm, "", "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
				mu.Lock()
				if err == nil {
					err = os.Rename(wasm, filepath.Join(tmp, "app.wasm"))
				}
				if failure = ""; err != nil {
					failure = err.Error()
					fmt.Fprintln(os.Stderr, failure)
				} else {
					fmt.Fprintf(os.Stderr, "built in %.2fs\n", time.Since(start).Seconds())
					close(changed)
					changed = make(chan struct{})
				}
				mu.Unlock()
			}
			time.Sleep(150 * time.Millisecond)
		}
	}()
	files := http.FileServer(http.Dir(tmp))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	})
	http.HandleFunc("/rune-changed", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		c := changed
		mu.Unlock()
		select {
		case <-c:
		case <-r.Context().Done():
		}
	})
	fmt.Fprintf(os.Stderr, "http://%s\n", l.Addr())
	return http.Serve(l, nil)
}

const reloadScript = `<script>
(async () => {
  for (;;) {
    try { if ((await fetch("rune-changed")).ok) return location.reload(); }
    catch { await new Promise(r => setTimeout(r, 500)); }
  }
})();
</script>`
