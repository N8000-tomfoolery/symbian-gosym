# godbg: gdb on the phone

A gdb server for Symbian programs on the 5800, on gosym's kernel debugger. Use, limits and verified results:
`../../README.md`, section "godbg".

| Part | What |
|---|---|
| `main.go`, `rsp.go` | The server (gosym program, AllFiles + NetworkServices): starts the program, runs it to its entry point, speaks gdb's remote protocol on a TCP port |
| `driver/` | `godbg.ldd`: attach, stops, registers, memory, breakpoints (`gosym/symbian/kernel` Debug*), all for callers with AllFiles |
| `symbian/target.cpp` | The debugged process (create without running, resume, kill, memory layout) |
| `testprog/` | `gdbtest`, the program the test debugs (`debug = true`: `build/gdbtest.debug.elf`) |

`go test` here runs the protocol against a fake target (`rsp_test.go`).
