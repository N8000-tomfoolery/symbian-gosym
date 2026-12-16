// godbg.ldd: the kernel driver of godbg (a run-mode debugger, gosym/symbian/kernel Debug*). Functions (little-endian
// words), all for callers with AllFiles:
//
//	0 attach:  thread handle, process handle (of the caller: kernel.HandleArgs)
//	1 detach:  removes every breakpoint, lets every stopped thread go on
//	2 poll:    -> token, exception code, fault address, 17 registers (r0..r12, sp, lr, pc, cpsr); KErrNotFound if none
//	3 setregs: token, 17 registers
//	4 resume:  token, pass (0: go on at pc; 1: the kernel's normal handling of the exception)
//	5 read:    addr, n -> n bytes of the process's memory (n <= 32768)
//	6 write:   addr, bytes
//	7 break:   addr, size (2 Thumb, 4 ARM), value
//	8 unbreak: addr
package main

import (
	"encoding/binary"
	"fmt"

	"gosym/symbian/kernel"
)

const (
	fnAttach = iota
	fnDetach
	fnPoll
	fnSetRegs
	fnResume
	fnRead
	fnWrite
	fnBreak
	fnUnbreak
	fnCount
)

var (
	attached bool
	breaks   = map[uint32]bool{}
	stops    = map[uint32]kernel.DebugStop{} // reported, not resumed
)

func main() {
	for fn := 0; fn < fnCount; fn++ {
		kernel.Require(fn, kernel.CapAllFiles) // another process's memory and threads: everything
	}
	kernel.HandleArgs(fnAttach, kernel.ThreadHandle, kernel.ProcessHandle)
	kernel.Serve(handle)
}

func detach() {
	for a := range breaks {
		kernel.DebugUnbreak(a)
	}
	breaks = map[uint32]bool{}
	stops = map[uint32]kernel.DebugStop{}
	kernel.DebugDetach()
	attached = false
}

func handle(r *kernel.Request) {
	le := binary.LittleEndian
	in := r.In
	need := func(n int) bool {
		if len(in) < n {
			r.Reply(kernel.KErrArgument, nil)
			return false
		}
		return true
	}
	switch r.Func {
	case fnAttach:
		th, pr := le.Uint32(in), le.Uint32(in[4:])
		if attached {
			kernel.Release(th)
			kernel.Release(pr)
			r.Reply(kernel.KErrInUse, nil)
			return
		}
		if err := kernel.DebugAttach(th, pr); err != nil {
			kernel.Release(th)
			kernel.Release(pr)
			r.Reply(code(err), nil)
			return
		}
		attached = true
		kernel.Log("attached")
		r.Reply(kernel.KErrNone, nil)
	case fnDetach:
		if attached {
			detach()
			kernel.Log("detached")
		}
		r.Reply(kernel.KErrNone, nil)
	case fnPoll:
		s, ok := kernel.PollDebugStop()
		if !ok {
			r.Reply(kernel.KErrNotFound, nil)
			return
		}
		stops[s.Token] = s
		out := make([]byte, 12+17*4)
		le.PutUint32(out, s.Token)
		le.PutUint32(out[4:], uint32(s.Exc))
		le.PutUint32(out[8:], s.Fault)
		for i, v := range s.Regs {
			le.PutUint32(out[12+4*i:], v)
		}
		r.Reply(kernel.KErrNone, out)
	case fnSetRegs:
		if !need(4 + 17*4) {
			return
		}
		s, ok := stops[le.Uint32(in)]
		if !ok {
			r.Reply(kernel.KErrNotFound, nil)
			return
		}
		var regs [17]uint32
		for i := range regs {
			regs[i] = le.Uint32(in[4+4*i:])
		}
		r.Reply(code(s.SetRegs(regs)), nil)
	case fnResume:
		if !need(8) {
			return
		}
		s, ok := stops[le.Uint32(in)]
		if !ok {
			r.Reply(kernel.KErrNotFound, nil)
			return
		}
		delete(stops, s.Token)
		r.Reply(code(s.Resume(le.Uint32(in[4:]) != 0)), nil)
	case fnRead:
		if !need(8) {
			return
		}
		n := int(le.Uint32(in[4:]))
		if n > 32768 {
			r.Reply(kernel.KErrArgument, nil)
			return
		}
		b, err := kernel.DebugRead(le.Uint32(in), n)
		r.Reply(code(err), b)
	case fnWrite:
		if !need(5) {
			return
		}
		r.Reply(code(kernel.DebugWrite(le.Uint32(in), in[4:])), nil)
	case fnBreak:
		if !need(12) {
			return
		}
		a := le.Uint32(in)
		err := kernel.DebugBreak(a, int(le.Uint32(in[4:])), le.Uint32(in[8:]))
		if err == nil {
			breaks[a] = true
		}
		kernel.Log(fmt.Sprintf("break %#x: %v", a, err))
		r.Reply(code(err), nil)
	case fnUnbreak:
		if !need(4) {
			return
		}
		a := le.Uint32(in)
		delete(breaks, a)
		r.Reply(code(kernel.DebugUnbreak(a)), nil)
	default:
		r.Reply(kernel.KErrNotSupported, nil)
	}
}

func code(err error) int {
	if err == nil {
		return kernel.KErrNone
	}
	if e, ok := err.(kernel.Error); ok {
		return int(e)
	}
	return kernel.KErrGeneral
}
