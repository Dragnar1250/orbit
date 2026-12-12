//go:build darwin

package main

// The drawing helpers 1.19–1.25 added on Windows, on the Mac (same names and arguments).

/*
#include <stdlib.h>
#include "gdip_darwin.h"
*/
import "C"

import (
	"unsafe"
)

const pixelOffsetHalf = 4

func gFlush(g uintptr)                {} // Core Graphics draws at once
func gdiFlush()                       {}
func setPixelOffset(g uintptr, m int) {}
func closeFigure(path uintptr)        { C.og_path_close(opath(path)) }
func drawEllipsePen(g, pen uintptr, x, y, w, h float32) {
	C.og_stroke_ellipse(og(g), open_(pen), C.float(x), C.float(y), C.float(w), C.float(h))
}

// polylinePath: an open line through pts.
func polylinePath(pts []PointF) uintptr {
	p := newPath()
	for _, q := range pts {
		C.og_path_line(opath(p), C.float(q.X), C.float(q.Y))
	}
	return p
}

// closedCurvePath: a smooth closed curve through pts (a cardinal spline, like GDI+'s).
func closedCurvePath(pts []PointF, tension float32) uintptr {
	p := newPath()
	n := len(pts)
	if n < 3 {
		return p
	}
	k := tension / 3
	at := func(i int) PointF { return pts[(i%n+n)%n] }
	C.og_path_move(opath(p), C.float(pts[0].X), C.float(pts[0].Y))
	for i := 0; i < n; i++ {
		p0, p1, p2, p3 := at(i-1), at(i), at(i+1), at(i+2)
		c1 := PointF{p1.X + k*(p2.X-p0.X), p1.Y + k*(p2.Y-p0.Y)}
		c2 := PointF{p2.X - k*(p3.X-p1.X), p2.Y - k*(p3.Y-p1.Y)}
		C.og_path_curve(opath(p), C.float(c1.X), C.float(c1.Y), C.float(c2.X), C.float(c2.Y), C.float(p2.X), C.float(p2.Y))
	}
	C.og_path_close(opath(p))
	return p
}

func getTransform(g uintptr) (m [6]float32) {
	var c [6]C.float
	C.og_get_ctm(og(g), &c[0])
	for i := range m {
		m[i] = float32(c[i])
	}
	return
}

func setTransform(g uintptr, m [6]float32) {
	var c [6]C.float
	for i := range m {
		c[i] = C.float(m[i])
	}
	C.og_set_ctm(og(g), &c[0])
}

// gImageHQ: an image drawn smoothly (high quality), as on Windows.
func gImageHQ(g, img uintptr, x, y, w, h float32) {
	setInterp(g, interpHighQualityBicubic)
	gImage(g, img, x, y, w, h)
}

// fillPathCover: the cover, square at (x, y) size s, inside path.
func fillPathCover(g, img uintptr, x, y, s float32, path uintptr) {
	if img == 0 || s < 1 {
		return
	}
	clipPath(g, path)
	drawCoverSquare(g, img, x, y, s)
	clipReset(g)
}

// pix: a canvas' pixels as a Go slice (premultiplied BGRA, w × h, rows w pixels apart).
func pix(c *Canvas) []uint32 {
	if c == nil || c.g == 0 {
		return nil
	}
	g := og(c.g)
	b := C.og_bits(g)
	if b == nil || int(C.og_width(g)) != c.w || int(C.og_height(g)) != c.h {
		return nil // (a surface canvas: its rows are padded)
	}
	return unsafe.Slice((*uint32)(b), c.w*c.h)
}

// pixels: a bitmap's own pixels (for drawing in Go).
func (b *Bitmap) pixels() []uint32 {
	if b == nil || b.g == 0 {
		return nil
	}
	p := C.og_bits(og(b.g))
	if p == nil {
		return nil
	}
	return unsafe.Slice((*uint32)(p), b.w*b.h)
}

// edit hands the bitmap's pixels to f and keeps what it changed.
func (b *Bitmap) edit(f func(px []uint32, w, h int)) {
	if px := b.pixels(); px != nil {
		f(px, b.w, b.h)
	}
}

/* ---------- each word's outline, made once (as on Windows) ---------- */

type textPathKey struct {
	fam   uintptr
	size  float32
	style int
	s     string
}

type textPathEntry struct {
	path     uintptr
	w, h     float32
	measured bool
}

var textPaths = map[textPathKey]*textPathEntry{}

func cachedTextPath(f *Font, s string) *textPathEntry {
	k := textPathKey{f.family, f.size, f.style, s}
	if e, ok := textPaths[k]; ok {
		return e
	}
	if len(textPaths) >= 700 {
		flushTextPaths()
	}
	e := &textPathEntry{path: newPath()}
	addTextPath(e.path, f, s, 0, 0)
	textPaths[k] = e
	return e
}

func flushTextPaths() {
	for _, e := range textPaths {
		freePath(e.path)
	}
	textPaths = map[textPathKey]*textPathEntry{}
}

func (e *textPathEntry) size(f *Font, s string) (float32, float32) {
	if !e.measured {
		e.w, e.h = measure(f, s)
		e.measured = true
	}
	return e.w, e.h
}

// desktopSprites: the desktop lyrics also copy each word from a picture made once (Core Graphics
// strokes the glow outlines far slower than GDI+; Windows keeps drawing them).
const desktopSprites = true

// freezeBitmap: b is finished — keep one image of it for drawing (Core Graphics would copy it each time).
func freezeBitmap(b *Bitmap) {
	if b != nil && b.bmp != 0 {
		C.og_img_freeze(oimg(b.bmp))
	}
}
