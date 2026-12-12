//go:build darwin

package main

// Full screen on the Mac: the same FullView as on Windows (fullscreen.go, skinview.go); this is
// its window, input, the music video window and the player controls it uses.

/*
#cgo CFLAGS: -fobjc-arc -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Cocoa -framework QuartzCore -framework WebKit
#include <stdlib.h>
#include "gdip_darwin.h"
#include "app_darwin.h"
#include "fullscreen_darwin.h"
*/
import "C"

import (
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unsafe"
)

// fsMonitor: the screen under the mouse, or the main one.
func fsMonitor() RECT {
	mons, prim := monitors()
	if cfg.FsScreen == 0 {
		pt := cursorPos()
		for _, m := range mons {
			if pt.X >= m.Left && pt.X < m.Right && pt.Y >= m.Top && pt.Y < m.Bottom {
				return m
			}
		}
	}
	for i, m := range mons {
		if prim[i] {
			return m
		}
	}
	if len(mons) > 0 {
		return mons[0]
	}
	return RECT{0, 0, 1920, 1080}
}

func openFullscreen() {
	if editMode {
		setEditMode(false)
	}
	setHover("")
	m := fsMonitor()
	W, H := int(m.Right-m.Left), int(m.Bottom-m.Top)
	// Retina: Cinema is drawn in Go, pixel by pixel — about 2560×1600 worth, the GPU stretches
	// the rest (a 5K screen has 3.5 times as many and it would not keep 60 fps)
	if k := math.Sqrt(2560 * 1600 / float64(W*H)); k < 1 {
		W, H = int(float64(W)*k), int(float64(H)*k)
	}
	f := &FullView{winW: W, winH: H, mon: m, q: float64(W) / float64(m.Right-m.Left), last: time.Now(), ver: -1}
	if !f.cinemaAlloc() {
		f.free()
		logf("full screen: out of memory for %dx%d", W, H)
		return
	}
	f.q = float64(W) / float64(m.Right-m.Left) // (cinemaAlloc sets 1: the mouse comes in screen pixels)
	f.lyr = &LyricsView{w: offscreenWidget("lyrics"), version: -1, idx: -2, rng: rand.New(rand.NewSource(time.Now().UnixNano()))}
	f.vin = &VinylView{w: offscreenWidget("vinyl"), last: time.Now(), version: -1, sx: 1, sy: 1, armT: 0, swapT: -1}
	f.mouseAt = time.Now()
	fs = f
	f.hwnd = uintptr(C.fs_open(C.double(m.Left), C.double(m.Top), C.double(m.Right-m.Left), C.double(m.Bottom-m.Top)))
	if glowView != nil {
		glowView.hideAll()
	}
	for _, w := range widgets { // the desktop widgets sleep under full screen
		if w.visible && !w.offscreen {
			w.hide()
		}
	}
	atomic.StoreInt32(&fpsNow, 60)
	setFullscreenWorkers(true)
	f.say("Press H for shortcuts")
	logf("full screen (Cinema) on %dx%d, drawn at %dx%d", m.Right-m.Left, m.Bottom-m.Top, W, H)
	buildMenu()
}

func closeFullscreen() {
	f := fs
	if f == nil {
		return
	}
	logf("full screen closed: %dx%d, %.1f ms a frame — %s — %s", f.winW, f.winH, f.cin.frameMs, frameStats(), profLine())
	fs = nil
	C.fs_close()
	setFullscreenWorkers(false)
	f.free()
	applyFPS()
	needRedraw, layoutDirty, styleDirty = true, true, true
	runtime.GC()
	debug.FreeOSMemory()
	buildMenu()
}

func (f *FullView) cinemaPresent(full bool, dirty []rectF) {
	if f.cin.buf == nil || f.hwnd == 0 {
		return
	}
	C.fs_show(og(f.cin.buf.g))
}

// wake: the mouse moved — show the cursor.
func (f *FullView) wake() {
	f.mouseAt = time.Now()
	if f.cursorOff {
		f.cursorOff = false
		C.fs_cursor(1)
	}
}

// hideIdleCursor: the mouse has been still for a while — hide it while we are in front.
func (f *FullView) hideIdleCursor(now time.Time) {
	if C.fs_in_front() != 0 {
		f.cursorOff = true
		C.fs_cursor(0)
	} else {
		f.mouseAt = now
	}
}

