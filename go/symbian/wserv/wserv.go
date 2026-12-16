// Package wserv reads the screen and simulates input through the window server (RWsSession), for test tools and
// remote control: a copy of the screen, key presses and touches as the drivers make them, text to the focused app,
// and the window groups (which app is in front).
//
// Simulated input (Press, KeyDown, KeyUp, Tap, Touch, Type) needs the capability SwEvent; a system capability, so
// the program must be signed by a root the phone trusts. The screen copy and the window groups need none.
// Native backend only; elsewhere every call returns an error.
package wserv

import (
	"image"
	"strconv"
	"strings"
	"time"

	"gosym/symbian/internal/sys"
)

// Scan codes (TStdScanCode, e32keys.h) of the keys an S60 phone has.
const (
	ScanBackspace = 0x01
	ScanEnter     = 0x03
	ScanLeft      = 0x0e
	ScanRight     = 0x0f
	ScanUp        = 0x10
	ScanDown      = 0x11
	ScanVolumeUp  = 0xa2
	ScanVolumeDn  = 0xa3
	ScanLeftSoft  = 0xa4 // EStdKeyDevice0
	ScanRightSoft = 0xa5 // EStdKeyDevice1
	ScanSelect    = 0xa7 // EStdKeyDevice3: the middle of the navigation key
	ScanMenu      = 0xb4 // EStdKeyApplication0: the Menu key
	ScanCamera    = 0xe6 // EStdKeyDevice6 on Nokia phones [unverified]
	ScanCall      = 0xc4 // EStdKeyYes: green
	ScanEnd       = 0xc5 // EStdKeyNo: red
	ScanStar      = 0x2a
	ScanHash      = 0x7f
)

// Wake resets the phone's inactivity timer, as a key press does: the display light comes on and the screen saver
// goes. While the display is off, Screenshot gives a black screen and Avkon drops touches. When the phone had been
// idle for idle or longer, Wake waits a moment for the light (500 ms) and reports true. No capability.
func Wake(idle time.Duration) bool {
	if sys.WsWake(int(idle / time.Second)) {
		time.Sleep(500 * time.Millisecond)
		return true
	}
	return false
}

// Size returns the screen size in pixels (the current screen mode: it changes with the orientation).
func Size() (w, h int, err error) {
	w, h, r := sys.WsScreen()
	return w, h, sys.Err("wserv screen", r)
}

// Screenshot copies the screen as the window server shows it.
func Screenshot() (*image.RGBA, error) {
	w, h, r := sys.WsScreen()
	if err := sys.Err("wserv screen", r); err != nil {
		return nil, err
	}
	for try := 0; try < 2; try++ {
		buf := make([]byte, w*h*4)
		var r int
		w, h, r = sys.WsShot(buf)
		if r == -9 { // KErrOverflow: the screen turned meanwhile; again with the new size
			continue
		}
		if err := sys.Err("wserv screenshot", r); err != nil {
			return nil, err
		}
		// B, G, R, unused -> R, G, B, A in place
		for i := 0; i+3 < len(buf); i += 4 {
			buf[i], buf[i+2], buf[i+3] = buf[i+2], buf[i], 0xff
		}
		return &image.RGBA{Pix: buf, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}, nil
	}
	return nil, sys.Err("wserv screenshot", -9)
}

// KeyDown and KeyUp send a raw key event (a scan code) as the keypad driver does: key repeat and long presses
// follow from the time between them.
func KeyDown(scan int) error { return sys.Err("wserv key", sys.WsRaw(1, scan, 0)) }
func KeyUp(scan int) error   { return sys.Err("wserv key", sys.WsRaw(2, scan, 0)) }

// Press presses a key for hold (a short press: 100 ms; a long press: 1 s or more).
func Press(scan int, hold time.Duration) error {
	if err := KeyDown(scan); err != nil {
		return err
	}
	time.Sleep(hold)
	return KeyUp(scan)
}

// Touch sends one pointer event at screen pixel (x, y): down, move or up.
type Touch int

const (
	TouchDown Touch = 3
	TouchUp   Touch = 4
	TouchMove Touch = 5
)

