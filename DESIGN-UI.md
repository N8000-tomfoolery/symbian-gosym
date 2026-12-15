# Design: a UI library for gosym (Avkon)

Status (2026-12-15): steps 1 to 3 done, verified in qembian with `examples/goui` and `tools/gotop`: title, list,
text view, menu, softkeys, notes, the three queries, events. Next: step 4 when an app needs it. Markers: [verified] (with the evidence), [inferred] (best
guess, with the reason), [doubt] (open question).

## Goal

Go programs get a real S60 5th Edition user interface: title, a list, the Options menu, softkeys, notes and
queries, with touch. The program needs no C++ of its own. First user: `tools/gotop` (a list of the Go programs,
Options > Sort, Details, Refresh).

Out of scope for the first version: custom drawing (a canvas), forms and setting lists, several views, icons in
lists, the status pane beyond the title.

## Facts that set the design

| Fact | Evidence |
|---|---|
| Go runs in a worker thread named `gosym` with an 80 KB stack and its own heap. The main thread only waits for it. | `runtime/e32glue.cpp` (`E32Main`, `Worker`) [verified] |
| symdev gives every EXE an 8 KB main-thread stack and a 1 MB heap (it ignores `EPOCSTACKSIZE`, `EPOCHEAPSIZE`). | `apps/DEVELOPING.md` section 4 [verified] |
| Avkon apps with list boxes run on that 8 KB stack: navi5800, diag5800, vmodemui. A larger heap: `UserHeap::ChunkHeap` + `User::SwitchHeap` before `EikStart::RunApplication`. | `apps/DEVELOPING.md` (navi5800, qembian 2026-12-14) [verified] |
| The SDK tree that gosym builds against (S60 3rd FP2 + Open C) has `avkon.rh`, `avkon.rsg`, `aknlists.h`, `eikstart.h` and `avkon`, `eikcore`, `eikcoctl`, `eikctl`, `cone`, `apparc`, `bafl` import libraries. | `work/sdk/s60_3rd_fp2-openc17/epoc32` [verified 2026-12-15] |
| symdev compiles `START RESOURCE` blocks of the `.mmp` and puts the `.rsc` and `_reg.rsc` in the package. | `apps/hello5800/build/hello5800.pkg` lines 8-9 [verified] |
| Go waits for Symbian requests by polling (`sys.Await`), and the IPC server already moves events from a C++ thread to Go through a locked queue (`gs_srv_next`). | `runtime/symrt.cpp`, `go/symbian/internal/sys/sys.go` [verified] |
| `sydb ui` reads the foreground app's title, softkeys, list items and highlight through uiprobe, on the 5800 in qembian. | `work/qembian/docs/ui-automation.md` (5800: works, 2026-12-13) [verified]. Tests of the library can use it. |
| Avkon and CONE objects belong to the thread that made `CEikonEnv`. Another thread must not call them. | Standard Symbian rule [inferred: not tested here; the design does not depend on breaking it] |

## Threads

```
main thread (8 KB stack, Avkon)                       worker thread "gosym" (80 KB stack, Go)
------------------------------------                  ---------------------------------------
E32Main -> heap switch -> EikStart::RunApplication
CGsAppUi::ConstructL
  starts the worker thread  ------------------------> Go main()
  CGsCallPump (active object)                          ui.App calls: SetTitle, SetItems, Note, Query ...
     <---- call queue + RThread::RequestComplete ----     (gs_ui_call: copy the arguments, signal the pump)
     runs the call on Avkon, stores the result  ------>  sys.Await(id) gets the result (query text, choice)
  list box observer, menu, softkeys, exit
     ----- event queue (locked) ---------------------->  gs_ui_next: Command, Select, Open, Exit, Resize
CGsAppUi::Exit  <-------- call "exit" ---------------  Go main returns
```

- Go never touches an Avkon object. Every UI action is a call record in a queue. The worker signals the pump's
  `TRequestStatus` with `RThread::RequestComplete` (the worker keeps a handle to the main thread).
- The pump runs on the main thread's active scheduler, so it runs between key and pointer events. A modal dialog
  (query, note with wait) runs its own nested scheduler: the pump still runs during it [verified in step 2; first guess: nested
  `CActiveSchedulerWait` services all active objects], so Go calls made during a dialog do not block.
