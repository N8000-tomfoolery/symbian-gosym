// gocrash.ldd: the kernel driver of gocrash. Function 0: the oldest report not taken yet (kernel.Crash.Bytes), or
// KErrNotFound. Needs ReadDeviceData: a report holds another process's registers and stack.
package main

import (
	"fmt"

	"gosym/symbian/kernel"
)

const maxQueue = 32

var queue []kernel.Crash

func main() {
	kernel.Require(0, kernel.CapReadDeviceData)
	if err := kernel.WatchCrashes(true); err != nil {
		kernel.Log(fmt.Sprintf("WatchCrashes: %v", err))
	}
	go collect()
	kernel.Serve(handle)
}

func collect() {
	for {
		c := kernel.NextCrash()
		kernel.Log(fmt.Sprintf("crash: %s exc %d pc %#x fault %#x", c.Thread, c.Exc, c.Regs[15], c.Fault))
		if len(queue) == maxQueue {
			queue = queue[1:]
		}
		queue = append(queue, c)
	}
}

func handle(r *kernel.Request) {
	if r.Func != 0 {
		r.Reply(kernel.KErrNotSupported, nil)
		return
	}
	if len(queue) == 0 {
		r.Reply(kernel.KErrNotFound, nil)
		return
	}
	c := queue[0]
	queue = queue[1:]
	r.Reply(kernel.KErrNone, c.Bytes())
}
