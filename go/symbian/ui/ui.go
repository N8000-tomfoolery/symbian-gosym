// Package ui gives a gosym program an S60 user interface (Avkon): the title, a list, the Options menu, softkeys
// and notes. The project needs ui = true in gosym.toml (tinygo-native); the app then has a window instead of
// the console, and fmt output goes only to the debug log.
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
	return f(a)
}

func (a *App) call(op, arg int, b []byte) (int, error) {
	id := sys.UICall(op, arg, b)
	if id < 0 {
		if id == -5 {
			return 0, ErrNoUI
		}
		return 0, sys.Err("ui call", id)
	}
	r, _ := sys.AwaitPoll(func() int { return sys.UIPoll(id) }, time.Time{})
	sys.UIRelease(id)
	_ = b // the main thread read b in place: keep it alive until here
	return r, sys.Err("ui call", r)
}

// pollEvents moves UI events to the channel (1 ms to 20 ms between polls when idle).
func (a *App) pollEvents() {
	sleep := time.Millisecond
	for {
		r, kind, id, index := sys.UINext()
		if r == 1 {
			a.events <- Event{Kind(kind), id, index}
			sleep = time.Millisecond
			continue
		}
		if r < 0 {
			close(a.events)
			return
		}
		time.Sleep(sleep)
		if sleep < 20*time.Millisecond {
			sleep *= 2
		}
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

// List is the app's list view.
func (a *App) List() *List { return &a.list }

// List is the main view: a list of rows.
type List struct{ app *App }

// SetItems replaces the rows. The highlight stays on the same index where possible.
func (l *List) SetItems(style Style, rows []Row) error {
	var b strings.Builder
	for i, r := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(clean(r.Text))
		if style == Double {
			b.WriteByte('\t')
			b.WriteString(clean(r.Detail))
		}
	}
	_, err := l.app.call(opItems, int(style), []byte(b.String()))
	return err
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
