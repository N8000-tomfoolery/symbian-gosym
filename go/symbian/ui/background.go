package ui

import (
	"os"
	"strings"

	"gosym/symbian/internal/sys"
)

// BackgroundArg is the command line token that starts a UI build without its window.
const BackgroundArg = "gosym:background"

// BackgroundProcess reports whether the program runs as its app's background process: the same EXE, started by
// StartBackgroundProcess, without a window. It has the app's SID, private directory and capabilities; Run returns ErrNoUI.
// Global notes (gosym/symbian/globalnote) still work. The heap limit is background_heap_mb of gosym.toml (default
// heap_mb). os.Args holds the arguments given to StartBackgroundProcess.
func BackgroundProcess() bool { return sys.UIBackground() }

// StartBackgroundProcess starts the program's own EXE again as a background process (BackgroundProcess is true there) with args.
// It returns when the new process runs; it keeps running after the app ends, until its main returns. The phone
// does not stop a second one: a program that wants one background process checks for it first (for example with
// an IPC server name, gosym/symbian/ipc).
func StartBackgroundProcess(args ...string) error {
	exe := os.Args[0] + ".exe"
	cl := BackgroundArg
	for _, a := range args {
		if strings.ContainsAny(a, " \"") {
			a = "\"" + a + "\""
		}
		cl += " " + a
	}
	return sys.Err("start background", sys.ProcStart(exe, cl))
}
