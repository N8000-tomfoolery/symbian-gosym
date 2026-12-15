package sys

import (
	"fmt"
	"os"
	"runtime"
	"time"
)

// Pending is what a running request polls as.
const Pending = -1000000

// Argument kinds of an IPC call (gs_ses_call).
const (
	ArgNone = 0
	ArgInt  = 1
	ArgIn   = 2 // input descriptor (TDesC8)
	ArgOut  = 3 // output descriptor (TDes8 over the buffer's capacity)
)

// Arg is one argument of an IPC call.
type Arg struct {
	Kind int
	Val  int
	Buf  []byte
}

// Error is a Symbian error code.
type Error struct {
	Op   string
	Code int
}

func (e *Error) Error() string { return fmt.Sprintf("symbian %s: %s (%d)", e.Op, Name(e.Code), e.Code) }

// Timeout reports whether the error is KErrTimedOut.
func (e *Error) Timeout() bool { return e.Code == -33 }

// Err returns nil for code >= 0, else an *Error.
func Err(op string, code int) error {
	if code >= 0 {
		return nil
	}
	return &Error{Op: op, Code: code}
}

// Name gives a short name for common Symbian error codes.
func Name(code int) string {
	switch code {
	case -1:
		return "not found"
	case -2:
		return "general error"
	case -3:
		return "cancelled"
	case -4:
		return "no memory"
	case -5:
		return "not supported"
	case -6:
		return "bad argument"
	case -8:
		return "bad handle"
	case -9:
		return "overflow"
	case -11:
		return "already exists"
	case -14:
		return "in use"
	case -15:
		return "server terminated"
	case -16:
		return "server busy"
	case -18:
		return "not ready"
	case -21:
		return "access denied"
	case -25:
		return "end of file"
	case -33:
		return "timed out"
	case -46:
		return "permission denied"
	}
	return "error"
}

// Await polls request id until it completes or the deadline passes (zero: no deadline). Between polls it lets
// other goroutines run and then sleeps 1 ms, doubling up to 20 ms.
func Await(id int, deadline time.Time) (int, error) {
	return AwaitPoll(func() int { return ReqPoll(id) }, deadline)
}

// AwaitPoll is Await with another poll function (for example UIPoll).
func AwaitPoll(poll func() int, deadline time.Time) (int, error) {
	sleep := time.Duration(0)
	for {
		if r := poll(); r != Pending {
			return r, nil
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return 0, os.ErrDeadlineExceeded
		}
		if sleep == 0 {
			runtime.Gosched()
			sleep = time.Millisecond
			continue
		}
		time.Sleep(sleep)
		if sleep < 20*time.Millisecond {
			sleep *= 2
		}
	}
}
