package kernel

// Logical channels (gosym.toml kchannel = "logical"): the driver's channels follow Symbian's DLogicalChannel model,
// with this Go program in the place of the driver's DFC thread. Clients use the plain RBusLogicalChannel API
// (DoCreate, DoControl, DoRequest, DoCancel, Close) with the device names, version, units and info of gosym.toml
// (kdevices, kversion, kunits, kinfo). Each client call becomes a Message: Id is TThreadMessage::iValue and Arg is
// TThreadMessage::iArg, as in DLogicalChannel::HandleMsg. The Go program reads and writes the client's memory through
// Thread (Kern::ThreadRawRead/Write, Kern::ThreadDesRead/Write) and completes asynchronous requests through
// ClientRequest (Kern::RequestComplete). See README "Logical channels".

// Message ids (TThreadMessage::iValue).
const (
	ECloseMsg     = -0x80000000 // DLogicalChannel::ECloseMsg: the channel is being closed
	ECreateMsg    = -0x7fffffff // gosym: the client's DoCreate (DLogicalChannelBase::DoCreate)
	ECancelMsg    = 0x7fffffff  // KMaxTInt: DoCancel; Arg[0] is the request mask
	EMinRequestId = -0x40000000 // DLogicalChannel::EMinRequestId: DoRequest ids are EMinRequestId..-1
)

// Modes of Thread.DesWrite (Kern::ThreadDesWrite).
const (
	KChunkShiftBy0       = 0          // write bytes
	KTruncateToMaxLength = 0x40000000 // cut the data to the client descriptor's maximum length instead of failing
)

// More Symbian error codes for drivers.
const (
	KErrCancel        = -3
	KErrBadDescriptor = -38
	KErrTooBig        = -40
)

// Version is a TVersion.
type Version struct{ Major, Minor, Build int }

// Channel is one open channel of a client (a DLogicalChannelBase).
type Channel struct {
	Device  int     // the logical device: its index in kdevices
	Unit    int     // the client's unit (KNullUnit = -1 when units are not allowed)
	Info    []byte  // the client's info descriptor (a copy; nil when none)
	Version Version // the version the client asked for (already checked against kversion)

	id   uint32
	msgs chan *Message
	reqs map[*ClientRequest]bool // taken requests not completed yet
}

// LogicalChannel handles the messages of one channel, one at a time in order, as DLogicalChannel::HandleMsg. HandleMsg
// must complete the message before it returns (a message it leaves gets KErrNotSupported; ECloseMsg gets KErrNone).
// Work that takes longer belongs to an asynchronous request: TakeRequest, then ClientRequest.Complete later.
type LogicalChannel interface {
	HandleMsg(m *Message)
}

// Message is one client call on a channel (a TThreadMessage).
type Message struct {
	Id      int       // TThreadMessage::iValue: >= 0 DoControl, EMinRequestId..-1 DoRequest, ECancelMsg, ECloseMsg
	Arg     [3]uint32 // DoControl: a1, a2. DoRequest: the TRequestStatus*, a1, a2. DoCancel: the request mask
	Caps    uint32    // the capabilities Require/RequireRequest set for it (the client has them)
	Channel *Channel

	h    uint32
	done bool
	req  *ClientRequest
	in   []byte // the message's input (ECreateMsg: the info descriptor)
}

// IsControl reports a DoControl message; Function is then its function number.
func (m *Message) IsControl() bool { return m.Id >= 0 && m.Id != ECancelMsg }

// IsRequest reports a DoRequest message; Function is then its request number.
func (m *Message) IsRequest() bool { return m.Id < 0 && m.Id >= EMinRequestId }

// Function is the DoControl function number or the DoRequest request number (~Id).
func (m *Message) Function() int {
	if m.IsRequest() {
		return ^m.Id
	}
	return m.Id
}

// HasCapability reports whether c was among the capabilities that Require or RequireRequest set for this message.
func (m *Message) HasCapability(c Capability) bool {
	return c >= 0 && c < 32 && m.Caps&(1<<uint(c)) != 0
}

// Client is the calling thread. Its memory can be read and written until the message is completed.
func (m *Message) Client() *Thread { return &Thread{msg: m} }

