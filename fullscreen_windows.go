package main

// Full screen: Cinema — one ordinary window over a whole monitor (see cinema_windows.go).
// Esc, F11 or a double-click close it.

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	pBitBlt           = gdi32.NewProc("BitBlt")
	pGdiFlush         = gdi32.NewProc("GdiFlush")
	msimg32           = syscall.NewLazyDLL("msimg32.dll")
	pAlphaBlend       = msimg32.NewProc("AlphaBlend")
	pDestroyWindow    = user32.NewProc("DestroyWindow")
	pMonitorFromPoint = user32.NewProc("MonitorFromPoint")
	pSetFocus         = user32.NewProc("SetFocus")
	pValidateRect     = user32.NewProc("ValidateRect")
)

const (
	fsWS_VISIBLE      = 0x10000000
	fsWS_EX_TOPMOST   = 0x00000008
	fsCS_DBLCLKS      = 0x0008
	fsWM_PAINT        = 0x000F
	fsWM_ERASEBKGND   = 0x0014
	fsWM_ACTIVATE     = 0x0006
	fsWM_KEYDOWN      = 0x0100
	fsWM_SYSKEYDOWN   = 0x0104
	fsWM_MOUSEMOVE    = 0x0200
	fsWM_LBUTTONDBL   = 0x0203
	fsWM_LBUTTONUP    = 0x0202
	fsWM_LBUTTONDOWN  = 0x0201
	fsWM_RBUTTONUP    = 0x0205
	fsWM_MOUSEWHEEL   = 0x020A
	fsWM_SETCURSOR    = 0x0020
	fsHWND_NOTOPMOST  = ^uintptr(1) // -2
	fsSWP_NOMOVESIZE  = 0x0001 | 0x0002 | 0x0010
	fsMONITOR_NEAREST = 2
)

var (
	fsClass      = u16("OrbitLyricsFullScreen")
	fsProcCB     uintptr // set on first use (a package-level NewCallback(fsProc) would be an init cycle)
	fsRegistered bool
	fs           *FullView
)

type FullView struct {
	hwnd       uintptr
	W, H       int
	mon        RECT
	winW, winH int     // the screen
	q          float64 // always 1 (kept for the mouse maths)
	frameMs    float64

	lyr *LyricsView // the lyrics stage's own lyrics (any of the lyric styles)
	vin *VinylView  // the turning record, when the cover is shown as one

	last time.Time
	t    float64
	ver  int

	hiKey, hiBusy string
	hiImg         uintptr
	hiTries       int // looked again (Spotify\'s cover may come in later)
	hiNext        time.Time
	hiVer         int

	mouseAt   time.Time
	mousePt   POINT
	cursorOff bool
	toast     string
	toastAt   time.Time
	nav       fsNav
	cin       cinState
}

/* ---------- open / close ---------- */

func setFullscreen(open bool) {
	if open && fs == nil {
		openFullscreen()
	} else if !open && fs != nil {
		closeFullscreen()
	}
}

func toggleFullscreen() { setFullscreen(fs == nil) }

