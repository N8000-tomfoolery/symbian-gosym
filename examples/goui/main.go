// goui tests gosym/symbian/ui: title, a list, the Options menu, softkeys, notes and events. Every step and event
// goes to the debug log ("gosym log: goui ..."), so a test can follow it in the serial log.
package main

import (
	"fmt"
	"strings"
	"time"

	"gosym/symbian"
	"gosym/symbian/ui"
)

const (
	cmdRefresh = 1
	cmdSingle  = 2
	cmdDouble  = 3
	cmdBack    = 4
	cmdQuit    = 5
	cmdText    = 6
	cmdAsk     = 7
	cmdConfirm = 8
	cmdChoose  = 9
)

func logf(format string, a ...any) { symbian.Log("goui " + fmt.Sprintf(format, a...)) }

func main() {
	err := ui.Run(func(app *ui.App) error {
		must := func(what string, err error) {
			if err != nil {
				logf("FAIL %s: %v", what, err)
			} else {
				logf("ok %s", what)
			}
		}
		must("title", app.SetTitle("Go UI test"))
		must("menu", app.SetMenu(
			ui.Item{ID: cmdRefresh, Text: "Refresh"},
			ui.Item{ID: cmdSingle, Text: "Single lines"},
			ui.Item{ID: cmdDouble, Text: "Two lines"},
			ui.Item{ID: cmdBack, Text: "Back softkey"},
			ui.Item{ID: cmdText, Text: "Text view"},
			ui.Item{ID: cmdAsk, Text: "Ask text"},
			ui.Item{ID: cmdConfirm, Text: "Confirm"},
			ui.Item{ID: cmdChoose, Text: "Choose"},
			ui.Item{ID: cmdQuit, Text: "Quit"},
		))
		list := app.List()
		style := ui.Double
		n := 0
		fill := func() {
			n++
			rows := []ui.Row{
				{"Refresh " + fmt.Sprint(n), time.Now().Format("15:04:05")},
				{"Goroutines", "two lines per row"},
				{"Tab\tand\nnew line", "are made spaces"},
			}
			for i := 0; i < 12; i++ {
				rows = append(rows, ui.Row{fmt.Sprintf("Row %d", i+4), fmt.Sprintf("detail %d", i+4)})
			}
			must("items", list.SetItems(style, rows))
		}
		fill()
		cur, err := list.Current()
		logf("current %d %v", cur, err)
		must("set current", list.SetCurrent(1))

		// The title shows a clock: Go keeps running while the user works the UI. While a dialog is open, each title
		// update that completes is logged: the main thread runs Go's calls during the dialog too.
		dialog := false
		go func() {
			for {
				time.Sleep(time.Second)
				err := app.SetTitle("Go UI " + time.Now().Format("15:04:05"))
				if dialog {
					logf("title during dialog: %v", err)
				}
			}
		}()

		for ev := range app.Events() {
			logf("event %s id %d index %d", ev.Kind, ev.ID, ev.Index)
			switch ev.Kind {
			case ui.Command:
				switch ev.ID {
				case cmdRefresh:
					fill()
				case cmdSingle:
					style = ui.Single
					fill()
				case cmdDouble:
					style = ui.Double
					fill()
				case cmdBack:
					must("softkeys back", app.SetSoftkeys(ui.OptionsBack))
				case cmdText:
					var b strings.Builder
					for i := 1; i <= 60; i++ {
						fmt.Fprintf(&b, "Line %d of a long text. Up and down scroll it.\n", i)
					}
					must("text", app.SetText(b.String()))
				case cmdAsk:
					dialog = true
					s, err := app.AskText("Your name:", "gopher", 20)
					dialog = false
					logf("asktext %q (%d bytes) %v", s, len(s), err)
				case cmdConfirm:
					dialog = true
					yes, err := app.Confirm("Is this a Nokia 5800?")
					dialog = false
					logf("confirm %v %v", yes, err)
				case cmdChoose:
					dialog = true
					i, err := app.Choose("Pick a colour", "Red", "Green", "Blue")
					dialog = false
					logf("choose %d %v", i, err)
				case cmdQuit:
					must("quit", app.Quit())
				}
			case ui.Open:
				must("note", app.Note(ui.Info, fmt.Sprintf("Opened row %d", ev.Index)))
			case ui.Back:
				must("softkeys exit", app.SetSoftkeys(ui.OptionsExit))
			case ui.Exit:
				logf("exit")
				return nil
			}
		}
		return nil
	})
	if err != nil {
		logf("FAIL run: %v", err)
	}
}
