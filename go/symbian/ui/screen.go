package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gosym/symbian/internal/sys"
	"gosym/symbian/ipc"
)

// Screen is what a gosym app shows, as data: for test tools and remote control (README "Screen as data"). The app
// describes its own controls (runtime/uiglue.cpp, EOpDescribe), so the texts are exact and the rectangles are where
// the rows and softkeys are on the screen.
type Screen struct {
	App      uint32    `json:"-"`
	Title    string    `json:"title"`
	Softkeys []Softkey `json:"softkeys"`
	View     string    `json:"view"`           // "list" or "text"
	List     *ListView `json:"list,omitempty"` // the main list (View "list")
	Text     string    `json:"text,omitempty"` // the text view's text (View "text")
	Menu     *Menu     `json:"menu,omitempty"` // the Options menu while it is open
	Dialog   *Dialog   `json:"dialog,omitempty"`
}

// Rect is a rectangle in screen pixels. W == 0: not on the screen.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Softkey is the left or right softkey of the button group on top (the app's, the menu's or a dialog's).
type Softkey struct {
	Pos     string `json:"pos"`   // "left", "right"
	Command int    `json:"cmd"`   // the command id (EAknSoftkey...)
	Label   string `json:"label"` // Options, Back, Exit, Cancel, OK, Select, Yes, No, Done, Close, Open, Show; "" for others
	Rect    Rect   `json:"rect"`
}

// ListView is a list box: the app's list or a dialog's.
type ListView struct {
	Count   int       `json:"count"`
	Current int       `json:"current"` // the highlighted row, -1 when empty
	Top     int       `json:"top"`
	Bottom  int       `json:"bottom"`
	Rows    []ListRow `json:"rows"`
}

type ListRow struct {
	Index  int    `json:"index"`
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	Rect   Rect   `json:"rect"` // W == 0: scrolled out of view
}

// Menu is the open Options menu.
type Menu struct {
	Selected int        `json:"selected"`
	Items    []MenuItem `json:"items"`
}

type MenuItem struct {
	Index int    `json:"index"`
	ID    int    `json:"id"` // the Item.ID the program gave; -1 for the system's items
	Text  string `json:"text"`
}

// Dialog is one of the app's own dialogs while it is open.
type Dialog struct {
	Kind   string    `json:"kind"` // "text", "secret", "confirm", "choose"
	Prompt string    `json:"prompt"`
	Edit   string    `json:"edit,omitempty"` // the editor's text ("secret": one * per character)
	List   *ListView `json:"list,omitempty"` // "choose"
}

const (
	opDescribe = 15
	opSetEdit  = 16
)

// SetDialogText sets the text of the app's open text dialog (AskText, AskSecret) as if it was typed: for test tools.
// An error when no text dialog is open.
func (a *App) SetDialogText(text string) error {
	_, err := a.call(opSetEdit, 0, []byte(text))
	return err
}

// Describe returns the app's screen.
func (a *App) Describe() (*Screen, error) {
	b, err := a.describeRaw()
	if err != nil {
		return nil, err
	}
	return ParseScreen(string(b))
}

func (a *App) describeRaw() ([]byte, error) {
	for size := 8 << 10; ; size *= 4 {
		out := make([]byte, size)
		n, err := a.callOut(opDescribe, 0, nil, out)
		if err != nil {
			var e *sys.Error
			if errors.As(err, &e) && e.Code == -9 && size < 1<<20 { // KErrOverflow
				continue
			}
			return nil, err
		}
		return out[:n], nil
	}
}

// ScreenServer is the IPC server name of the screen description of the app with UID3 uid. Every gosym UI app runs
// it; only clients with the capability SwEvent may read it (they can operate the app anyway).
func ScreenServer(uid uint32) string { return fmt.Sprintf("gosym.ui.%08x", uid) }

const capSwEvent = 12 // TCapability ECapabilitySwEvent

var screenVersion = ipc.Version{Major: 1}