// fsMonitor: the screen under the mouse, or the main one.
func fsMonitor() RECT {
	mons, prim := monitors()
	if cfg.FsScreen == 0 {
		var pt POINT
		call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
		h := call(pMonitorFromPoint, uintptr(uint32(pt.X))|uintptr(uint32(pt.Y))<<32, fsMONITOR_NEAREST)
		mi := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
		if h != 0 && call(pGetMonitorInfoW, h, uintptr(unsafe.Pointer(&mi))) != 0 {
			return mi.Monitor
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
	return RECT{0, 0, int32(call(pGetSystemMetrics, 0)), int32(call(pGetSystemMetrics, 1))}
}

func offscreenWidget(name string) *Widget {
	return &Widget{name: name, label: name, alpha: 255, offscreen: true}
}

func openFullscreen() {
	if editMode {
		setEditMode(false)
	}
	setHover("")
	if !fsRegistered {
		fsProcCB = syscall.NewCallback(fsProc)
		cursor := call(pLoadCursorW, 0, 32512)
		wc := WNDCLASSEXW{Style: fsCS_DBLCLKS, LpfnWndProc: fsProcCB, HInstance: hInstance, LpszClassName: fsClass, HCursor: cursor,
			HIcon: appIcon(int(call(pGetSystemMetrics, 11))), HIconSm: appIcon(int(call(pGetSystemMetrics, 49)))} // the taskbar / Alt+Tab icon
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassExW, uintptr(unsafe.Pointer(&wc)))
		fsRegistered = true
	}
	m := fsMonitor()
	W, H := int(m.Right-m.Left), int(m.Bottom-m.Top)
	f := &FullView{winW: W, winH: H, mon: m, q: 1, last: time.Now(), ver: -1}
	if !f.cinemaAlloc() {
		f.free()
		logf("full screen: out of memory for %dx%d", W, H)
		return
	}
	f.lyr = &LyricsView{w: offscreenWidget("lyrics"), version: -1, idx: -2, rng: rand.New(rand.NewSource(time.Now().UnixNano()))}
	f.vin = &VinylView{w: offscreenWidget("vinyl"), last: time.Now(), version: -1, sx: 1, sy: 1, armT: 0, swapT: -1}
	f.mouseAt = time.Now()
	fs = f
	// an ordinary window: Windows shows what we draw without blending the whole screen
	f.hwnd = call(pCreateWindowExW, fsWS_EX_TOPMOST, uintptr(unsafe.Pointer(fsClass)), uintptr(unsafe.Pointer(u16("Orbit — Cinema"))),
		WS_POPUP|fsWS_VISIBLE, uintptr(m.Left), uintptr(m.Top), uintptr(W), uintptr(H), 0, 0, hInstance, 0)
	if f.hwnd == 0 {
		logf("full screen: CreateWindowEx failed")
		fs = nil
		f.free()
		return
	}
	// a background app may only take the focus right after a key press: tap Alt first
	call(pKeybdEvent, 0x12, 0, 0, 0)
	call(pSetForegroundWindow, f.hwnd)
	call(pKeybdEvent, 0x12, 0, 2, 0)
	call(pSetFocus, f.hwnd)
	if glowView != nil {
		glowView.hideAll()
	}
	atomic.StoreInt32(&fpsNow, 60)
	vsyncStart(f.hwnd)
	setPriority(true)
	setFullscreenWorkers(true)
	f.say("Press H for shortcuts")
	logf("full screen (Cinema) on %dx%d", W, H)
}

func closeFullscreen() {
	f := fs
	if f == nil {
		return
	}
	fs = nil
	// how smooth it was (for a report: Orbit's folder → orbit.log)
	logf("full screen closed: %dx%d, %.1f ms a frame, %.0f Hz screen, %d fps asked — %s — %s", f.winW, f.winH, f.cin.frameMs,
		1e9/math.Max(1, float64(refreshNs.Load())), cfg.FsFPS, frameStats(), profLine())
	vsyncStop()
	setPriority(false)
	setFullscreenWorkers(false)
	if f.hwnd != 0 {
		call(pDestroyWindow, f.hwnd)
	}
	f.free()
	applyFPS()
	needRedraw, layoutDirty, styleDirty = true, true, true
	// hand the full-screen buffers (tens of MB on a big screen) straight back to Windows.
	// (Not trimWorkingSet: that pages the whole app out and the desktop stutters while it
	// comes back.)
	runtime.GC()
	debug.FreeOSMemory()
	logf("full screen closed")
}

func (f *FullView) free() {
	f.cinemaFree()
	if f.lyr != nil {
		f.lyr.w.canvas.Free()
		f.lyr.w.canvas = nil
	}
	f.freeVinyl()
	if f.hiImg != 0 {
		freeImage(f.hiImg)
		f.hiImg = 0
	}
}

func fsProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	f := fs
	if f == nil || f.hwnd != hwnd && f.hwnd != 0 {
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	}
	switch msg {
	case fsWM_ERASEBKGND:
		return 1
	case fsWM_PAINT:
		f.cinemaPresent(true, nil)
		call(pValidateRect, hwnd, 0)
		return 0
	case fsWM_ACTIVATE: // let other windows in front while we are not the active one
		after := HWND_TOPMOST
		if wp&0xFFFF == 0 {
			after = fsHWND_NOTOPMOST
		}
		call(pSetWindowPos, hwnd, after, 0, 0, 0, 0, fsSWP_NOMOVESIZE)
		return 0
	case fsWM_KEYDOWN, fsWM_SYSKEYDOWN:
		if wp == 0x73 && msg == fsWM_SYSKEYDOWN { // Alt+F4
			closeFullscreen()
			return 0
		}
		f.cinemaKey(int(wp))
		return 0
	case fsWM_LBUTTONDOWN:
		x, y := f.at(lp)
		f.cinemaDown(float64(x), float64(y))
		return 0
	case fsWM_LBUTTONUP:
		f.cinemaUp()
		return 0
	case fsWM_LBUTTONDBL:
		x, y := f.at(lp)
		if f.cinemaDown(float64(x), float64(y)) {
			return 0 // a quick second click on a button is still a click
		}
		closeFullscreen()
		return 0
	case fsWM_RBUTTONUP:
		f.wake()
		showMenu()
		if fs != nil { // the menu took the focus: take it back
			call(pSetForegroundWindow, fs.hwnd)
		}
		return 0
	case fsWM_MOUSEWHEEL:
		f.wake()
		f.cinemaWheel(int(int16(uint16(wp>>16))) > 0)
		return 0
	case fsWM_MOUSEMOVE:
		pt := POINT{int32(int16(uint16(lp))), int32(int16(uint16(lp >> 16)))}
		if pt != f.mousePt { // Windows repeats WM_MOUSEMOVE without a real move
			f.mousePt = pt
			f.wake()
			x, y := f.at(lp)
			f.cinemaMove(float64(x), float64(y))
		}
		return 0
	case fsWM_SETCURSOR:
		if f.cursorOff {
			call(pSetCursor, 0)
			return 1
		}
		if f.cin.hover != cinHoverNone {
			call(pSetCursor, call(pLoadCursorW, 0, IDC_HAND))
			return 1
		}
	case WM_CLOSE:
		closeFullscreen()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

// wake: the mouse moved — show the cursor.
func (f *FullView) wake() {
	f.mouseAt = time.Now()
	if f.cursorOff {
		f.cursorOff = false
		call(pSetCursor, call(pLoadCursorW, 0, 32512))
	}
}

// at: mouse position (window pixels in lp) in frame pixels.
func (f *FullView) at(lp uintptr) (float32, float32) {
	q := float32(f.q)
	return float32(int16(uint16(lp))) * q, float32(int16(uint16(lp>>16))) * q
}

func (f *FullView) say(s string) { f.toast, f.toastAt = tJoin(s), time.Now() }

func cycle(v, n, d int) int { return ((v+d)%n + n) % n }

func (f *FullView) set(change func(), msg string) {
	withCfg(change)
	saveConfigSoon()
	styleDirty = true
	f.say(msg)
}

func (f *FullView) textSize(d int) {
	f.set(func() { cfg.FsTextSize = clampI(cfg.FsTextSize+d, 20, 200) }, fmt.Sprintf("Lyrics size · %d", cfg.FsTextSize+d))
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

/* ---------- every frame ---------- */

func (f *FullView) Update(now time.Time, snap MediaSnap, bands [nBands]float32, bass float32) {
	dt := math.Max(0, math.Min(0.1, now.Sub(f.last).Seconds()))
	f.last = now
	f.t += dt
	if snap.Version != f.ver {
		f.ver = snap.Version
		if snap.Track != nil {
			pushHistory(snap.Track) // the desktop turntable is asleep: keep its list up to date
		}
		f.followSong(snap)
	}
	for _, n := range spotify.takeNotes() { // what Spotify answered to a change asked from here
		f.say(n)
	}
	updateCover(snap.Track)
	f.fetchHiRes(snap.Track)
	if !f.cursorOff && now.Sub(f.mouseAt) > 2500*time.Millisecond {
		var pt POINT
		call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
		if pt.X >= f.mon.Left && pt.X < f.mon.Right && pt.Y >= f.mon.Top && pt.Y < f.mon.Bottom && call(pGetForegroundWnd) == f.hwnd {
			f.cursorOff = true // only our own screen, and only while we are in front
			call(pSetCursor, 0)
		} else {
			f.mouseAt = now
		}
	}
	f.cinemaFrame(now, snap, dt, bands, bass)
}

func (f *FullView) fetchHiRes(t *Track) {
	if !cfg.FsHiRes || t == nil || f.hiBusy == t.Key {
		return
	}
	if f.hiKey == t.Key { // found, or looked for: look again a few times while there is none
		if f.hiImg != 0 || f.hiTries >= 4 || time.Now().Before(f.hiNext) {
			return
		}
		f.hiTries++
		f.hiNext = time.Now().Add(8 * time.Second)
		key, title := t.Key, t.Title
		f.hiBusy = key
		go func() {
			defer func() { recover() }()
			b := spotifyCover(title)
			if b != nil {
				_ = os.WriteFile(hiResPath(key), b, 0o644)
			}
			runOnUI(func() {
				if fs == nil || fs.hiBusy != key {
					return
				}
				fs.hiBusy = ""
				if b != nil {
					fs.useHiRes(key, b)
				}
			})
		}()
		return
	}
	f.hiTries, f.hiNext = 0, time.Now().Add(8*time.Second)
	key, title, artist, album := t.Key, t.Title, t.Artist, t.Album
	// already on disk (fetched earlier, or in the background while the song played): no wait
	if b, err := os.ReadFile(hiResPath(key)); err == nil && len(b) > 0 {
		f.useHiRes(key, b)
		return
	}
	f.hiBusy = key
	ref := coverRef(key) // the player's own cover: the big one must be the same picture
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logf("hi-res cover panic: %v", r)
			}
		}()
		b := fetchHiResCached(key, title, artist, album, ref)
		runOnUI(func() {
			if fs == nil || fs.hiBusy != key {
				return
			}
			fs.hiBusy = ""
			fs.useHiRes(key, b)
		})
	}()
}