func (t Touch) At(x, y int) error { return sys.Err("wserv touch", sys.WsRaw(int(t), x, y)) }

// Tap touches the screen at (x, y) for hold (a tap: 50-100 ms; a long tap: 1 s or more).
func Tap(x, y int, hold time.Duration) error {
	if err := TouchDown.At(x, y); err != nil {
		return err
	}
	time.Sleep(hold)
	return TouchUp.At(x, y)
}

// Swipe moves a touch from (x0, y0) to (x1, y1) in d, with a move event every 20 ms.
func Swipe(x0, y0, x1, y1 int, d time.Duration) error {
	if err := TouchDown.At(x0, y0); err != nil {
		return err
	}
	steps := int(d / (20 * time.Millisecond))
	if steps < 1 {
		steps = 1
	}
	for i := 1; i <= steps; i++ {
		time.Sleep(d / time.Duration(steps))
		TouchMove.At(x0+(x1-x0)*i/steps, y0+(y1-y0)*i/steps)
	}
	return TouchUp.At(x1, y1)
}

// Type sends text to the focused app as character events (EEventKey). Letters and signs reach editors as typed.
// Digits do not: the keypad input method takes a digit's character event as a key press of the phone keypad and
// writes its multi-tap letter ("1.2:3" became ".ad" in a text editor; qembian 2026-12-16). So each digit is a long
// press of its key (raw key down, 900 ms, up), which enters the digit in text and number editors alike.
// Key codes such as EKeyBackspace (8) and the arrows (0xf807-0xf80a) can be part of text.
func Type(text string) error {
	for _, c := range text {
		if c >= '0' && c <= '9' {
			if err := Press(int(c), 900*time.Millisecond); err != nil {
				return err
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if err := sys.Err("wserv type", sys.WsChar(int(c))); err != nil {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

// Group is a window group: one per app (and some servers), with the app's name fields.
type Group struct {
	ID      int
	Name    string // the raw name
	Caption string // the app's caption (CApaWindowGroupName)
	UID     uint32 // the app's UID, 0 when the name is not an app's
	Doc     string // the document name
	Hidden  bool   // the app hides itself from the task list
	System  bool   // a system app (not closed by the task switcher)
	Ready   bool   // the app has finished starting (EAppReady)
}

// Focus returns the window group that has the keyboard focus: the app in front.
func Focus() (Group, error) {
	id := sys.WsFocus()
	if err := sys.Err("wserv focus", id); err != nil {
		return Group{}, err
	}
	return group(id)
}

// Groups returns the window groups, front first.
func Groups() ([]Group, error) {
	ids := make([]int32, 64)
	n := sys.WsGroups(ids)
	if err := sys.Err("wserv groups", n); err != nil {
		return nil, err
	}
	if n > len(ids) {
		ids = make([]int32, n+8)
		if n = sys.WsGroups(ids); n < 0 {
			return nil, sys.Err("wserv groups", n)
		}
		n = min(n, len(ids))
	}
	gs := make([]Group, 0, n)
	for _, id := range ids[:n] {
		if g, err := group(int(id)); err == nil {
			gs = append(gs, g)
		}
	}
	return gs, nil
}

func group(id int) (Group, error) {
	buf := make([]byte, 1024)
	n := sys.WsGroupName(id, buf)
	if err := sys.Err("wserv group name", n); err != nil {
		return Group{ID: id}, err
	}
	g := Group{ID: id, Name: string(buf[:n])}
	// CApaWindowGroupName (apgwgnam.h): status (hex), UID (8 hex digits), caption, document, separated by NUL.
	f := strings.Split(g.Name, "\x00")
	if len(f) >= 3 {
		u, err := strconv.ParseUint(f[1], 16, 32)
		if err == nil {
			g.UID = uint32(u)
			g.Caption = f[2]
			if st, err := strconv.ParseUint(f[0], 16, 32); err == nil {
				g.System = st&0x01 != 0 // ESystem
				g.Hidden = st&0x20 != 0 // EIsHidden
				g.Ready = st&0x40 != 0  // EAppReady
			}
			if len(f) >= 4 {
				g.Doc = f[3]
			}
		}
	}
	return g, nil
}
