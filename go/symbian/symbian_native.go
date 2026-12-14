//go:build gosym_native

package symbian

// The native backend (compiler = "tinygo-native") calls these C functions of runtime/e32glue.cpp.
// symbian_native.c has weak stand-ins only so that TinyGo's own check link succeeds.

/*
void gs_log(const void *p, unsigned int n);
unsigned int gs_ticks_ms(void);
*/
import "C"

import "unsafe"

// OnPhone is true in a gosym build (the program runs on the phone or in qembian).
const OnPhone = true

// Log writes msg to the phone's debug log (RDebug). qembian shows it in the serial log; the screen does not.
func Log(msg string) {
	if len(msg) == 0 {
		return
	}
	C.gs_log(unsafe.Pointer(unsafe.StringData(msg)), C.uint(len(msg)))
}

// Ticks returns the phone's millisecond tick counter.
func Ticks() uint32 { return uint32(C.gs_ticks_ms()) }
