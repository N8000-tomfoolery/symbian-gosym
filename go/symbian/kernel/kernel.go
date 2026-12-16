// Package kernel is the Go side of a gosym kernel driver (gosym.toml: kind = "ldd").
//
// The program runs inside the Symbian kernel, in a supervisor thread of its own (runtime/kernel/kglue.cpp).
// Goroutines, channels, timers, maps, the GC and most of the standard library work as in a gosym program; files,
// sockets and the user-side Symbian packages do not (there is no file server or socket server in the kernel).
// User-side programs talk to it through the driver's channel (runtime/kernel/gokern.h: RGoKern::Call); each call
// is a Request here.
//
// Rules: keep the work per request short (clients wait in a critical section until Reply); never use unsafe
// pointers to kernel or hardware addresses you have not checked (a fault stops the phone, not only this program);
// a panic or the end of main ends the driver's Go thread and every later call returns KErrDied.
package kernel

import "time"

// Symbian error codes for Reply.
const (
	KErrNone             = 0
	KErrNotFound         = -1
	KErrGeneral          = -2
	KErrNoMemory         = -4
	KErrNotSupported     = -5
	KErrArgument         = -6
	KErrOverflow         = -9
	KErrDied             = -13
	KErrPermissionDenied = -46
	KErrTimedOut         = -33
	KErrInUse            = -14
	KErrBadHandle        = -8
	KErrNotReady         = -18
)

// A Request is one RGoKern::Call of a user-side client.
type Request struct {
	Func   int    // the client's function number (0 or more)
	In     []byte // the client's input (a copy)
	OutMax int    // the size of the client's output buffer
	HAL    bool   // a HAL function of a group from ServeHAL, not a channel call
	Caps   uint32 // the capabilities Require set for this function, checked in the caller's thread (bit per Capability)
	h      uint32
	done   bool
}

// Next waits for the next call of a client and returns it. Other goroutines run meanwhile.
func Next() *Request {
	for {
		if r := take(); r != nil {
			return r
		}
		waitEvent()
	}
}

// Serve answers calls for ever: h runs in a new goroutine per call. If h returns without Reply, the call gets
// KErrNotSupported.
func Serve(h func(r *Request)) {
	for {
		r := Next()
		go func() {
			defer func() {
				if !r.done {
					r.Reply(KErrNotSupported, nil)
				}
			}()
			h(r)
		}()
	}
}

// Reply completes the call: the client's DoControl returns result and its output descriptor gets out (cut to
// OutMax; then the result is KErrOverflow). Only the first Reply counts.
func (r *Request) Reply(result int, out []byte) {
	if r.done {
		return
	}
	r.done = true
	complete(r.h, out, result)
}

// TickPeriod is the length of one kernel tick.
func TickPeriod() time.Duration { return time.Duration(tickUs()) * time.Microsecond }

// EventKind is a kernel event (TKernelEvent in the kernel's kernel.h). WatchEvents takes these only.
type EventKind int

const (
	EventAddProcess    EventKind = 2  // a process is created (partly constructed)
	EventRemoveProcess EventKind = 4  // a process has ended
	EventAddThread     EventKind = 5  // a thread is created
	EventStartThread   EventKind = 6  // a thread runs for the first time
	EventKillThread    EventKind = 8  // a thread ends (in its own context)
	EventRemoveThread  EventKind = 9  // a thread object is closed
	EventNewChunk      EventKind = 10 // a chunk is created
	EventDeleteChunk   EventKind = 12 // a chunk is deleted
	EventAddLibrary    EventKind = 13 // a DLL is loaded into a process
	EventRemoveLibrary EventKind = 14 // a DLL is unloaded
)

var eventNames = map[EventKind]string{
	EventAddProcess: "add-process", EventRemoveProcess: "remove-process", EventAddThread: "add-thread",
	EventStartThread: "start-thread", EventKillThread: "kill-thread", EventRemoveThread: "remove-thread",
	EventNewChunk: "new-chunk", EventDeleteChunk: "delete-chunk", EventAddLibrary: "add-library",
	EventRemoveLibrary: "remove-library",
}

func (k EventKind) String() string {
	if s, ok := eventNames[k]; ok {
		return s
	}
	return "event-" + itoa(int(k))
}

// An Event is one kernel event: its kind, the tick count when it happened and the full name of the object
// (thread "process[uid]0001::Main", process, chunk or library).
type Event struct {
	Kind  EventKind
	Ticks uint32
	Name  string
	Lost  uint32 // events dropped so far because the ring of 64 was full
}

// WatchEvents starts delivering the given kernel events to NextEvent (a DKernelEventHandler in the driver). The
// handler stays for the life of the driver; another call changes the set (none: stops delivery).
func WatchEvents(kinds ...EventKind) error {
	var mask uint32
	for _, k := range kinds {
		if k < 0 || k >= 32 {
			return Error(KErrArgument)
		}
		mask |= 1 << uint(k)
	}
	if r := watch(mask); r != KErrNone {
		return Error(r)
	}
	return nil
}

