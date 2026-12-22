//go:build !ios

package window

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func init() {
	runtime.LockOSThread() // AppKit works only on the thread the program started on
}

type (
	nsPoint struct{ X, Y float64 }
	nsSize  struct{ W, H float64 }
	nsRect  struct {
		Origin nsPoint
		Size   nsSize
	}
	nsRange struct{ Location, Length uint64 }
)

const notFound = 1<<63 - 1

var sels = map[string]objc.SEL{}

func sel(name string) objc.SEL {
	s, ok := sels[name]
	if !ok {
		s = objc.RegisterName(name)
		sels[name] = s
	}
	return s
}

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func nsString(s string) objc.ID {
	return class("NSString").Send(sel("stringWithUTF8String:"), strings.ReplaceAll(s, "\x00", "")+"\x00")
}

func goString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	return objc.Send[string](id, sel("UTF8String"))
}

// surface is one buffer shared with the window server.
type surface struct {
	ref            uintptr
	stale          bool // some of it is out of date:
	x0, y0, x1, y1 int
}

type macWindow struct {
	client Client
	app    objc.ID
	win    objc.ID
	view   objc.ID
	layer  objc.ID

	fixed      float64
	w, h       float64 // the view, in AppKit's points
	backing    float64
	pw, ph     int
	surfaces   []*surface
	sw, sh     int
	cursors    [6]objc.ID
	cursor     objc.ID
	input      Input
	marked     string
	key        *Event // the key press being turned into text
	pressed    bool
	full       bool
	framing    bool
	done, open bool
	wait       time.Duration
	last       time.Time
}

// theWindow is the only window; Objective-C methods find it here.
var theWindow *macWindow

// MacKeys reports whether shortcuts use Command, as on a Mac.
func MacKeys() bool { return true }

var (
	surfaceCreate   func(props objc.ID) uintptr
	surfaceLock     func(s uintptr, options uint32, seed uintptr) int32
	surfaceUnlock   func(s uintptr, options uint32, seed uintptr) int32
	surfaceBase     func(s uintptr) unsafe.Pointer
	surfaceStride   func(s uintptr) uintptr
	surfaceInUse    func(s uintptr) bool
	surfaceSetValue func(s uintptr, key, value objc.ID)
	spaceNamed      func(name objc.ID) uintptr
	spaceProps      func(space uintptr) objc.ID
	cfRelease       func(uintptr)
	loadErr         error
)

func load() error {
	open := func(name string) uintptr {
		h, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil && loadErr == nil {
			loadErr = err
		}
		return h
	}
	open("AppKit")
	open("QuartzCore")
	io, cg, cf := open("IOSurface"), open("CoreGraphics"), open("CoreFoundation")
	if loadErr != nil {
		return loadErr
	}
	purego.RegisterLibFunc(&surfaceCreate, io, "IOSurfaceCreate")
	purego.RegisterLibFunc(&surfaceLock, io, "IOSurfaceLock")
	purego.RegisterLibFunc(&surfaceUnlock, io, "IOSurfaceUnlock")
	purego.RegisterLibFunc(&surfaceBase, io, "IOSurfaceGetBaseAddress")
	purego.RegisterLibFunc(&surfaceStride, io, "IOSurfaceGetBytesPerRow")
	purego.RegisterLibFunc(&surfaceInUse, io, "IOSurfaceIsInUse")
	purego.RegisterLibFunc(&surfaceSetValue, io, "IOSurfaceSetValue")
	purego.RegisterLibFunc(&spaceNamed, cg, "CGColorSpaceCreateWithName")
	purego.RegisterLibFunc(&spaceProps, cg, "CGColorSpaceCopyPropertyList")
	purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
	return nil
}

