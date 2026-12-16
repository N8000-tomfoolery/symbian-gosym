// gokern: a Go program inside the Symbian kernel, as a logical device driver (gosym.toml kind = "ldd").
// It answers the calls of client/ (functions below) and checks goroutines, timers, maps and the GC on the way.
package main

import (
	"crypto/sha256"
	"fmt"
	"runtime"
	"strings"
	"time"

	"gosym/symbian/kernel"
)

// Function numbers of the client's calls.
const (
	fnEcho   = 0 // input in upper case
	fnSHA256 = 1 // SHA-256 of the input
	fnInfo   = 2 // text: ticks, free RAM, Go heap, goroutines, wakeups
	fnSleep  = 3 // sleeps the number of milliseconds in the input (decimal), then replies: goroutines overlap
	fnGC     = 4 // allocates and drops a few MB, runs the GC, replies with the heap before and after
	fnFib    = 5 // fib(n) in 4 goroutines, results over a channel
	fnPanic  = 6 // panics: the Go thread ends, every later call returns KErrDied
	fnWatch  = 7 // starts watching process and thread events (a DKernelEventHandler); each one is logged
	fnEvents = 8 // text: the last events seen
)

var (
	calls  = map[int]int{}
	events []kernel.Event // the last 32
)

// watchEvents logs each kernel event and keeps the last 32 (one goroutine: the handler goroutines only read).
func watchEvents() {
	for {
		e := kernel.NextEvent()
		kernel.Log(fmt.Sprintf("event %v %s (tick %d, lost %d)", e.Kind, e.Name, e.Ticks, e.Lost))
		if len(events) == 32 {
			events = events[1:]
		}
		events = append(events, e)
	}
}

var watching bool

func main() {
	kernel.Log(fmt.Sprintf("hello from Go in the kernel (%s, tick %v)", runtime.Version(), kernel.TickPeriod()))
	go heartbeat()
	kernel.Serve(handle)
}

func heartbeat() {
	for i := 1; i <= 3; i++ {
		time.Sleep(2 * time.Second)
		kernel.Log(fmt.Sprintf("heartbeat %d, %d calls", i, total()))
	}
}

func total() int {
	n := 0
	for _, c := range calls {
		n += c
	}
	return n
}

func handle(r *kernel.Request) {
	calls[r.Func]++
	switch r.Func {
	case fnEcho:
		r.Reply(kernel.KErrNone, []byte(strings.ToUpper(string(r.In))))
	case fnSHA256:
		s := sha256.Sum256(r.In)
		r.Reply(kernel.KErrNone, s[:])
	case fnInfo:
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		r.Reply(kernel.KErrNone, []byte(fmt.Sprintf("ticks=%d free_ram_kb=%d heap_alloc=%d heap_sys=%d goroutines=%d wakeups=%d calls=%v",
			kernel.Ticks(), kernel.FreeRAM()/1024, m.HeapAlloc, m.HeapSys, runtime.NumGoroutine(), kernel.Wakeups(), calls)))
	case fnSleep:
		var ms int
		fmt.Sscan(string(r.In), &ms)
		t := time.Now()
		time.Sleep(time.Duration(ms) * time.Millisecond)
		r.Reply(kernel.KErrNone, []byte(fmt.Sprintf("slept %d ms", time.Since(t).Milliseconds())))
	case fnGC:
		var before, after runtime.MemStats
		var keep [][]byte
		for i := 0; i < 64; i++ {
			keep = append(keep, make([]byte, 16*1024))
		}
		keep = nil
		runtime.ReadMemStats(&before)
		runtime.GC()
		runtime.ReadMemStats(&after)
		r.Reply(kernel.KErrNone, []byte(fmt.Sprintf("gc: heap_alloc %d -> %d", before.HeapAlloc, after.HeapAlloc)))
	case fnFib:
		ch := make(chan [2]int)
		for _, n := range []int{20, 21, 22, 23} {
			go func(n int) { ch <- [2]int{n, fib(n)} }(n)
		}
		res := map[int]int{}
		for i := 0; i < 4; i++ {
			v := <-ch
			res[v[0]] = v[1]
		}
		r.Reply(kernel.KErrNone, []byte(fmt.Sprint(res)))
	case fnWatch:
		if err := kernel.WatchEvents(kernel.EventAddProcess, kernel.EventRemoveProcess, kernel.EventStartThread, kernel.EventKillThread); err != nil {
			r.Reply(int(err.(kernel.Error)), nil)
			return
		}
		if !watching {
			watching = true
			go watchEvents()
		}
		r.Reply(kernel.KErrNone, nil)
	case fnEvents:
		var b strings.Builder
		for _, e := range events {
			fmt.Fprintf(&b, "%v %s\n", e.Kind, e.Name)
		}
		r.Reply(kernel.KErrNone, []byte(b.String()))
	case fnPanic:
		var m map[string]int
		m["boom"] = 1 // nil map write: a Go panic, not a kernel fault
	default:
		r.Reply(kernel.KErrNotSupported, nil)
	}
}

func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}
