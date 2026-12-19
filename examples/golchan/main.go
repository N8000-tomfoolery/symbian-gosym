// golchan: a kernel driver in Go whose channels follow Symbian's DLogicalChannel model (gosym.toml kchannel =
// "logical"). Clients use plain RBusLogicalChannel calls; client/ runs a test of each part of the model.
package main

import (
	"fmt"
	"strings"
	"time"

	"gosym/symbian/kernel"
)

// DoControl functions.
const (
	ctlEcho     = 0  // a1: const TDesC8* in, a2: TDes8* out: in upper case (descriptors of the client)
	ctlInc      = 1  // a1: a number: returns it + 1
	ctlSum      = 2  // a1: two TUint32 in client memory, a2: a TInt in client memory: their sum (raw read and write)
	ctlBadRead  = 3  // a1: an address: raw read of 4 bytes there; returns the result
	ctlDesInfo  = 4  // a1: TDes8*: returns length*65536 + maximum length
	ctlWho      = 5  // returns device*1000 + unit*100 + length of the channel's info
	ctlTCB      = 6  // needs TCB (kernel.Require): a test of the denial
	ctlTrunc    = 7  // a2: TDes8*: writes 32 bytes with KTruncateToMaxLength
	ctlNoTrunc  = 8  // a2: TDes8*: writes 32 bytes without it (KErrOverflow for a short descriptor)
	ctlStats    = 9  // a2: TDes8*: text: messages per kind, channels open
	ctlRename   = 10 // a1 const TDesC8* device name, a2 const TDesC8* new name: renames that logical device (K5)
	ctlClient   = 11 // a2 TDes8*: the client thread's full name
	ctlTakeOver = 12 // "GoLChan.Two" -> "GoLChan.Two.Hw", then "GoLChan.Spare" -> "GoLChan.Two" (the USB/IP switch)
	ctlGiveBack = 13 // the reverse of ctlTakeOver
	reqTimer    = 0  // a1: milliseconds, a2: TDes8*: after that time "done <ms>" goes to the descriptor, then KErrNone
	reqWait     = 1  // completes only on DoCancel(1<<1) or the channel's close: KErrCancel
	reqFail     = 2  // fails without taking the request: the client's status gets KErrArgument
	reqTCB      = 3  // needs TCB (kernel.RequireRequest)
	refusedUnit = 1  // DoCreate with this unit is refused (KErrAccessDenied)
)

var stats = map[string]int{}
var open int

type channel struct {
	c       *kernel.Channel
	waiting *kernel.ClientRequest // reqWait
}

func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}
func put32(v uint32) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)} }

func errCode(err error) int {
	if err == nil {
		return kernel.KErrNone
	}
	if e, ok := err.(kernel.Error); ok {
		return int(e)
	}
	return kernel.KErrGeneral
}

func (ch *channel) HandleMsg(m *kernel.Message) {
	cl := m.Client()
	switch {
	case m.Id == kernel.ECloseMsg:
		stats["close"]++
		open--
		kernel.Log(fmt.Sprintf("channel of device %d closed", ch.c.Device))
		// a request still waiting gets KErrCancel from ServeChannels
	case m.Id == kernel.ECancelMsg:
		stats["cancel"]++
		if ch.waiting != nil && m.Arg[0]&(1<<reqWait) != 0 {
			ch.waiting.Complete(kernel.KErrCancel)
			ch.waiting = nil
		}
		m.Complete(kernel.KErrNone)
	case m.IsControl():
		stats["control"]++
		ch.control(m, cl)
	case m.IsRequest():
		stats["request"]++
		ch.request(m)
	}
}