// Run opens a window and runs the client in it until either closes. It must be called from the
// main goroutine.
func Run(o Options, c Client) error {
	if err := load(); err != nil {
		return err
	}
	if !objc.Send[bool](class("NSThread"), sel("isMainThread")) {
		return errors.New("on macOS the app must run from the main goroutine")
	}
	pool := class("NSAutoreleasePool").Send(sel("new"))
	defer pool.Send(sel("drain"))

	x := &macWindow{client: c, fixed: o.Scale}
	theWindow = x
	view, err := viewClass()
	if err != nil {
		return err
	}
	x.app = class("NSApplication").Send(sel("sharedApplication"))
	x.app.Send(sel("setActivationPolicy:"), 0)
	defaults := class("NSDictionary").Send(sel("dictionaryWithObject:forKey:"),
		class("NSNumber").Send(sel("numberWithBool:"), false), nsString("ApplePressAndHoldEnabled"))
	class("NSUserDefaults").Send(sel("standardUserDefaults")).Send(sel("registerDefaults:"), defaults) // held keys repeat
	x.menu(o.Title)

	x.view = objc.ID(view).Send(sel("alloc")).Send(sel("initWithFrame:"), nsRect{Size: nsSize{o.W, o.H}})
	x.app.Send(sel("setDelegate:"), x.view)
	x.app.Send(sel("finishLaunching"))

	const titled, closable, miniaturizable, resizable = 1, 2, 4, 8
	x.win = class("NSWindow").Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		nsRect{Size: nsSize{o.W, o.H}}, uint64(titled|closable|miniaturizable|resizable), uint64(2), false)
	if x.win == 0 {
		return errors.New("cannot create a window")
	}
	x.win.Send(sel("setReleasedWhenClosed:"), false)
	x.win.Send(sel("setCollectionBehavior:"), uint64(1<<7)) // the green button makes it full screen
	x.win.Send(sel("setTabbingMode:"), 2)
	x.win.Send(sel("setDelegate:"), x.view)
	x.SetTitle(o.Title)

	x.layer = class("CALayer").Send(sel("layer"))
	x.layer.Send(sel("setContentsGravity:"), nsString("topLeft"))
	x.layer.Send(sel("setOpaque:"), true)
	x.view.Send(sel("setLayer:"), x.layer)
	x.view.Send(sel("setWantsLayer:"), true)
	const enterExit, moved, cursor, inActiveApp, visible = 1, 2, 4, 0x40, 0x200
	area := class("NSTrackingArea").Send(sel("alloc")).Send(sel("initWithRect:options:owner:userInfo:"),
		nsRect{}, uint64(enterExit|moved|cursor|inActiveApp|visible), x.view, objc.ID(0))
	x.view.Send(sel("addTrackingArea:"), area)
	x.win.Send(sel("setContentView:"), x.view)
	x.win.Send(sel("makeFirstResponder:"), x.view)
	x.measure()
	x.fit(o.W, o.H)
	x.measure()
	for i, name := range [...]string{"arrowCursor", "arrowCursor", "pointingHandCursor", "IBeamCursor", "resizeLeftRightCursor", "resizeUpDownCursor"} {
		x.cursors[i] = class("NSCursor").Send(sel(name)).Send(sel("retain"))
	}
	x.cursor = x.cursors[0]

	// AppKit runs its own loop while a menu is open or the window is being resized.
	timer := class("NSTimer").Send(sel("timerWithTimeInterval:target:selector:userInfo:repeats:"), 1.0/60, x.view, sel("runeTick:"), objc.ID(0), true)
	class("NSRunLoop").Send(sel("currentRunLoop")).Send(sel("addTimer:forMode:"), timer, nsString("NSEventTrackingRunLoopMode"))

	c.Open(x)
	x.open = true
	x.frame()
	x.win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	x.app.Send(sel("activateIgnoringOtherApps:"), true)
	mode := nsString("kCFRunLoopDefaultMode").Send(sel("retain"))
	past := class("NSDate").Send(sel("distantPast"))
	future := class("NSDate").Send(sel("distantFuture"))
	for !x.done {
		inner := class("NSAutoreleasePool").Send(sel("new"))
		until := future
		if x.wait >= 0 {
			until = class("NSDate").Send(sel("dateWithTimeIntervalSinceNow:"), x.wait.Seconds())
		}
		for !x.done {
			ev := x.app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), uint64(math.MaxUint64), until, mode, true)
			if ev == 0 {
				break
			}
			x.app.Send(sel("sendEvent:"), ev)
			until = past
		}
		x.app.Send(sel("updateWindows"))
		x.frame()
		inner.Send(sel("drain"))
	}
	timer.Send(sel("invalidate"))
	x.win.Send(sel("setDelegate:"), objc.ID(0))
	x.app.Send(sel("setDelegate:"), objc.ID(0))
	x.win.Send(sel("close"))
	x.drop()
	theWindow = nil
	return nil
}

