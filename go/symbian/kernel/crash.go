package kernel

import "encoding/binary"

// Crash is a user-mode exception (the KERN-EXEC 3 kind of crash) of some thread, recorded in that thread before
// the kernel panicked it (WatchCrashes).
type Crash struct {
	Thread   string     // full name: process[uid]instance::thread
	Ticks    uint32     // kernel tick count
	Exc      int        // 0 prefetch abort, 1 data abort, 2 undefined instruction
	Fault    uint32     // fault address (aborts)
	FSR      uint32     // fault status
	Regs     [17]uint32 // r0..r12, sp, lr, pc, cpsr
	CodeBase uint32     // the code segment that holds the pc (0: none)
	CodeSize uint32
	CodeAt   uint32   // address of Code: pc - 8, word aligned
	Code     []byte   // the instructions around the pc (as far as readable)
	Stack    []uint32 // the top of the user stack from sp (as far as readable, at most 64 words)
	Lost     uint32   // reports dropped so far because the ring of 8 was full
}

// WatchCrashes starts (or stops) crash reports: from now on every user-mode exception of every process (except
// one under DebugAttach) is recorded for NextCrash, then handled by the kernel as usual.
func WatchCrashes(on bool) error {
	if r := crashWatch(on); r != KErrNone {
		return Error(r)
	}
	return nil
}

// PollCrash returns a new crash report, if there is one.
func PollCrash() (Crash, bool) {
	b, lost := crashNext()
	if b == nil {
		return Crash{}, false
	}
	return decodeCrash(b, lost), true
}

// NextCrash waits for the next crash report. Other goroutines run meanwhile.
func NextCrash() Crash {
	for {
		if c, ok := PollCrash(); ok {
			return c
		}
		waitKernelEvent()
	}
}

// crashFixed is the size of the fixed part of the kernel's record (kglue.cpp TCrash up to iName).
const crashFixed = 376

func decodeCrash(b []byte, lost uint32) Crash {
	le := binary.LittleEndian
	u := func(off int) uint32 { return le.Uint32(b[off:]) }
	c := Crash{Ticks: u(0), Exc: int(int32(u(4))), Fault: u(8), FSR: u(12), CodeBase: u(84), CodeSize: u(88),
		CodeAt: u(92), Lost: lost}
	for i := range c.Regs {
		c.Regs[i] = u(16 + 4*i)
	}
	if n := int(u(112)); n > 0 && n <= 16 {
		c.Code = append([]byte(nil), b[96:96+n]...)
	}
	if n := int(u(116)); n > 0 && n <= 256 {
		for i := 0; i < n/4; i++ {
			c.Stack = append(c.Stack, u(120+4*i))
		}
	}
	c.Thread = string(b[crashFixed:])
	return c
}

// Bytes encodes the report for a client (ParseCrash): the kernel's fixed layout, the lost count, the thread name.
func (c Crash) Bytes() []byte {
	le := binary.LittleEndian
	b := make([]byte, crashFixed+4, crashFixed+4+len(c.Thread))
	p := func(off int, v uint32) { le.PutUint32(b[off:], v) }
	p(0, c.Ticks)
	p(4, uint32(int32(c.Exc)))
	p(8, c.Fault)
	p(12, c.FSR)
	for i, v := range c.Regs {
		p(16+4*i, v)
	}
	p(84, c.CodeBase)
	p(88, c.CodeSize)
	p(92, c.CodeAt)
	copy(b[96:112], c.Code)
	p(112, uint32(len(c.Code)))
	p(116, uint32(4*len(c.Stack)))
	for i, v := range c.Stack {
		if i < 64 {
			p(120+4*i, v)
		}
	}
	p(crashFixed, c.Lost)
	return append(b, c.Thread...)
}

// ParseCrash decodes a report made by Bytes.
func ParseCrash(b []byte) (Crash, error) {
	if len(b) < crashFixed+4 {
		return Crash{}, Error(KErrArgument)
	}
	lost := binary.LittleEndian.Uint32(b[crashFixed:])
	rec := append(append([]byte(nil), b[:crashFixed]...), b[crashFixed+4:]...)
	return decodeCrash(rec, lost), nil
}
