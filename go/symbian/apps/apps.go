// Package apps lists the installed applications and starts, finds and closes them (RApaLsSession, TApaTaskList).
// No capability, except Kill: PowerMgmt (without it the kernel panics the caller, KERN-EXEC 46; verified 2026-12-16).
// Native backend only; elsewhere every call returns an error.
package apps

import (
	"strconv"
	"strings"

	"gosym/symbian/internal/sys"
)

// App is an installed application.
type App struct {
	UID          uint32
	Caption      string // the name in the Menu
	ShortCaption string
	Path         string // its EXE, e.g. z:\sys\bin\Calendar.exe
}

// List returns the installed applications (waits up to 10 s for the list after a boot).
func List() ([]App, error) {
	buf := make([]byte, 16<<10)
	n := sys.AppList(buf)
	if n > len(buf) {
		buf = make([]byte, n+4096)
		n = sys.AppList(buf)
	}
	if err := sys.Err("apps list", n); err != nil {
		return nil, err
	}
	if n > len(buf) {
		n = len(buf)
	}
	var out []App
	for _, l := range strings.Split(string(buf[:n]), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 4 {
			continue
		}
		u, err := strconv.ParseUint(f[0], 16, 32)
		if err != nil {
			continue
		}
		out = append(out, App{UID: uint32(u), Caption: f[1], ShortCaption: f[2], Path: f[3]})
	}
	return out, nil
}

// Find returns the installed application whose caption (or short caption) is name, ignoring case.
func Find(name string) (App, bool, error) {
	l, err := List()
	if err != nil {
		return App{}, false, err
	}
	for _, a := range l {
		if strings.EqualFold(a.Caption, name) || strings.EqualFold(a.ShortCaption, name) {
			return a, true, nil
		}
	}
	return App{}, false, nil
}

// Start starts application uid with its "run" command; args is the command line tail (empty: none).
func Start(uid uint32, args string) error { return sys.Err("apps start", sys.AppStart(uid, args)) }

// Running returns the window group of running application uid, or false.
func Running(uid uint32) (wg int, ok bool) {
	r := sys.AppTask(uid, 0)
	return r, r >= 0
}

// Foreground brings running application uid to the front.
func Foreground(uid uint32) error { return sys.Err("apps foreground", sys.AppTask(uid, 1)) }

// Close asks running application uid to exit, as the task switcher does.
func Close(uid uint32) error { return sys.Err("apps close", sys.AppTask(uid, 2)) }

// Kill ends running application uid at once.
func Kill(uid uint32) error { return sys.Err("apps kill", sys.AppTask(uid, 3)) }