func (x *macWindow) frame() {
	if x.framing || x.done || !x.open {
		return
	}
	x.framing = true
	x.last = time.Now()
	x.wait, x.done = x.client.Frame()
	x.framing = false
}

// menu makes the menu bar every app has, which is also what makes ⌘Q and the like work.
func (x *macWindow) menu(title string) {
	if title == "" {
		title = filepath.Base(os.Args[0])
	}
	newMenu := func(title string) objc.ID {
		return class("NSMenu").Send(sel("alloc")).Send(sel("initWithTitle:"), nsString(title))
	}
	bar := newMenu("")
	add := func(menu objc.ID, title, action, key string, mods uint64) {
		it := menu.Send(sel("addItemWithTitle:action:keyEquivalent:"), nsString(title), sel(action), nsString(key))
		if mods != 0 {
			it.Send(sel("setKeyEquivalentModifierMask:"), mods)
		}
	}
	sub := func(title string) objc.ID {
		it := class("NSMenuItem").Send(sel("new"))
		m := newMenu(title)
		it.Send(sel("setSubmenu:"), m)
		bar.Send(sel("addItem:"), it)
		return m
	}
	const command, option, control = 1 << 20, 1 << 19, 1 << 18
	app := sub(title)
	add(app, "About "+title, "orderFrontStandardAboutPanel:", "", 0)
	app.Send(sel("addItem:"), class("NSMenuItem").Send(sel("separatorItem")))
	add(app, "Hide "+title, "hide:", "h", 0)
	add(app, "Hide Others", "hideOtherApplications:", "h", command|option)
	add(app, "Show All", "unhideAllApplications:", "", 0)
	app.Send(sel("addItem:"), class("NSMenuItem").Send(sel("separatorItem")))
	add(app, "Quit "+title, "terminate:", "q", 0)
	win := sub("Window")
	add(win, "Minimize", "performMiniaturize:", "m", 0)
	add(win, "Zoom", "performZoom:", "", 0)
	add(win, "Enter Full Screen", "toggleFullScreen:", "f", command|control)
	add(win, "Close", "performClose:", "w", 0)
	x.app.Send(sel("setMainMenu:"), bar)
	x.app.Send(sel("setWindowsMenu:"), win)
}

// ratio is our points per AppKit's, which differ only when the app fixes its scale.
func (x *macWindow) ratio() float64 {
	if x.fixed > 0 {
		return x.backing / x.fixed
	}
	return 1
}

func (x *macWindow) measure() bool {
	b := objc.Send[nsRect](x.view, sel("bounds")).Size
	backing := objc.Send[float64](x.win, sel("backingScaleFactor"))
	if backing <= 0 {
		backing = 1
	}
	if b.W == x.w && b.H == x.h && backing == x.backing {
		return false
	}
	x.w, x.h, x.backing = b.W, b.H, backing
	x.pw, x.ph = max(int(math.Round(b.W*backing)), 1), max(int(math.Round(b.H*backing)), 1)
	x.layer.Send(sel("setContentsScale:"), backing)
	return true
}

// fit makes the window's contents w × h points, or as near as the screen allows, and centres it.
func (x *macWindow) fit(w, h float64) {
	r := x.ratio()
	size := nsSize{w / r, h / r}
	if screen := x.win.Send(sel("screen")); screen != 0 {
		room := objc.Send[nsRect](screen, sel("visibleFrame"))
		inner := objc.Send[nsRect](x.win, sel("contentRectForFrameRect:"), room)
		size = nsSize{min(size.W, inner.Size.W), min(size.H, inner.Size.H)}
	}
	x.win.Send(sel("setContentSize:"), size)
	x.win.Send(sel("center"))
}

