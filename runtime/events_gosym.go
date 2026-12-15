//go:build gosym_native

// gosym: waiting for Symbian events without polling (copied into TinyGo's runtime by tinygo-patches.sh, patch 7).
//
// A goroutine that waits for a Symbian request (a socket, an IPC call, a property, the UI) takes the current event
// channel (gosymEventChan, through gosym/symbian/internal/sys.WaitEvent) and blocks on it. When no goroutine can
// run, the scheduler calls gosymIdle instead of sleeping: gs_idle_wait (runtime/symrt.cpp) blocks on the thread's
// request semaphore until a request completes, another thread wakes it, or the next timer is due. On an event the
// channel is closed: every waiting goroutine runs, polls its own request again and waits again if it is not done.
// While goroutines run, the scheduler looks for pending signals between task switches (gosymPoll).

package runtime

//export gs_idle_wait
func gsIdleWait(us int64) int32

//export gs_events_pending
func gsEventsPending() int32

var (
	gosymEventCh      chan struct{}
	gosymEventWaiters int // goroutines between gosymEventChan and gosymEventDone
)

// gosymEventChan returns the channel that is closed at the next event. The caller blocks on it (also with a timer
// for a deadline) and then calls gosymEventDone.
func gosymEventChan() chan struct{} {
	if gosymEventCh == nil {
		gosymEventCh = make(chan struct{})
	}
	gosymEventWaiters++
	return gosymEventCh
}

func gosymEventDone() { gosymEventWaiters-- }

func gosymWake() {
	if gosymEventCh != nil {
		close(gosymEventCh)
		gosymEventCh = nil
	}
}

// gosymIdle waits for an event: us < 0 without a time limit, else at most us microseconds.
func gosymIdle(us int64) {
	if gsIdleWait(us) != 0 {
		gosymWake()
	}
}

// gosymPoll takes the signals that are already there (between task switches, without blocking).
func gosymPoll() {
	if gosymEventWaiters > 0 && gsEventsPending() != 0 {
		gosymIdle(0)
	}
}
