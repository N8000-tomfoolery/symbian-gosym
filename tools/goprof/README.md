# goprof: a sampling profiler for the phone

Samples the interrupted pc and thread from the kernel's timer interrupt and names the hot functions of Go and C code
on the PC. Use, method and verified results: `../../README.md`, section "goprof".

| Part | What |
|---|---|
| `main.go`, `rom.go`, `symbian/run.cpp` | The program (gosym program, ReadDeviceData): starts the driver, optionally the program to profile, writes the profile file and prints samples per code segment and thread |
| `driver/` | `goprof.ldd`: `kernel.ProfileStart`/`ProfileRead` (the samples) and `kernel.TraceStart` with categories 3 and 9 (thread, process and code segment names); makes the profile text. Functions for callers with ReadDeviceData |
| `report/` | `goprof-report`, the PC side (its own module, standard library only): per code segment, thread and function, with symbols from ELF files |

Profile format (text, one record per line): `goprof 1`; `period TICKS TICK_US`; `seconds S`; `samples N taken N
dropped N`; `modes MODE=N ...` (cpsr mode of the interrupted code: 10 user, 13 supervisor); `seg TEXT_ADDR SIZE NAME`
(code segments, from BTrace); `thread NTHREAD NAME`; `s PC NTHREAD COUNT`; `rom CODE_ADDR SIZE NAME` (the XIP ROM's
executables, added by the program). Numbers in hex except counts and seconds.
