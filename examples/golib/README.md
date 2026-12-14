# golib: self-test of the Go Symbian packages

A gosym project that tests `gosym/symbian/property`, `gosym/symbian/ipc` and `gosym/symbian/metrics` in one process
(`../../README.md`, section "Symbian packages"). UID3 0xE5800A96, no capabilities, no network.

```
./gosym run examples/golib          # qembian
./gosym metrics examples/golib      # afterwards: the published numbers (they stay until the phone restarts)
```

Expected (2026-12-14): 18 lines `ok`, then `golib: 0 failed`. The checks:

- property: own category = UID3, define/set/get int and bytes, a watcher woken by a change (about 200 ms), a
  watcher deadline;
- ipc: serve (a second server with the same name fails with -11), connect, a call with ints, an echo with In/Out
  descriptors, a completion 300 ms later while another goroutine keeps running (the client wait does not block the
  program), an unknown function (-5), a missing server (-1);
- metrics: publish, the JSON read back from P&S, the per-metric integer keys.