func (x *macWindow) resized() {
	if x.measure() && x.open {
		x.client.Event(Event{Kind: Resize})
		x.frame() // AppKit may be running its own resizing loop
	}
}

func (x *macWindow) state() {
	if x.open {
		x.client.Event(Event{Kind: State, FullScreen: x.full, Maximized: !x.full && objc.Send[bool](x.win, sel("isZoomed"))})
	}
}

func modsOf(ev objc.ID) Mods {
	f := objc.Send[uint64](ev, sel("modifierFlags"))
	return Mods{Shift: f&(1<<17) != 0, Ctrl: f&(1<<18) != 0, Alt: f&(1<<19) != 0, Super: f&(1<<20) != 0}
}

func (x *macWindow) pointer(k Kind, ev objc.ID) Event {
	p := objc.Send[nsPoint](x.view, sel("convertPoint:fromView:"), objc.Send[nsPoint](ev, sel("locationInWindow")), objc.ID(0))
	r := x.ratio()
	return Event{Kind: k, X: p.X * r, Y: p.Y * r, Mods: modsOf(ev)}
}

var keyNames = map[uint16]string{
	36: "Enter", 76: "Enter", 48: "Tab", 49: " ", 51: "Backspace", 53: "Escape", 117: "Delete", 115: "Home", 119: "End",
	116: "PageUp", 121: "PageDown", 123: "ArrowLeft", 124: "ArrowRight", 125: "ArrowDown", 126: "ArrowUp",
	122: "F1", 120: "F2", 99: "F3", 118: "F4", 96: "F5", 97: "F6", 98: "F7", 100: "F8", 101: "F9", 109: "F10", 103: "F11", 111: "F12",
}

func keyOf(ev objc.ID) *Event {
	k := &Event{Kind: Key, Mods: modsOf(ev), Key: keyNames[objc.Send[uint16](ev, sel("keyCode"))]}
	if k.Key == "" {
		k.Key = printable(goString(ev.Send(sel("charactersIgnoringModifiers"))))
	}
	return k
}

// printable drops control characters and AppKit's private ones for function keys.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r >= 0xf700 && r < 0xf900 {
			return -1
		}
		return r
	}, s)
}

func (x *macWindow) keyDown(ev objc.ID) {
	k := keyOf(ev)
	if k.Mods.Super {
		return // runePerform and the menus have had it
	}
	if !x.input.Active {
		if !k.Mods.Ctrl {
			k.Text = printable(goString(ev.Send(sel("characters"))))
		}
		if k.Key != "" {
			x.client.Event(*k)
		}
		return
	}
	x.key = k
	x.view.Send(sel("interpretKeyEvents:"), class("NSArray").Send(sel("arrayWithObject:"), ev))
	x.key = nil
}

// plain is the text of a string that may carry attributes.
func plain(s objc.ID) string {
	if objc.Send[bool](s, sel("isKindOfClass:"), class("NSAttributedString")) {
		s = s.Send(sel("string"))
	}
	return goString(s)
}

func (x *macWindow) insertText(s string) {
	composing := x.marked != ""
	x.marked = ""
	if k := x.key; k != nil && !composing && printable(s) == s && s != "" {
		x.key = nil
		k.Text = s
		if k.Key == "" {
			k.Key = s
		}
		x.client.Event(*k)
		return
	}
	x.client.Event(Event{Kind: Insert, Text: s})
}

func (x *macWindow) caret() nsRect {
	r := x.ratio()
	box := nsRect{nsPoint{x.input.X / r, x.input.Y / r}, nsSize{1, x.input.H / r}}
	box = objc.Send[nsRect](x.view, sel("convertRect:toView:"), box, objc.ID(0))
	return objc.Send[nsRect](x.win, sel("convertRectToScreen:"), box)
}