// Complete ends the client's call with result (TMessageBase::Complete). For DoRequest, a result other than KErrNone
// without TakeRequest completes the client's TRequestStatus with it, as a driver does when its DoRequest fails. Only
// the first Complete counts.
func (m *Message) Complete(result int) {
	if m.done {
		return
	}
	m.done = true
	msgComplete(m.h, result)
}

// TakeRequest takes over the client's asynchronous request of a DoRequest message that is not completed yet: the
// client's thread stays open until ClientRequest.Complete. Then Complete the message (KErrNone) so that the
// client's DoRequest returns. nil when the message is not a DoRequest or the request was taken already.
func (m *Message) TakeRequest() *ClientRequest {
	if m.done || !m.IsRequest() || m.req != nil {
		return nil
	}
	h := lreqTake(m.h)
	if h == 0 {
		return nil
	}
	r := &ClientRequest{ReqNo: ^m.Id, Arg: [2]uint32{m.Arg[1], m.Arg[2]}, Channel: m.Channel, h: h}
	m.req = r
	if m.Channel != nil {
		m.Channel.reqs[r] = true
	}
	return r
}

// ClientRequest is a client's asynchronous request that the driver took (the TRequestStatus and the client thread).
type ClientRequest struct {
	ReqNo   int       // the request number (DoRequest's first argument)
	Arg     [2]uint32 // DoRequest's a1, a2
	Channel *Channel

	h    uint32
	done bool
}

// Client is the thread that made the request; its memory can be read and written until Complete.
func (r *ClientRequest) Client() *Thread { return &Thread{req: r} }

// Pending reports whether the request is not completed yet.
func (r *ClientRequest) Pending() bool { return !r.done }

// Complete completes the client's request with reason (Kern::RequestComplete: the TRequestStatus gets reason, the
// thread's request semaphore is signalled). Only the first Complete counts; a later one returns KErrNotFound.
func (r *ClientRequest) Complete(reason int) error {
	if r.done {
		return Error(KErrNotFound)
	}
	r.done = true
	if r.Channel != nil {
		delete(r.Channel.reqs, r)
	}
	if e := lreqComplete(r.h, reason); e != KErrNone {
		return Error(e)
	}
	return nil
}

// Thread is a client thread whose memory the driver uses, on behalf of a Message (until it is completed) or a
// ClientRequest (until it is completed). Addresses are the client's; only memory the client can access is reached
// (KErrBadDescriptor otherwise), as with Kern::ThreadRawRead and friends.
type Thread struct {
	msg *Message
	req *ClientRequest
}

func (t *Thread) handle() (kind int, h uint32, ok bool) {
	if t.msg != nil {
		return 0, t.msg.h, !t.msg.done
	}
	if t.req != nil {
		return 1, t.req.h, !t.req.done
	}
	return 0, 0, false
}

func (t *Thread) mem(op int, addr uint32, b []byte, offset, mode int) (int, error) {
	kind, h, ok := t.handle()
	if !ok {
		return 0, Error(KErrBadHandle)
	}
	r := clientMem(kind, h, op, addr, b, offset, mode)
	if r < 0 {
		return 0, Error(r)
	}
	return r, nil
}

// RawRead fills b from the client's memory at addr (Kern::ThreadRawRead).
func (t *Thread) RawRead(addr uint32, b []byte) error {
	if len(b) == 0 {
		return nil
	}
	_, err := t.mem(0, addr, b, 0, 0)
	return err
}

// RawWrite writes b to the client's memory at addr (Kern::ThreadRawWrite).
func (t *Thread) RawWrite(addr uint32, b []byte) error {
	if len(b) == 0 {
		return nil
	}
	_, err := t.mem(1, addr, b, 0, 0)
	return err
}

// DesLength is the length of the client's descriptor at des (Kern::ThreadGetDesLength).
func (t *Thread) DesLength(des uint32) (int, error) { return t.mem(2, des, nil, 0, 0) }

// DesMaxLength is the maximum length of the client's modifiable descriptor at des (Kern::ThreadGetDesMaxLength).
func (t *Thread) DesMaxLength(des uint32) (int, error) { return t.mem(3, des, nil, 0, 0) }

