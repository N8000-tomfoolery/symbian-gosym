package symbian

import "fmt"

// Error is shared by the native backend (net_native.go, tls_native.go) and the desktop stand-ins, so that code which
// inspects it (for example errors.As(err, &e) and e.Code) builds everywhere.

// Error is a Symbian error code from the network stack.
type Error struct {
	Op   string
	Code int
}

func (e *Error) Error() string {
	return fmt.Sprintf("symbian %s: %s (%d)", e.Op, errName(e.Code), e.Code)
}

// Timeout reports whether the error is a time-out (net.Error).
func (e *Error) Timeout() bool { return e.Code == -33 }

// Temporary is part of the old net.Error interface.
func (e *Error) Temporary() bool { return e.Code == -33 }

func errName(code int) string {
	switch code {
	case -1:
		return "not found"
	case -3:
		return "cancelled (access point query closed?)"
	case -4:
		return "no memory"
	case -14:
		return "in use"
	case -18:
		return "not ready"
	case -25:
		return "end of file"
	case -33:
		return "timed out"
	case -34:
		return "connection refused"
	case -36:
		return "disconnected"
	case -46:
		return "permission denied (add NetworkServices to capabilities in gosym.toml)"
	case -190:
		return "network unreachable"
	case -191:
		return "host unreachable"
	case -5120:
		return "no such host"
	}
	return "error"
}
