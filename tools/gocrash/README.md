# gocrash: crash reports

Writes a report for every crash of a user thread on the 5800, from the kernel's exception event. Use, report format
and verified results: `../../README.md`, section "gocrash".

| Part | What |
|---|---|
| `main.go`, `rom.go` | The program (gosym program, ReadDeviceData): takes reports from the driver, names addresses through the XIP ROM directory, prints them and saves `crash-TICKS.txt` per crash |
| `driver/` | `gocrash.ldd`: `kernel.WatchCrashes` and a queue of 32; function 0 gives the next report (`Crash.Bytes`), for callers with ReadDeviceData |
| `testcrash/` | `testcrash`: writes to address 8 in its own C code, or with the argument `rom` in `Mem::Copy` of `euser.dll` |
