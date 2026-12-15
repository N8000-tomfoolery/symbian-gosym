# gotop

An S60 app that shows the gosym programs that run on the phone, like `top` for Go programs. Built with
`gosym/symbian/ui` (`ui = true`).

- **Overview:** one row per program: name, CPU% (when the kernel counts it), and PID, heap, goroutines and uptime
  (when the program publishes metrics). The list refreshes every 2 s and keeps the highlight on the same program.
  `(this app)` marks gotop itself.
- **Details:** open a row (select key, or a tap on the highlighted row): process name, PID and UID, CPU time,
  threads, code and data size, priorities, and the program's metrics. Back returns to the overview. If the program
  ends, the view says "Ended".
- **Options:** Details, Refresh, Sort by name / CPU / heap. In the details: Refresh, All metrics (also `heap_sys`,
  `total_alloc`, `mallocs`, `frees`) or Main metrics only.
- No capabilities are needed.

Where the numbers come from:

- Programs: every gosym EXE runs Go in a thread named `gosym`; `gosym/symbian/proc` finds them through it. Programs
  without metrics are listed too.
- CPU: CPU time of the Go thread (`RThread::GetCpuTime`). The kernel counts it only when it is built with
  `MONITOR_THREAD_CPU_TIME` (`kernel/eka/kernel/sexec.cpp`, else `KErrNotSupported`). qembian's kernel is not: there
  the overview shows no CPU% and the details say "not counted by this kernel". [doubt] Whether the real 5800's
  kernel has it is not checked.
- Metrics: what the program publishes with `gosym/symbian/metrics` (`metrics.Read`).

```
gosym install tools/gotop          # then start it from the menu, or: sydb launch 0xe5800a9a
gosym package tools/gotop          # build/gotop.sisx for the phone
```

An install right after packaging can fail with -10254 in qembian; install again a minute later (gosym README, "User
interface"). `gosym run` does not work for an app (`ui = true`; README "User interface").

Verified in qembian (2026-12-15, with a test program that publishes metrics): overview with both programs, highlight
kept across refreshes, details by key, Back, the menu (sorting changes the offered items), "Ended" after the other
program was killed, Exit. Not tested on the real 5800.

On the S24 app (2026-12-15, installed with `sydb sis install` through the shared `sydb-s24` session): starts from
`sydb launch`, overview and details work; the S24's hosted kernel does not count CPU time either.