- Calls with a result (a text query, a list query) return a request id. Go waits with `sys.Await`, as for IPC.
- Events from the UI (menu command, list selection, Exit softkey, focus change) go into a queue under the same lock
  pattern as the IPC server. Go reads them with `gs_ui_next` in a goroutine and sends them on a channel.
- Exit: the Exit softkey sends an `Exit` event and does not end the app. Go decides and returns from main (or calls
  `app.Exit()`); then the main thread calls `CAknAppUi::Exit`. When the user closes the app from the task list,
  the framework ends it; the worker dies with the process [inferred].
- Strings: Go sends UTF-8. The main thread converts to UTF-16 into its own heap. No memory of one thread's heap is
  freed by the other.

## Go API (first version)

```go
import "gosym/symbian/ui"

func main() {
	ui.Run(func(app *ui.App) error {
		app.SetTitle("gotop")
		list := app.List(ui.DoubleStyle)                 // the main view is a list
		app.SetMenu(ui.Item{ID: 1, Text: "Refresh"}, ui.Item{ID: 2, Text: "Sort by CPU"})
		list.SetItems([]ui.Row{{"golib", "pid 412, 3 threads"}})
		for ev := range app.Events() {
			switch ev.Kind {
			case ui.Command: // ev.ID from the menu
			case ui.Open:    // ev.Index: the user tapped or pressed select on a row
			case ui.Exit:
				return nil
			}
		}
		return nil
	})
}
```

| Part | Avkon class | Calls / events |
|---|---|---|
| Title | `CAknTitlePane` | `SetTitle` |
| List view | `CAknSingleStyleListBox`, `CAknDoubleStyleListBox` in one container control | `SetItems`, `SetCurrent`, `Current`; events `Select` (highlight moved), `Open` |
| Text view | read-only `CEikRichTextEditor` [inferred: scrolls by itself, touch included] | `SetText` (an alternative to the list) |
| Options menu | one empty `MENU_PANE` in the resource, filled in `DynInitMenuPaneL` | `SetMenu`; event `Command` |
| Softkeys | `R_AVKON_SOFTKEYS_OPTIONS_EXIT`, `..._OPTIONS_BACK` | `SetSoftkeys`; events `Command` / `Exit` |
| Notes | `CAknInformationNote`, `CAknErrorNote`, `CAknConfirmationNote` | `Note(kind, text)` |
| Queries | `CAknTextQueryDialog`, `CAknQueryDialog` (yes/no), `CAknListQueryDialog` | `AskText`, `Confirm`, `Choose` (blocking for the goroutine only) |

The program can still print with `fmt`: in a UI build stdout and stderr go only to the debug log (no console).

## Build and package (gosym script)

`gosym.toml` gets `ui = true` (the default stays the console; `ui` and `console` exclude each other). With it gosym:

1. Adds `runtime/uiglue.cpp` (App, Document, AppUi, container, pump, queues) and compiles `e32glue.cpp` with
   `GOSYM_UI` (then `E32Main` calls `EikStart::RunApplication` and the AppUi starts the worker).
2. Generates `NAME.rss` (`EIK_APP_INFO` with the Options/Exit softkeys and the empty menu pane,
   `LOCALISABLE_APP_INFO` with the caption) and `NAME_reg.rss`, as in `apps/hello5800/data/`, and adds two
   `START RESOURCE` blocks to the `.mmp`.
3. Adds the libraries `apparc cone eikcore eikcoctl eikctl avkon bafl gdi egul`.
4. Icon: optional `icon = "gfx/NAME.svg"` in `gosym.toml`, passed to symdev (`icon` in `[symbian]`, as hello5800).
5. Main-thread heap: 4 MB `ChunkHeap` before `EikStart::RunApplication` (as navi5800). The Go heap stays in the
   worker as now.

The `gosym` script has uncommitted changes of another session (the `gc` option). Coordinate before step 1-4.

## Tests

- `examples/goui`: a self-test that sets a title, a list and a menu, then waits for scripted events.
- In qembian: `gosym install`, `sydb launch UID`, then `sydb ui --json` checks the title, softkeys and list rows;
  `sydb key` / `sydb ui select TEXT --open` drive it; the program logs each event (`symbian.Log`) for the check.
- Regression: an Exit while a query is open; many quick `SetItems` calls; a Go panic (the app must close and log).

## Plan

