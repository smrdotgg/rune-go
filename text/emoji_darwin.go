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
	fileURL        func(alloc uintptr, path string, n int, dir bool) uintptr
	count          func(array uintptr) int
	at             func(array uintptr, i int) uintptr
	release        func(uintptr)
	descriptors    func(url uintptr) uintptr
	font           func(descriptor uintptr, size float64, matrix uintptr) uintptr
	bounds         func(font uintptr, orientation uint32, glyphs *uint16, rects *cgRect, n int) cgRect
	draw           func(font uintptr, glyphs *uint16, at *cgPoint, n uint, ctx uintptr)
	context        func(data *byte, w, h, bits, stride uint, space uintptr, info uint32) uintptr
	releaseContext func(uintptr)
	scale          func(ctx uintptr, x, y float64)
	space          func() uintptr
	rgb            uintptr
}

// systemGlyph has macOS or iOS draw a glyph of its emoji font, whose pictures are in a format of
// Apple's own.
func (f *fonts) systemGlyph(face *font.Face, id font.GID, size float64) *Mask {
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
		purego.RegisterLibFunc(&c.fileURL, cf, "CFURLCreateFromFileSystemRepresentation")
		purego.RegisterLibFunc(&c.count, cf, "CFArrayGetCount")
		purego.RegisterLibFunc(&c.at, cf, "CFArrayGetValueAtIndex")
		purego.RegisterLibFunc(&c.release, cf, "CFRelease")
		purego.RegisterLibFunc(&c.descriptors, lib, "CTFontManagerCreateFontDescriptorsFromURL")
		purego.RegisterLibFunc(&c.font, lib, "CTFontCreateWithFontDescriptor")
		purego.RegisterLibFunc(&c.bounds, lib, "CTFontGetBoundingRectsForGlyphs")
		purego.RegisterLibFunc(&c.draw, lib, "CTFontDrawGlyphs")
		purego.RegisterLibFunc(&c.context, cg, "CGBitmapContextCreate")
		purego.RegisterLibFunc(&c.releaseContext, cg, "CGContextRelease")
		purego.RegisterLibFunc(&c.scale, cg, "CGContextScaleCTM")
		purego.RegisterLibFunc(&c.space, cg, "CGColorSpaceCreateDeviceRGB")
		c.rgb = c.space()
		c.ok = true
	})
	if !c.ok {
		return nil
	}
	// Apple enlarges small emoji past the width the font gives them, so scale down a large one.
	const large = 160
	k := size / large
	if f.emoji == 0 {
		// Systems have several of these files, and number their glyphs differently.
		file := f.system.FontLocation(face.Font)
		url := c.fileURL(0, file.File, len(file.File), false)
		if url == 0 {
			return nil
		}
		defer c.release(url)
		all := c.descriptors(url)
		if all == 0 {
			return nil
		}
		defer c.release(all)
		if int(file.Index) >= c.count(all) {
			return nil
		}
		if f.emoji = c.font(c.at(all, int(file.Index)), large, 0); f.emoji == 0 {
			return nil
		}
	}
	glyph := uint16(id)
	r := c.bounds(f.emoji, 0, &glyph, nil, 1)
	x0, y0 := math.Floor(r.X*k), math.Floor(r.Y*k)
	w, h := int(math.Ceil((r.X+r.W)*k)-x0), int(math.Ceil((r.Y+r.H)*k)-y0)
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
	c.scale(ctx, k, k)
	at := cgPoint{-x0 / k, -y0 / k}
	c.draw(f.emoji, &glyph, &at, 1, ctx)
	return &Mask{X: int(x0), Y: -int(y0) - h, W: w, H: h, RGBA: px}
}
