package proc

import (
	"strings"

	"gosym/symbian/internal/sys"
)

// Start starts an EXE (RProcess::Create, for example `z:\sys\bin\UsbWatcher.exe`) and waits until it signals its
// rendezvous or ends. The result is the rendezvous code (a server that started), or the exit reason.
func Start(exe, args string) error { return sys.Err("start "+exe, sys.ProcStart(exe, args)) }

// Kill kills every process whose full name matches pattern (TFindProcess wildcards, for example "usbsvr*") with
// reason, and returns how many it killed: the processes that match at the call (a process that starts meanwhile is
// left alone). RProcess::Kill needs the PowerMgmt capability.
func Kill(pattern string, reason int) (int, error) {
	n := sys.ProcKill(pattern, reason)
	if n < 0 {
		return 0, sys.Err("kill "+pattern, n)
	}
	return n, nil
}

// Spawn starts an EXE and returns at once (RProcess::Create, Resume): for programs that never signal a rendezvous.
func Spawn(exe, args string) error { return sys.Err("spawn "+exe, sys.ProcSpawn(exe, args)) }

// Run starts an EXE (RProcess::Create, Resume), waits until it ends (RProcess::Logon) and returns how it ended:
// ExitKill with reason 0 is a normal end, and a program's exit status is its reason (os.Exit(3) gives ExitKill, 3).
// err is set only when the process could not be started.
func Run(exe, args string) (t ExitType, reason int, err error) {
	ty, r, code := sys.ProcRun(exe, args)
	if err = sys.Err("run "+exe, code); err != nil {
		return ExitPending, 0, err
	}
	return ExitType(ty), r, nil
}

// Find returns the full names of the running processes that match pattern (TFindProcess wildcards).
func Find(pattern string) []string {
	var out []string
	for _, s := range strings.Split(sys.ProcFind(pattern), "\n") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
