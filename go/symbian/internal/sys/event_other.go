//go:build !gosym_native

package sys

import "time"

// Wake: without the native backend WaitEvent returns by itself within a millisecond; nothing to do.
func Wake() {}

// WaitEvent: without the native backend there are no Symbian events; it waits a millisecond (or until the deadline
// or done).
func WaitEvent(deadline time.Time, done <-chan struct{}) {
	d := time.Millisecond
	if !deadline.IsZero() {
		if r := time.Until(deadline); r < d {
			d = r
		}
	}
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	select {
	case <-t.C:
	case <-done:
	}
	t.Stop()
}
