# gotop

Shows the gosym programs that run on the phone, like `top` for Go programs. It refreshes every 2 seconds.

```
gotop 02:44:50  2 Go program(s)
  PID NAME          CPU%  CPU s THR
  218 gobusy           -      -   3
  266*gotop            -      -   3

gobusy pid 218 uid e5800a9b
 code 132K data 47K prio 250/0
 uptime_s       11s
 heap_alloc     577K
 live_objects   240
 goroutines     6
 loops          183

gotop pid 266 uid e5800a9a
 code 209K data 47K prio 350/0
 no metrics (add gosym/symbian/metrics/auto)
```

(qembian, 2026-12-15: `gobusy` is a test program with `metrics.Counter("loops")`.)

- Programs: every gosym EXE (both backends) runs Go in a thread named `gosym`; `gosym/symbian/proc` finds them
  through it. Programs without metrics are listed too. `*` marks gotop itself.
- CPU: CPU time of the Go thread (`RThread::GetCpuTime`); `-` when the kernel does not count it. CPU% is the change
  since the last refresh. The kernel counts it only when it is built with `MONITOR_THREAD_CPU_TIME`
  (`kernel/eka/kernel/sexec.cpp`, else `KErrNotSupported`). qembian's kernel is not: the columns show `-` there.
  [doubt] Whether the real 5800's kernel has it is not checked.
- Metrics: what the program publishes with `gosym/symbian/metrics` (`metrics.Read`). The short view leaves out
  `heap_sys`, `total_alloc`, `mallocs` and `frees`; `-all` shows them.
- No capabilities are needed.

Options (command line): `-once` (one snapshot, then exit), `-every N` (seconds), `-all`.

Limits: the console has no key input, so there is no selection or sort. Close gotop with the phone's red key or the
task list ([doubt] not tried on the phone). A list with softkeys needs a Symbian UI library in gosym (not done yet).

```
gosym run tools/gotop -- -once     # snapshot in qembian
gosym install tools/gotop          # menu entry in qembian
gosym package tools/gotop          # build/gotop.sisx for the phone
```

Verified in qembian (2026-12-15, session `sydb-gotop`): both programs found, the metrics of `gobusy` read, the
refresh mode clears the screen and redraws every ~2.2 s (0.15 s per frame). Not tested on the real 5800.
