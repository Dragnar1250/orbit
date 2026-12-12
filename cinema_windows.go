package main

import (
	"math"
	"unsafe"
)

func (f *FullView) cinemaPresent(full bool, dirty []rectF) {
	c := &f.cin
	if c.buf == nil || f.hwnd == 0 {
		return
	}
	gdiFlush()
	dc := call(pGetDC, f.hwnd)
	if dc == 0 {
		return
	}
	defer call(pReleaseDC, f.hwnd, dc)
	const srccopy = 0x00CC0020
	if full {
		call(pBitBlt, dc, 0, 0, uintptr(c.buf.w), uintptr(c.buf.h), c.buf.dc, 0, 0, srccopy)
		return
	}
	for _, r := range dirty {
		x0, y0 := int(math.Max(0, math.Floor(r.X))), int(math.Max(0, math.Floor(r.Y)))
		x1, y1 := int(math.Min(float64(c.buf.w), math.Ceil(r.right()))), int(math.Min(float64(c.buf.h), math.Ceil(r.bottom())))
		if x1 > x0 && y1 > y0 {
			call(pBitBlt, dc, uintptr(x0), uintptr(y0), uintptr(x1-x0), uintptr(y1-y0), c.buf.dc, uintptr(x0), uintptr(y0), srccopy)
		}
	}
}

/* ---------- mouse and keys ---------- */

// pix: a canvas' pixels as a Go slice (the DIB memory itself).
func pix(c *Canvas) []uint32 {
	if c == nil || c.bits == 0 {
		return nil
	}
	return unsafe.Slice((*uint32)(unsafe.Pointer(c.bits)), c.w*c.h)
}

/* ---------- the lyrics stage: any lyric style, big, on the right half ---------- */

// withCfg on the UI thread while Cinema holds the settings runs at once instead of waiting
func init() { threadID = func() uint64 { return uint64(call(pGetCurrentThreadId)) } }

var pGetKeyState = user32.NewProc("GetKeyState")

func ctrlDown() bool { return call(pGetKeyState, 0x11)&0x8000 != 0 }
func gdiFlush()      { call(pGdiFlush) }

func fsCapture(hwnd uintptr, on bool) {
	if on {
		call(pSetCapture, hwnd)
	} else {
		call(pReleaseCapture)
	}
}
