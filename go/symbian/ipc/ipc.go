// Package ipc is Symbian client/server IPC for gosym programs, in Go.
//
// Server: Serve(name) starts a server (CServer2 in a helper thread of gosym's runtime) and gives its connects,
// messages and disconnects on a channel; the Go code reads and writes the client's descriptors and completes each
// message, now or later. Client: Connect(name, ...) opens a session (RSessionBase) and Call sends a message with up
// to 4 arguments (Int, In, Out). Calls wait without blocking other goroutines.
//
// Native backend only; elsewhere every call fails with KErrNotSupported.
package ipc

import (
	"time"

	"gosym/symbian/internal/sys"
)

// Error is a Symbian error code.
type Error = sys.Error

// Common completion codes.
const (
	KErrNone       = 0
	KErrNotFound   = -1
	KErrCancel     = -3
	KErrArgument   = -6
	KErrEof        = -25
	KErrPermission = -46
)

// ---- server ----

// EventKind tells what an Event is.
type EventKind int

const (
	Opened  EventKind = iota // a client opened a session
	Request                  // a message (Msg)
	Closed                   // a session closed; its pending messages must not be completed any more
)

// Event is one thing that happened on a server.
type Event struct {
	Kind    EventKind
	Session int
	Msg     *Message // for Request
}

// Server is a running IPC server.
type Server struct {
	id     int
	name   string
	events chan Event
}

// Serve starts the server name. It fails with KErrAlreadyExists (-11) when another process has the name.
func Serve(name string) (*Server, error) { return ServeSharing(name, UnsharableSessions) }

// Sharing is CServer2::TServerType: whether a client may share its session with its other threads
// (RSessionBase::ShareAuto) or with other processes (ShareProtected).
type Sharing int

const (
	UnsharableSessions     Sharing = 0 // EUnsharableSessions
	SharableSessions       Sharing = 1 // ESharableSessions: ShareAuto
	GlobalSharableSessions Sharing = 2 // EGlobalSharableSessions: also ShareProtected
)

// ServeSharing is Serve with the session sharing of the server (CServer2's TServerType). A client that shares an
// unsharable session is panicked (KERN-EXEC 23).
func ServeSharing(name string, sharing Sharing) (*Server, error) {
	id := sys.SrvStartSharing(name, int(sharing))
	if id < 0 {
		return nil, sys.Err("start server "+name, id)
	}
	s := &Server{id: id, name: name, events: make(chan Event, 64)}
	go s.pump()
	return s, nil
}

// Events gives the server's events in order.
func (s *Server) Events() <-chan Event { return s.events }

// pump moves events from the runtime's queue to the channel. Idle, it polls with sleeps from 1 to 50 ms.
func (s *Server) pump() {
	for {
		r, ses, fn, slot := sys.SrvNext(s.id)
		if r == 1 {
			switch fn {
			case -1:
				s.events <- Event{Kind: Opened, Session: ses}
			case -2:
				s.events <- Event{Kind: Closed, Session: ses}
			default:
				s.events <- Event{Kind: Request, Session: ses, Msg: &Message{slot: slot, Function: fn, Session: ses}}
			}
			continue
		}
		sys.WaitEvent(time.Time{}, nil) // the server thread wakes the Go thread for each queued event
	}
}

// Rendezvous tells the process that started this one (with StartProcess or RProcess::Rendezvous) that this
// program is ready (err 0) or failed.
func Rendezvous(err int) { sys.ProcRendezvous(err) }

// Message is one client request. Complete (or Drop) it exactly once.
type Message struct {
	slot     int
	Function int
	Session  int
	done     bool
}

// Int returns integer argument i (0..3).
func (m *Message) Int(i int) int { return sys.MsgInt(m.slot, i) }

// Len and MaxLen give the length and maximum length of descriptor argument i.
func (m *Message) Len(i int) int    { return sys.MsgDesLen(m.slot, i) }
func (m *Message) MaxLen(i int) int { return sys.MsgDesMax(m.slot, i) }

// Read copies descriptor argument i from the client.
func (m *Message) Read(i int) ([]byte, error) {
	n := sys.MsgDesLen(m.slot, i)
	if n < 0 {
		return nil, sys.Err("read message", n)
	}
	buf := make([]byte, n)
	r := sys.MsgRead(m.slot, i, buf, 0)
	if r < 0 {
		return nil, sys.Err("read message", r)
	}
	return buf[:r], nil
}

