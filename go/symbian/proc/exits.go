package proc

import (
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"gosym/symbian/internal/sys"
)

// ExitType is how a thread ended (TExitType).
type ExitType int

const (
	ExitKill      ExitType = 0 // ended by Kill or a normal return; Reason 0 is a normal end
	ExitTerminate ExitType = 1 // terminated
	ExitPanic     ExitType = 2 // panicked: Category and Reason name the panic
	ExitPending   ExitType = 3 // still running (not seen in exit records)
)

func (t ExitType) String() string {
	switch t {
	case ExitKill:
		return "kill"
	case ExitTerminate:
		return "terminate"
	case ExitPanic:
		return "panic"
	case ExitPending:
		return "pending"
	}
	return fmt.Sprintf("exit type %d", int(t))
}

// Exit is the end of one thread anywhere on the phone.
type Exit struct {
	Time     time.Time // when the watcher saw it
	TID      uint32    // thread id
	PID      uint32    // process id (0 if the process was gone)
	SID      uint32    // the process's secure id (UID3 for most programs)
	Name     string    // full thread name: "process[uid]instance::thread"
	Type     ExitType
	Reason   int
	Category string // panic category, for example "USER", "KERN-EXEC", "E32USER-CBase"
}

// Process is the process part of Name ("Phone[100058b3]0001").
func (e Exit) Process() string {
	if i := strings.Index(e.Name, "::"); i >= 0 {
		return e.Name[:i]
	}
	return e.Name
}

// Thread is the thread part of Name ("Main").
func (e Exit) Thread() string {
	if i := strings.Index(e.Name, "::"); i >= 0 {
		return e.Name[i+2:]
	}
	return e.Name
}

// Abnormal reports a panic, a termination or a kill with a reason other than 0.
func (e Exit) Abnormal() bool {
	return e.Type == ExitPanic || e.Type == ExitTerminate || (e.Type == ExitKill && e.Reason != 0)
}

// String gives one log line: "Phone[100058b3]0001::Main panic USER 23".
func (e Exit) String() string {
	switch {
	case e.Type == ExitPanic:
		return fmt.Sprintf("%s panic %s %d", e.Name, e.Category, e.Reason)
	case e.Type == ExitKill && e.Reason == 0:
		return e.Name + " ended"
	default:
		return fmt.Sprintf("%s %s %d (%s)", e.Name, e.Type, e.Reason, e.Category)
	}
}

// ExitWatcher reports the end of every thread on the phone, through the kernel's undertaker. No capability is
// needed. One watcher per process.
//
// A thread that ends while no request is outstanding is not reported (the kernel does not queue them). Next starts
// the next request as soon as it has a record, so the gap is the time between two calls of Next plus the copy.
type ExitWatcher struct {
	req int
	buf []byte
}

// WatchExits starts a watcher.
func WatchExits() (*ExitWatcher, error) {
	size := sys.UndRecSize()
	if !sys.Supported || size <= 0 {
		return nil, sys.Err("watch exits", -5)
	}
	if r := sys.UndOpen(); r < 0 {
		return nil, sys.Err("watch exits", r)
	}
	w := &ExitWatcher{req: -1, buf: make([]byte, size)}
	if err := w.start(); err != nil {
		sys.UndClose()
		return nil, err
	}
	return w, nil
}

func (w *ExitWatcher) start() error {
	id := sys.UndStart()
	if id < 0 {
		return sys.Err("watch exits", id)
	}
	w.req = id
	return nil
}

// Next waits for the next thread exit until deadline (zero: no deadline). After a timeout the request stays
// outstanding, so a later Next continues without a gap.
func (w *ExitWatcher) Next(deadline time.Time) (Exit, error) {
	if w.req < 0 {
		if err := w.start(); err != nil {
			return Exit{}, err
		}
	}
	res, err := sys.Await(w.req, deadline)
	if err != nil {
		return Exit{}, err
	}
	now := time.Now()
	n := -1
	if res == -13 { // KErrDied: the handle of the dead thread is there
		n = sys.UndTake(w.buf)
	} else {
		sys.UndTake(nil) // forget the request
	}
	sys.ReqRelease(w.req)
	w.req = -1
	if res != -13 {
		return Exit{}, sys.Err("watch exits", res)
	}
	serr := w.start() // as early as possible: exits before the next logon are lost
	if n < 0 {
		return Exit{}, sys.Err("watch exits", n)
	}
	e := parseExit(w.buf, now)
	if serr != nil {
		return e, serr
	}
	return e, nil
}

func parseExit(r []byte, t time.Time) Exit {
	le := binary.LittleEndian
	e := Exit{
		Time:   t,
		TID:    le.Uint32(r[0:]),
		PID:    le.Uint32(r[4:]),
		SID:    le.Uint32(r[8:]),
		Type:   ExitType(int32(le.Uint32(r[12:]))),
		Reason: int(int32(le.Uint32(r[16:]))),
	}
	if cl := int(le.Uint32(r[20:])); cl > 0 && cl <= 16 {
		e.Category = string(r[24 : 24+cl])
	}
	if nl := int(le.Uint32(r[40:])); nl > 0 && 44+nl <= len(r) {
		e.Name = string(r[44 : 44+nl])
	}
	return e
}

// Close stops the watcher.
func (w *ExitWatcher) Close() error {
	if w.req >= 0 {
		sys.UndCancel()
		sys.Await(w.req, time.Time{})
		sys.UndTake(nil)
		sys.ReqRelease(w.req)
		w.req = -1
	}
	sys.UndClose()
	return nil
}
