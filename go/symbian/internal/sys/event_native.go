//go:build gosym_native

package sys

import (
	"time"
	_ "unsafe" // go:linkname
)

//go:linkname eventChan runtime.gosymEventChan
func eventChan() chan struct{}

//go:linkname eventDone runtime.gosymEventDone
func eventDone()

// Wake lets every goroutine in WaitEvent run and poll its request again, without a Symbian event. For a request
// whose completion signal gosym took itself (a cancelled socket operation: the socket is then gone), so that its
// waiter learns about it. Call it from the Go thread.
//
//go:linkname Wake runtime.gosymWake
func Wake()

// WaitEvent blocks the goroutine until the next Symbian event of this program (any request completed, or another
// thread of the program signalled it), the deadline (zero: none), or done is closed (nil: never). Other goroutines
// run meanwhile; when none can run, the thread sleeps in the kernel until the event (TinyGo patch 7,
// runtime/events_gosym.go). The caller polls its own request after it returns: the event may be another one.
func WaitEvent(deadline time.Time, done <-chan struct{}) {
	ch := eventChan()
	defer eventDone()
	if deadline.IsZero() {
		select {
		case <-ch:
		case <-done:
		}
		return
	}
	d := time.Until(deadline)
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	select {
	case <-ch:
	case <-done:
	case <-t.C:
	}
	t.Stop()
}
