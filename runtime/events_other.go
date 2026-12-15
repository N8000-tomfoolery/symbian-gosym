//go:build !gosym_native

// gosym: stand-ins of events_gosym.go for builds without the native backend (the scheduler patch calls them).

package runtime

var gosymEventWaiters int

func gosymIdle(us int64) {}
func gosymPoll()         {}
