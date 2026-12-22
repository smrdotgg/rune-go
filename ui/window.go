package ui

import (
	"os"
	"time"

	"github.com/smrdotgg/rune-go/internal/x11"
	"github.com/smrdotgg/rune-go/raster"
)

const frameTime = time.Second / 60

// window shows the runtime in a native window until it closes. It sleeps whenever nothing moves.
func (c *Core) window(title string, scale float64, q *queue, ready func()) error {
	if s := os.Getenv("RUNE_COLOR_SCHEME"); s != "" {
		c.env.SystemDark = s != "light"
	}
	win, err := x11.Open(title, c.w, c.h, scale)
	if err != nil {
		return err
	}
	defer win.Close()
	c.host.copyOut, c.host.pasteIn = win.Copy, win.Paste
	w, h, scale := win.Size()
	c.Resize(w, h, scale)

	var (
		px     *raster.Pixels
		damage raster.Damage
		last   = time.Now()
		shown  = Cursor(255)
		full   = true
		first  = true
	)
	timer := time.NewTimer(0)
	for {
		// Wait for input, a wake, a timer or the next frame.
		var ev x11.Event
		got := false
		wait := time.Duration(-1)
		if c.Animating() {
			wait = max(time.Until(last.Add(frameTime)), 0)
		} else if d, ok := c.nextTimer(); ok {
			wait = time.Duration(d * float64(time.Second))
		}
		if first {
			wait = 0
		}
		var tick <-chan time.Time
		if wait >= 0 {
			timer.Reset(wait)
			tick = timer.C
		}
		select {
		case ev, got = <-win.Events:
			if !got {
				return win.Err()
			}
		case <-q.wake:
		case <-tick:
		}
		timer.Stop()

		now := time.Now()
		// Input counts as one frame old, so the motion it starts shows at once.
		elapsed := now.Sub(last)
		lead := min(elapsed, frameTime)
		c.advance((elapsed - lead).Seconds())
		last = now
		for got {
			switch ev.Kind {
			case x11.Close:
				return nil
			case x11.Expose:
				full = true
			case x11.Resize:
				w, h, scale := win.Size()
				c.Resize(w, h, scale)
			case x11.State:
				if c.host.maximized != ev.Maximized || c.host.fullScreen != ev.FullScreen {
					c.host.maximized, c.host.fullScreen, c.dirty = ev.Maximized, ev.FullScreen, true
				}
			case x11.Move:
				c.PointerMove(ev.X, ev.Y)
			case x11.Leave:
				c.PointerLeave()
			case x11.Down:
				c.PointerDownMods(ev.X, ev.Y, Mods(ev.Mods))
			case x11.Up:
				c.PointerUp(ev.X, ev.Y)
			case x11.Wheel:
				c.Wheel(ev.X, ev.Y, ev.DX, ev.DY)
			case x11.Key:
				c.Key(KeyEvent{Key: ev.Key, Text: ev.Text, Mods: Mods(ev.Mods)})
			}
			select {
			case ev, got = <-win.Events:
				if !got {
					return win.Err()
				}
			default:
				got = false
			}
		}
		q.drain(c)
		c.flush()
		c.advance(lead.Seconds())
		c.paintFrame()
		if c.host.quit {
			return nil
		}
		if c.host.title != nil {
			win.SetTitle(*c.host.title)
			c.host.title = nil
		}
		if c.host.wantMax != nil {
			win.SetMaximized(*c.host.wantMax)
			c.host.wantMax = nil
		}
		if c.host.wantFull != nil {
			win.SetFullScreen(*c.host.wantFull)
			c.host.wantFull = nil
		}
		if s := c.CursorShape(); s != shown {
			win.SetCursor(uint8(s))
			shown = s
		}

		pw, ph := win.Pixels()
		if px == nil || px.W != pw || px.H != ph {
			px, full = raster.New(pw, ph), true
		}
		area := damage.Next(c.ops)
		if full {
			area, full = raster.Rect{X1: float64(pw), Y1: float64(ph)}, false
		}
		if !area.Empty() {
			raster.Paint(px, c.ops, area)
			win.Present(px.Pix, px.W, px.H, int(area.X0), int(area.Y0), int(area.X1)+1, int(area.Y1)+1)
		}
		if first {
			first = false
			ready()
		}
	}
}
