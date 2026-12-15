//go:build !wasip1 && !gosym_native

package symbian

import (
	"fmt"
	"os"
	"time"
)

// OnPhone is false outside a gosym build.
const OnPhone = false

var start = time.Now()

// Log writes msg to stderr (on the phone: the debug log).
func Log(msg string) { fmt.Fprintln(os.Stderr, "[symbian.Log]", msg) }

// Ticks returns milliseconds since program start (on the phone: the tick counter).
func Ticks() uint32 { return uint32(time.Since(start).Milliseconds()) }

// Wakeups is counted by the native backend only (0 here).
func Wakeups() uint32 { return 0 }