func (a *App) serveScreen() {
	srv, err := ipc.Serve(ScreenServer(sys.OwnSID()))
	if err != nil {
		return // another instance has it
	}
	for ev := range srv.Events() {
		if ev.Kind != ipc.Request {
			continue
		}
		m := ev.Msg
		if !m.HasCapability(capSwEvent) {
			m.Complete(-46) // KErrPermissionDenied
			continue
		}
		if m.Function == 2 { // SetDialogText: arg 0 the text
			b, err := m.Read(0)
			if err == nil {
				err = a.SetDialogText(string(b))
			}
			var e *sys.Error
			switch {
			case err == nil:
				m.Complete(0)
			case errors.As(err, &e):
				m.Complete(e.Code)
			default:
				m.Complete(-2)
			}
			continue
		}
		b, err := a.describeRaw()
		switch {
		case err != nil:
			var e *sys.Error
			if errors.As(err, &e) {
				m.Complete(e.Code)
			} else {
				m.Complete(-2)
			}
		case len(b) > m.MaxLen(0):
			m.Complete(-9) // KErrOverflow: the client asks again with a larger buffer
		default:
			if err := m.Write(0, b); err != nil {
				m.Complete(-2)
				continue
			}
			m.Complete(len(b))
		}
	}
}

// ReadScreen asks the gosym app with UID3 uid for its screen (the caller needs the capability SwEvent).
func ReadScreen(uid uint32, timeout time.Duration) (*Screen, error) {
	s, err := ipc.Connect(ScreenServer(uid), screenVersion, -1)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	for size := 16 << 10; size <= 1<<20; size *= 4 {
		buf := make([]byte, size)
		p, err := s.Start(1, ipc.Out(buf))
		if err != nil {
			return nil, err
		}
		var deadline time.Time
		if timeout > 0 {
			deadline = time.Now().Add(timeout)
		}
		res, err := p.Wait(deadline)
		if res.Code == -9 {
			continue
		}
		if err != nil {
			return nil, err
		}
		sc, err := ParseScreen(string(buf[:res.Len[0]]))
		if sc != nil {
			sc.App = uid
		}
		return sc, err
	}
	return nil, errors.New("ui: screen description too large")
}

// SetScreenDialogText sets the text of the open text dialog of the gosym app with UID3 uid (the caller needs the
// capability SwEvent).
func SetScreenDialogText(uid uint32, text string, timeout time.Duration) error {
	s, err := ipc.Connect(ScreenServer(uid), screenVersion, -1)
	if err != nil {
		return err
	}
	defer s.Close()
	p, err := s.Start(2, ipc.In([]byte(text)))
	if err != nil {
		return err
	}
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	_, err = p.Wait(deadline)
	return err
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ParseScreen parses the app's description lines (runtime/uiglue.cpp, TGsDescribe).
func ParseScreen(text string) (*Screen, error) {
	sc := &Screen{}
	lists := map[string]*ListView{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, "\t")
		n := func(i int) int {
			if i >= len(f) {
				return -1
			}
			v, err := strconv.Atoi(f[i])
			if err != nil {
				return -1
			}
			return v
		}
		s := func(i int) string {
			if i >= len(f) {
				return ""
			}
			return unescape(f[i])
		}
		rect := func(i int) Rect {
			r := Rect{n(i), n(i + 1), n(i + 2), n(i + 3)}
			if r.W < 0 {
				return Rect{}
			}
			return r
		}
		switch f[0] {
		case "app":
			if v, err := strconv.ParseUint(s(1), 16, 32); err == nil {
				sc.App = uint32(v)
			}
		case "title":
			sc.Title = s(1)
		case "softkey":
			sc.Softkeys = append(sc.Softkeys, Softkey{Pos: s(1), Command: n(2), Label: s(3), Rect: rect(4)})
		case "view":
			sc.View = s(1)
		case "text":
			sc.Text = s(1)
		case "list":
			l := &ListView{Count: n(2), Current: n(3), Top: n(4), Bottom: n(5)}
			lists[s(1)] = l
		case "row":
			if l := lists[s(1)]; l != nil {
				l.Rows = append(l.Rows, ListRow{Index: n(2), Rect: rect(3), Text: s(7), Detail: s(8)})
			}
		case "menu":
			sc.Menu = &Menu{Selected: n(1)}
		case "mitem":
			if sc.Menu != nil {
				sc.Menu.Items = append(sc.Menu.Items, MenuItem{Index: n(1), ID: n(2), Text: s(3)})
			}
		case "dialog":
			sc.Dialog = &Dialog{Kind: s(1), Prompt: s(2)}
		case "edit":
			if sc.Dialog != nil {
				sc.Dialog.Edit = s(1)
			}
		}
	}
	sc.List = lists["main"]
	if sc.Dialog != nil {
		sc.Dialog.List = lists["dialog"]
	}
	return sc, nil
}
