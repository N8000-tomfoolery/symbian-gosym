// Package ui gives a gosym program an S60 user interface (Avkon): the title, a list or a read-only text view, the
// Options menu, softkeys, notes and queries (AskText, Confirm, Choose). The project needs ui = true in gosym.toml
// (tinygo-native); the app then has a window instead of the console, and fmt output goes only to the debug log.
//
//	func main() {
//		ui.Run(func(app *ui.App) error {
//			app.SetTitle("Hello")
//			app.SetMenu(ui.Item{ID: 1, Text: "Refresh"})
//			list := app.List()
//			list.SetItems(ui.Double, []ui.Row{{"first", "detail"}})
//			for ev := range app.Events() {
//				switch ev.Kind {
//				case ui.Command: // ev.ID: the menu item
//				case ui.Open:    // ev.Index: the row
//				case ui.Exit:
//					return nil
//				}
//			}
//			return nil
//		})
//	}
//
// Avkon runs in the app's main thread and Go in its own thread (runtime/uiglue.cpp). Each call waits until the
// main thread has run it; other goroutines run in the meantime. The app ends when main returns.
package ui

import (
	"errors"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gosym/symbian/internal/sys"
)

// Calls (runtime/uiglue.cpp, TUiOp).
const (
	opTitle      = 1
	opItems      = 2
	opMenu       = 3
	opNote       = 4
	opSetCurrent = 5
	opCurrent    = 6
	opSoftkeys   = 7
	opExit       = 8
	opText       = 9
	opAskText    = 10
	opConfirm    = 11
	opChoose     = 12
	opForeground = 13
	opAskSecret  = 14
)

// Kind is the kind of an Event.
type Kind int

const (
	Command Kind = 1 // a menu item: Event.ID (and Event.Index, the highlighted row)
	Select  Kind = 2 // the highlight moved to Event.Index
	Open    Kind = 3 // the user opened row Event.Index (select key, or a tap on the highlighted row)
	Exit    Kind = 4 // the Exit softkey: the program decides (return from Run's function to end the app)
	Back    Kind = 5 // the Back softkey (SetSoftkeys(OptionsBack))
)

func (k Kind) String() string {
	switch k {
	case Command:
		return "command"
	case Select:
		return "select"
	case Open:
		return "open"
	case Exit:
		return "exit"
	case Back:
		return "back"
	}
	return "kind " + strconv.Itoa(int(k))
}

// An Event comes from the user.
type Event struct {
	Kind  Kind
	ID    int // menu item ID (Command)
	Index int // row (Select, Open, Command), -1 for none
}

// Style of the list rows.
type Style int

const (
	Single Style = 0 // one line per row (Row.Text)
	Double Style = 1 // two lines per row (Row.Text, Row.Detail)
)

// A Row of the list.
type Row struct {
	Text   string
	Detail string // second line (Double)
}

// An Item of the Options menu.
type Item struct {
	ID   int
	Text string
}

// NoteKind is the kind of a note (Note).
type NoteKind int

const (
	Info    NoteKind = 0
	Confirm NoteKind = 1
	Error   NoteKind = 2
)

// Softkeys sets (SetSoftkeys).
type Softkeys int

const (
	OptionsExit Softkeys = 0
	OptionsBack Softkeys = 1
)

// ErrNoUI is returned when the program is not a UI build (ui = true in gosym.toml), or not on the phone.
var ErrNoUI = errors.New("ui: not a UI build (set ui = true in gosym.toml)")

// App is the running app.
type App struct {
	events chan Event
	list   List
}

// Run runs f with the app. The app ends when Run returns (when main returns).
func Run(f func(app *App) error) error {
	if !sys.Supported {
		return ErrNoUI
	}
	a := &App{events: make(chan Event, 16)}
	a.list.app = a
	if _, err := a.call(opCurrent, 0, nil); err != nil && !isEmpty(err) { // is the UI there?
		return err
	}
	go a.pollEvents()
	go a.serveScreen() // the screen as data for test tools (screen.go)
	return f(a)
}

func (a *App) call(op, arg int, b []byte) (int, error) { return a.callOut(op, arg, b, nil) }

// callOut is call with a buffer for a text result (the result is then its length).
func (a *App) callOut(op, arg int, b, out []byte) (int, error) {
	id := sys.UICall(op, arg, b, out)
	if id < 0 {
		if id == -5 {
			return 0, ErrNoUI
		}
		return 0, sys.Err("ui call", id)
	}
	r, _ := sys.AwaitPoll(func() int { return sys.UIPoll(id) }, time.Time{})
	sys.UIRelease(id)
	runtime.KeepAlive(b) // the main thread used them in place: keep them alive until here (also for gc = "precise")
	runtime.KeepAlive(out)
	return r, sys.Err("ui call", r)
}

// pollEvents moves UI events to the channel. Between events it waits without polling (sys.WaitEvent).
func (a *App) pollEvents() {
	for {
		r, kind, id, index := sys.UINext()
		if r == 1 {
			a.events <- Event{Kind(kind), id, index}
			continue
		}
		if r < 0 {
			close(a.events)
			return
		}
		sys.WaitEvent(time.Time{}, nil) // the main thread wakes the Go thread for each queued event
	}
}

// Events gives the user's actions.
func (a *App) Events() <-chan Event { return a.events }

// SetTitle sets the title in the status pane.
func (a *App) SetTitle(s string) error {
	_, err := a.call(opTitle, 0, []byte(s))
	return err
}