// useHiRes shows the big cover if it really is this song's (iTunes may find another one).
func (f *FullView) useHiRes(key string, b []byte) {
	img := imageFromBytes(b)
	if img != 0 && cover.key == key && cover.img != 0 && imageDiff(img, cover.img) > 0.30 {
		logf("hi-res cover does not match the player's (%.2f) — keeping the original", imageDiff(img, cover.img))
		freeImage(img)
		img = 0
	}
	freeImage(f.hiImg)
	f.hiImg, f.hiKey = img, key
	if img != 0 {
		f.hiVer++
	}
}

func hiResPath(key string) string {
	h := sha1.Sum([]byte(key))
	return filepath.Join(appDir(), "cache", "bigcover-"+hex.EncodeToString(h[:8])+".jpg")
}

// fetchHiResCached downloads the big cover once and keeps it (an empty file = none found).
// iTunes by song, by album, then Deezer; only the same picture as the player's (ref).
func fetchHiResCached(key, title, artist, album string, ref *coverSig) []byte {
	p := hiResPath(key)
	if b, err := os.ReadFile(p); err == nil {
		if len(b) > 0 {
			return b
		}
		// none found before: Spotify may know it now (connected later, or its answer came in)
		if b = spotifyCover(title); b == nil {
			return nil
		}
		_ = os.WriteFile(p, b, 0o644)
		return b
	}
	b, answered := findBigCover(title, artist, album, ref)
	if len(b) == 0 && (ref == nil || !answered) {
		return nil // offline, or not checked against the player's cover: try again later
	}
	if len(b) == 0 {
		logf("big cover: none found for %q", title)
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if os.WriteFile(p+".tmp", b, 0o644) == nil {
		_ = os.Rename(p+".tmp", p)
	}
	pruneHiRes(300)
	return b
}

// pruneHiRes keeps the cache to the newest n covers (about 200 KB each).
func pruneHiRes(n int) {
	old, _ := filepath.Glob(filepath.Join(appDir(), "cache", "hires-*.jpg")) // 1.13's smaller ones
	for _, p := range old {
		_ = os.Remove(p)
	}
	pruneGlob("sq-*.jpg", 200) // Spotify queue pictures
	pruneGlob("bigcover-*.jpg", n)
	old, _ = filepath.Glob(filepath.Join(appDir(), "cache", "hires2k-*.jpg"))   // 1.14–1.23's (iTunes only)
	old2, _ := filepath.Glob(filepath.Join(appDir(), "cache", "cover2k-*.jpg")) // 1.23.3's (bad Windows match)
	old = append(old, old2...)
	for _, p := range old {
		_ = os.Remove(p)
	}
}

func pruneGlob(pattern string, n int) {
	files, _ := filepath.Glob(filepath.Join(appDir(), "cache", pattern))
	if len(files) <= n {
		return
	}
	type fi struct {
		p string
		t time.Time
	}
	var all []fi
	for _, p := range files {
		if st, err := os.Stat(p); err == nil {
			all = append(all, fi{p, st.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].t.After(all[j].t) })
	for _, x := range all[min(n, len(all)):] {
		_ = os.Remove(x.p)
	}
}

var hiPrefetchKey string

func prefetchHiRes(t *Track) {
	if t == nil || !cfg.FsHiRes || t.Key == hiPrefetchKey || looksLikeID(t.Title) {
		return
	}
	hiPrefetchKey = t.Key
	key, title, artist, album := t.Key, t.Title, t.Artist, t.Album
	go func() {
		defer func() { recover() }()
		time.Sleep(3 * time.Second) // the lyrics and the normal cover go first
		ch := make(chan *coverSig, 1)
		runOnUI(func() { ch <- coverRef(key) })
		var ref *coverSig
		select {
		case ref = <-ch:
		case <-time.After(5 * time.Second):
		}
		fetchHiResCached(key, title, artist, album, ref)
	}()
}

// coverRef: the player's cover of this song at 8×8 (nil if it has none yet). UI thread only.
func coverRef(key string) *coverSig {
	if cover.key != key || cover.img == 0 {
		return nil
	}
	return sigFromHandle(cover.img)
}

// imageDiff: 0 = the same picture, 1 = opposite (compared at 8×8).
func imageDiff(a, b uintptr) float64 {
	A, B := sigFromHandle(a), sigFromHandle(b)
	if A == nil || B == nil {
		return 0
	}
	return sigDiff(A, B)
}

func fmtTime(s float64) string {
	if s < 0 {
		s = 0
	}
	n := int(s)
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}
