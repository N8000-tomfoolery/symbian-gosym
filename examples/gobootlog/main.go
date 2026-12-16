// gobootlog: a Go kernel extension (gosym.toml kind = "kext") that records the boot: every process start and end and
// every thread start from the moment the kernel starts it, with the tick count. A client reads the timeline.
package main

import (
	"fmt"
	"strings"

	"gosym/symbian/kernel"
)

const (
	fnTimeline = 0 // text: one line per event, "tick kind name" (cut to the client's buffer)
	fnSummary  = 1 // text: start tick, number of events per kind, events lost
	maxEvents  = 600
)

var (
	startTick uint32
	timeline  []kernel.Event
	counts    = map[kernel.EventKind]int{}
	dropped   int // events after maxEvents
)

func main() {
	startTick = kernel.Ticks()
	kernel.Log(fmt.Sprintf("boot log started at tick %d", startTick))
	if err := kernel.WatchEvents(kernel.EventAddProcess, kernel.EventRemoveProcess, kernel.EventStartThread,
		kernel.EventKillThread); err != nil {
		kernel.Log(fmt.Sprintf("WatchEvents: %v", err))
	}
	go record()
	kernel.Serve(handle)
}

func record() {
	for {
		e := kernel.NextEvent()
		counts[e.Kind]++
		if len(timeline) < maxEvents {
			timeline = append(timeline, e)
		} else {
			dropped++
		}
		if e.Kind == kernel.EventAddProcess {
			kernel.Log(fmt.Sprintf("tick %d: process %s", e.Ticks, e.Name))
		}
	}
}

func handle(r *kernel.Request) {
	switch r.Func {
	case fnTimeline:
		var b strings.Builder
		for _, e := range timeline {
			fmt.Fprintf(&b, "%d %v %s\n", e.Ticks, e.Kind, e.Name)
		}
		out := b.String()
		if len(out) > r.OutMax {
			out = out[:r.OutMax]
		}
		r.Reply(kernel.KErrNone, []byte(out))
	case fnSummary:
		lost := uint32(0)
		if len(timeline) > 0 {
			lost = timeline[len(timeline)-1].Lost
		}
		r.Reply(kernel.KErrNone, []byte(fmt.Sprintf("started at tick %d, now %d; events %v; kept %d, dropped %d, lost in the ring %d",
			startTick, kernel.Ticks(), counts, len(timeline), dropped, lost)))
	default:
		r.Reply(kernel.KErrNotSupported, nil)
	}
}
