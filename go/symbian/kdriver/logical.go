package kdriver

// Any driver's channel: LogicalChannel is RBusLogicalChannel for Go programs (DoCreate, DoControl, DoRequest,
// DoCancel, Close), for gosym drivers with kchannel = "logical" and for the phone's own drivers alike. Arguments are
// the words the driver gets as a1 and a2: numbers, or addresses of descriptors and buffers in this program's memory
// (Des, DesBuf, Mem), which stay alive while the driver may use them. DoRequest returns at once; Request.Wait lets the
// other goroutines run until the driver completes the request.

import (
	"time"
	"unsafe"
)

// Version is a TVersion.
type Version struct{ Major, Minor, Build int }

// KNullUnit is the unit of a device that has no units.
const KNullUnit = -1

// Symbian error codes that drivers often return.
const (
	KErrNone          = 0
	KErrNotFound      = -1
	KErrCancel        = -3
	KErrNotSupported  = -5
	KErrArgument      = -6
	KErrOverflow      = -9
	KErrAlreadyExists = -11
	KErrBadDescriptor = -38
	KErrPermission    = -46
)

// LoadLogicalDevice loads a logical device driver file (User::LoadLogicalDevice, for example "golchan" for
// golchan.ldd in \sys\bin). A driver that is loaded already is not an error.
func LoadLogicalDevice(file string) error {
	if r := loadLDD(file); r != KErrNone && r != KErrAlreadyExists {
		return Error(r)
	}
	return nil
}

// LoadPhysicalDevice loads a physical device driver file (User::LoadPhysicalDevice, for example "medmap.pdd" in
// \sys\bin; a media driver registers its local drives there). A driver that is loaded already is not an error.
func LoadPhysicalDevice(file string) error {
	if r := loadPDD(file); r != KErrNone && r != KErrAlreadyExists {
		return Error(r)
	}
	return nil
}

// LogicalChannel is an open channel to a logical device (RBusLogicalChannel). It belongs to the program's Go thread.
type LogicalChannel struct {
	h      int
	closed bool
}

// Create opens a channel to the logical device named device (RBusLogicalChannel::DoCreate): the driver checks ver,
// unit (KNullUnit when the device has none) and info (nil: no info descriptor).
func Create(device string, ver Version, unit int, info []byte) (*LogicalChannel, error) {
	h := create(device, ver, unit, info)
	if h < 0 {
		return nil, Error(h)
	}
	return &LogicalChannel{h: h}, nil
}

// Arg is one argument word of DoControl or DoRequest. nil is 0.
type Arg struct {
	word uint32
	buf  []byte   // memory the word points into (kept alive)
	hdr  []uint32 // the descriptor header (TPtrC8, TPtr8) the word points at
	des  bool     // hdr is a modifiable descriptor (TPtr8)
}

// Word is a number argument.
func Word(v uint32) *Arg { return &Arg{word: v} }

// Des is a constant descriptor over b (a TPtrC8; the driver reads it as const TDesC8*).
func Des(b []byte) *Arg {
	a := &Arg{buf: b, hdr: make([]uint32, 2)}
	a.hdr[0] = uint32(len(b)) | 1<<28 // iLength with type EPtrC in the top 4 bits
	a.hdr[1] = addr(b)
	a.word = uint32(uintptr(unsafe.Pointer(&a.hdr[0])))
	return a
}

// DesBuf is a modifiable descriptor over buf (a TPtr8 with length len(buf) and maximum length cap(buf); the driver
// writes it as TDes8*). After the call Bytes returns buf with the length the driver set.
func DesBuf(buf []byte) *Arg {
	a := &Arg{buf: buf[:cap(buf)], hdr: make([]uint32, 3), des: true}
	a.hdr[0] = uint32(len(buf)) | 2<<28 // iLength with type EPtr
	a.hdr[1] = uint32(cap(buf))         // iMaxLength
	a.hdr[2] = addr(a.buf)
	a.word = uint32(uintptr(unsafe.Pointer(&a.hdr[0])))
	return a
}

// Mem is the address of b: memory the driver reads or writes as it is (Kern::ThreadRawRead/Write on its side).
func Mem(b []byte) *Arg { return &Arg{word: addr(b), buf: b} }

// Bytes returns a DesBuf's buffer with the length the driver set, or the buffer of Des and Mem.
func (a *Arg) Bytes() []byte {
	if a == nil {
		return nil
	}
	if a.des {
		n := int(a.hdr[0] & 0x0fffffff)
		if n > len(a.buf) {
			n = len(a.buf)
		}
		return a.buf[:n]
	}
	return a.buf
}

func (a *Arg) value() uint32 {
	if a == nil {
		return 0
	}
	return a.word
}

func addr(b []byte) uint32 {
	if cap(b) == 0 {
		return 0
	}
	return uint32(uintptr(unsafe.Pointer(&b[:1][0])))
}

// DoControl makes a synchronous call (RBusLogicalChannel::DoControl). A negative result is an Error; zero or more
// is returned as the int.
func (c *LogicalChannel) DoControl(fn int, a1, a2 *Arg) (int, error) {
	if c.closed {
		return 0, Error(-8)
	}
	r := control(c.h, fn, a1.value(), a2.value())
	if r < 0 {
		return r, Error(r)
	}
	return r, nil
}

// Request is an asynchronous request in progress (RBusLogicalChannel::DoRequest).
type Request struct {
	id     int
	a1, a2 *Arg // kept alive while the driver may use them
	done   bool
	result int
}

// DoRequest starts asynchronous request reqNo (0 or more) and returns at once.
func (c *LogicalChannel) DoRequest(reqNo int, a1, a2 *Arg) (*Request, error) {
	if c.closed {
		return nil, Error(-8)
	}
	id := request(c.h, reqNo, a1.value(), a2.value())
	if id < 0 {
		return nil, Error(id)
	}
	return &Request{id: id, a1: a1, a2: a2}, nil
}

// Wait waits until the driver completes the request, or until deadline (zero: no deadline; then the request goes
// on and Wait can be called again). Other goroutines run meanwhile. The completion code is returned; a negative one
// also as an Error.
func (r *Request) Wait(deadline time.Time) (int, error) {
	if !r.done {
		res, err := reqWait(r.id, deadline)
		if err != nil {
			return 0, err
		}
		r.done, r.result = true, res
		reqRelease(r.id)
	}
	if r.result < 0 {
		return r.result, Error(r.result)
	}
	return r.result, nil
}

// Done reports (without waiting) whether the driver completed the request.
func (r *Request) Done() bool {
	if !r.done {
		if res := reqPoll(r.id); res != pending {
			r.done, r.result = true, res
			reqRelease(r.id)
		}
	}
	return r.done
}

// DoCancel asks the driver to cancel the requests in mask (bit 1<<reqNo; RBusLogicalChannel::DoCancel). The requests
// still complete (usually with KErrCancel): Wait for them.
func (c *LogicalChannel) DoCancel(mask uint32) {
	if !c.closed {
		cancel(c.h, mask)
	}
}

// Close closes the channel. The driver completes the requests still pending (usually with KErrCancel).
func (c *LogicalChannel) Close() {
	if !c.closed {
		c.closed = true
		closeLogical(c.h)
	}
}
