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

// ---- logical channels on the PC (go test): InjectMessage queues a message as a client call would; client memory
// is not there (every Thread call fails with KErrNotSupported), taken requests complete into the channel that
// InjectMessage returns as reasons after the message's own result. ----

type hostMsg struct {
	m   *Message
	ch  uint32
	dev int
}

var (
	hostMsgs    = make(chan hostMsg, 16)
	hostResults = map[uint32]chan int{}
	hostReqs    = map[uint32]chan int{}
)

// InjectMessage queues a message for ServeChannels (PC tests only): channel ch of device dev, message id and
// arguments, info for ECreateMsg. The returned channel gets the message's result, then (for a DoRequest the driver
// took) the request's completion reason.
func InjectMessage(ch uint32, dev, id int, args [3]uint32, info []byte) <-chan int {
	res := make(chan int, 2)
	mu.Lock()
	nextH++
	h := nextH
	hostResults[h] = res
	mu.Unlock()
	hostMsgs <- hostMsg{&Message{Id: id, Arg: args, h: h, in: info}, ch, dev}
	return res
}

var hostPending *hostMsg

func waitMsg() { hm := <-hostMsgs; hostPending = &hm }

func takeMsg() (*Message, uint32, int, bool) {
	if hm := hostPending; hm != nil {
		hostPending = nil
		return hm.m, hm.ch, hm.dev, true
	}
	select {
	case hm := <-hostMsgs:
		return hm.m, hm.ch, hm.dev, true
	default:
		return nil, 0, 0, false
	}
}

func msgComplete(h uint32, result int) {
	mu.Lock()
	res := hostResults[h]
	delete(hostResults, h)
	mu.Unlock()
	if res != nil {
		res <- result
	}
}

func lreqTake(h uint32) uint32 {
	mu.Lock()
	defer mu.Unlock()
	if res := hostResults[h]; res != nil {
		hostReqs[h] = res
		return h
	}
	return 0
}

func lreqComplete(h uint32, reason int) int {
	mu.Lock()
	res := hostReqs[h]
	delete(hostReqs, h)
	mu.Unlock()
	if res == nil {
		return KErrNotFound
	}
	res <- reason
	return KErrNone
}

func clientMem(kind int, h uint32, op int, addr uint32, b []byte, offset, mode int) int {
	return KErrNotSupported
}

// No kernel objects on the PC.
func objOpen(c int, name string) (uint32, int) { return 0, KErrNotSupported }
func objName(obj uint32) string                { return "" }
func objSetName(obj uint32, name string) int   { return KErrNotSupported }
func clientName(kind int, h uint32) string     { return "" }
func propDelete(category, key uint32) int      { return KErrNotSupported }