func viewClass() (objc.Class, error) {
	type (
		id  = objc.ID
		cmd = objc.SEL
	)
	def := func(name string, fn any) objc.MethodDef { return objc.MethodDef{Cmd: sel(name), Fn: fn} }
	yes := func(id, cmd) bool { return true }
	mouse := func(k Kind) func(id, cmd, id) {
		return func(_ id, _ cmd, ev id) {
			x := theWindow
			switch k {
			case Down:
				x.pressed = true
			case Up:
				if !x.pressed {
					return
				}
				x.pressed = false
			}
			x.client.Event(x.pointer(k, ev))
		}
	}
	var protocols []*objc.Protocol
	if p := objc.GetProtocol("NSTextInputClient"); p != nil {
		protocols = append(protocols, p)
	}
	c, err := objc.RegisterClass("RuneView", objc.GetClass("NSView"), protocols, nil, []objc.MethodDef{
		def("isFlipped", yes),
		def("isOpaque", yes),
		def("acceptsFirstResponder", yes),
		def("acceptsFirstMouse:", func(id, cmd, id) bool { return true }),
		def("mouseDown:", mouse(Down)),
		def("mouseUp:", mouse(Up)),
		def("mouseMoved:", mouse(Move)),
		def("mouseDragged:", mouse(Move)),
		def("mouseEntered:", mouse(Move)),
		def("mouseExited:", func(id, cmd, id) {
			if x := theWindow; !x.pressed {
				x.client.Event(Event{Kind: Leave})
			}
		}),
		def("cursorUpdate:", func(id, cmd, id) { theWindow.cursor.Send(sel("set")) }),
		def("scrollWheel:", func(_ id, _ cmd, ev id) {
			x := theWindow
			out := x.pointer(Wheel, ev)
			out.DX, out.DY = -objc.Send[float64](ev, sel("scrollingDeltaX")), -objc.Send[float64](ev, sel("scrollingDeltaY"))
			if out.Precise = objc.Send[bool](ev, sel("hasPreciseScrollingDeltas")); !out.Precise {
				const line = 16 // the system has already accelerated it
				out.DX, out.DY = out.DX*line, out.DY*line
			}
			if out.DX != 0 || out.DY != 0 {
				x.client.Event(out)
			}
		}),
		def("keyDown:", func(_ id, _ cmd, ev id) { theWindow.keyDown(ev) }),
		def("performKeyEquivalent:", func(_ id, _ cmd, ev id) bool {
			k := keyOf(ev)
			return k.Mods.Super && k.Key != "" && theWindow.client.Event(*k)
		}),
		def("viewDidChangeEffectiveAppearance", func(id, cmd) {
			if x := theWindow; x != nil && x.open {
				dark, _ := x.Dark()
				x.client.Event(Event{Kind: Scheme, Dark: dark})
				x.Wake()
			}
		}),
		def("runeTick:", func(id, cmd, id) {
			if x := theWindow; x != nil && x.wait >= 0 && time.Since(x.last) >= x.wait {
				x.frame()
			}
		}),

		// NSTextInputClient
		def("insertText:replacementRange:", func(_ id, _ cmd, s id, _ nsRange) { theWindow.insertText(plain(s)) }),
		def("doCommandBySelector:", func(_ id, _ cmd, _ cmd) {
			if x := theWindow; x.key != nil && x.key.Key != "" {
				k := *x.key
				x.key = nil
				x.client.Event(k)
			}
		}),
		def("setMarkedText:selectedRange:replacementRange:", func(_ id, _ cmd, s id, _, _ nsRange) {
			x := theWindow
			x.marked = plain(s)
			x.client.Event(Event{Kind: Compose, Text: x.marked})
		}),
		def("unmarkText", func(id, cmd) {
			if x := theWindow; x.marked != "" {
				x.insertText(x.marked)
			}
		}),
		def("hasMarkedText", func(id, cmd) bool { return theWindow.marked != "" }),
		def("markedRange", func(id, cmd) nsRange {
			if m := theWindow.marked; m != "" {
				return nsRange{0, objc.Send[uint64](nsString(m), sel("length"))}
			}
			return nsRange{notFound, 0}
		}),
		def("selectedRange", func(id, cmd) nsRange { return nsRange{0, 0} }),
		def("validAttributesForMarkedText", func(id, cmd) id { return class("NSArray").Send(sel("array")) }),
		def("attributedSubstringForProposedRange:actualRange:", func(id, cmd, nsRange, unsafe.Pointer) id { return 0 }),
		def("characterIndexForPoint:", func(id, cmd, nsPoint) uint64 { return notFound }),
		def("firstRectForCharacterRange:actualRange:", func(id, cmd, nsRange, unsafe.Pointer) nsRect { return theWindow.caret() }),

		// The window's delegate
		def("windowShouldClose:", func(id, cmd, id) bool {
			theWindow.client.Event(Event{Kind: Close})
			return false // the client decides, in its next frame
		}),
		def("windowDidResize:", func(id, cmd, id) {
			theWindow.resized()
			theWindow.state()
		}),
		def("windowDidChangeBackingProperties:", func(id, cmd, id) { theWindow.resized() }),
		def("windowDidEnterFullScreen:", func(id, cmd, id) { theWindow.full = true; theWindow.state() }),
		def("windowDidExitFullScreen:", func(id, cmd, id) { theWindow.full = false; theWindow.state() }),
		// The application's
		def("applicationShouldTerminate:", func(id, cmd, id) uint64 {
			x := theWindow
			x.client.Event(Event{Kind: Close})
			x.Wake()
			return 0 // Run returns instead, so the app can finish up
		}),
		def("applicationSupportsSecureRestorableState:", func(id, cmd, id) bool { return true }),
	})
	if err != nil {
		return 0, fmt.Errorf("cannot define the view: %w", err)
	}
	return c, nil
}

