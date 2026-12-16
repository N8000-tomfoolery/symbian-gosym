package kernel

// Handle arguments and a run-mode debugger for one user process (kglue.cpp, "debugging").

// ObjectType of a handle argument (HandleArgs).
type ObjectType int

const (
	ThreadHandle  ObjectType = 1 // a thread handle of the caller (1 + EThread)
	ProcessHandle ObjectType = 2 // a process handle of the caller (1 + EProcess)
)

// HandleArgs makes the leading input words of channel function fn (0..63) handles of the caller, of the given
// types (at most 4). The caller's thread turns each into an opened kernel object and puts the object's address in
// its place (a bad handle: KErrBadHandle, Go never sees the call). Go must give each object back with Release.
func HandleArgs(fn int, types ...ObjectType) error {
	if len(types) > 4 {
		return Error(KErrArgument)
	}
	b := make([]byte, 4)
	for i, t := range types {
		b[i] = byte(t)
	}
	if r := handleArgs(0, fn, b[:len(types)]); r != KErrNone {
		return Error(r)
	}
	return nil
}

// Release gives back an object from a handle argument.
func Release(obj uint32) { release(obj) }

// DebugStop is a thread of the attached process that took an exception and waits in the kernel.
type DebugStop struct {
	Token uint32     // identifies the stop (and the parked thread)
	Regs  [17]uint32 // r0..r12, sp, lr, pc, cpsr (user mode); pc is the faulting instruction
	Exc   int        // 0 prefetch abort, 1 data abort, 2 undefined instruction (a breakpoint)
	Fault uint32     // fault address (aborts)
}

// DebugAttach attaches to a process: thread and process are objects from handle arguments (the references pass to
// the debugger). From now on every exception of a thread of that process stops the thread (PollDebugStop).
func DebugAttach(thread, process uint32) error {
	if r := dbgAttach(thread, process); r != KErrNone {
		return Error(r)
	}
	return nil
}

// DebugDetach lets every stopped thread go on (with its registers as they are) and ends the attachment. Remove the
// breakpoints first.
func DebugDetach() { dbgDetach() }

// PollDebugStop returns a new stop, if there is one.
func PollDebugStop() (DebugStop, bool) { return dbgNextStop() }

// WaitDebugStop waits for the next stop. Other goroutines run meanwhile.
func WaitDebugStop() DebugStop {
	for {
		if s, ok := dbgNextStop(); ok {
			return s
		}
		waitKernelEvent()
	}
}

// SetRegs changes the registers the thread will go on with (only flags and the Thumb bit of cpsr).
func (s DebugStop) SetRegs(regs [17]uint32) error {
	if r := dbgSetRegs(s.Token, regs); r != KErrNone {
		return Error(r)
	}
	return nil
}

// Resume lets the thread go on: with pass, the exception goes to the kernel's normal handling (usually a panic of
// the thread); without, the thread runs on at its pc.
func (s DebugStop) Resume(pass bool) error {
	if r := dbgResume(s.Token, pass); r != KErrNone {
		return Error(r)
	}
	return nil
}

// DebugRead reads memory of the attached process.
func DebugRead(addr uint32, n int) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	b := make([]byte, n)
	if r := dbgRead(addr, b); r != KErrNone {
		return nil, Error(r)
	}
	return b, nil
}

// DebugWrite writes memory of the attached process (data; code goes through DebugBreak).
func DebugWrite(addr uint32, b []byte) error {
	if len(b) == 0 {
		return nil
	}
	if r := dbgWrite(addr, b); r != KErrNone {
		return Error(r)
	}
	return nil
}

// DebugBreak writes a breakpoint instruction (size 2: Thumb, 4: ARM) at addr through the kernel's code modifier.
// It is global: every process that runs this code stops there, and only the attached process's threads are caught
// (others get the exception: a panic). Put breakpoints only in code that only the attached process runs.
func DebugBreak(addr uint32, size int, value uint32) error {
	if r := dbgBreak(addr, size, value); r != KErrNone {
		return Error(r)
	}
	return nil
}

// DebugUnbreak puts the original code back at addr.
func DebugUnbreak(addr uint32) error {
	if r := dbgUnbreak(addr); r != KErrNone {
		return Error(r)
	}
	return nil
}