// SetMenu sets the items of the Options menu.
func (a *App) SetMenu(items ...Item) error {
	var b strings.Builder
	for i, it := range items {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strconv.Itoa(it.ID))
		b.WriteByte('\t')
		b.WriteString(clean(it.Text))
	}
	_, err := a.call(opMenu, 0, []byte(b.String()))
	return err
}

// SetSoftkeys sets the softkeys: Options/Exit (the start) or Options/Back.
func (a *App) SetSoftkeys(s Softkeys) error {
	_, err := a.call(opSoftkeys, int(s), nil)
	return err
}

// Note shows a short note that closes by itself.
func (a *App) Note(kind NoteKind, text string) error {
	_, err := a.call(opNote, int(kind), []byte(text))
	return err
}

// Quit ends the app now (as when Run's function returns).
func (a *App) Quit() error {
	_, err := a.call(opExit, 0, nil)
	return err
}

// SetText shows a read-only text view (up and down scroll it) instead of the list. List.SetItems shows the list
// again.
func (a *App) SetText(s string) error {
	_, err := a.call(opText, 0, []byte(s))
	return err
}

// Foreground brings the app to the front and wakes the screen (an alarm, a call). With stay, it stays above other
// apps until Background (as the phone's own alarm notes do).
func (a *App) Foreground(stay bool) error {
	arg := 1
	if stay {
		arg = 2
	}
	_, err := a.call(opForeground, arg, nil)
	return err
}

// Background sends the app behind the others.
func (a *App) Background() error {
	_, err := a.call(opForeground, 0, nil)
	return err
}

// ErrCancel is returned by AskText and Choose when the user cancels.
var ErrCancel = errors.New("ui: cancelled")

// AskText asks for a line of text (at most max characters; 0: 256), starting with initial.
func (a *App) AskText(prompt, initial string, max int) (string, error) {
	if max <= 0 {
		max = 256
	}
	out := make([]byte, max*3) // UTF-8: at most 3 bytes per character of the phone's 16-bit text
	n, err := a.callOut(opAskText, max, []byte(clean(prompt)+"\t"+clean(initial)), out)
	if isCancel(err) {
		return "", ErrCancel
	}
	if err != nil {
		return "", err
	}
	return string(out[:n]), nil
}

// AskSecret asks for a secret such as a password (at most max characters, 0: 128): the editor shows each character as
// *. It starts empty.
func (a *App) AskSecret(prompt string, max int) (string, error) {
	if max <= 0 || max > 128 {
		max = 128
	}
	out := make([]byte, max*3)
	n, err := a.callOut(opAskSecret, max, []byte(clean(prompt)+"\t"), out)
	if isCancel(err) {
		return "", ErrCancel
	}
	if err != nil {
		return "", err
	}
	return string(out[:n]), nil
}

// Confirm asks a yes/no question.
func (a *App) Confirm(question string) (bool, error) {
	r, err := a.call(opConfirm, 0, []byte(question))
	return r == 1, err
}

// Choose lets the user pick one of options in a popup list; it returns the index.
func (a *App) Choose(heading string, options ...string) (int, error) {
	if len(options) == 0 {
		return -1, errors.New("ui: Choose needs options")
	}
	var b strings.Builder
	b.WriteString(clean(heading))
	for _, o := range options {
		b.WriteByte('\n')
		b.WriteString(clean(o))
	}
	r, err := a.call(opChoose, 0, []byte(b.String()))
	if isCancel(err) {
		return -1, ErrCancel
	}
	if err != nil {
		return -1, err
	}
	return r, nil
}

func isCancel(err error) bool {
	e, ok := err.(*sys.Error)
	return ok && e.Code == -3
}

// List is the app's list view.
func (a *App) List() *List { return &a.list }

// List is the main view: a list of rows.
type List struct{ app *App }

// SetItems replaces the rows. The highlight stays on the same index where possible.
func (l *List) SetItems(style Style, rows []Row) error {
	// One buffer of the exact size: a growing builder and a copy leave several large blocks behind, which
	// fragment TinyGo's fixed heap when a long list is set again and again (out of memory with 3566 rows).
	n := 0
	for _, r := range rows {
		n += len(r.Text) + 1
		if style == Double {
			n += len(r.Detail) + 1
		}
	}
	b := make([]byte, 0, n)
	for i, r := range rows {
		if i > 0 {
			b = append(b, '\n')
		}
		b = appendClean(b, r.Text)
		if style == Double {
			b = append(b, '\t')
			b = appendClean(b, r.Detail)
		}
	}
	_, err := l.app.call(opItems, int(style), b)
	return err
}

// appendClean appends s with tabs and line breaks as spaces (they separate rows and columns).
func appendClean(b []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\t' || c == '\n' || c == '\r' {
			c = ' '
		}
		b = append(b, c)
	}
	return b
}

// Current gives the highlighted row, -1 when the list is empty.
func (l *List) Current() (int, error) {
	r, err := l.app.call(opCurrent, 0, nil)
	if err != nil {
		if isEmpty(err) {
			return -1, nil
		}
		return -1, err
	}
	return r, nil
}

// SetCurrent highlights row i.
func (l *List) SetCurrent(i int) error {
	_, err := l.app.call(opSetCurrent, i, nil)
	return err
}

// isEmpty: opCurrent returns -1 (KErrNotFound) for an empty list.
func isEmpty(err error) bool {
	e, ok := err.(*sys.Error)
	return ok && e.Code == -1
}

// clean removes the separators of the call format (tabs, new lines) from a text.
func clean(s string) string {
	if !strings.ContainsAny(s, "\t\n\r") {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return ' '
		}
		return r
	}, s)
}