// Size implements [Window].
func (x *macWindow) Size() (w, h, scale float64) {
	r := x.ratio()
	return x.w * r, x.h * r, x.backing / r
}

// Pixels implements [Window].
func (x *macWindow) Pixels() (w, h int) { return x.pw, x.ph }

// Insets implements [Window].
func (x *macWindow) Insets() [4]float64 { return [4]float64{} }

// Dark implements [Window].
func (x *macWindow) Dark() (dark, known bool) {
	aqua, darkAqua := nsString("NSAppearanceNameAqua"), nsString("NSAppearanceNameDarkAqua")
	names := class("NSArray").Send(sel("arrayWithObject:"), aqua).Send(sel("arrayByAddingObject:"), darkAqua)
	best := x.app.Send(sel("effectiveAppearance")).Send(sel("bestMatchFromAppearancesWithNames:"), names)
	return best != 0 && objc.Send[bool](best, sel("isEqualToString:"), darkAqua), true
}

// SetTitle implements [Window].
func (x *macWindow) SetTitle(s string) { x.win.Send(sel("setTitle:"), nsString(s)) }

// SetMaximized implements [Window].
func (x *macWindow) SetMaximized(on bool) {
	if !x.full && on != objc.Send[bool](x.win, sel("isZoomed")) {
		x.win.Send(sel("zoom:"), objc.ID(0))
	}
}

// SetFullScreen implements [Window].
func (x *macWindow) SetFullScreen(on bool) {
	if on != x.full {
		x.win.Send(sel("toggleFullScreen:"), objc.ID(0))
	}
}

// SetCursor implements [Window].
func (x *macWindow) SetCursor(c uint8) {
	x.cursor = x.cursors[min(int(c), len(x.cursors)-1)]
	x.cursor.Send(sel("set"))
}

// SetInput implements [Window].
func (x *macWindow) SetInput(in Input) {
	was := x.input
	x.input = in
	ctx := x.view.Send(sel("inputContext"))
	if x.marked != "" && (in.Epoch != was.Epoch || !in.Active) {
		x.marked = ""
		ctx.Send(sel("discardMarkedText"))
	}
	if in.Active {
		ctx.Send(sel("invalidateCharacterCoordinates"))
	}
}

const plainText = "public.utf8-plain-text"

