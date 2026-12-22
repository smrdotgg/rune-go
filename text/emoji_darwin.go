package text

import (
	"math"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/go-text/typesetting/font"
)

type (
	cgPoint struct{ X, Y float64 }
	cgRect  struct{ X, Y, W, H float64 }
)

var coreText struct {
	once           sync.Once
	ok             bool
	cfString       func(alloc uintptr, s string, encoding uint32) uintptr
	release        func(uintptr)
	fontNamed      func(name uintptr, size float64, matrix uintptr) uintptr
	bounds         func(font uintptr, orientation uint32, glyphs *uint16, rects *cgRect, n int) cgRect
	draw           func(font uintptr, glyphs *uint16, at *cgPoint, n uint, ctx uintptr)
	context        func(data *byte, w, h, bits, stride uint, space uintptr, info uint32) uintptr
	releaseContext func(uintptr)
	space          func() uintptr
	rgb            uintptr
}

// systemGlyph has macOS or iOS draw a glyph of its emoji font, whose pictures are in a format of
// Apple's own.
func systemGlyph(face *font.Face, id font.GID, size float64) *Mask {
	if face.Describe().Family != "Apple Color Emoji" {
		return nil
	}
	c := &coreText
	c.once.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/CoreText.framework/CoreText", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		cf, err1 := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		cg, err2 := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err1 != nil || err2 != nil {
			return
		}
		purego.RegisterLibFunc(&c.cfString, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&c.release, cf, "CFRelease")
		purego.RegisterLibFunc(&c.fontNamed, lib, "CTFontCreateWithName")
		purego.RegisterLibFunc(&c.bounds, lib, "CTFontGetBoundingRectsForGlyphs")
		purego.RegisterLibFunc(&c.draw, lib, "CTFontDrawGlyphs")
		purego.RegisterLibFunc(&c.context, cg, "CGBitmapContextCreate")
		purego.RegisterLibFunc(&c.releaseContext, cg, "CGContextRelease")
		purego.RegisterLibFunc(&c.space, cg, "CGColorSpaceCreateDeviceRGB")
		c.rgb = c.space()
		c.ok = true
	})
	if !c.ok {
		return nil
	}
	const utf8 = 0x08000100
	name := c.cfString(0, "AppleColorEmoji", utf8)
	defer c.release(name)
	f := c.fontNamed(name, size, 0)
	if f == 0 {
		return nil
	}
	defer c.release(f)
	glyph := uint16(id)
	r := c.bounds(f, 0, &glyph, nil, 1)
	x0, y0 := math.Floor(r.X), math.Floor(r.Y)
	w, h := int(math.Ceil(r.X+r.W)-x0), int(math.Ceil(r.Y+r.H)-y0)
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return nil
	}
	px := make([]byte, w*h*4)
	const premultipliedLast = 1
	ctx := c.context(&px[0], uint(w), uint(h), 8, uint(w*4), c.rgb, premultipliedLast)
	if ctx == 0 {
		return nil
	}
	defer c.releaseContext(ctx)
	at := cgPoint{-x0, -y0}
	c.draw(f, &glyph, &at, 1, ctx)
	return &Mask{X: int(x0), Y: -int(y0) - h, W: w, H: h, RGBA: px}
}
