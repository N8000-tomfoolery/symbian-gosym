//go:build wasip1

// Package symbian gives Go programs built with gosym access to the Nokia 5800 (Symbian 9.4).
// In a normal desktop build (not GOOS=wasip1) the functions have stand-ins, so `go run` and tests work.
package symbian

import (
	"time"
	"unsafe"
)

//go:wasmimport symbian log
func sysLog(p unsafe.Pointer, n uint32)

//go:wasmimport symbian ticks
func sysTicks() uint32

// OnPhone is true in a gosym build (the program runs on the phone or in qembian).
const OnPhone = true

// Log writes msg to the phone's debug log (RDebug). qembian shows it in the serial log; the screen does not.
func Log(msg string) {
	if len(msg) == 0 {
		return
	}
	sysLog(unsafe.Pointer(unsafe.StringData(msg)), uint32(len(msg)))
}

// Ticks returns the phone's millisecond tick counter.
func Ticks() uint32 { return sysTicks() }

// Wakeups is counted by the native backend only (0 here).
func Wakeups() uint32 { return 0 }

// WaitEvent: without the native backend there are no Symbian events; it waits a millisecond or until the deadline.
func WaitEvent(deadline time.Time) {
	d := time.Millisecond
	if !deadline.IsZero() {
		if r := time.Until(deadline); r < d {
			d = r
		}
	}
	if d > 0 {
		time.Sleep(d)
	}
}