// Copy implements [Window].
func (x *macWindow) Copy(s string) {
	board := class("NSPasteboard").Send(sel("generalPasteboard"))
	board.Send(sel("clearContents"))
	board.Send(sel("setString:forType:"), nsString(s), nsString(plainText))
}

// Paste implements [Window].
func (x *macWindow) Paste() string {
	return goString(class("NSPasteboard").Send(sel("generalPasteboard")).Send(sel("stringForType:"), nsString(plainText)))
}

func (x *macWindow) drop() {
	for _, s := range x.surfaces {
		cfRelease(s.ref)
	}
	x.surfaces = nil
}

// free returns a surface the window server is not showing.
func (x *macWindow) free(w, h int) *surface {
	if w != x.sw || h != x.sh {
		x.drop()
		x.sw, x.sh = w, h
	}
	for _, s := range x.surfaces {
		if !surfaceInUse(s.ref) {
			return s
		}
	}
	if len(x.surfaces) >= 4 {
		return x.surfaces[0]
	}
	props := class("NSMutableDictionary").Send(sel("dictionary"))
	for k, v := range map[string]int{"IOSurfaceWidth": w, "IOSurfaceHeight": h, "IOSurfaceBytesPerElement": 4, "IOSurfacePixelFormat": 'B'<<24 | 'G'<<16 | 'R'<<8 | 'A'} {
		props.Send(sel("setObject:forKey:"), class("NSNumber").Send(sel("numberWithInt:"), int32(v)), nsString(k))
	}
	ref := surfaceCreate(props)
	if ref == 0 {
		return nil
	}
	if space := spaceNamed(nsString("kCGColorSpaceSRGB")); space != 0 {
		if list := spaceProps(space); list != 0 {
			surfaceSetValue(ref, nsString("IOSurfaceColorSpace"), list)
			cfRelease(uintptr(list))
		}
		cfRelease(space)
	}
	s := &surface{ref: ref, stale: true, x1: w, y1: h}
	x.surfaces = append(x.surfaces, s)
	return s
}

// Present implements [Window].
func (x *macWindow) Present(rgba []byte, w, h, x0, y0, x1, y1 int) {
	for _, s := range x.surfaces {
		if s.stale {
			s.x0, s.y0, s.x1, s.y1 = min(s.x0, x0), min(s.y0, y0), max(s.x1, x1), max(s.y1, y1)
		} else {
			s.stale, s.x0, s.y0, s.x1, s.y1 = true, x0, y0, x1, y1
		}
	}
	s := x.free(w, h)
	if s == nil {
		return
	}
	surfaceLock(s.ref, 0, 0)
	stride := int(surfaceStride(s.ref))
	px := unsafe.Slice((*byte)(surfaceBase(s.ref)), stride*h)
	for y := s.y0; y < s.y1; y++ {
		src, dst := rgba[(y*w+s.x0)*4:(y*w+s.x1)*4], px[y*stride+s.x0*4:y*stride+s.x1*4]
		for i := 0; i+3 < len(src) && i+3 < len(dst); i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 255
		}
	}
	surfaceUnlock(s.ref, 0, 0)
	s.stale = false
	tx := class("CATransaction")
	tx.Send(sel("begin"))
	tx.Send(sel("setDisableActions:"), true)
	x.layer.Send(sel("setContents:"), objc.ID(s.ref))
	tx.Send(sel("commit"))
}

// Wake implements [Window].
func (x *macWindow) Wake() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := class("NSAutoreleasePool").Send(selNew)
	ev := class("NSEvent").Send(selOther, uint64(15), nsPoint{}, uint64(0), 0.0, 0, objc.ID(0), int16(0), 0, 0)
	x.app.Send(selPost, ev, true)
	pool.Send(selDrain)
}

// Wake runs on any goroutine, where the sels map may not be touched.
var (
	selNew   = objc.RegisterName("new")
	selDrain = objc.RegisterName("drain")
	selPost  = objc.RegisterName("postEvent:atStart:")
	selOther = objc.RegisterName("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:")
)