| Step | What | Done when |
|---|---|---|
| 1. Spike | `ui = true` in the gosym script, `uiglue.cpp` with title + one list + Exit, `gs_ui_call`/`gs_ui_next` | A Go program shows a list in qembian; `sydb ui` reads its rows and title; Exit ends it |
| 2. Core | Menu, softkeys, notes, the three queries, text view, events | `examples/goui` passes in qembian |
| 3. gotop v2 | gotop on `ui` (list of programs, Options: Refresh, Sort, Details) | Runs in qembian and on the S24 app |
| 4. Later | Canvas (`CCoeControl::Draw` from a Go command list), several views, setting lists, icons | One by one, when an app needs it |

## Results of the spike (qembian, 2026-12-15)

- [verified] Avkon in the main thread and Go in the worker work together: calls, events, the title updated every
  second from a goroutine (also while the Options menu is open), Exit from Go (`Quit`) and from the softkey.
- [verified] Touch: the first tap on a row gives `EEventItemClicked` (highlight); a tap on the highlighted row gives
  `EEventItemDoubleClicked` (open). The select key gives `EEventEnterKeyPressed`.
- [verified] Every Go menu item showed twice (screenshot). Cause: `DynInitMenuPaneL` ran twice for the same pane
  [inferred]. Fixed: Go's items are removed before they are added (screenshot after the fix: once).
- [verified] symdev puts the generated `.rsc` and `_reg.rsc` in the package; `sydb launch 0xe5800a9b` starts the app
  (apparc found the registration). The menu entry and its caption were not looked at.
- [doubt] One tap on the highlighted row, about 1 s after the first tap, gave no event; the next tap did. Not
  repeated.
- [doubt] At start the log shows two PlatSec warnings (ReadDeviceData, a P&S Get by the app's main thread). The app
  works. Probably Avkon start-up code [inferred]; check whether hello5800 shows the same.

## Results of step 2 (qembian, 2026-12-15)

- [verified] The pump runs while a modal query waits in its nested scheduler: the clock goroutine's `SetTitle` calls
  completed every second while a text query was open (goui log "title during dialog: <nil>").
- [verified] `AskText` (OK, typed text), `Confirm` (Yes, No), `Choose` (an option, Cancel = `ErrCancel`).
- [verified] A typed `ö` reaches Go as 2 bytes (correct UTF-8). The debug log shows it as `Ã¶`: the log path
  (`gs_log` -> RDebug -> serial log) encodes twice, not the UI.
- [verified] The text view: read-only editor, scrolls with up and down. Without a skin background context it drew
  green text on white; with `CAknsBasicBackgroundControlContext` and the skin's text colour (`QsnTextColors` CG6)
  it matches the list. Margins must be set before the editor gets its size.
- [doubt] The scroll bar thumb of the text view does not move when the text scrolls (`MoveDisplayL` +
  `UpdateScrollBarsL`, which works through a `CIdle` in the editor). Cosmetic.

## Open doubts

- [doubt] Is 8 KB enough for the main thread with the pump and the dialogs? The C++ side stays small; if not, raise
  `iStackSize` (E32 header offset 0x40) after the build, like `scripts/e32-setcap.py` patches the capabilities
  (same header CRC rule).
- [doubt] qembian runs the 5800's own ROM, so Avkon is the same as on the phone. The kernel and the timing are not.
  The real phone is not tested.
- [doubt] At app exit the app UI kills the worker and then cancels the pump, which takes the UI lock. If the worker
  dies while it holds that lock (a few instructions in `gs_ui_call` / `gs_ui_next`), the exit would hang. Not seen;
  a fix is to cancel without the lock once the worker is dead.
- [doubt] Started as a plain process (`RProcess::Create`, `sydb run`) instead of through the app launcher, the app
  dies in `CAknAppUi::BaseConstructL`: USER 23 (16-bit descriptor overflow, in Bafl, called from Avkon) when the
  EXE is on C: and its resources on E:, KERN-EXEC 3 when both are on E: (qembian 2026-12-15, `sydb catch`). Through
  `sydb launch` it works. Not known whether hand-written Avkon apps (hello5800) behave the same. `gosym run`
  refuses `ui = true` for now.
- [inferred] Installs right after packaging failed with -10254 (installer log: CertificateValidationError); the same
  package installed a minute later (once the app was running at the first try, once it was not). The package is signed with a certificate
  made at packaging time, and the phone's clock was about 30 s behind the PC (Go's UTC time in the title against
  the PC), so the certificate is not yet valid on the phone. (First guess, the app file in use: wrong.)