// DesRead copies the client's descriptor at des, from offset, into b (at most len(b) bytes; Kern::ThreadDesRead)
// and returns the number of bytes.
func (t *Thread) DesRead(des uint32, b []byte, offset int) (int, error) {
	return t.mem(4, des, b, offset, 0)
}

// ReadDes returns the whole client descriptor at des (DesLength, then DesRead).
func (t *Thread) ReadDes(des uint32) ([]byte, error) {
	n, err := t.DesLength(des)
	if err != nil || n == 0 {
		return nil, err
	}
	b := make([]byte, n)
	n, err = t.DesRead(des, b, 0)
	return b[:n], err
}

// DesWrite writes data into the client's modifiable descriptor at des, at offset, and sets its length to
// offset+len(data) (Kern::ThreadDesWrite). mode: KChunkShiftBy0, or KTruncateToMaxLength to cut data to the
// descriptor's maximum length instead of failing with KErrOverflow.
func (t *Thread) DesWrite(des uint32, data []byte, offset int, mode int) error {
	_, err := t.mem(5, des, data, offset, mode)
	return err
}

// RequireRequest makes DoRequest number reqNo (0..63) need the given capabilities; checked in the client's thread,
// a client without them gets KErrPermissionDenied in its TRequestStatus and Go never sees the request.
func RequireRequest(reqNo int, caps ...Capability) error { return require(2, reqNo, caps) }

// RequireOpen makes opening a channel of any of the driver's logical devices (DoCreate) need the given capabilities;
// a client without them gets KErrPermissionDenied from DoCreate. Require(fn, ...) applies to DoControl function fn.
func RequireOpen(caps ...Capability) error {
	for dev := 0; dev < 64; dev++ {
		if err := require(3, dev, caps); err != nil {
			return err
		}
	}
	return nil
}

// RequireOpenDevice is RequireOpen for one logical device: its index in kdevices.
func RequireOpenDevice(device int, caps ...Capability) error { return require(3, device, caps) }

// ServeChannels serves the driver's logical channels for ever. For each new channel (the client's DoCreate) it calls
// create with the channel (device, unit, info, version) and the client; create returns the channel's handler, or an
// error that DoCreate returns to the client (an Error is passed as its code; any other error as KErrGeneral).
// Each channel's messages then go to its handler, one at a time. On ECloseMsg, requests the handler took and did
// not complete get KErrCancel, as a driver cancels everything when its channel closes.
func ServeChannels(create func(c *Channel, client *Thread) (LogicalChannel, error)) {
	channels := map[uint32]*Channel{}
	for {
		m, ch, dev, ok := takeMsg()
		if !ok {
			waitMsg()
			continue
		}
		if m.Id == ECreateMsg {
			c := &Channel{Device: dev, Unit: int(int32(m.Arg[0])), id: ch, reqs: map[*ClientRequest]bool{},
				msgs:    make(chan *Message, 8),
				Version: Version{int(m.Arg[1] >> 24), int(m.Arg[1] >> 16 & 0xff), int(m.Arg[1] & 0xffff)}}
			c.Info = m.in
			m.Channel = c
			channels[ch] = c
			go runChannel(c, m, create, func() { delete(channels, ch) })
			continue
		}
		c := channels[ch]
		if c == nil { // not ours (should not happen): finish it so the client does not wait
			m.Complete(KErrNotReady)
			continue
		}
		m.Channel = c
		c.msgs <- m
	}
}

// runChannel is the goroutine of one channel: its create message, then its messages in order until ECloseMsg.
func runChannel(c *Channel, cm *Message, create func(c *Channel, client *Thread) (LogicalChannel, error), gone func()) {
	h, err := create(c, cm.Client())
	if err != nil || h == nil {
		code := KErrGeneral
		if e, ok := err.(Error); ok {
			code = int(e)
		}
		gone()
		cm.Complete(code)
		return
	}
	cm.Complete(KErrNone)
	for m := range c.msgs {
		h.HandleMsg(m)
		if m.Id == ECloseMsg {
			for r := range c.reqs {
				r.Complete(KErrCancel)
			}
			gone()
			m.Complete(KErrNone)
			return
		}
		if !m.done {
			m.Complete(KErrNotSupported)
		}
	}
}
