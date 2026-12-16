//go:build !gosym_kernel

package kernel

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// InKernel is false outside a gosym kernel driver build. On the PC, Log prints to stderr and Next waits for
// requests that a test queues with Inject (gosym host, go test).
const InKernel = false

var (
	start    = time.Now()
	injected = make(chan *Request, 16)
	mu       sync.Mutex
	replies  = map[uint32]hostCall{}
	nextH    uint32
	pending  *Request
)

type hostCall struct {
	ch     chan Reply
	outMax int
}

// Reply is what an injected Request got (PC tests only).
type Reply struct {
	Result int
	Out    []byte
}

func Log(msg string)  { fmt.Fprintln(os.Stderr, "[kernel.Log]", msg) }
func Ticks() uint32   { return uint32(time.Since(start).Milliseconds()) }
func FreeRAM() int    { return 0 }
func Wakeups() uint32 { return 0 }
func tickUs() int     { return 1000 }

func take() *Request {
	r := pending
	pending = nil
	return r
}

func waitEvent() { pending = <-injected }

// Inject queues a request as a client call would (PC tests only) and returns the channel that gets its reply.
func Inject(fn int, in []byte, outMax int) <-chan Reply {
	ch := make(chan Reply, 1)
	mu.Lock()
	nextH++
	h := nextH
	replies[h] = hostCall{ch, outMax}
	mu.Unlock()
	injected <- &Request{Func: fn, In: append([]byte(nil), in...), OutMax: outMax, h: h}
	return ch
}

func complete(h uint32, out []byte, result int) {
	mu.Lock()
	c, ok := replies[h]
	delete(replies, h)
	mu.Unlock()
	if !ok {
		return
	}
	if len(out) > c.outMax { // as the driver does: cut to the client's buffer
		out = out[:c.outMax]
		if result == KErrNone {
			result = KErrOverflow
		}
	}
	c.ch <- Reply{Result: result, Out: append([]byte(nil), out...)}
}

// On the PC there are no kernel events: WatchEvents fails and NextEvent blocks for ever.
func watch(mask uint32) int    { return KErrNotSupported }
func takeEvent() (Event, bool) { return Event{}, false }

func waitKernelEvent() { select {} }

// On the PC there is no kernel: no HAL, no kernel memory, no ROM.
func halRegister(group int) int          { return KErrNotSupported }
func safeRead(addr uint32, b []byte) int { return KErrNotSupported }
func romPatch(addr uint32, b []byte) int { return KErrNotSupported }
func romRestore(addr uint32) int         { return KErrNotSupported }

// On the PC the requirement is kept but not enforced (Inject has no caller).
func setRequired(source, fn int, mask uint32) int {
	if fn < 0 || fn >= 64 {
		return KErrArgument
	}
	return KErrNone
}

func kernelWrite(addr uint32, old, new []byte) int { return KErrNotSupported }
func romRange() (uint32, uint32)                   { return 0, 0 }
func superPage() uint32                            { return 0 }

// No kernel debugging on the PC.
func handleArgs(source, fn int, types []byte) int      { return KErrNotSupported }
func release(obj uint32)                               {}
func dbgAttach(thread, process uint32) int             { return KErrNotSupported }
func dbgDetach()                                       {}
func dbgNextStop() (DebugStop, bool)                   { return DebugStop{}, false }
func dbgSetRegs(tok uint32, regs [17]uint32) int       { return KErrNotSupported }
func dbgResume(tok uint32, pass bool) int              { return KErrNotSupported }
func dbgRead(addr uint32, b []byte) int                { return KErrNotSupported }
func dbgWrite(addr uint32, b []byte) int               { return KErrNotSupported }
func dbgBreak(addr uint32, size int, value uint32) int { return KErrNotSupported }
func dbgUnbreak(addr uint32) int                       { return KErrNotSupported }

func crashWatch(on bool) int      { return KErrNotSupported }
func crashNext() ([]byte, uint32) { return nil, 0 }

func traceStart(mask uint32, words int) int         { return KErrNotSupported }
func traceRead(buf []uint32) int                    { return 0 }
func traceStop()                                    {}
func traceStatus() (uint32, uint32, uint32, uint32) { return 0, 0, 0, 0 }

func profStart(period, samples int) int    { return KErrNotSupported }
func profRead(buf []uint32) int            { return 0 }
func profStop()                            {}
func profStatus() (uint32, uint32, uint32) { return 0, 0, 0 }