// NextEvent waits for the next kernel event of WatchEvents. Other goroutines run meanwhile.
func NextEvent() Event {
	for {
		if e, ok := takeEvent(); ok {
			return e
		}
		waitKernelEvent()
	}
}

// Error is a Symbian error code.
type Error int

func (e Error) Error() string { return "symbian error " + itoa(int(e)) }

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [12]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// Capability is a Symbian platform security capability (TCapability).
type Capability int

const (
	CapTCB Capability = iota
	CapCommDD
	CapPowerMgmt
	CapMultimediaDD
	CapReadDeviceData
	CapWriteDeviceData
	CapDRM
	CapTrustedUI
	CapProtServ
	CapDiskAdmin
	CapNetworkControl
	CapAllFiles
	CapSwEvent
	CapNetworkServices
	CapLocalServices
	CapReadUserData
	CapWriteUserData
	CapLocation
	CapSurroundingsDD
	CapUserEnvironment
)

// HasCapability reports whether c was among the capabilities that Require set for this call (the caller has them:
// the driver checked them in the caller's thread before Go got the call).
func (r *Request) HasCapability(c Capability) bool {
	return c >= 0 && c < 32 && r.Caps&(1<<uint(c)) != 0
}

// Read copies n bytes of kernel-visible memory at addr (ROM, kernel data, the current process). An address that is
// not mapped gives an error instead of a fault.
func Read(addr uint32, n int) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	b := make([]byte, n)
	if r := safeRead(addr, b); r != n {
		return nil, Error(r)
	}
	return b, nil
}

// PatchROM replaces bytes of the XIP ROM for every process, through RAM shadow pages (Epoc::AllocShadowPage,
// CopyToShadowMemory). If old is not nil, the ROM must hold exactly old at addr first (KErrNotFound otherwise), so a
// patch made for other firmware does not land. The patch lasts until RestoreROM or a restart.
func PatchROM(addr uint32, old, new []byte) error {
	if len(new) == 0 || (old != nil && len(old) != len(new)) {
		return Error(KErrArgument)
	}
	if old != nil {
		cur, err := Read(addr, len(old))
		if err != nil {
			return err
		}
		if string(cur) != string(old) {
			return Error(KErrNotFound)
		}
	}
	if r := romPatch(addr, new); r != KErrNone {
		return Error(r)
	}
	return nil
}

// RestoreROM drops the shadow page that holds addr: the whole page is the ROM's again (all patches in it end).
func RestoreROM(addr uint32) error {
	if r := romRestore(addr); r != KErrNone {
		return Error(r)
	}
	return nil
}

// ServeHAL sends the HAL functions of group (UserSvr::HalFunction(group, function, a1, a2), with the descriptor
// contract of a channel call) to Next and Serve as requests with HAL set. Groups the kernel or the variant uses
// give an error (KErrInUse); the kernel refuses 0, 1, 3 and 32 or more.
func ServeHAL(group int) error {
	if r := halRegister(group); r != KErrNone {
		return Error(r)
	}
	return nil
}

// Require makes channel function fn (0..63) need the given capabilities: the driver checks them in the caller's
// thread, and a caller without them gets KErrPermissionDenied (with the kernel's PlatSec diagnostic) without Go seeing
// the call. Any process can open the channel, so give every function that changes the system a Require.
func Require(fn int, caps ...Capability) error { return require(0, fn, caps) }

// RequireHAL is Require for the functions of the ServeHAL group.
func RequireHAL(fn int, caps ...Capability) error { return require(1, fn, caps) }

func require(source, fn int, caps []Capability) error {
	var mask uint32
	for _, c := range caps {
		if c < 0 || c > CapUserEnvironment {
			return Error(KErrArgument)
		}
		mask |= 1 << uint(c)
	}
	if r := setRequired(source, fn, mask); r != KErrNone {
		return Error(r)
	}
	return nil
}

// WriteKernel replaces old with new in kernel RAM at addr (kernel data, the super page; not the ROM: PatchROM). The
// old bytes must be there (KErrNotFound otherwise); an unmapped address gives KErrArgument, not a fault.
func WriteKernel(addr uint32, old, new []byte) error {
	if len(new) == 0 || len(old) != len(new) {
		return Error(KErrArgument)
	}
	if r := kernelWrite(addr, old, new); r != KErrNone {
		return Error(r)
	}
	return nil
}

// ROM returns the XIP ROM's address range (TRomHeader iRomBase, iRomSize).
func ROM() (base, size uint32) { return romRange() }

// SuperPage returns the address of the kernel's super page.
func SuperPage() uint32 { return superPage() }

// Write replaces old with new at addr: through shadow pages in the XIP ROM (PatchROM), else in kernel RAM
// (WriteKernel). The range must not cross the ROM's end.
func Write(addr uint32, old, new []byte) error {
	base, size := ROM()
	if addr >= base && addr-base < size {
		if uint64(addr)+uint64(len(new)) > uint64(base)+uint64(size) {
			return Error(KErrArgument)
		}
		return PatchROM(addr, old, new)
	}
	return WriteKernel(addr, old, new)
}