func (ch *channel) control(m *kernel.Message, cl *kernel.Thread) {
	switch m.Function() {
	case ctlEcho:
		in, err := cl.ReadDes(m.Arg[0])
		if err != nil {
			m.Complete(errCode(err))
			return
		}
		m.Complete(errCode(cl.DesWrite(m.Arg[1], []byte(strings.ToUpper(string(in))), 0, kernel.KChunkShiftBy0)))
	case ctlInc:
		m.Complete(int(m.Arg[0]) + 1)
	case ctlSum:
		b := make([]byte, 8)
		if err := cl.RawRead(m.Arg[0], b); err != nil {
			m.Complete(errCode(err))
			return
		}
		m.Complete(errCode(cl.RawWrite(m.Arg[1], put32(le32(b)+le32(b[4:])))))
	case ctlBadRead:
		m.Complete(errCode(cl.RawRead(m.Arg[0], make([]byte, 4))))
	case ctlDesInfo:
		n, err := cl.DesLength(m.Arg[0])
		if err != nil {
			m.Complete(errCode(err))
			return
		}
		max, err := cl.DesMaxLength(m.Arg[0])
		if err != nil {
			m.Complete(errCode(err))
			return
		}
		m.Complete(n*65536 + max)
	case ctlWho:
		m.Complete(ch.c.Device*1000 + ch.c.Unit*100 + len(ch.c.Info))
	case ctlTCB:
		m.Complete(kernel.KErrNone) // never reached without TCB
	case ctlRename:
		from, err := cl.ReadDes(m.Arg[0])
		if err != nil {
			m.Complete(errCode(err))
			return
		}
		to, err := cl.ReadDes(m.Arg[1])
		if err != nil {
			m.Complete(errCode(err))
			return
		}
		m.Complete(errCode(rename(string(from), string(to))))
	case ctlClient:
		m.Complete(errCode(cl.DesWrite(m.Arg[1], []byte(cl.FullName()), 0, kernel.KTruncateToMaxLength)))
	case ctlTakeOver:
		err := rename("GoLChan.Two", "GoLChan.Two.Hw") // free the name first: the kernel does not keep names unique
		if err == nil {
			err = rename("GoLChan.Spare", "GoLChan.Two")
		}
		m.Complete(errCode(err))
	case ctlGiveBack:
		err := rename("GoLChan.Two", "GoLChan.Spare")
		if err == nil {
			err = rename("GoLChan.Two.Hw", "GoLChan.Two")
		}
		m.Complete(errCode(err))
	case ctlTrunc, ctlNoTrunc:
		mode := kernel.KTruncateToMaxLength
		if m.Function() == ctlNoTrunc {
			mode = kernel.KChunkShiftBy0
		}
		m.Complete(errCode(cl.DesWrite(m.Arg[1], []byte("0123456789abcdef0123456789ABCDEF"), 0, mode)))
	case ctlStats:
		s := fmt.Sprintf("open %d, create %d, control %d, request %d, cancel %d, close %d, refused %d",
			open, stats["create"], stats["control"], stats["request"], stats["cancel"], stats["close"], stats["refused"])
		m.Complete(errCode(cl.DesWrite(m.Arg[1], []byte(s), 0, kernel.KTruncateToMaxLength)))
	default:
		m.Complete(kernel.KErrNotSupported)
	}
}

func (ch *channel) request(m *kernel.Message) {
	switch m.Function() {
	case reqTimer:
		r := m.TakeRequest()
		m.Complete(kernel.KErrNone) // the client's DoRequest returns; the request stays pending
		ms := int(r.Arg[0])
		go func() {
			time.Sleep(time.Duration(ms) * time.Millisecond)
			err := r.Client().DesWrite(r.Arg[1], []byte(fmt.Sprintf("done %d", ms)), 0, kernel.KTruncateToMaxLength)
			r.Complete(errCode(err))
		}()
	case reqWait:
		ch.waiting = m.TakeRequest()
		m.Complete(kernel.KErrNone)
	case reqFail:
		m.Complete(kernel.KErrArgument)
	default: // reqTCB is never reached without TCB
		m.Complete(kernel.KErrNotSupported)
	}
}

func main() {
	kernel.Log("golchan: logical channels in Go")
	kernel.Require(ctlTCB, kernel.CapTCB)
	kernel.RequireRequest(reqTCB, kernel.CapTCB)
	for _, fn := range []int{ctlRename, ctlTakeOver, ctlGiveBack} { // renaming devices changes the system
		kernel.Require(fn, kernel.CapWriteDeviceData)
	}
	kernel.ServeChannels(func(c *kernel.Channel, client *kernel.Thread) (kernel.LogicalChannel, error) {
		kernel.Log(fmt.Sprintf("DoCreate device %d unit %d version %d.%d.%d info %q", c.Device, c.Unit,
			c.Version.Major, c.Version.Minor, c.Version.Build, c.Info))
		if c.Unit == refusedUnit {
			stats["refused"]++
			return nil, kernel.Error(-21) // KErrAccessDenied
		}
		stats["create"]++
		open++
		return &channel{c: c}, nil
	})
}

// rename renames the logical device named from to to (kernel.OpenObject, SetObjectName, Release).
func rename(from, to string) error {
	obj, err := kernel.OpenObject(kernel.ELogicalDevice, from)
	if err != nil {
		return err
	}
	defer kernel.Release(obj)
	kernel.Log(fmt.Sprintf("rename logical device %q -> %q", kernel.ObjectFullName(obj), to))
	return kernel.SetObjectName(obj, to)
}