func ctrlDown() bool { return C.fs_ctrl_down() != 0 } // (⌘ or ⌃ on the Mac)

// goFSEvent: the full-screen window's keys and mouse. x, y: window pixels.
//
//export goFSEvent
func goFSEvent(kind C.int, x, y C.double, data C.int) {
	f := fs
	if f == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			logf("full screen input panic: %v\n%s", r, debug.Stack())
		}
	}()
	q := float32(f.q)
	fx, fy := float32(x)*q, float32(y)*q
	switch kind {
	case 1:
		f.cinemaKey(int(data))
	case 2: // a letter the key table did not know
		if r := unicode.ToUpper(rune(data)); r < 128 {
			f.cinemaKey(int(r))
		}
	case 3:
		f.wake()
		f.cinemaDown(float64(fx), float64(fy))
	case 4:
		f.cinemaUp()
	case 5:
		if !f.cinemaDown(float64(fx), float64(fy)) {
			closeFullscreen()
		}
	case 6:
		f.wake()
		showMenu()
	case 7:
		f.wake()
		f.cinemaWheel(data > 0)
	case 8:
		if pt := (POINT{int32(x), int32(y)}); pt != f.mousePt {
			f.mousePt = pt
			f.wake()
			f.cinemaMove(float64(fx), float64(fy))
		}
	case 9:
		closeFullscreen()
	}
	requestRedraw()
}

func fsInFront(f *FullView) bool   { return C.fs_in_front() != 0 }
func showCursor(on bool)           { C.fs_cursor(C.int(b2i(on))) }
func fsCapture(h uintptr, on bool) {}
func fsRefocus()                   { C.fs_refocus() }
func showMenu()                    { C.os_show_menu() }

func openURL(u string) bool {
	s := C.CString(u)
	defer C.free(unsafe.Pointer(s))
	return C.os_open_url(s) != 0
}

func popupMenu(items []string, checked int, owner uintptr) int {
	cs := make([]*C.char, len(items))
	for i, it := range items {
		cs[i] = C.CString(it)
	}
	defer func() {
		for _, c := range cs {
			C.free(unsafe.Pointer(c))
		}
	}()
	if len(cs) == 0 {
		return -1
	}
	arr := C.malloc(C.size_t(len(cs)) * C.size_t(unsafe.Sizeof(uintptr(0))))
	defer C.free(arr)
	sl := unsafe.Slice((**C.char)(arr), len(cs))
	copy(sl, cs)
	return int(C.os_popup((**C.char)(arr), C.int(len(cs)), C.int(checked)))
}

/* ---------- the player's controls (Spotify / Apple Music by AppleScript) ---------- */

func macPlayerApp() string {
	switch macApp {
	case "music":
		return "Music"
	case "spotify":
		return "Spotify"
	}
	if running("Spotify") {
		return "Spotify"
	}
	return "Music"
}

// mediaKey: the Windows media keys full screen presses, done on the Mac's player.
func mediaKey(vk uintptr) {
	switch vk {
	case vkMediaNext:
		macControl("next track")
	case vkMediaPrev:
		macControl("previous track")
	default:
		macControl("playpause")
	}
}

var smtcReady atomic.Bool // (Windows only; here the player is asked directly)

func requestSeek(sec float64) bool {
	media.Seek(sec)
	go osascript(fmt.Sprintf(`tell application "%s" to set player position to %s`, macPlayerApp(), strings.Replace(fmt.Sprintf("%.2f", math.Max(0, sec)), ",", ".", 1)))
	return true
}

func requestShuffle(on bool) bool {
	v := map[bool]int{true: 1, false: 0}[on]
	media.WantModes(v, -1)
	if macPlayerApp() == "Spotify" {
		go osascript(fmt.Sprintf(`tell application "Spotify" to set shuffling to %v`, on))
	} else {
		go osascript(fmt.Sprintf(`tell application "Music" to set shuffle enabled to %v`, on))
	}
	return true
}

// requestRepeat: 0 off, 1 this song, 2 the list (Spotify only knows on/off: both 1 and 2 are on).
func requestRepeat(mode int) bool {
	media.WantModes(-1, mode)
	if macPlayerApp() == "Spotify" {
		go osascript(fmt.Sprintf(`tell application "Spotify" to set repeating to %v`, mode != 0))
	} else {
		go osascript(`tell application "Music" to set song repeat to ` + []string{"off", "one", "all"}[mode])
	}
	return true
}
