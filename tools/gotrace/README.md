# gotrace: BTrace analysed in the kernel

Captures kernel trace (BTrace) and lets Go in the kernel analyse it: CPU time and switches per thread, interrupts,
IDFCs. Use, limits and verified results: `../../README.md`, section "gotrace".

| Part | What |
|---|---|
| `main.go` | The program (gosym program, ReadDeviceData): starts a capture, waits, stops it, prints the report |
| `driver/` | `gotrace.ldd`: `kernel.TraceStart`/`TraceRead`/`TraceStop` and the analysis; functions 0 start (category mask, ring words), 1 stop, 2 report, for callers with ReadDeviceData |
