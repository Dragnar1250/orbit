package main

// Small drawing helpers with the same names on the Mac (gdip_darwin.go, over Core Graphics),
// so the widget and Cinema drawing code is shared.

var (
	gpDrawImageRectRect = gdiplus.NewProc("GdipDrawImageRectRect")
	gpSetPathFillMode   = gdiplus.NewProc("GdipSetPathFillMode")
	gpAddPathPath       = gdiplus.NewProc("GdipAddPathPath")
)

func setTextHint(g uintptr, hint int)  { call(gpSetTextRenderingHint, g, uintptr(hint)) }
func setInterp(g uintptr, mode int)    { call(gpSetInterpolationMode, g, uintptr(mode)) }
func setPixelOffset(g uintptr, m int)  { call(gpSetPixelOffsetMode, g, uintptr(m)) }
func gFlush(g uintptr)                 { call(gpFlush, g, 1) }
func drawPathPen(g, pen, path uintptr) { call(gpDrawPath, g, pen, path) }
func penDash(p uintptr)                { call(gpSetPenDashStyle, p, dashStyleDash) }
func closeFigure(path uintptr)         { call(gpClosePathFigure, path) }
func pathWinding(path uintptr)         { call(gpSetPathFillMode, path, 1) }
func addPath(path, other uintptr)      { call(gpAddPathPath, path, other, 0) }
func setCopyMode(g uintptr, copy bool) {
	m := uintptr(0)
	if copy {
		m = 1
	}
	call(gpSetCompositingMode, g, m)
}
func drawArc(g, pen uintptr, x, y, w, h, start, sweep float32) {
	call(gpDrawArc, g, pen, fl(x), fl(y), fl(w), fl(h), fl(start), fl(sweep))
}
func drawEllipsePen(g, pen uintptr, x, y, w, h float32) {
	call(gpDrawEllipse, g, pen, fl(x), fl(y), fl(w), fl(h))
}
func addEllipse(path uintptr, x, y, w, h float32) {
	call(gpAddPathEllipse, path, fl(x), fl(y), fl(w), fl(h))
}

// gImageSrc draws the part (sx, sy, sw, sh) of an image into (x, y, w, h).
func gImageSrc(g, img uintptr, x, y, w, h, sx, sy, sw, sh float32) {
	call(gpDrawImageRectRect, g, img, fl(x), fl(y), fl(w), fl(h), fl(sx), fl(sy), fl(sw), fl(sh), 2, 0, 0, 0)
}

const desktopSprites = false // (the Mac copies words from pictures on the desktop too)

func freezeBitmap(b *Bitmap) {} // (the Mac keeps one image of a finished picture)
