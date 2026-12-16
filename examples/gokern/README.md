# gokern: a Go program in the Symbian kernel

A logical device driver (`gosym.toml`: `kind = "ldd"`) whose work is done by Go code in a kernel thread. Design,
rules and results: `../../README.md`, section "Kernel drivers". `client/` is a gosym program that loads the driver and
calls each function.

| Function | Does |
|---|---|
| 0 | the input in upper case |
| 1 | SHA-256 of the input |
| 2 | text: ticks, free RAM, Go heap, goroutines, kernel waits, calls per function |
| 3 | sleeps the milliseconds in the input, then replies |
| 4 | allocates and drops 1 MB, runs the GC, replies with the heap before and after |
| 5 | fib(20..23) in 4 goroutines |
| 6 | panics (a nil map write): the driver's Go thread ends, later calls return KErrDied (-13) |
| 7 | starts watching process and thread events (each is logged with `Kern::Printf`) |
| 8 | text: the last 32 events |
| 9 | input: address and length (4 bytes each, little endian): that kernel-visible memory (`kernel.Read`) |
| 10 | input: ROM address + new bytes: `kernel.PatchROM` over zero bytes; needs WriteDeviceData (`kernel.Require`) |
| 11 | input: ROM address: `kernel.RestoreROM`; needs WriteDeviceData |
| 12 | needs TCB (`kernel.Require`): a test of the denial |
| HAL group 28 | function 0: the input in upper case; 1: ticks (`kernel.ServeHAL`) |

```
gosym build examples/gokern && gosym install examples/gokern
gosym build examples/gokern/client
gosym run examples/gokern/client -- watch     # all functions except 6, then the event watch
gosym run examples/gokern/client -- events    # the events the driver saw since
gosym run examples/gokern/client -- panic     # ends with function 6
gosym run examples/gokern/client -- hooks     # 9..12 and the HAL group; the client has WriteDeviceData
```

The driver's output (`gokern: ...`) and the client's (`gosym 1: ...`) are in the session's serial log. A loaded
driver stays until the phone restarts: restart the qembian session after a new build. `go test` in this directory
runs the handler on the PC (`kernel.Inject`).
