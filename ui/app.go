package ui

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
)

// App describes an app with state S.
type App[S any] struct {
	Title         string
	Width, Height float64
	// Init returns the starting state; nil starts from the zero value.
	Init func() *S
	View func(*S, *Cx) *El
	// Scenes are named states for headless runs: --scene name.
	Scenes []Scene[S]
	// OnReady runs once the window is up, for starting background work.
	OnReady func(*Handle[S])
	// OnKey sees keys nothing focused used; return true to consume one.
	OnKey func(*S, KeyEvent, *Tx) bool
}

// Scene is a named variation of the starting state.
type Scene[S any] struct {
	Name  string
	Apply func(*S)
}

// Handle reaches a running app from other goroutines.
type Handle[S any] struct {
	state *S
	q     *queue
}

// Update runs f on the UI goroutine and shows the result. It may be called from anywhere.
func (h *Handle[S]) Update(f func(*S, *Tx)) { h.q.push(func(tx *Tx) { f(h.state, tx) }) }

type queue struct {
	mu   sync.Mutex
	fs   []func(*Tx)
	wake chan struct{}
}

func newQueue() *queue { return &queue{wake: make(chan struct{}, 1)} }

func (q *queue) push(f func(*Tx)) {
	q.mu.Lock()
	q.fs = append(q.fs, f)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue) drain(c *Core) {
	q.mu.Lock()
	fs := q.fs
	q.fs = nil
	q.mu.Unlock()
	for _, f := range fs {
		c.do(f)
	}
}

// NewRuntime returns a headless runtime for the app at its default size, for tests.
func (a App[S]) NewRuntime(env Env) *Runtime[S] {
	state := new(S)
	if a.Init != nil {
		state = a.Init()
	}
	rt := NewRuntime(state, a.View, a.Width, a.Height, env)
	if a.OnKey != nil {
		rt.onKey = func(ev KeyEvent, tx *Tx) bool { return a.OnKey(state, ev, tx) }
	}
	return rt
}

// Run opens the app's window, or renders headlessly when given flags such as --snap, and exits
// the process with an error if it cannot. Run with --help to list the flags.
func (a App[S]) Run() {
	if err := a.run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "rune:", err)
		os.Exit(1)
	}
}

func (a App[S]) run(args []string) error {
	var o options
	fs := flag.NewFlagSet(a.Title, flag.ExitOnError)
	o.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if o.listScenes {
		for _, s := range a.Scenes {
			fmt.Println(s.Name)
		}
		return nil
	}
	if a.Width == 0 || a.Height == 0 {
		a.Width, a.Height = 800, 600
	}
	if o.size != "" {
		if _, err := fmt.Sscanf(strings.ToLower(o.size), "%gx%g", &a.Width, &a.Height); err != nil || a.Width <= 0 || a.Height <= 0 {
			return fmt.Errorf("--size wants WIDTHxHEIGHT, not %q", o.size)
		}
	}
	rt := a.NewRuntime(Env{SystemDark: !o.light, Scale: max(o.scale, 1)})
	if o.scene != "" {
		found := false
		for _, s := range a.Scenes {
			if s.Name == o.scene {
				s.Apply(rt.State)
				found = true
			}
		}
		if !found {
			return fmt.Errorf("no scene %q; see --list-scenes", o.scene)
		}
	}
	if o.headless() {
		return rt.Core.headless(&o)
	}
	q := newQueue()
	return rt.Core.window(a.Title, o.scale, q, func() {
		if a.OnReady != nil {
			a.OnReady(&Handle[S]{rt.State, q})
		}
	})
}
