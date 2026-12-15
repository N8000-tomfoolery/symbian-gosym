# goui

Test of `gosym/symbian/ui` (`ui = true`): title with a clock (updated from a goroutine), a list of 15 rows,
the Options menu (Refresh, Single lines, Two lines, Back softkey, Text view, Ask text, Confirm, Choose, Quit),
notes, the text view, the three queries, the Back and Exit softkeys. While a query is open, each title update that
completes is logged (`title during dialog`). Each
step and event goes to the debug log as `gosym log: goui ...` (`ok ...`, `FAIL ...`, `event KIND id N index N`).

```
gosym install examples/goui --session sydb-goui     # then: sydb launch 0xe5800a9b
sydb --session build/sydb-goui ui                    # title, softkeys, rows, highlight
sydb --session build/sydb-goui key down ok           # select, open (a note "Opened row N")
sydb --session build/sydb-goui tap 120 265           # first tap: highlight; tap on the highlighted row: open
sydb --session build/sydb-goui log --grep 'goui'     # what Go saw
```

Run 2026-12-15 in qembian: all steps `ok`, events for key and tap, menu commands 2 and 4 and 5, Back, Exit; the
app ends on Exit and on Quit (no panic).
A second run the same day: text view (scrolls by key), Ask text (OK; `ö` = 2 bytes), Confirm (Yes, No), Choose
(Green = 1, Cancel), title updates during the queries.