// Write puts b into the client's descriptor argument i (its length becomes len(b)).
func (m *Message) Write(i int, b []byte) error {
	return sys.Err("write message", sys.MsgWrite(m.slot, i, b, 0))
}

// WriteInt writes v into a client TPckgBuf<TInt> argument i (for example a TSockXfrLength).
func (m *Message) WriteInt(i, v int) error {
	return sys.Err("write message", sys.MsgWriteInt(m.slot, i, v))
}

// ClientSID is the secure ID of the client process.
func (m *Message) ClientSID() uint32 { return sys.MsgClientSID(m.slot) }

// HasCapability reports whether the client has Symbian capability c (TCapability: 13 NetworkServices, ...).
func (m *Message) HasCapability(c int) bool { return sys.MsgHasCap(m.slot, c) }

// Complete finishes the request with code (0 or a Symbian error code, or a positive result).
func (m *Message) Complete(code int) {
	if !m.done {
		m.done = true
		sys.MsgComplete(m.slot, code)
	}
}

// Drop forgets the request without completing it (after its session disconnected).
func (m *Message) Drop() {
	if !m.done {
		m.done = true
		sys.MsgDrop(m.slot)
	}
}

// ---- client ----

// Session is a client connection to a server.
type Session struct{ h int }

// Version is a server version (TVersion).
type Version struct{ Major, Minor, Build int }

// Connect opens a session to server name. slots: message slots for concurrent requests (-1: the system pool).
func Connect(name string, v Version, slots int) (*Session, error) {
	h := sys.SesConnect(name, v.Major, v.Minor, v.Build, slots)
	if h < 0 {
		return nil, sys.Err("connect "+name, h)
	}
	return &Session{h: h}, nil
}

// Dial is Connect that starts exe (for example "myserver.exe") when the server does not run yet, and waits for
// the server's Rendezvous.
func Dial(name string, v Version, slots int, exe string) (*Session, error) {
	s, err := Connect(name, v, slots)
	if e, ok := err.(*Error); ok && (e.Code == KErrNotFound || e.Code == -15) && exe != "" {
		if r := sys.ProcStart(exe, ""); r < 0 && r != -11 {
			return nil, sys.Err("start "+exe, r)
		}
		s, err = Connect(name, v, slots)
	}
	return s, err
}

// Close ends the session.
func (s *Session) Close() { sys.SesClose(s.h) }

// Arg is one argument of a call.
type Arg = sys.Arg

// Int is an integer argument.
func Int(v int) Arg { return Arg{Kind: sys.ArgInt, Val: v} }

// In is an input descriptor argument (the server reads it).
func In(b []byte) Arg { return Arg{Kind: sys.ArgIn, Buf: b} }

// Out is an output descriptor argument over buf's capacity (the server writes it). Result.Len gives the length.
func Out(buf []byte) Arg { return Arg{Kind: sys.ArgOut, Buf: buf[:0]} }

// Result of a completed call: the completion code and the lengths of Out arguments.
type Result struct {
	Code int
	Len  [4]int
}

// Pending is a call in progress (Start).
type Pending struct {
	req  int
	args [4]Arg // keeps the buffers alive while the server uses them
	res  *Result
}

// Start sends a message and returns at once.
func (s *Session) Start(fn int, args ...Arg) (*Pending, error) {
	p := &Pending{}
	copy(p.args[:], args)
	p.req = sys.SesCall(s.h, fn, &p.args)
	if p.req < 0 {
		return nil, sys.Err("call", p.req)
	}
	return p, nil
}

// Wait waits for the call (letting other goroutines run) until it completes or the deadline passes (zero: none).
// After a timeout the call still runs and the server may still use the buffers of In and Out arguments: keep p and
// call Wait again; the buffers stay alive through p.
// A negative completion code is returned as an *Error together with the Result.
func (p *Pending) Wait(deadline time.Time) (Result, error) {
	if p.res != nil {
		return *p.res, sys.Err("call", p.res.Code)
	}
	code, err := sys.Await(p.req, deadline)
	if err != nil {
		return Result{}, err
	}
	res := Result{Code: code}
	for i := range p.args {
		if p.args[i].Kind == sys.ArgOut {
			res.Len[i] = sys.ReqOutLen(p.req, i)
		}
	}
	sys.ReqRelease(p.req)
	p.res = &res
	return res, sys.Err("call", code)
}

// Call sends a message and waits for its completion.
func (s *Session) Call(fn int, args ...Arg) (Result, error) {
	p, err := s.Start(fn, args...)
	if err != nil {
		return Result{}, err
	}
	return p.Wait(time.Time{})
}
