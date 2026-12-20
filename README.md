# symbian-gosym

`gosym` builds a normal Go project as a Symbian 9.4 (S60 5th Edition) program: an EXE or a self-signed `.sisx`.
It comes with Go packages for Symbian services (Publish & Subscribe, client/server IPC, metrics, networking), so
programs need no C++ of their own, and with gdb support for debugging in an emulator.

Developed on and for the Nokia 5800 XpressMusic (RM-356, firmware v60.0.003). The output should run on other
S60 5th Edition phones and probably on S60 3rd Edition FP2 (Open C 1.7); that is not tested.

Two backends:

```
wasm:    Go project --(tinygo or go, GOOS=wasip1)--> app.wasm --(wasm2c)--> app.c --(GCCE 12.1 + Open C 1.7, symdev)--> NAME.exe
native:  Go project --(tinygo, linux/arm GOARM=5)--> LLVM IR --(svc rewrite, llc)--> app.o --(symdev link + native.c)--> NAME.exe
```

Both give native ARM code; no interpreter runs on the phone. The native backend (`compiler = "tinygo-native"`)
is much faster and smaller and has files, networking and TLS; the wasm backend has the full Go runtime
(`compiler = "go"`).

## Status

| Part | State |
|---|---|
| Both backends, goroutines, timers, files (native) | works in emulation (qembian with the 5800 ROM) |
| Networking (`net`, `net/http`) and Go's own `crypto/tls` (native) | works in emulation (qembian's emulated WLAN) |
| Go packages for P&S, IPC, metrics | works in emulation (`examples/golib`: 18 checks) |
| Source-level debugging, goroutine list, Go value printers (gdb) | works in emulation only |
| Kernel drivers and extensions (`kind = "ldd"`, `"kext"`, package `gosym/symbian/kernel`) | works in emulation, on qembian's kernel and on Nokia's own 9.4 kernel |
| Real Nokia 5800 | **not tested yet** |

## Requirements

- Linux with [Nix](https://nixos.org): gosym takes Go, TinyGo (0.41), wabt, LLVM 20 (`llc`, must match TinyGo's
  LLVM) and gcc from nixpkgs.
- The GCCE 12.1 cross compiler (`arm-none-symbianelf-*`, built from
  [GCC4Symbian](https://github.com/fedor4ever/GCC4Symbian)) and [symdev](https://github.com/4akloon/symdev).
  Tested only with symdev built with two local patches (an S60 5th Edition package platform, privileged
  capabilities); plain symdev is not tested. Set `SYMDEV_ENV` to a script that gosym sources and that puts
  `symdev` on `PATH` and sets `SYMDEV_GXX` and `SYMDEV_LD` to GCCE's `g++` and `ld`; or set those yourself.
- An S60 SDK tree with Open C 1.7 (`epoc32/include/stdapis`), for example the S60 3rd Edition FP2 SDK with the Open C
  plugin: set `OPENC_EPOCROOT` to it.
- For `run`, `install`, `metrics`, `debug`, `dbg`: [qembian](https://github.com/emgfc/qembian) with a 5800 ROM (set
  `QEMBIAN` to the checkout; `QEMBIAN_DEVICE` is its device profile, default `nokia-5800-rm356@60.0.003`;
  optional `GOSYM_SEED`: a run directory that new sessions start from, `sydb start --seed`). qembian runs in
  podman; `PODMAN_NO_KEEPID` defaults to 1.

`gosym doctor` checks all of this.

## Quick start

```
./gosym doctor                     # check the toolchain
./gosym new ~/src/hello            # project from the template (gosym.toml, go.mod, main.go)
./gosym host ~/src/hello           # run on the PC (fast check)
./gosym run ~/src/hello -- a b     # build, run in qembian, show the output
./gosym install ~/src/hello        # .sisx into qembian: the app is in the phone's menu
./gosym package ~/src/hello        # -> ~/src/hello/build/hello.sisx for the real phone
```

Put this directory on your `PATH` to type `gosym ...`. The script finds its files from its own location (a symlink
to it works). Examples: `examples/gowasm` (runtime test), `examples/gonet` (networking), `examples/gotls` (TLS),
`examples/golib` (the Symbian packages), `examples/gohttp2` (HTTP/2), `examples/gohttp3` (HTTP/3), `examples/gogrpc` (gRPC). `examples/goui` (an app with the S60 UI). `examples/gocbs` (cell broadcast messages), `examples/gohw` (vibration, lights, sound), `examples/goalert` (an alert app: cell broadcast warning, foreground, sound, vibration, light), `examples/gosyslog` (system events: thread exits, Connection Monitor, P&S system keys, `C:\Logs`). `examples/gokern` (a kernel driver in Go, with its client in `examples/gokern/client`). `examples/golchan` (a driver with Symbian's logical channel model: `RBusLogicalChannel` clients, DoRequest, DoCancel; section "Logical channels"). `examples/gobootlog` (a Go kernel extension that records the boot). Tools: `tools/godbg` (gdb on the phone, section "godbg"), `tools/gocrash` (crash reports, section "gocrash"), `tools/gotrace` (BTrace analysed in the kernel, section "gotrace"), `tools/goprof` (a sampling profiler, section "goprof").
Tools: `tools/gotop` (the running gosym programs on the phone, with their metrics).

## Commands

| Command | Does |
|---|---|
| `new DIR [--name N] [--uid3 0xE...] [--compiler tinygo\|go\|tinygo-native]` | Make a project. Without `--uid3`, a random UID3 in 0xE0000000..0xEFFFFFFF |
| `build [DIR] [--compiler C] [--debug] [-- GO-BUILD-FLAGS]` | Make `DIR/build/NAME.exe` (with `--debug` also `NAME.debug.elf`) |
| `package [DIR]` | Build, then make the self-signed `DIR/build/NAME.sisx` |
| `host [DIR] [-- ARGS]` | Run on the PC: wasm backends compile the same C; tinygo-native makes a plain TinyGo PC build |
| `run [DIR] [--session S] [--wait SEC] [--screenshot PNG] [--stop] [-- ARGS]` | Build, run in qembian, print stdout, stderr and `symbian.Log` lines |
| `install [DIR] [--session S]` | Package and install in qembian (menu entry, starts with a console) |
| `metrics [DIR] [--session S] [--every SEC]` | Print the numbers the program publishes with `gosym/symbian/metrics` (qembian session) |
| `debug [DIR] [--break LOC]... [--wait SEC] [--session S] [-- ARGS]` | Debug build, start in qembian, gdb attached with symbols, breakpoints, run to the first one (section "Debugging") |
| `dbg [DIR] [--session S] -- ARGS` | `sydb dbg ARGS` in that session: `bt`, `eval EXPR`, `next`, `step`, `finish`, `continue`, `break LOC`, `delete`, `detach` |
| `clean [DIR]` | Remove `DIR/build/gosym` and the outputs |
| `doctor` | Check GCCE, symdev, the Open C SDK tree, qembian and the nixpkgs tools |
| `compile [DIR] [--compiler C] [-- GO-BUILD-FLAGS]` | The Go part of `build` only (native: TinyGo with gosym's patches to `app.o`; wasm: `app.c`). Needs no SDK or GCCE (section "Tests") |
| `test [DIR] [--arm\|--phone] [--session S] [-- ARGS]` | `go test` (ARGS, default `./...`) on the PC; `--arm`: each package with tests as a TinyGo binary for 32-bit ARM (GOARM=6) with gosym's patches, run under qemu-arm; `--phone`: the tests of the package in DIR as a gosym EXE in qembian (section "Tests") |
| `tinygoroot [--nethttp tinygo\|go]` | Print gosym's patched TinyGo root (made if needed), for plain `tinygo build` runs with gosym's patches |

With `kind = "ldd"` or `"kext"` in gosym.toml, `build` makes `DIR/build/NAME.ldd` and `install` copies it to `C:\sys\bin` of the
qembian session (section "Kernel drivers"); `run` and `package` refuse a driver.

`run` and `install` use the qembian session `$QEMBIAN/build/sydb-gosym` and start it if it does not run.
Stop it with `--stop` on the last run, or with `sydb ... --session build/sydb-gosym stop`.

## gosym.toml

```
name = "hello"            # EXE and package name: lower case letters, digits, _
uid3 = "0xebaf4cb8"       # unprotected range 0xE0000000..0xEFFFFFFF, unique per app
compiler = "tinygo"       # tinygo, go or tinygo-native
capabilities = []         # user capabilities only, e.g. ["NetworkServices"]
console = true            # text console window on the phone
heap_mb = 64              # maximum heap (wasm: the linear memory lives in it; native: a quarter is the Go heap's limit)
background_heap_mb = 64   # ui = true: heap_mb of the app's background process (ui.StartBackgroundProcess); default heap_mb
iap = 0                   # native networking: access point id; 0 = the phone asks at the first network use
nethttp = "tinygo"        # native: tinygo (TinyGo's net/http, smaller) or go (Go's own: HTTP/2; section "HTTP/2")
http = "system"           # native: net/http's default transport: system (the phone's HTTP stack) or go (section "System HTTP")
gc = "precise"            # native: TinyGo's GC, precise (default) or conservative (section "Memory")
fpu = "vfp"               # native: floating point on the VFP (default) or soft (section "Floating point")
stack_kb = 64             # native: the stack of every goroutine in KB (section "Goroutine stacks")
gc_percent = 100          # native: heap growth after a collection, free space as % of live data (section "Memory")
sources = []              # native: own Symbian C/C++ files (outside the Go package dir, e.g. ["symbian/srv.cpp"])
libraries = []            # native: extra Symbian libraries, e.g. ["efsrv.lib"]
debug = false             # native: keep debug info (DWARF) and optimise less; also --debug on the command line
ui = false                # native: true = an S60 app with a window (gosym/symbian/ui) instead of the console
autostart = false         # true: the phone's startup list starts the program at each boot (registered at install)
menu = true               # false: no entry in the phone's menu (a hidden app registration); not with ui = true
kind = "exe"              # exe; ldd: a kernel driver; kext: a kernel extension (section "Kernel drivers"; kheap_kb, kgstack_kb, kpriority)
                          # ldd/kext: kchannel = "logical" with kdevices, kversion, kunits, kinfo (section "Logical channels")
version = "1.0.0"
```

`--compiler` on the command line overrides `compiler`.

Own C/C++ code (native backend), when the Go packages below do not cover a Symbian API: list the files in `sources`
(keep them out of the Go package directory, for example in `symbian/`; headers next to them are copied too) and
libraries in `libraries`. Go calls them through cgo declarations; TinyGo's check link needs weak stand-ins in a `.c`
file of the package (pattern: `go/symbian/internal/sys/sys_native.c`). `console = false` gives a program without a
window, for example a server.

A program that must run at each boot: `autostart = true` adds a startup-list resource (`[UID3].rsc` in
`\private\101f875a\import`). Only the phone's installer registers it, so install the package on the phone (PC Suite,
or open the SIS on the phone); `gosym install` and `sydb sis install` skip that step. Verified on a real 5800 (S60 5th
Edition). With `menu = false` the program has a hidden app registration: it has no icon in the menu, but the startup
list, `RApaLsSession` and the file name still start it.

| Compiler | Backend | EXE size (`examples/gowasm`) | Build | Notes |
|---|---|---|---|---|
| `tinygo-native` | native | ~150 KB | ~10 s | Fastest by far (section "Speed"); files work; TinyGo's standard library subset |
| `tinygo` (0.41) | wasm | ~0.5 MB | ~15 s | Deep recursion can hit the call depth limit (below) |
| `go` (1.26) | wasm | ~4 MB | ~3 min first build (~3 GB RAM for the C compile), ~3 s when the Go code did not change | The full Go runtime and standard library |

Recommendation: `tinygo-native`, unless the program needs a package that TinyGo does not support.

## The program on the phone

The toolchain that built a program is in it: `symbian.GoVersion`, `symbian.TinyGoVersion`, `symbian.LLVMVersion`,
`symbian.GosymVersion` (gosym commit), and `symbian.Toolchain()` (`"go1.25.14; tinygo 0.41.1; llvm 20.1.8; gosym
d607dec"`). gosym sets them at link time (native backend, programs that import `gosym/symbian`).

| Go feature | On the 5800 |
|---|---|
| `fmt.Print*`, `os.Stdout`, `os.Stderr` | The console window and the debug log (lines `gosym 1:`, `gosym 2:`) |
| `os.Args` | `argv[0]` = name, then the process command line (spaces separate, "quotes" group) |
| `time.Now` | Phone time (UTC) |
| `time.Sleep`, timers | Real waits (`User::AfterHighRes`) |
| `crypto/rand` | `TRandom::RandomL` (random.dll in ROM) |
| Goroutines, channels, maps, GC | Yes (the Go or TinyGo runtime, compiled to ARM) |
| Files (`os.Open`, `ReadFile`, `WriteFile`, `Stat`, `Remove`, `Mkdir`, `MkdirAll`, `RemoveAll`, `File.ReadAt`/`WriteAt`, `Truncate`, `Sync`, `Chtimes`) | native: yes, through Open C; paths with `\` (`C:\Data\x`) or `/` (`E:/dir/file`): `os` treats both as separators (TinyGo patch 13); `Chtimes` sets the modification time only (Symbian keeps one time per file). Test: `tests/files`. wasm: not yet (`function not implemented`) |
| `net`, `net/http` (TCP, UDP, DNS, listen) | native: yes (section "Networking"; needs NetworkServices). wasm: no |
| `http.Get`, `http.DefaultClient` | native: through the phone's HTTP stack, so through gohttp when installed (section "System HTTP"); `http = "go"`: Go's own transport |
| `crypto/tls`, HTTPS | native: yes, Go's own TLS 1.3 and 1.2 (section "TLS"). Roots: `C:\etc\ssl\certs\ca-certificates.crt` |
| HTTP/2, connection reuse | native with `nethttp = "go"` (section "HTTP/2") |
| HTTP/3 (QUIC) | native with `nethttp = "go"` and quic-go (section "UDP and HTTP/3") |
| gRPC (grpc-go v1.82.0) | native: client in plaintext or over the phone's TLS stack, with gosym's module patches (section "gRPC") |
| Console control | A form feed (`\f`) in the output clears the console (`CConsoleBase::ClearScreen`). No key input (`os.Stdin` is end of file) |
| Directory listing (`os.ReadDir`, `File.ReadDir`) | native: yes (`opendir`/`readdir` of Open C behind `getdents64`). wasm: no |
| `os.Stdin` | End of file |
| `os.Getenv`, `os.Environ` | Empty at start (Symbian processes have no environment; `runtime/native.c`). `os.Setenv` then `Getenv` work inside the program, but libraries that read a variable in their package init (gRPC's `GRPC_GO_*`) have already read it empty |

## Symbian packages (pure Go)

The module `gosym/symbian` (`go/symbian`; a new project gets it through a `replace` line in `go.mod`) wraps
Symbian services so that programs need no C++ of their own. Native backend; in other builds the calls fail with
`KErrNotSupported` (or use stand-ins), so programs still build and test on the PC.

| Package | What |
|---|---|
| `gosym/symbian` | `Log` (debug log), `Ticks`, `OnPhone`; networking: importing it registers the Symbian netdev for `net` (`SetIAP`, `IAP`, `NetUp`); `HTTPTransport` (system HTTP, `SystemHTTP`) |
| `gosym/symbian/property` | Publish & Subscribe: `Define` (own category `Own()` needs no capability), `SetInt`/`GetInt`, `SetBytes`/`GetBytes`, `Watch` + `Wait` for changes |
| `gosym/symbian/ipc` | Client/server IPC. Server: `Serve(name)`, `ServeSharing(name, SharableSessions)` (CServer2 TServerType, for clients that use ShareAuto), `Events()` (Opened, Request, Closed), `Message` with `Int`, `Read`, `Write`, `WriteInt`, `MaxLen`, `ClientSID`, `HasCapability`, `Complete` (now or later). Client: `Connect`/`Dial` (starts the server EXE), `Call`/`Start`+`Wait` with `Int`, `In`, `Out` arguments. `Rendezvous` for servers started on demand |
| `gosym/symbian/metrics` | expvar-like numbers in P&S: `Counter(name)` with `Add`/`Set`, `Start(interval)`, `Publish`. The runtime's numbers (uptime, heap, allocations) are always included |
| `gosym/symbian/metrics/auto` | `import _ "gosym/symbian/metrics/auto"`: publish the runtime numbers every 2 s, no code |
| `gosym/symbian/proc` | `List`: the running gosym programs (PID, SID, threads, Go thread CPU time, code and data size). Found through their worker thread `gosym`; no capability. `WatchExits`: the end of every thread on the phone (panic category and reason, kill and terminate reasons, full thread name, process SID) through the kernel's undertaker; no capability. `Find` (any process by name pattern), `Start` (waits for its rendezvous), `Spawn` (does not wait), `Run` (waits for the end; returns exit type and reason, so a program's exit status), `Kill` (needs PowerMgmt). Section "System events" |
| `gosym/symbian/connmon` | The Connection Monitor server: `Connections`, attributes (`Int`, `Uint`, `Bool`, `String`, `Package`, `Info`: access point, APN, bearer, status, data volumes, start time, client UIDs), events (`Watch`, `Next`: connection created/deleted, status, bearer, network status and registration, signal strength, packet data availability). No capability. Section "System events" |
| `gosym/symbian/cbs` | Cell broadcast (3GPP TS 23.041): `Open` a receiver (topics, or all), `Next` gives whole messages (pages joined, repeats dropped, GSM 7-bit / UCS-2 / 8-bit decoded, language), `NextPage` the raw 88-byte pages; `IsWarning` for the public warning range 4352-6399. No capability. Section "Cell broadcast" |
| `gosym/symbian/fileserver` | The file server's file system administration (RFs): `AddFileSystem`, `RemoveFileSystem`, `MountFileSystem` (sync or own drive thread), `DismountFileSystem`, `NotifyDismount` (with a time limit), `FileSystemName`, `Drive`, `Volume`, `RemountDrive` (`RemountForceMediaChange`: restarts a removable drive as a removal and insert would), `CharToDrive`. The admin calls need DiskAdmin |
| `gosym/symbian/blockdev` | Block devices under Symbian's own file systems (Nokia's FAT): `Serve(drive, Device, Options)` (IPC server `goblk.<letter>`), `Mount`, `Unmount` (finalises first), `Shutdown`. Needs the bridge `goblk.fxt` (`gosym bridge goblk`). Section "Block devices" |
| `gosym/symbian/hwrm` | Vibration (`Vibrate`, `StopVibra`, `VibraEnabled`) and lights (`LightOn`, `LightOff`, `LightBlink` of the display / keyboard) through S60's Hardware Resource Manager. No capability. Section "Alerts". Power state: `ReadPowerState`, `WatchPowerState` (battery level 0-7, battery status, charging status). Section "Telephony and power state" |
| `gosym/symbian/telephony` | The ETel third-party API (`CTelephony`): `BatteryInfo`, `SignalStrength`, `Indicator`, `FlightMode`, `NetworkRegistration`, `NetworkName`, `OperatorName`, `PhoneID`, and `Notify...` for the next change of each; `NetworkInfo` and `SubscriberID` need ReadDeviceData. Section "Telephony and power state" |
| `gosym/symbian/sound` | Tones (`Tone`, also dual), sound files (`File`) and sounds from memory (`Data`, `PCM16WAV`) through MMF, with volume, priority and preference, repeats; `Wait`, `Stop`, `Playing`. One sound at a time. Section "Alerts" |
| `gosym/symbian/ui` | The S60 (Avkon) UI for `ui = true`: `Run`, title, a list (one or two lines per row), the Options menu, softkeys, notes, `Events()` (menu command, select, open, Exit, Back), `Foreground`/`Background`; the app's EXE as a background process without its window (`StartBackgroundProcess`, `BackgroundProcess`). Section "User interface" |
| `gosym/symbian/globalnote` | Global notes and message queries (`CAknGlobalNote`, `CAknGlobalMsgQuery`): `Show`, `Cancel`, `MsgQuery`. Above any app, from any program. Section "Global notes and the background process" |

Waiting (an IPC call, a property change) never blocks the program: the packages poll the request and let other
goroutines run in between (`internal/sys.Await`: yield, then sleeps of 1 to 20 ms). An IPC server runs in a helper
thread of the runtime (`CServer2` with its own active scheduler) that only queues messages; Go reads, writes and
completes them. When a client closes its session or dies, the runtime cancels the session's outstanding messages
(`KErrCancel`) before the kernel invalidates them; calls on such a `Message` afterwards return `KErrBadHandle`
(before this fix: a KERN-EXEC 44 panic of the server). Tested by `examples/golib` (18 checks, qembian 2026-12-14). A TLS service (Go's `crypto/tls` behind Symbian IPC)
has been written as a pure-Go server with these packages.

Metrics layout (the program's own category, readable by any process): key 1, 2, ... one integer per metric in
registration order (runtime first: `uptime_s`, `heap_alloc`, `heap_sys`, `total_alloc`, `mallocs`, `frees`,
`live_objects`, `goroutines`), key 0xFF the number of JSON chunks, keys 0x100.. the JSON `{"name": value, ...}` in chunks of 250
bytes. On the PC: `gosym metrics DIR [--session S] [--every SEC]`; on the phone: `tools/gotop`, or any Publish & Subscribe
viewer. From Go: `metrics.Read(sid)` (another program's metrics; `proc.List` gives the SIDs).

At the end of the program the console shows `[exit N] Press a key` and waits. `gosym run` passes the token
`gosym:nowait` on the command line to skip the wait.

## The native backend (tinygo-native)

TinyGo compiles for `linux/arm`, `GOARM=5` (`armv5-unknown-linux-musleabi`: soft float, the Symbian EABI), with its
conservative GC and the cooperative `tasks` scheduler (no OS threads), to LLVM IR. Three things make that run on
Symbian:

1. **System calls.** Go's `syscall` package makes raw Linux system calls; TinyGo emits them as `svc #0`. On Symbian
   `svc` is a Symbian kernel call (the first attempt died with KERN-EXEC 3 in `prlimit64`). gosym rewrites each
   `svc #0` in the IR to a call to `runtime/native_svc.S`, which saves all registers and calls
   `gosym_linux_syscall()` in `runtime/native.c`. That maps Linux calls to Open C: `openat`, `read`, `write`,
   `close`, `fstat64`, `fstatat64`, `_llseek`, `mkdirat`, `unlinkat`, clocks, `nanosleep`, `getrandom`, exit.
   `/dev/urandom` is a pseudo file on `TRandom`. Others return `ENOSYS` and log `gosym log: linux syscall N`
   once (`prlimit64`, 369, is expected).
2. **libc calls of TinyGo's runtime** (`native.c`): `mmap` for the heap (a `malloc` of up to `heap_mb`/4, committed
   at once), the clocks, `getrandom`, `exit`/`abort` back to the worker thread, single-thread `__sync_*` atomics,
   futex waits as sleeps, and `write` (with `ld --wrap=write`) so that fd 1 and 2 reach the console.
3. **GC roots.** TinyGo finds globals through the ELF program headers at `__ehdr_start`; `native.c` makes a fake
   header with one segment, the EXE's `.data` + `.bss` from `RProcess::GetMemoryInfo` (symdev's E32 writer refuses
   a relocation to the linker symbol `_end`).

`llc` comes from `nixpkgs#llvmPackages_20.llvm` and must match TinyGo's LLVM version (gosym checks it).
TinyGo's ARM assembly (`asm_arm.S`, `task_stack_arm.S`) and `native_svc.S` are assembled with GCCE; the ld wrapper
puts them and `app.o` on symdev's link line (`GOSYM_EXTRA_OBJS`).

The `gosym/symbian` package calls `gs_log` and `gs_ticks_ms` through cgo in a native build. TinyGo links a check
build before it writes the IR, so `symbian_native.c` gives weak stand-ins for that check.

## Networking (native backend)

TinyGo's `net` package does not use system calls: it sends every socket operation to a "netdev" driver.
`gosym/symbian` registers a Symbian one when the program imports it (`//go:linkname net.useNetdev`), on
`runtime/net.cpp`:

- One `RConnection` for the process, started at the first network use (or `symbian.NetUp()`): with the IAP from
  `symbian.SetIAP(id)` or `iap` in `gosym.toml` without a query (`ECommDbDialogPrefDoNotPrompt`), or, with 0, the
  phone's access point query (`ECommDbDialogPrefPrompt`). `symbian.IAP()` gives the IAP that was used.
- `RSocket` (TCP, UDP) and `RHostResolver` on that connection. IPv4 only. Up to 32 sockets. Send and receive are
  separate operations per socket: one goroutine can send while another waits in a receive (Go's real `net/http`
  does this; with one shared operation the socket server panicked the program with `ESock_client 3`).
- Asynchronous: Go starts a request and polls it (`gs_net_poll`, at most 10 ms per poll) and yields to other
  goroutines in between, so a slow socket or the access point query does not stop the program. Read and write
  deadlines cancel the request. Closing a socket also ends a read or write that another goroutine waits for on it
  (it returns an error; before 2026-12-15 that goroutine slept for ever, and gRPC's `ClientConn.Close` hung).
- After a network change the connection can go down under the program; sockets and DNS then fail with -18
  (KErrNotReady). gosym then closes it and starts a new one on the same access point (no query) and tries once more
  (gohttp issue #2; test: `TestReconnectAfterConnectionStopped` in `go/symbian/net_test.go`, which stops the
  connection itself and needs `--caps NetworkControl`).
- Needs `capabilities = ["NetworkServices"]`; without it, errors say "permission denied (add NetworkServices ...)".
- Errors are `*symbian.Error` with the Symbian code (for example -34 connection refused, -5120 no such host,
  -3 cancelled when the access point query is closed).

The program must import `gosym/symbian` (the template does). Test program: `examples/gonet` (its README has the qembian
Wi-Fi recipe). Verified in qembian 2026-12-14: query and connection, DNS, HTTP, TCP, UDP, listen/accept, deadline.

## TLS (native backend)

TinyGo replaces `crypto/tls` with a stub that hands TLS to the network driver. gosym builds native programs against
Go's real `crypto/tls` instead: a private TinyGo root (`~/.cache/gosym/tinygoroot-*`, symlinks to TinyGo's) whose
`src/crypto/tls` is the package from TinyGo's GOROOT (Go 1.25.14), with one file replaced: `runtime/tls-cache.go`
(the certificate cache needs `sync.Map.CompareAndSwap`, which TinyGo lacks; now each connection parses its own
certificates). `crypto/x509` and the primitives are the standard ones already. `net/http` HTTPS then works too.

- Roots: Go's Linux default, `/etc/ssl/certs/ca-certificates.crt`; Open C maps it to `C:\etc\ssl\certs\` on the phone.
  Copy a bundle there (for example the PC's, which holds Mozilla's roots).
- TLS 1.3 picks ChaCha20-Poly1305 (no AES hardware), which suits the ARM11.
- Verified in qembian 2026-12-14 (`examples/gotls`): TLS 1.3 and 1.2 handshakes with verification against OpenSSL test
  servers, and `http.Get("https://example.com/")` = 200 OK. In-memory test (client + server in one program): TLS 1.3
  handshake 168 ms, TLS 1.2 29 to 39 ms, ChaCha20-Poly1305 16 to 28 MB/s, AES-128-GCM 6.5 MB/s (QEMU, not the phone).
- Size: a program with `crypto/tls` or `net/http` is about 1 MB.

## System HTTP (native backend, http = "system")

With `http = "system"` in `gosym.toml` (the default) a program that uses `net/http` sends its requests through the
phone's own HTTP framework (`RHTTPSession`), the HTTP stack of the stock browser: `http.DefaultTransport` is a
`symbian.HTTPTransport` (`go/symbian/http_native.go`, `runtime/httpglue.cpp`). So `http.Get`, `http.DefaultClient`
and every `http.Client` without its own `Transport` use it.

- With [symbian-gohttp](../symbian-gohttp) installed the requests go through gohttpd: one connection pool for all
  apps, HTTP/2, a log line and metrics per request, TLS through the phone's `ssl.dll` (with symbian-gotls: TLS 1.3).
  Without it they go through the ROM's HTTP/1.1 handler and the ROM's TLS, which cannot reach most HTTPS servers
  of today (`TLS handshake failure (-7540)`).
- The program then needs no TLS of its own for HTTPS, and the requests use its access point (the session runs on
  the program's connection, `symbian.Default()` or `HTTPTransport.Network`).
- gosym builds such a program with build tag `gosym_syshttp`, `runtime/httpglue.cpp` and the libraries `http.lib`,
  `inetprotutil.lib`, `bafl.lib`, and with Go's own `net/http` (as `nethttp = "go"`): TinyGo's reduced client ignores
  `Transport` and `DefaultTransport` and does not follow redirects. A program that does not import `net/http` gets
  none of this.
- `http = "go"`: Go's own transport and TLS in the program (Go's roots in `C:\etc\ssl\certs`). gohttpd itself
  and the examples that test Go's own stack (gonet, gotls, gohttp2, gohttp3) use it. A program can also give one
  client an `&http.Transport{}`.

Differences from Go's `http.Transport`:

- Request bodies are read completely before the request starts.
- No connection upgrades (101): the framework cannot hand over the connection (`symbian.ErrHTTPUpgrade`). WebSocket
  libraries that dial on their own (gorilla/websocket, gobwas/ws) are not affected; coder/websocket needs a client
  with Go's own transport.
- The phone's TLS decides which certificates are trusted (no `TLSClientConfig`); an untrusted one fails the request
  without a dialog.
- `Response.Proto` is always `HTTP/1.1`.
- The ROM's filters add to each request: `3gpp-gba` at the end of the User-Agent, `X-Nokia-MusicShop-Version` and
  `X-Nokia-MusicShop-Bearer`. gohttpd adds its User-Agent token.
- Close every response body: an open one keeps one of 16 transaction slots.
- The framework ends every non-2xx transaction with `EFailed`; the transport passes those responses to Go as normal
  responses (Go's client then follows redirects itself: the framework's redirect filter is removed).

Verified in qembian (2026-12-15, a test program with a PC test server; 5800 ROM `wlan-hostbridge`), on the ROM's stack
and with gohttp and symbian-gotls installed: GET with response headers, a redirect followed by Go, a 404, a 300 KB body
streamed and compared byte for byte, a POST with a UTF-8 body and Content-Type, request headers, a context deadline
(the request ends after 2.0 s; gohttpd logs it as cancelled), and HTTPS: ROM stack `TLS handshake failure (-7540)`,
through gohttp `200 OK` over HTTP/2 with TLS 1.3 from gotlsd. Not tested on the real 5800.

## WebSocket

The standard library has no WebSocket client; three common libraries build with the native backend and ran in
qembian (2026-12-15, three text messages to an echo server on the PC over `ws://`): gorilla/websocket v1.5.3 (1.2 MB
EXE), coder/websocket v1.8.14 (1.4 MB), gobwas/ws v1.4.0 (1.0 MB), each with `nethttp = "go"`. Newer coder/websocket
(1.8.16) and gobwas/ws (1.6.1) need Go 1.26, which TinyGo 0.41 does not have yet. gorilla and gobwas dial with
gosym's sockets and Go's TLS; coder/websocket dials through `http.Client`, so with `http = "system"` it needs a client
with Go's own transport (see "System HTTP").

## HTTP/2 (native backend, nethttp = "go")

TinyGo's `net/http` is a reduced copy: no HTTP/2 (`h2_bundle.go` removed) and a smaller `http.Transport`
(`golang.org/x/net/http2` does not build against it). With `nethttp = "go"` in `gosym.toml`, gosym builds against Go's
own `net/http` (from TinyGo's GOROOT) in a second private TinyGo root (`tinygoroot-*-nethttp-go-*`;
`runtime/tinygo-patches.sh`, patch 3). It runs on TinyGo's `net` package and the Symbian netdev.

- The standard `http.Client` then negotiates HTTP/2 (ALPN `h2`) over Go's TLS, keeps connections alive and reuses
  them, and multiplexes requests to one host over one connection.
- Go's `net/http` sends and receives on a connection at the same time (a read loop and a write loop). The netdev
  has separate send and receive operations per socket for this (`runtime/net.cpp`).
- Cost: about +300 KB (`examples/gohttp2`: 1.3 MB) and a longer first build of the root.
- Verified in qembian 2026-12-15 (`examples/gohttp2`): `HTTP/2.0 200 OK` from public and self-hosted servers; the
  second and third request reuse the connection (76 to 324 ms, against 200 to 500 ms for a new TLS handshake).

## UDP and HTTP/3 (native backend)

TinyGo's `net` has only connected UDP (`DialUDP`) and no `Resolver`. gosym's private TinyGo root adds
(`runtime/udpsock_gosym.go`, patch 4 of `runtime/tinygo-patches.sh`): `net.ListenUDP`, `ReadFrom`, `WriteTo`,
`ReadMsgUDP`, `WriteMsgUDP` (no out-of-band data), `SetReadBuffer`/`SetWriteBuffer` (no effect) and a minimal
`net.DefaultResolver` (`LookupNetIP`, `LookupIPAddr`, `LookupHost`: one IPv4 address). They work with a netdev that
also has `SendTo`/`RecvFrom`, which gosym's Symbian netdev implements on `RSocket::SendTo`/`RecvFrom`.

With that, [quic-go](https://github.com/quic-go/quic-go) builds and runs: `examples/gohttp3` (HTTP/3.0 to
cloudflare-quic.com; later requests on the same QUIC connection in about 120 ms). Give quic-go a plain
`net.PacketConn` (without `SyscallConn`, see the example): `UDPConn.SyscallConn` returns an error, which quic-go's
optimized path treats as fatal. QUIC's TLS runs in the program (Go's `crypto/tls`), not in the phone's TLS stack.

## gRPC (native backend)

[grpc-go](https://github.com/grpc/grpc-go) v1.82.0 builds and runs as a client: `examples/gogrpc` (health checks and
streaming tests of an own `.proto` service against a server on the PC, plaintext and TLS).

- **Not through the phone's HTTP stack.** grpc-go has its own HTTP/2 transport on a `net.Conn` and never calls
  `net/http`'s client, so `http = "system"` (section "System HTTP") and gohttp do not apply to it; a gRPC program
  links the system transport only because grpc-go imports `net/http`. The system transport could not carry gRPC
  anyway: request bodies are read completely before the request starts (no client or bidirectional streaming), and
  responses are HTTP/1.1 without trailers (gRPC's status). TLS can still be the phone's: dial with `symbian.DialTLS`
  (`examples/gogrpc/systls.go`). Checked: with gohttp's request feed on, a gogrpc run left no record, a plain
  `http.Get` right after it did.

- **Module patches** (`runtime/modpatches`, its README): grpc-go and protobuf-go use parts of Go that TinyGo does not
  have. gosym patches them by itself when a native build uses the listed versions (grpc v1.82.0, protobuf
  v1.36.11): a patched copy in `~/.cache/gosym/mods` and a go.mod copy with `replace` lines
  (`GOFLAGS=-modfile`). The project's `go.mod` stays plain. Use these versions: grpc v1.85 and later need Go 1.26
  (TinyGo 0.41 is on Go 1.25).
  - grpc: TinyGo's `net` has no `Dialer.Control`, `UnixConn`, `IPConn`, `SRV`, `LookupSRV`, `LookupTXT` or
    `DNSError`, and TinyGo has no `runtime/pprof` labels. gRPC's DNS resolver then does A records only (no service
    config from TXT records, no grpclb SRV records, no DNS server in the target).
  - protobuf: TinyGo's `reflect` has no `NewAt`: protobuf's first message panics with `unimplemented: reflect.New()`
    (on the phone the panic text was lost: the program hung after the channel became READY). No
    `Type.MethodByName` either; its use is only for code from protoc-gen-go before 1.4 (2020).
- **`llc`**: TinyGo names some basic blocks after whole interface method sets; reflect-heavy code (protobuf) makes
  names of several KB. gosym runs `llc` with `-non-global-value-max-name-size=65536` (the default limit is 1024).
- **TLS through the phone's TLS stack**: `examples/gogrpc/systls.go`, a dialer with `symbian.DialTLS` (ALPN `h2`) and
  transport credentials that hand that connection to gRPC with the security level `PrivacyAndIntegrity`. With
  symbian-gotls: TLS 1.3 with ALPN `h2`. With the ROM's `ssl.dll`: TLS 1.0 only, no ALPN, roots of the phone's
  certificate store (a private CA fails with -7548, unknown CA). Go's own TLS in the program (`credentials.NewTLS`)
  is the other option (not tested).
- **Close**: `ClientConn.Close` waits for the transport's reader goroutine. On a plain TCP connection it hung for
  ever: closing a socket did not wake a goroutine that waited in a read on it (fixed in `netdev.Close`, section
  "Networking"). Found with `gosym debug` and `info goroutines` (reader in `sys.WaitEvent` under `netdev.Recv`,
  `Close` in `<-t.readerDone`, the socket table empty).
- **Environment variables** (`GRPC_GO_LOG_SEVERITY_LEVEL`, `GRPC_ENFORCE_ALPN_ENABLED`, ...): no effect. A gosym
  program starts with an empty environment, and grpc-go reads its variables in package init, before `main` can call
  `os.Setenv`. Configure gRPC in code instead (`grpclog.SetLoggerV2`, dial and server options).
- **Size**: 1.4 MB EXE for the health client (about 2.4 MB of ARM code before compression).
- `gosym test --arm` of a program with gRPC: LLVM 20 fails on grpc-go's float `min`/`max` ("Cannot select ...
  setcc"). Phone builds replace these calls (`fpu = "vfp"`, section "Floating point"); `test --arm` builds the test
  binary without that step. A GOARM=5 test binary under qemu-arm works with `__sync_*` stand-ins (as in
  `runtime/native.c`).
- Verified in qembian (5800 RM-356, 2026-12-15, `examples/gogrpc`): plaintext: 3 health checks, 329/13/122 ms, then
  `Close` in 144 ms; TLS through symbian-gotls: TLS 1.3 TLS_CHACHA20_POLY1305_SHA256 with ALPN `h2` (server log),
  checks 1.37 s (with gotlsd's start)/17/11 ms. In-process
  client and server under qemu-arm (GOARM=5): 40 ms, 1 ms, 0.5 ms.
- Streaming, verified in qembian 2026-12-16 (`fpu = "vfp"` build): all 13 tests of `examples/gogrpc/stream.go` pass
  in plaintext, over TLS through symbian-gotls, and with gohttp installed as well: unary up to 1 MB, server and client
  streams of 4 MB with every chunk checked, bidirectional ping-pong, four streams and a download at once on one
  connection, cancel, deadline, error status with a UTF-8 message. 4 MB down: 6.6 MB/s plaintext, 1.8 MB/s through
  gotlsd (QEMU; numbers in the example's README). Not tested: a gRPC server on the phone, the real 5800.

## Memory (native backend)

- The Go heap is one region that TinyGo maps at start: the largest power of two at or below `heap_mb`/4. `heap_mb = 64`
  and `96` give 16 MB, `128` gives 32 MB. The 5800 has 128 MB RAM in total. Since 2026-12-16 the region is only
  reserved (a chunk with nothing committed); TinyGo's heap starts at 128 KB inside it and grows by about a third at
  a time, and gosym commits RAM up to the new size first (patch 9 of `runtime/tinygo-patches.sh`, `gs_heap_commit`
  in `runtime/e32glue.cpp`). Before, all of the region was committed at start. TinyGo never gives heap back: the
  peak stays committed until the program ends. Measured in qembian (both kernels), as the free RAM that another
  program sees: a small running program 16.8 MB before, 0.45 MB now; a program that allocates 12 MB takes RAM as it
  grows, up to the 16 MB region.
- The GC's cost (2026-12-16, measured with `tools/insncount` on `tests/workload`: about 14% of the program's
  instructions before, 9% after). Patch 12 of `runtime/tinygo-patches.sh`: (a) the globals are scanned without the
  writable Go globals that cannot hold a pointer (`runtime/irgc` lists those of 256 bytes or more, following named
  types; large pointer-free fields of a struct count too). Crypto tables (P-256 88 KB, Ed25519 38 KB) are random
  numbers: scanned word by word they looked like pointers and kept dead objects alive. Go's own GC is precise for
  globals as well, so a pointer kept only as `uintptr` or bytes in a global keeps nothing alive there either.
  `GOSYM_NOGC_GLOBALS=0` scans them again (comparisons). (b) `gc_percent` (default 100, Go's GOGC): after a
  collection the heap grows until its free space is that percentage of the live data; TinyGo's own rule (`0`) is
  about 50. (c) `runtime.ReadMemStats` counts collections (`NumGC`). Measured, the same work in each build:

  | Build | Instructions | Collections | Heap at the end |
  |---|---|---|---|
  | before (all globals, TinyGo's rule) | 8543 M | 967 | 2142 KB |
  | pointer-free globals skipped | -2.5% | 1411 | 905 KB |
  | gc_percent 100 | -4.1% | 576 | 2142 KB |
  | gc_percent 200 | -6.0% | 380 | 2855 KB |
  | both (the default) | -6.0% | 644 | 1606 KB |

  A small daemon that should use the least RAM: a lower `gc_percent` (50, or 0); a program that allocates much: a
  higher one.
- `gc = "precise"` in `gosym.toml` (the default since 2026-12-15; `"conservative"` is still there): TinyGo's precise
  GC knows which words of a heap object are pointers. On 32 bits this matters: with the conservative GC every word that looks like an address in
  the heap counts as a pointer, and random data (TLS records, QUIC packets, the P-256 table in `.data`) hits a
  16 MB heap in a 4 GB address space often.
- Goroutine stacks (patch 6 of `runtime/tinygo-patches.sh`): TinyGo scanned a goroutine stack as a whole object,
  all of it, also the stale area below the stack pointer and the stacks of ended goroutines that something still
  pointed to. Old frames then kept old objects alive, among them other dead stacks: a web that grew with every
  goroutine. Found with HTTP/3 (quic-go): about 1 MB per QUIC connection and 140 KB per request stayed on the
  heap; gc Go and 64-bit TinyGo stayed flat. gosym now allocates goroutine stacks as pointer-free objects and the
  runtime scans only the part in use of each live goroutine (from the current or saved stack pointer up), and an
  ending goroutine's stack is cleared. This needs `gc = "precise"`; with the conservative GC only the clearing
  helps.
- Rules for code with the precise GC: a Go object must stay reachable through a typed pointer while C or Symbian
  uses it. A `uintptr` does not keep it alive, and the compiler may drop a variable after its last use: keep
  buffers of an asynchronous request in a struct that lives until the request completes (`ipc.Pending`), or call
  `runtime.KeepAlive` after the wait (`ui`). gosym's own packages were checked for this on 2026-12-15: sockets, DNS
  and TLS copy their buffers into C; IPC and UI calls keep them alive as described.
- Verified 2026-12-15: an in-process HTTP/3 client and server (32-bit ARM, `qemu-arm`) stay at 1.8 MB over four
  connections (before: +0.9 MB per connection, never freed); on the phone see `examples/gohttp3`.
- Other TinyGo differences seen on the way: `runtime.NumGoroutine` was a stub (patch 5); `sync.Pool` never drops
  items (bounded, not a leak); `net/http`'s client `Timeout` kept each request reachable for the timeout with the
  old stack scanning.
- How it was found: `metrics` (heap, objects, goroutines), then gdb on the 32-bit ARM build under `qemu-arm -g`,
  walking TinyGo's heap metadata (16-byte blocks, 2 state bits each) for references to old objects.

## Waiting (native backend)

A gosym program that only waits (a daemon between requests, an app without input) lets the phone's CPU sleep: it
wakes only when something happens.

- When no goroutine can run, TinyGo's scheduler calls `gs_idle_wait` (`runtime/symrt.cpp`, patch 7 of
  `runtime/tinygo-patches.sh`, `runtime/events_gosym.go`) instead of sleeping until its next timer. It blocks on the
  thread's request semaphore until a Symbian request of the program completes, another thread of the program wakes
  it (the IPC server thread for a new message, the UI main thread for an event or a finished call), or the next
  timer is due.
- Goroutines that wait for a request (sockets, DNS, TLS, IPC calls, properties, UI calls and events) block in
  `sys.WaitEvent` on a channel that is closed at each event; they then poll their own request and wait again.
- Every signal on the semaphore is accounted for: a completed request is marked as taken (its owner does not wait
  for the signal again), a wake from another thread is a counted token, and a ready active object runs (ssl.dll and
  CSecureSocket work through active objects in the Go thread). A signal that fits none of these is logged as
  `gosym: N signal(s) of unknown requests`.
- Own C/C++ code with active objects (`sources` in `gosym.toml`, for example a client of the HTTP framework): wait
  for it with `symbian.WaitEvent(deadline)`; gosym runs ready active objects while the thread waits. A goroutine
  that only sleeps does not let them run.
- `symbian.Wakeups()` and the metric `wakeups`: how often the Go thread came back from a kernel wait.
  `examples/goidle` measures wakeups per second per kind of wait. In qembian, 2026-12-15:

  | Wait | before (polling) | now |
  |---|---|---|
  | `time.Sleep` | 0 | 0 |
  | property wait | 28.6/s | 0 |
  | IPC server without clients | 15.1/s | 0 |
  | TCP read on a silent connection | 54.5/s | 0 |
  | two property waits | 34.3/s | 0 |

  Before, an idle gohttpd (IPC server and some keep-alive connections) woke the CPU about 100 times per second.

## Tests

`tests/run.sh [SUITE...]` runs the checks that need no S60 SDK, GCCE, 5800 ROM or phone; Nix is the only
requirement. CI runs the same on every push and pull request (`.forgejo/workflows/ci.yaml`, the forge's `nix`
runner). Run it before a push.

| Suite | Checks |
|---|---|
| `lint` | `bash -n` and shellcheck (errors) of the scripts, gofmt of all Go files |
| `unit` | `go vet` and `go test` of the packages (desktop build with the stand-ins), `go vet` of every project |
| `arm` | the packages' tests as TinyGo binaries for 32-bit ARM under qemu-arm (`gosym test --arm`) |
| `compile` | `gosym compile` of every example and tool: TinyGo with gosym's patches to an ARM object, and wasm2c |
| `host` | the wasm backend end to end on the PC: `examples/gowasm` through wasm2c and gcc, run |
| `gcstack` | `tests/gcstack`: an HTTP/3 client and server in one process, 32-bit ARM under qemu-arm, 10 QUIC connections; fails when the heap grows more than 512 KB from connection 4 to 10 (patch 6). Measured with 6 connections, from connection 2: without patch 6 it grew 1158 KB, with it 1 KB. Connections 1 to 4 are a warm-up: TinyGo's `sync.Pool` keeps its high-water mark, and on a slow runner quic-go's buffer pool grew about 520 KB there |

On the phone, by hand: `tests/workload` (TLS, crypto, JSON and HTTP timings with the stack use; sections "TLS speed"
and "Goroutine stacks"), `tests/vfp` (floating point results against `GOSYM_FPU=soft`, `vfptest soak SECONDS` for two at
once), `tests/heap` (free RAM and Go heap while it allocates; sections "Floating point" and "Memory") and
`tests/phonebench` (build variants timed on a real phone; section "Speed on the real 5800"). The `compile` suite
builds them.

Tests of your own projects: `gosym test DIR` and `gosym test DIR --arm`. Both test the Go side: gosym's packages use
their desktop stand-ins, so Symbian calls return KErrNotSupported (-5). `--arm` adds what differs from Go on the
PC: TinyGo's runtime and standard library with gosym's patches (GC, goroutines), and 32 bits. The test binaries are
built without the `gosym_native` tag and with GOARM=6 (the 5800's ARM11, hard-float; phone builds use ARMv6 with soft-float
calling, or ARMv5 with `fpu = "soft"`). What needs the
phone (properties, IPC, sockets, the UI) runs with `--phone`:

- `gosym test DIR --phone [--session S] [-- -test.v -test.run=Name]`: the tests of the one package in DIR become a
  gosym program. gosym copies the package into `build/_gosymtest/` inside its module (with the `_test.go` files
  renamed into the build; `./...` skips directories that start with `_`), writes a `main` that runs the
  `TestXxx` functions through `testing.MainStart` (as `go test` does; a package `main` keeps its own code, its
  `func main` renamed), builds it with UID3 0xE5800A9D and the capabilities, `nethttp` and `heap_mb` of the
  project's `gosym.toml`, runs it in qembian and reads the exit status and `PASS`.
- Tests that need the phone skip themselves elsewhere: `if !sys.Supported { t.Skip(...) }` inside gosym, or
  `if !symbian.OnPhone { t.Skip(...) }` in programs. So one test file serves all three levels.
- gosym's own: `go/symbian/property` (define, int, bytes and large bytes, a watcher woken by a change, a deadline,
  another program's category refused), `ipc` (a server in the test: ints, descriptors, an unknown function, the
  client's SID, a late completion while another goroutine runs, a timed-out Wait continued, a missing server),
  `metrics` (publish and read back), `proc` (the own entry). `tests/run.sh phone` runs them (not in CI: it needs
  qembian with the 5800 ROM). Verified in qembian 2026-12-15, also gohttp's `gohttpd` tests (a package `main`).
- `t.Fatal`, `t.FailNow` and `t.Skip` end the test (patch 8 of `runtime/tinygo-patches.sh`): TinyGo's own
  `testing` only marked the test and let it run on. With the patch each test runs in its own goroutine, ended by
  `runtime.Goexit`; deferred functions still run. This applies to `--arm` and `--phone`.
- `--caps C,C` adds capabilities to the test program (for example `NetworkControl` for the network tests of
  `go/symbian`, which also need `examples/gonet/test-servers.sh` on the PC and the access point query answered).
  System capabilities make gosym set symdev's `allow_privileged`; qembian's agent copies such a program.
- Not yet: external test packages (`package X_test`), benchmarks, examples, fuzzing; tests that need the access
  point dialog (sockets) need someone or a script to answer it, as with `gosym run`.

A warm run takes about 5 minutes. Not covered (needs the SDK, GCCE or qembian with a 5800 ROM): the Symbian link,
`package`, and running on the phone (`gosym run` of the examples, by hand).

## Speed

Benchmark (sha256 of 32 MB, 1 M map updates, sort of 1 M ints, explicit GC), ms, in qembian. Measured before `fpu = "vfp"` (soft float;
none of these is float code). QEMU's TCG is not the
real CPU; it exaggerates memory-heavy code, so use the ratios with care. On x86 the wasm route was 1.5 to 2.5x
slower than native TinyGo.

| | tinygo-native | tinygo (wasm) | go (wasm) |
|---|---|---|---|
| fib(30) | 21 | 32 | 454 |
| sha256 32 MB | 376 | 1305 | 14777 |
| map 1 M | 586 | 4901 | 3055 |
| sort 1 M | 218 | 25470 | 3844 |
| runtime.GC | 15 | 25598 | 79 |

wasm numbers are after the aligned-access fix in `runtime/symbian-wasm.h` (before it: tinygo wasm sha256 10621 ms,
go wasm sha256 34856 ms and sort 7554 ms;
every wasm memory access was a call to Open C's `memcpy`). TinyGo on wasm has a very slow GC and sort here;
the full Go runtime on wasm does not (79 ms GC), so that part is specific to TinyGo's wasm runtime (not analysed).

### Speed on the real 5800 (2026-12-17)

`tests/phonebench` is an app with a menu icon (no command line needed on a real phone): it times integer, memory,
float, crypto and TLS work, shows the result and appends it to `C:\Data\gobench\<name>.txt` (MTP: `phone/gobench`).
`tests/phonebench/variants.sh` builds it once per code generation variant, each as its own app; when one ends it starts
the next (`apps.Start`), and `C:\Data\gobench\rounds` sets how often the chain runs, so one tap measures all, also
with the screen locked. `tests/phonebench/compare.py pb_base.txt pb_tune.txt ...` puts them side by side. Each item
reports the fastest of 5 batches of at least 300 ms (clock: the nanokernel tick, 1 ms).

Real 5800 (RM-356, v60.0.003, ARM1136 at 369 MHz [unverified: clock not measured]), 3 to 4 runs per variant, median
of the runs, ms:

| Item | base (`-opt=2`, VFP) | `GOSYM_TUNE=arm1136jf-s` | `GOSYM_OPT=s` | `GOSYM_FPU=soft` | qembian (base) |
|---|---|---|---|---|---|
| fib(25) | 6.8 | -0.6% | +0.3% | -0.6% | 1.9 |
| sha256 1 MB | 156 | -0.6% | -1.3% | +5.1% | 12 |
| sort 50k ints | 38.3 | -2.4% | +1.3% | -3.8% | 7.9 |
| float loop 20k (sqrt, mul, add) | 2.8 | -0.3% | -0.3% | **+467%** | 0.53 |
| matmul 48x48 float64 | 4.3 | **+29%** | -0.5% | **+394%** | 1.2 |
| x25519 keygen+ecdh | 26.5 | 0.0% | +8.1% | +2.5% | 7.6 |
| mlkem768 keygen+enc+dec | 19.5 | -5.4% | -1.4% | +0.5% | 5.1 |
| rsa2048 sign | 278 | -10.1% | -2.5% | -9.4% | 30 |
| aes128-gcm seal 64 KB | 22.8 | +1.8% | +1.8% | +9.9% | 3.9 |
| chacha20-poly1305 seal 64 KB | 8.2 | -1.0% | +6.1% | +3.8% | 0.9 |
| TLS 1.3 handshake, Go default (ML-KEM), both sides | 117 | -5.3% | +5.3% | -0.7% | 28 |
| TLS 1.3 handshake, X25519, both sides | 92 | -5.7% | +5.7% | -1.4% | 23 |
| TLS 1.3 resumed, both sides | 45 | -0.2% | +5.8% | +2.1% | 14 |

- VFP (the default) runs on the real phone: float code is 5 to 6 times faster than `fpu = "soft"`. phonebench does
  not compare the results (`tests/vfp` does; not run on the real phone yet).
- `GOSYM_TUNE=arm1136jf-s` stays off. It is not a clear gain: -5 to -10% for bignum and TLS, but +29% for the matrix
  product. Code that is the same in both builds also moves by up to 10%: `fpu = "soft"` makes RSA 9% faster although
  RSA has no float code [inferred: code placement in the caches]. Differences below about 10% are not significant.
- `-opt=s` gives a 13% smaller package (972 KB against 1124 KB) and code 0 to 8% slower. `-opt=2` stays.
- `GOSYM_ARCH=armv6` (with `GOSYM_LOWER_ATOMIC=1`) ends at start on the real phone. It has no ARMv6K instruction
  (no LDREX/STREX/CLREX). [inferred] Unaligned loads, which LLVM uses for ARMv6 and which work in QEMU, fault on the
  phone. gosym stays at ARMv5TE.
- The real CPU is 3.5 times slower than qembian for calls (fib), and 6 to 13 times slower for memory and table-heavy
  code (sha256, AES, ChaCha20, RSA). Use qembian timings only to compare builds.
- Throughput for a TLS client on the phone: ChaCha20-Poly1305 8 MB/s, AES-128-GCM 2.9 MB/s, SHA-256 6.7 MB/s.
  Go's TLS client prefers ChaCha20 on ARM without AES instructions [inferred from Go's cipher suite order].

## Goroutine stacks (native backend)

Every goroutine has a fixed stack of `stack_kb` (default 64 KB, from the Go heap; TinyGo has no growing stacks), the
main goroutine too. An overflow is found only afterwards, at the next goroutine switch, when the canary at the stack's
bottom has changed; in the tests a 4 KB stack overflowed into other memory first (KERN-EXEC 3), so choose the size
from measurements with a margin. Patch 11 (`runtime/tinygo-patches.sh`) helps:

- When a program ends gosym logs its deepest goroutine stack use: `gosym log: goroutine stacks: deepest use 3352 of
  65536 bytes` (stacks start zeroed; the lowest non-zero word is the deepest point reached).
- `symbian.StackStats()` gives the same (and the number of live goroutines) while the program runs.
- The first time a goroutine writes into the last 512 bytes of its stack, gosym prints `gosym: a goroutine came
  within 512 bytes of the end of its stack of N KB: raise stack_kb in gosym.toml`.

Measured (2026-12-16, `tests/workload` in qembian; `tests/gcstack` under qemu-arm):

| Work | Deepest stack use |
|---|---|
| Start-up (package init) | 2.4 KB |
| TLS 1.3 handshake with X25519 or P-256, HTTP/1.1 server, JSON | 4.5 KB |
| HTTP/3 client and server (quic-go, TLS 1.3) | 24 KB |
| TLS 1.3 handshake with Go's default key exchange (X25519MLKEM768: ML-KEM keeps large arrays on the stack) | 28 KB |

So a program that makes TLS connections with Go's default settings needs about 28 KB; one without TLS (or with
`CurvePreferences` without ML-KEM) fits in 8 to 16 KB. Run the program's real work once, read the log line, and set
`stack_kb` to about twice the deepest use.

## TLS speed (native backend)

`tests/workload` times the TLS handshake (client and server in one process, over a pipe) and its primitives; the
profile is from `tools/goprof`. In qembian (QEMU: compare the rows, not the absolute times with the phone):

| Handshake, both sides | ms | | Primitive | ms |
|---|---|---|---|---|
| TLS 1.3, Go's default (X25519MLKEM768) | 34.9 | | X25519 keygen + ECDH, 2 keys | 7.1 |
| TLS 1.3, X25519 | 26.7 | | P-256 keygen + ECDH, 2 keys | 9.5 |
| TLS 1.3, P-256 | 33.2 | | ML-KEM-768 keygen + encaps + decaps | 5.1 |
| TLS 1.3, X25519, RSA-2048 certificate | 48.0 | | ECDSA P-256 sign / verify | 5.7 / 7.0 |
| TLS 1.2, X25519 | 26.7 | | RSA-2048 sign / verify | 34.1 / 1.0 |
| TLS 1.3 resumed (session ticket) | 15.0 | | AES-128-GCM / ChaCha20-Poly1305, 256 KB | 11.3 / 3.8 |

- The time is field and bignum arithmetic: P-256 field multiply 11% of the samples, RSA's Montgomery multiply 11%,
  the X25519 field multiply and square 11.5%, ML-KEM about 6%; allocation and the GC about 11%.
- For a client on the phone: resumption halves a handshake (a `tls.Config.ClientSessionCache` shared between
  connections); X25519 is cheaper than P-256; verifying an RSA signature (1 ms) is much cheaper than an ECDSA one
  (7 ms), so a server chain of RSA certificates costs the phone less; ChaCha20-Poly1305 is 3 times faster than
  AES-GCM (Go's client puts it first when the CPU has no AES instructions; a server may still choose AES-GCM).

## Floating point (native backend)

The 5800's ARM1136JF-S has a VFP floating point unit (VFPv2). With `fpu = "vfp"` (the default since 2026-12-16)
gosym builds programs for ARMv5TE with VFPv2 instructions; `fpu = "soft"` builds them for ARMv5 with floating point in
software, as before. `GOSYM_FPU=soft` (environment) overrides `gosym.toml`, for comparisons.

- Calling convention: floats are still passed in core registers ("softfp", Symbian's EABI and GCCE's code). TinyGo's
  `GOARM=6` target is ARMv6, hard-float (`musleabihf`); gosym changes the IR's target triple to
  `armv5te-unknown-linux-musleabi` (and `+armv6` to `+armv5te` in the target features) and runs `llc` with
  `-float-abi=soft`.
- Why ARMv5TE and not ARMv6: LLVM uses LDREXD/STREXD for 64-bit atomics on any ARMv6, but they came with ARMv6K; the
  ARM1136 (plain ARMv6) has none. The first ARMv6 builds (2026-12-16, a few hours) crashed with an undefined
  instruction in `net/http` (found with gocrash). On ARMv5TE atomics are calls to `native.c`'s `__sync_*` functions,
  as in `soft` builds. The ARMv6 integer instructions are given up; VFPv2 is the same. C and C++ code of the program (`sources`) stays as GCCE builds it.
- Goroutines: TinyGo's ARM goroutine switch saves r4-r11 only. Patch 10 (`runtime/tinygo-patches.sh`) also saves the
  callee-saved VFP registers d8-d15; the first frame of a goroutine has room for them in every build.
- Kernel drivers (`kind = "ldd"`, `"kext"`) are always `soft`: kernel threads have no VFP context.
- LLVM 20 cannot compile `llvm.minimum.f64` and `llvm.maximum.f64` (Go's `min` and `max` of float64) for ARM with
  VFP ("Cannot select: setcc"). gosym replaces these calls with its own functions (`runtime/vfp-fminmax.ll`, the same
  results: NaN propagates, `min(-0, +0)` is -0). Vector forms stop the build with a message (`fpu = "soft"` then).

Verified (2026-12-16, qembian, 5800 v60.0.003, on qembian's kernel and on Nokia's own 9.4 kernel): a test program
with float arithmetic, `math` functions, conversions, `strconv`, NaN and infinities, `min`/`max` with NaN and -0,
float values live across goroutine switches and across `recover`: the same results as `fpu = "soft"` to the last bit.
Two VFP programs at the same time (15 s, each comparing every result): no wrong result, so the kernel keeps each
thread's VFP registers. gosym's `phone` and `arm` test suites pass. Speed in QEMU (TCG; not the real CPU):

| | soft | vfp |
|---|---|---|
| float64 loop (mul, add, sqrt, float32 conversion), 300k | 85 ms | 8 ms |
| `math.Sin` * `math.Log`, 100k | 300 ms | 150 ms |
| float32 64x64 matrix multiply | 15 ms | 2 ms |
| integer loop (no change expected) | 4 ms | 4 ms |

## Debugging (native backend, qembian)

Delve cannot work (it needs Linux `ptrace` and Go's full runtime) and TinyGo's `runtime/pprof` is a stub. Instead,
On a phone (or without qembian's gdbstub) use `tools/godbg`, gdb over the network (section "godbg").

gdb through qembian's debugger (`sydb dbg`, qembian `docs/sydb.md` "Debugger"), with TinyGo's debug information:

```
./gosym debug examples/golib --break main.check     # build with debug info, start, attach, run to the breakpoint
./gosym dbg examples/golib -- bt                    # then: bt, eval ok, eval "'main.failed'", next, step, finish
./gosym dbg examples/golib -- continue --wait 30
./gosym dbg examples/golib -- detach                # the phone runs on; the program finishes normally
```

How it works:

- `debug = true` (or `--debug`): TinyGo keeps its DWARF and uses `-opt=1` instead of `-opt=2`. symdev links with
  `--strip-debug`, so the ld wrapper links a second time without it into `build/NAME.debug.elf`: the same inputs,
  so the same addresses as the EXE (checked: identical `.text`). The EXE itself has no debug information.
- `gosym debug` starts the program with `gosym:debugwait`: before Go starts, the worker waits (up to 120 s) for P&S
  key 0xD0 of its own category to become 1. gosym attaches gdb (this stops the whole phone), loads the debug ELF at
  the load address from the `SYBCODE` line (`sydb dbg symbols`), sets the breakpoints (hardware, for the program's
  thread only), resumes the phone, sets the key through the agent and waits for the first stop.
- The release goes through P&S because gdb cannot write the program's memory: under the multiple memory model gdb sees
  the address space of whichever process was running when the phone stopped.

- After `sydb dbg symbols` (which places `.text`, `.data`, `.bss`), gosym loads the ELF again with every allocated
  section, so that `.rodata` (TinyGo's type descriptors) is at its run address too.

What you see: Go function names, source lines (also inlined functions), arguments and locals, the C/C++ glue and the
runtime.

### Goroutines and Go values (gdb/gosym.py, loaded by gosym debug)

```
./gosym dbg examples/golib -- cmd 'info goroutines'
*   1  running   main.server$1 main.go:78
    2  sleeping  main.testIPC$1 main.go:119
    3  waiting   main.server main.go:60
    4  runnable  (*gosym/symbian/ipc.Server).pump ipc.go:86
    5  sleeping  (*gosym/symbian/ipc.Pending).Wait ipc.go:229 (main goroutine)
./gosym dbg examples/golib -- cmd 'goroutine 5 bt'
goroutine 5 (sleeping):
#0  (*internal/task.state).pause at task_stack_arm.go:54
...
#5  (*gosym/symbian/ipc.Session).Call at ipc.go:250
#6  main.testIPC at main.go:123
#7  main.main at main.go:155
```

- `info goroutines`: every live goroutine with its state (running, runnable, sleeping, waiting: on a channel, a
  mutex, I/O) and the first frame outside the runtime. `goroutine N bt`: its backtrace.
- The list: TinyGo keeps none, so gosym adds one to TinyGo in its private root (`runtime/tinygo-patches.sh`:
  `internal/task.allTasks`, linked in `task.start`, unlinked in `taskExit`).
- A parked goroutine stopped in `tinygo_swapTask` (`push {r4-r11, lr}`, sp into `task.state.sp`). The script makes
  a frame there with `select-frame view` and a gdb Python unwinder gives that frame's caller: r4-r11 and lr from the
  goroutine's stack. Nothing is written to the phone's registers. (Writing them was the first attempt: setting r11,
  the frame pointer, made gdb hang for minutes.)
- Walks stop at `tinygo_startTask` (gdb can hang unwinding past it), at code without debug info, when a frame
  repeats, after 32 frames, and after the same function and line three times: a function that never returns (an
  endless loop such as `ipc.Server.pump`) need not save its return address, and gdb then unwinds into garbage.
- `runtime.NumGoroutine()` counts the live goroutines (TinyGo's stub returns 1; patch 5 uses the same list), and
  the metrics package publishes it as `goroutines`.
- Value printers: strings as `"text"`, slices as `[]T len N cap M = {...}` (first 64 elements), interfaces as
  `(*errors.errorString) 0x...` (dynamic type from the type descriptor symbol), maps as `map N entries (key K bytes,
  value V bytes)` (TinyGo's DWARF has no key/value types for maps).
- `go-global 'pkg.name'`: LLVM splits some globals into parts (`name.0`, `name.1`, ...); gdb places such globals
  with the code offset instead of the data offset (`Cannot access memory at address 0x79...`). `go-global` rebuilds
  the value from the parts, which have correctly placed symbols: `go-global 'os.ErrNotExist'`.
- Trace (when a command is slow): `cmd "python _TRACE = '/tmp/trace.log'"`, then the step log is in that file.

Limits:

- gdb shows the goroutine that runs at the stop; other goroutines through `info goroutines` / `goroutine N bt`
  (backtraces, no locals of other goroutines).
- Package variables need their full name in quotes: `eval "'main.failed'"`. Some locals are optimised away.
- `sydb dbg cmd` runs one line: a command with a newline leaves gdb waiting for more input (it then times out and
  must be restarted: stop only this session's gdb process).
- A stop freezes the whole phone; time-outs in other programs (and in this one) can fire after `continue`.
- qembian only: the real phone has no debug access we can use.

Verified 2026-12-14 with `examples/golib`: breakpoint hit in thread `golib::gosym`, backtrace `main.check` <-
`main.testProperty` (main.go:28) <- `main.main` (main.go:154) <- the scheduler <- `tinygo_startTask`; `eval ok` =
true, `eval name` = `{ptr = ... "own category", len = 12}`, `finish` back to main.go:29, `detach`, program finished
with 0 failed.

## User interface (ui = true)

With `ui = true` in `gosym.toml` (native backend only) the program is an S60 app with a window: status pane with
the title, a list or a text view, softkeys Options/Exit, the Options menu, notes and queries. It has no console;
`fmt` output goes to the debug log.

```go
ui.Run(func(app *ui.App) error {
	app.SetTitle("Hello")
	app.SetMenu(ui.Item{ID: 1, Text: "Refresh"})
	app.List().SetItems(ui.Double, []ui.Row{{"first", "detail"}})
	for ev := range app.Events() {
		switch ev.Kind {
		case ui.Command: // ev.ID: the menu item
		case ui.Open:    // ev.Index: the row
		case ui.Exit:    // the Exit softkey: return to end the app
			return nil
		}
	}
	return nil
})
```

How it works (`runtime/uiglue.cpp`; design and plan: `DESIGN-UI.md`):

- Avkon runs in the main thread (`EikStart::RunApplication`, 8 MB heap); the app UI starts the Go worker thread.
  The app ends when Go's main returns (or on `app.Quit()`).
- Go never touches Avkon. A call (`SetTitle`, `SetItems`, ...) is queued; the main thread runs it in an active
  object and stores the result; Go waits for it by polling, so other goroutines keep running.
- Events (menu command, row highlighted or opened, Exit, Back) come back through a queue to `app.Events()`.
- gosym generates the app and registration resources (caption = `name`) and links the Avkon libraries.
- Rows: a tap on a row highlights it (`Select`); a tap on the highlighted row or the select key opens it (`Open`).
- `app.Foreground(stay)` brings the app to the front and wakes the screen (`stay`: above other apps, needs SwEvent); `app.Background()` sends it behind the others.
- `app.SetText(s)` shows a read-only text view (up and down scroll it); `List().SetItems` shows the list again.
- Queries wait for the user (only the calling goroutine waits): `AskText(prompt, initial, max)` gives the text,
  `Confirm(question)` yes or no, `Choose(heading, options...)` an index; cancel gives `ui.ErrCancel`. Go's other
  calls still run while a query is open.
- The system can still close the app (task list, out of memory): then the app ends without an `Exit` event.
- Start it through the app launcher: `gosym install DIR`, then the menu or `sydb launch UID3`. Started as a plain
  process (`sydb run`, so `gosym run`) the app dies in `CAknAppUi::BaseConstructL`; `gosym run` refuses `ui = true`.
  An app gets no command line arguments.
- `gosym install` right after `gosym package` can fail with -10254 (CertificateValidationError): the package is
  signed with a certificate made at that moment, and the emulated phone's clock is behind the PC [inferred]. The
  same package installs a minute later.

Verified in qembian (2026-12-15, `examples/goui`): title (also updated from a goroutine every second), list in
both styles, highlight, select and open by key and by tap, notes, the Options menu, the Back and Exit softkeys,
Quit, the text view (scrolling by key), the three queries with OK and cancel, UTF-8 text from a query (`ö` = 2
bytes), title updates from Go while a query is open. `sydb ui` reads the title, softkeys and rows, so the app can be tested by script. Not tested on the real 5800.

## Cell broadcast (native backend)

```go
r, err := cbs.Open(cbs.Options{Topics: []uint16{919, 4370, 4371}})   // nil Topics: every topic
m, err := r.Next(time.Time{})            // m.ID, m.Serial, m.Text, m.Language, m.Pages, m.Warning(), m.Immediate()
```

The receiver opens ETel's broadcast messaging subsession (`RMobileBroadcastMessaging` of the multimode API) through
the public `RTelSubSessionBase` of `etel.lib`: the public S60 SDKs have no `etelmm` import library, and `etel.lib` is
on every S60 phone, so every native program links it at no cost. ETel completes a page for every client with a receive
outstanding (the common TSY marks the request "multiple completion"), so the receiver works next to the phone's own
cell broadcast application and sees every topic, also those above 999 that S60's own Cell broadcast application drops.
When the modem has no cell broadcast routing (Reception off in Messaging > Options > Cell broadcast), the first receive
sets it (common TSY `CMmBroadcastTsy::ReceiveMessageL`). Only GSM pages are decoded (`FormatWCDMA` pages come out of
`NextPage` without content). One receiver per process.

The joiner (`Joiner`, also usable alone) keeps the pages of a message until all have come (at most `MaxAge`, default
30 min) and passes a message identifier and serial number once (`Keep`, default 24 h); a new update number in the
serial number is a new message.

Verified in qembian (2026-12-15, `examples/gocbs`, 5800 RM-356 with qembian's virtual modem and `vnet.py cbs`): a
2-page message on topic 4371 joined and the repeat dropped; topic 100; with Reception off in the phone's menu the
receive set the routing and a page on 919 came through; the receiver opens without a SIM and without capabilities.
Not tested on a real phone or network yet.

## Alerts: vibration, lights, sound (native backend)

`gosym/symbian/hwrm` and `gosym/symbian/sound` link libraries that every S60 3rd and 5th Edition phone has
(`hwrmvibraclient`, `hwrmlightclient`, `mediaclientaudio`), so every native program links them. `ui.App.Foreground`
brings an app to the front and wakes the screen; `Foreground(true)` also asks the window server to keep it above
other apps, which needs the capability SwEvent (without it, that part is refused and the app only comes to the front).
`examples/goalert` puts them together with `gosym/symbian/cbs`.

Findings on the 5800 (qembian, 2026-12-15):

- MMF tones (`sound.Tone`) are generated by the cellular modem's DSP: the phone sends them as ISI (resource 0x77,
  the frequencies in the frame). qembian's virtual modem plays nothing and completes them at once, so in the emulator
  a tone is silent and `Wait` returns after about 100 ms [inferred: a real 5800 plays them]. A WAV from memory
  (`sound.Data(sound.PCM16WAV(...))`) or a file plays on the Symbian side and is heard in qembian (853 Hz + 960 Hz
  measured in the session's sound output).
- HWRM refuses vibration while a charger is connected: `KErrLocked` (-22), from the phone's setting "charger blocks
  vibra" (`KHWRMInternalSettingsChargerBlockVibra`). With "Vibrating alert" off in the profile: `KErrAccessDenied`.
  Neither can be overridden by an application.
- The End (red) key closes a gosym UI app; an app that must keep running (an alert receiver) has to stay alive or
  be started again [open].

## Global notes and the background process (native backend)

`gosym/symbian/globalnote` shows notes and message queries through the Avkon notifier server (`runtime/noteglue.cpp`,
`aknnotify.lib`), so they appear above whatever app is in front and need no window of their own: a console program,
an IPC server, or the background process below can use them. No capability.

```go
globalnote.Show(globalnote.Information, "Saved", globalnote.ToneDefault)        // returns at once
key, err := globalnote.MsgQuery(ctx, "Front door", "Someone rang.", globalnote.OK, globalnote.QueryConfirmationTone)
```

`MsgQuery` waits for a softkey (only the calling goroutine waits; ctx ending takes the query off the screen). The
phone shows one global query at a time and queues the others.

**The app's background process.** The End key and Exit close a UI app. For work that must go on (a push channel, a
watcher), `ui.StartBackgroundProcess(args...)` starts the app's own EXE a second time with the token
`gosym:background`: `uiglue.cpp` then runs Go without Avkon (as a program without a console) and `ui.Run` returns
`ErrNoUI`, so main checks `ui.BackgroundProcess()` first. Same EXE, so the same SID, private directory and
capabilities as the app: it can read the app's files. Its heap limit is `background_heap_mb` (a quarter is the Go
heap). The process rendezvous at once, so `StartBackgroundProcess` returns when it runs. The phone does not stop a
second one: use an IPC server name (`gosym/symbian/ipc`) as the single-instance check and as the app's control
channel (check `Message.ClientSID()`). The access point query can appear in the background process; pass the app's
`symbian.IAP()` as an argument and call `symbian.SetIAP` there.

Verified in qembian (2026-12-16, symbian-ha 0.2.0): the background process started from the app with the app's IAP,
kept a WebSocket open after Exit, and showed message queries above the home screen and above the app; IPC reload and
stop from the app. Not tested on the real 5800 (memory: two processes of the same app).

## Screen, input and applications (native backend)

`gosym/symbian/wserv` reads the screen and simulates input through the window server (`runtime/wsglue.cpp`).
`gosym/symbian/apps` lists, starts, finds and closes applications (`RApaLsSession`, `TApaTaskList`). Every native
build links `ws32.lib`, `fbscli.lib`, `apgrfx.lib` and `apparc.lib` for them.

```go
img, err := wserv.Screenshot()                 // *image.RGBA, the screen as the window server shows it
wserv.Press(wserv.ScanSelect, 100*time.Millisecond)
wserv.Tap(120, 300, 80*time.Millisecond)       // screen pixels in the current orientation
wserv.Type("hello")                            // characters to the focused app
g, _ := wserv.Focus()                          // the app in front: g.Caption, g.UID, g.Ready
a, ok, _ := apps.Find("Calculator"); apps.Start(a.UID, "")
apps.Close(a.UID)                              // as the task switcher does; returns before the app has exited
```

- Simulated input (`Press`, `KeyDown`, `KeyUp`, `Tap`, `Swipe`, `Touch`, `Type`) needs the capability SwEvent. A
  self-signed package cannot have it: sign with a root the phone trusts. The window server panics a client without
  it. The screenshot, the window groups and `apps` need no capability; `apps.Kill` needs PowerMgmt (without it the kernel panics the caller with KERN-EXEC 46).
- The window server turns raw touch positions by the screen mode's rotation (`WsPointer::PreProcessEvent`): the
  glue undoes it, so callers give pixels as the screen shows them. Found 2026-12-16 on the 5800 in qembian, whose
  panel is landscape with the UI turned: before the fix, taps landed outside the screen.
- `Type` sends EEventKey characters with no scan code to the focused window group. Editors take them; apps that read
  scan codes (the Calculator) do not.
- While the display is off (light timed out), the screen copy is black and Avkon drops touches. `wserv.Wake` resets
  the inactivity timer as a key press does and waits 500 ms when the phone was idle; the light was on within that
  time on the S24's 5800 after 90 s idle.
- The glue makes a new `CWsScreenDevice` for each call: a device kept from an earlier call keeps the screen mode it
  was made in (on the S24, a portrait screen then came out as 640x360, half black and half white).
- Window group names follow `CApaWindowGroupName`: status, UID, caption, document, separated by NUL.

Verified in qembian and on the S24's 5800 (2026-12-16, apptest agent 0.1.0): screenshots, raw keys, taps on the
Calculator, app list, start, close and the focused app. Not tested on a real 5800 yet.

## Screen as data (native backend, UI apps)

Every gosym UI app describes its own screen for test tools (`go/symbian/ui/screen.go`, `runtime/uiglue.cpp`
`EOpDescribe`): the title, the left and right softkeys (label from the command id, screen rectangle), the list rows
(text, detail, screen rectangle, or none when scrolled out of view), the text view, the Options menu while it is open
(items, highlight, the `Item.ID`s) and the app's own dialogs (`AskText`, `AskSecret`, `Confirm`, `Choose`: prompt,
editor text, list rows). A secret editor's text comes out as one `*` per character.

```go
sc, err := app.Describe()                         // in the app
sc, err := ui.ReadScreen(0xe5800ac3, 5*time.Second) // from another process (capability SwEvent)
```

`ui.Run` starts the IPC server `gosym.ui.<UID3>` for it. Only clients with the capability SwEvent may read it: they
can take screenshots and operate the app anyway. The apptest agent (symbian-apptest) uses it for its locators.
Softkey labels are known for the standard commands (Options, Back, Exit, Cancel, OK, Select, Yes, No, Done, Close,
Open, Show); others have only the command id. System prompts (the access point list and other global queries) are
drawn by the notifier server (`aknnfysrv`), not by the app, so they are not in the description.

Verified in qembian (2026-12-16): the AppTest app's list with rectangles that match the screenshot, its Options menu
and a text query with the typed text.

## System events (native backend)

For logging what the phone does. `examples/gosyslog` shows all of it as one stream of log lines.

**Thread exits** (`proc.WatchExits`, `Next`, `Close`): `RUndertaker` reports the end of every thread of every
process, with exit type, reason, panic category, full name (`process[uid]instance::thread`) and the process SID.
`Exit.Abnormal` is true for a panic, a termination and a kill with a reason other than 0. One watcher per process.
The kernel completes only an outstanding request: a thread that ends while Go handles the previous record is not
reported (Next starts the next request at once, so the gap is short). Verified in qembian 2026-12-15 (boot-time kills
of `usbsvr`, `xnthemeserver`, `SATSERVER`, `mpmserver`, and normal ends).

**Connection Monitor** (`connmon.Open`, `Watch`, `Next`, `Connections`, `Info`, attribute getters): events and
attributes come from `CONNMONEXE.EXE` (in the 5800 ROM). The server's policy lets every client read and receive
events; only stopping a connection needs NetworkServices and NetworkControl [Symbian^3 source, inferred the same on
9.4]. Events are queued in the runtime (64 events; `Dropped` counts the rest). Network-wide attributes take a bearer
id as the connection (`m.Int(connmon.BearerIdGSM, 0, connmon.AttrNetworkRegistration)`).
- Verified in qembian 2026-12-15: open, `Connections` (0), the registration attribute. On the S24 app the same day:
  `Connections` and `Info` of a WLAN and a GPRS connection (access point, APN, bearer, status, data volumes, start
  time, client UIDs), the registration attribute, `SetUint` of the thresholds.
- Signal strength and bearer availability events come only after `SetUint(BearerIdGSM, 0, threshold, 1)`; on
  `BearerIdAll` the server answers -1.
- [doubt] Events are not seen yet: in qembian the seed never brings its WLAN connection up, and on the S24 no
  connection started or ended during the runs (a new start on an access point joined a connection that was already
  open). The delivery path (connmon's active object run by the Go thread's wait) is therefore not proven.
- `Open`, `Connections` (`GetConnectionInfo`) are synchronous calls: while the server is blocked, they block the whole
  Go thread. Seen once in qembian after a WLAN start that never completed (a new session fixed it).

**Publish & Subscribe system keys** need nothing new: `property.GetInt` and `property.Watch` on the category
`0x101f75b6` (KUidSystemCategory) and the keys of `sacls.h` (phone power, SIM status, network status and strength,
charger, battery, profile, software install). In qembian most of these keys read -19 [doubt: what the
publisher means by it; not an error code from the read].

**Log files**: components that use FLogger write to `C:\Logs\<dir>\` only when that folder exists. `os.Mkdir` makes
it, `os.ReadDir` lists it.

## Telephony and power state (native backend)

Two shims for the phone's state, shaped like their Symbian APIs:

- `gosym/symbian/telephony` is `CTelephony` (`etel3rdparty.h`, `runtime/telglue.cpp`): `Open`, then `BatteryInfo`
  (`GetBatteryInfo`: power status and charge in percent), `SignalStrength` (dBm and bars), `Indicator` (charger,
  network, call in progress, each with "reported at all"), `FlightMode`, `NetworkRegistration`, `NetworkName`,
  `OperatorName`, `PhoneID` (manufacturer, model, IMEI), `NetworkInfo` (mode, MCC/MNC, names, LAC and cell ID) and
  `SubscriberID` (IMSI). `NotifyBatteryInfo`, `NotifySignalStrength`, `NotifyIndicator`, `NotifyFlightMode`,
  `NotifyNetworkRegistration` and `NotifyNetworkInfo` wait for the next change (`NotifyChange`), with a deadline.
  Capabilities from CTelephony's documentation in the Symbian source (`etel3rdpartyapi/src/Telephony.cpp`): none,
  except `NetworkInfo`, `NotifyNetworkInfo` and `SubscriberID` (ReadDeviceData).
- `hwrm.ReadPowerState` and `hwrm.WatchPowerState` read HWRM's power state keys (Publish & Subscribe category
  `KPSUidHWRMPowerState` 0x10205041, `hwrmpowerstatesdkpskeys.h`): battery level as the 8 steps of the indicator,
  battery status (ok, low, empty) and charging status. `PowerWatcher.Next` returns only states that differ from the
  last one (the phone sets the keys one by one).
- CTelephony takes one outstanding request per operation; the package serialises calls of the same kind, so a
  `Notify...` and a get of the same value can run at the same time, two gets of it cannot overlap.

Verified in qembian (2026-12-16, `examples/gosensors`, 5800 ROM `wlan-hostbridge` with the host bridge; the seed's
phone is in the Offline profile):

- `PhoneID` (Nokia, 5800 XpressMusic, the session's IMEI), `BatteryInfo`, `Indicator`, `FlightMode` (on),
  `NetworkRegistration` (denied), the power state keys.
- Change notifications: `sydb battery 20 charger charging` and back gave `NotifyBatteryInfo` (28 %, 85 %) and the
  power watcher (charger, then level) within a second.
- In flight mode CTelephony refuses `SignalStrength`, `NetworkName`, `OperatorName` and `NetworkInfo` with
  KErrAccessDenied (-21).
- On the 5800 in the S24 app (2026-12-16, online, registered on the lab's 2G network through vmodem): signal `64`,
  5 bars (the dBm value without its sign), indicators network on, flight mode off, registration home network, network
  name "Lab", operator "qembian"; `NetworkInfo` without ReadDeviceData: KErrPermissionDenied (-46, PlatSec log
  "missing the capabilities: ReadDeviceData"). All reads together took 452 ms. The signal and network notifications
  are not verified yet (nothing changed during the run).
- qembian's battery model: CTelephony's battery status reads "power fault" while the charge level follows `sydb
  battery`; the indicator's charger bit stays off while HWRM reports the charger. [inferred: the fake modem's EM and
  the host bridge's power service are separate sources.]

## Kernel drivers and extensions (kind = "ldd", "kext")

A gosym program can run inside the Symbian kernel: as a logical device driver (LDD, `kind = "ldd"`) that user-side
programs call through its channel or a HAL group, or as a kernel extension (`kind = "kext"`) that the kernel starts at
boot from the ROM and that is also such a driver. Examples: `examples/gokern` (driver: calls, kernel events, kernel
memory, ROM patching, a HAL group), `examples/gokern/client` (a gosym program that calls both), `examples/gobootlog`
(extension: a timeline of the boot).

```
gosym.toml:  kind = "ldd" (or "kext"), compiler = "tinygo-native", kheap_kb = 2048, kgstack_kb = 16, kpriority = 12
gosym build examples/gokern            # -> examples/gokern/build/gokern.ldd (needs QEMBIAN, see below)
gosym install examples/gokern          # copies it to C:\sys\bin in the qembian session
gosym run examples/gokern/client -- watch        # also: hooks, events, panic, bootlog
```

How it works:

```
Go project --(TinyGo linux/arm GOARM=5, gosym's patches, tag gosym_kernel)--> app.o (as the native backend)
app.o + TinyGo's assembly + LLVM compiler-rt --(ld -r, only main global)--> go.o
go.o + runtime/kernel/kglue.cpp --(qembian's kernel SDK: sbs, GCCE 4.4.1, ekern.dso, kabi 9.2)--> NAME.ldd
```

- The Go code is compiled exactly as for the native backend. `runtime/kernel/kglue.cpp` replaces `native.c` and Open
  C: it gives TinyGo's runtime its libc functions and Linux system calls on the kernel API (`Kern::`, `NKern::`).
  Files and sockets return ENOSYS; stdout and stderr go to `Kern::Printf`, one line each, prefixed with the name.
- When the driver is installed (the first `User::LoadLogicalDevice`), or for an extension at boot
  (`DECLARE_STANDARD_EXTENSION`), it starts a supervisor thread `NAME-go` (absolute priority `kpriority`, default
  12 = a foreground app's normal thread; system servers run at 21). Go runs only there. Goroutines are TinyGo tasks
  with stacks of `kgstack_kb` in the Go heap; the Go heap is one block of `kheap_kb` from the kernel heap. The GC
  scans the driver's `.data` and `.bss` (`Kern::CodeSegGetMemoryInfo`; for an extension in ROM, which has no code
  segment at boot, its `TRomImageHeader` in the ROM's extension chain).
- When no goroutine can run, the Go thread waits in `Kern::SemaphoreWait` (gosym's TinyGo patch 7). A call or a
  kernel event signals the semaphore.
- A call (channel `DoControl`: `RGoKern::Call` in `runtime/kernel/gokern.h`; or `UserSvr::HalFunction` of a group
  from `ServeHAL`) runs in the caller's thread: it checks the capabilities that `Require` set for the function, copies
  the input with `Kern::ThreadDesRead` (it fails with KErrBadDescriptor instead of panicking), queues the call, waits on
  a fast semaphore in a critical section, and writes the output back with `Kern::ThreadDesWrite`. Go never touches
  user memory.
- Kernel functions that can take an exception (`Kern::SafeRead`, shadow pages; demand paging) run on the Go
  thread's own supervisor stack, through a trampoline (`OnSys` in kglue.cpp). The ARM abort handler faults the whole
  kernel when sp is outside the current thread's supervisor stack, before it looks at the exception, and goroutine
  stacks are in the Go heap. Found when reading address 4 halted qembian's kernel [verified]; with the trampoline the
  same read returns KErrArgument.
- Soft float and 64-bit division come from LLVM's compiler-rt (TinyGo's build for `armv5-unknown-linux-musleabi`
  in `~/.cache/tinygo`): Symbian's libgcc leaves them out, and the kernel cannot import `dfpaeabi.dll`.
- The driver never unloads (`DObject::CheckedOpen` in `Install`): its Go thread runs its code. A new build takes
  effect after the phone restarts.

The Go side, package `gosym/symbian/kernel`:

| Function | Does |
|---|---|
| `Serve(h)` / `Next()` | Answer calls: `r.Func`, `r.In`, `r.OutMax`, `r.HAL` (a HAL function, not a channel call); `r.Reply(result, out)` |
| `Require(fn, caps...)`, `RequireHAL(fn, caps...)` | Capabilities a caller needs for a function (0..63), checked in the caller's thread; without them KErrPermissionDenied and Go never sees the call |
| `ServeHAL(group)` | Serve the HAL group (the kernel refuses 0, 1, 3 and 32 or more; a used group gives KErrInUse) |
| `WatchEvents(kinds...)`, `NextEvent()` | Kernel events through a `DKernelEventHandler`: process and thread start and end, chunks, libraries; each with the object's full name |
| `Read(addr, n)` | Kernel-visible memory (ROM, kernel data); an unmapped address gives an error, not a fault |
| `PatchROM(addr, old, new)`, `RestoreROM(addr)` | Change XIP ROM bytes for every process through RAM shadow pages (`Epoc::AllocShadowPage`, `CopyToShadowMemory`, I-cache sync; no `FreezeShadowPage`: on the ARM1136 the next patch in a frozen page faults the kernel); `old` must match first |
| `Write(addr, old, new)`, `WriteKernel(addr, old, new)` | `Write`: through shadow pages in the ROM, else kernel RAM (`WriteKernel`: `Kern::SafeWrite`, the old bytes checked first) |
| `ROM()`, `SuperPage()` | The XIP ROM's address range, the super page's address |
| `HandleArgs(fn, types...)`, `Release(obj)` | Leading input words of a function are thread or process handles of the caller: the caller's thread turns them into opened kernel objects (`Kern::ObjectFromHandle`), Go releases them |
| `DebugAttach`, `PollDebugStop`/`WaitDebugStop`, `DebugStop.SetRegs`/`.Resume`, `DebugRead`/`DebugWrite`, `DebugBreak`/`DebugUnbreak`, `DebugDetach` | A run-mode debugger for one process: an exception of one of its threads (a breakpoint is an undefined instruction) parks the thread in the kernel event handler; Go reads and changes its registers and resumes it. Breakpoints through the kernel's code modifier (`DebugSupport::ModifyCode`, global only). Used by `tools/godbg` |
| `WatchCrashes(on)`, `PollCrash`/`NextCrash` | Exceptions of user threads in any process (except one under `DebugAttach`): for each, the thread's full name, exception type, fault address and status, registers, the code segment around the pc, 16 code bytes and 64 stack words, taken in the faulting thread before the kernel panics it (KERN-EXEC 3 as usual). A ring of 8 in the kernel; `Crash.Bytes`/`ParseCrash` pass one to a client. Used by `tools/gocrash` |
| `TraceStart(categories, ringWords)`, `TraceRead(buf)`, `TraceStop()`, `TraceStatus()`, `ParseTrace(words, f)` | BTrace capture: a C handler in front of the kernel's BTrace handler (it runs in any context, also interrupts and the scheduler) puts the records of the chosen categories with a fast-counter timestamp into a ring of words; Go drains the ring on a timer and parses the records. Used by `tools/gotrace` |
| `ProfileStart(period, ringSamples)`, `ProfileRead(buf)`, `ProfileStop()`, `ProfileStatus()`, `ParseSamples(words, f)` | A sampling profiler: a nanokernel timer callback (interrupt context) records the interrupted pc, cpsr and thread every period ticks into a ring; Go drains it. Names: `TraceStart` with `TraceThreadIdentification` and `TraceCodeSegs`. Used by `tools/goprof` |
| `Log(msg)` | `Kern::Printf` (the serial log in qembian) |
| `Ticks()`, `TickPeriod()`, `FreeRAM()`, `Wakeups()` | Kernel tick count, tick length, free RAM, kernel waits |

On the PC (`go test`, `gosym host`) the package has stand-ins: `kernel.Inject(fn, in, outMax)` queues a call for
`Serve` and returns its reply, so handlers can be tested without a phone (`examples/gokern/main_test.go`).

Rules for driver code:

- Any process can open the channel and call the HAL group: give every function that changes the system a `Require`.
- Register `Require` and `HandleArgs` before the first `Next` or `Serve`: calls wait in the caller's thread until the
  Go program asks for its first call (at most 10 s, then KErrNotReady). Without that wait a call that came before the
  registration skipped them (seen on Nokia's kernel, where a client's first call came before the new Go thread ran).
- A gosym program cannot hold TCB: a process loads only DLLs with at least its capabilities, and the S60 DLLs a gosym
  program links (AknNotify, ...) are All -TCB. Gate functions on AllFiles at most.
- Keep the work per call short: the caller waits in a critical section and cannot be killed meanwhile. A handler
  that never replies blocks its caller for ever (`Serve` replies `KErrNotSupported` when a handler returns without
  a reply).
- A Go panic, `os.Exit` or the end of `main` ends the Go thread (`Kern::Exit`), not the phone. Every waiting and
  later call returns `KErrDied` (-13). TinyGo checks nil pointers, bounds and nil maps itself, so these are panics.
  A fault in `kglue.cpp`, in `unsafe` Go code that touches a bad address, or a wrong `PatchROM` still stops the
  whole phone.
- An endless loop without a blocking call holds the CPU at `kpriority`: threads below it stop.
- New glue code: only kernel exports that Nokia's 9.4 `ekern.exe` (5800 v60.0.003) also has. The check: the
  driver's imports (`elf2e32 --dump=i`) by ordinal against the export table of Nokia's `ekern.exe` (symbian-5800
  project: `scripts/ekern-import-check.py`; gokern 89 of 89, gobootlog 90 of 90, gocrash 100 of 100, gotrace 107 of 107, goprof 111 of 111 present). No `__e32_atomic_*`
  (Symbian^3 only), also not through inline functions such as `DObject::Open()`; read kernel objects only through
  exported functions (`DObject::FullName`), not through fields (their offsets differ between 9.4 and Symbian^3); and
  any call that can take an exception through `OnSys`.

Build requirements: `QEMBIAN` (the kernel SDK is qembian's legacy build container: its epocroot with the EPL kernel
headers, `ekern.dso`, `ksrt_gcce.lib` and GCCE 4.4.1, as qembian's own `kinspect.ldd`), and podman. The driver is built
in the Syborg baseport with the device's kernel ABI (`kabi.mmh`, `__KERNEL_ABI_92__` for the 5800). udeb only: the
epocroot has the kernel startup library for udeb.

A kernel extension in a ROM: `gosym build` of a `kind = "kext"` project also writes the stand-in file
`epoc32/release/armv5/udeb/_syborg_NAME.ldd` into qembian's epocroot. qembian's 5800 model lists `gobootlog` as a
stand-in (kind `kext-ldd`, `baseport = true`) in ROM variant `gosym-kext` only; `tools/device.py build
nokia-5800-rm356@60.0.003 --variant gosym-kext` makes `hybrid-gosym-kext.img` and leaves the default ROM alone. For
another extension, add a stand-in like it. Nokia's kernel: the symbian-5800 project's
`work/emulation/nokia-ekern/compose.py --input hybrid-gosym-kext.img` composes the same ROM with Nokia's `ekern.exe`.

Verified (2026-12-16, 5800 RM-356 v60.0.003 ROM in qembian), on two kernels: qembian's own EPL kernel, and **Nokia's
own 9.4 `ekern.exe`** (the composed ROM of the symbian-5800 project's Nokia-kernel experiment):

| Check | Result (both kernels) |
|---|---|
| Load, Go thread, heap | 2 MB Go heap from the kernel heap, `hello from Go in the kernel` |
| Echo, SHA-256 of "abc" | `HELLO KERNEL`, `ba7816bf...15ad`, 1 to 9 ms per call |
| `time.Sleep` 250 ms in a handler | `slept 251 ms` |
| fib in 4 goroutines over a channel | `map[20:6765 21:10946 22:17711 23:28657]` |
| Allocate 1 MB, drop it, `runtime.GC()` | heap 1100896 -> 50512 bytes |
| Output larger than the client's buffer | cut, `KErrOverflow` (-9) |
| Kernel events (start and end of processes and threads) | `add-process gokernc.exe[e5800ad1]0001`, `start-thread ...::Main`, `kill-thread`, `remove-process`; none lost |
| `Read` of the ROM header, and of address 4 | the same 16 bytes as the client reads in user mode; address 4: KErrArgument (-6), no fault |
| HAL group 28 | `UserSvr::HalFunction(28, 0, "hello hal")` -> `hal: HELLO HAL` |
| `PatchROM` at ROM header + 0x180 (16 zero bytes) | the client then reads `gosym was here!!` there in user mode; a second patch over non-zero bytes: KErrNotFound; `RestoreROM`: zeros again |
| `Require(12, CapTCB)`, a caller without TCB | KErrPermissionDenied (-46) and one PlatSec diagnostic; Go never saw the call |
| Extension `gobootlog` at boot | started at tick 26 (qembian) / 16 (Nokia), before the file server's first thread; 254 and 267 events from boot (process and thread start and end), none lost; the client reads the timeline later |
| gdb through `tools/godbg` (section "godbg") | breakpoints, registers, memory, Go backtraces of a gosym program over Wi-Fi |
| Nil map write in a handler | `panic: ... assignment to entry in nil map`, Go thread ends, that call and later calls get -13; the phone runs on (`sydb ps`) |
| Debug kernel's precondition checks (qembian's kernel) | no assertion |
| Logical channels: `examples/golchan` + `client` (2026-12-17), 35 checks | all pass on both kernels: two devices (`kdevices`), version check (3.0.0 refused, KErrNotSupported), unit refused by Go, info descriptor, DoControl with raw words; `Thread` RawRead/RawWrite, DesLength/DesMaxLength, DesRead/DesWrite (also `KTruncateToMaxLength`, KErrOverflow without it); a kernel address and address 4 give KErrBadDescriptor; `Require`/`RequireRequest` give KErrPermissionDenied; DoRequest taken and completed later from a goroutine (timers of 50, 30 and 150 ms, two channels at once), DoCancel (KErrCancel), a DoRequest failed by Go (KErrArgument), a request pending at Close (KErrCancel) |
| Synchronous DoControl through the Go thread (200 calls) | 45 us per call (qembian's debug kernel), 15 us (Nokia's kernel) |
| Driver imports by ordinal against Nokia's `ekern.exe` | golchan 116 of 116 present |
| Go client `examples/golchan/goclient` (`kdriver.LogicalChannel`), 29 checks | all pass on both kernels: Des, DesBuf, Mem arguments; a goroutine ran 14 times (10 ms sleeps) while a 150 ms DoRequest waited; two requests waited for in two goroutines finish in their own order; `Wait` with a 20 ms deadline times out and a second `Wait` gets the result; DoCancel; a request pending at Close gets KErrCancel |
| From Go: DoControl / DoRequest + Wait (0 ms timer) | 50 us / 240 us (qembian's debug kernel), 15 us / 140 us (Nokia's kernel) |
| Kernel objects by name (golchan controls 10..13, in both clients) | all pass on both kernels: the client's full name (`golchang.exe[e5800ae6]0001::gosym`); rename of an unknown device (KErrNotFound) and to an invalid name (KErrBadName); a renamed device opens under the new name only; take-over of `GoLChan.Two` by the spare device while a channel stays open on the old one (new opens reach the spare, the held channel the old device), give-back; without WriteDeviceData KErrPermissionDenied |


### Logical channels (kchannel = "logical")

With `kchannel = "logical"` the driver's channels follow Symbian's `DLogicalChannel` model instead of the `RGoKern`
contract, so a driver in Go can implement an existing Symbian driver interface (any `RBusLogicalChannel` client:
`DoCreate`, `DoControl`, `DoRequest`, `DoCancel`, `Close`). Example: `examples/golchan` and its test client
`examples/golchan/client` (plain `RBusLogicalChannel` calls in C++).

```
kchannel = "logical"                    # default "calls": the RGoKern contract above
kdevices = ["GoLChan", "GoLChan.Two"]   # logical device names (DObject names; DoCreate's aDevice); default [name]
kversion = "2.1.0"                      # DLogicalDevice::iVersion; DoCreate checks it (Kern::QueryVersionSupported)
kunits = "0x3"                          # iUnitsMask; not 0 sets KDeviceAllowUnit (default 0: KNullUnit only)
kinfo = true                            # KDeviceAllowInfo: DoCreate's info descriptor reaches Go (at most 4 KB)
```

The first device is the one the loader installs (`User::LoadLogicalDevice("NAME")`, the file `NAME.ldd`); it installs
the others with `Kern::InstallLogicalDevice`. All devices share the Go program; `Channel.Device` is the index.

| Symbian | gosym (`package kernel`) |
|---|---|
| `DLogicalChannelBase::DoCreate(aUnit, anInfo, aVer)` | the `create` function of `ServeChannels(create)`: `Channel.Unit`, `Info`, `Version`, `Device`; return a `LogicalChannel` or an `Error` |
| `DLogicalChannel::HandleMsg(TMessageBase*)` | `LogicalChannel.HandleMsg(*Message)`: one message at a time per channel, in order |
| `TThreadMessage::iValue`, `iArg[0..2]` | `Message.Id`, `Message.Arg`: `>= 0` DoControl, `EMinRequestId..-1` DoRequest (`~reqNo`; `Arg[0]` is the `TRequestStatus*`), `ECancelMsg` (KMaxTInt; `Arg[0]` the mask), `ECloseMsg` |
| `TMessageBase::Complete(r)` | `Message.Complete(r)`; a message left by `HandleMsg` gets KErrNotSupported |
| keep `TRequestStatus*` + client `DThread*`, later `Kern::RequestComplete(DThread*, TRequestStatus*&, r)` | `Message.TakeRequest()` -> `*ClientRequest`, later `ClientRequest.Complete(r)` (9.4's form; `TClientRequest` is Symbian^3 only) |
| a failed DoRequest: `Kern::RequestComplete(client, status, r)` | `Message.Complete(r)` with `r != KErrNone` and no `TakeRequest`: the glue completes the status |
| `Kern::ThreadRawRead/Write`, `ThreadGetDesLength/MaxLength`, `ThreadDesRead/Write` (with `KTruncateToMaxLength`) | `Thread.RawRead/RawWrite`, `DesLength/DesMaxLength`, `DesRead/ReadDes`, `DesWrite(des, data, offset, mode)`; the `Thread` of a `Message` (until it is completed) or of a `ClientRequest` (until it is completed) |
| capability checks in `DoCreate`/`Request` | `RequireOpen(caps...)` (every device), `RequireOpenDevice(device, caps...)` (one of `kdevices`), `Require(fn, caps...)` (DoControl), `RequireRequest(reqNo, caps...)`: checked in the client's thread; Go never sees a refused call |
| ECloseMsg: cancel all outstanding requests | `ServeChannels` completes the requests the channel still holds with KErrCancel after `HandleMsg(ECloseMsg)` |

How it runs: `DGoLogicalChannel::Request` (kglue.cpp) is `DLogicalChannel::Request` with the Go thread as the DFC
thread: it reads a DoRequest's two arguments with `kumemget32` in the client's thread (a bad pointer panics the client,
as in Symbian), queues the message and waits in a critical section until Go completes it. `DoCreate` and the channel's
destructor (the client's `Close`, or its thread's death) send the create and close messages the same way. Client
memory calls run in the Go thread with the client's `DThread` (on `OnSys`, since they take exceptions on bad
addresses): they reach only memory the client itself can reach (user permissions; a kernel address or an unmapped one
gives KErrBadDescriptor). A taken request keeps its client thread open; when the Go program ends, each one gets
KErrDied. On the PC, `InjectMessage` feeds `ServeChannels` for `go test` (`channel_test.go`).

#### Client side: any driver's channel from Go (`kdriver.LogicalChannel`)

A gosym program (not a driver) opens and uses any logical channel with `gosym/symbian/kdriver`: a gosym driver with
`kchannel = "logical"` or one of the phone's own drivers. `LogicalChannel` is `RBusLogicalChannel`:

| Symbian | `package kdriver` |
|---|---|
| `User::LoadLogicalDevice(file)` | `LoadLogicalDevice(file)` (already loaded is not an error) |
| `RBusLogicalChannel::DoCreate(device, ver, unit, NULL, info)` | `Create(device, Version{...}, unit, info)` (`KNullUnit`; info nil: none) |
| `DoControl(fn, a1, a2)` | `ch.DoControl(fn, a1, a2)`: a negative result is an `Error` |
| `DoRequest(reqNo, status, a1, a2)` | `ch.DoRequest(reqNo, a1, a2)` -> `*Request`; `Request.Wait(deadline)` (other goroutines run), `Request.Done()` |
| `DoCancel(mask)`, `Close()` | `ch.DoCancel(mask)`, `ch.Close()` |
| a number, `const TDesC8*`, `TDes8*`, a raw pointer as a1/a2 | `Word(v)`, `Des(b)` (a `TPtrC8` over b), `DesBuf(buf)` (a `TPtr8`: length len(buf), maximum cap(buf); `Bytes()` after the call), `Mem(b)` (the address of b); nil is 0 |

The descriptor headers and buffers are in the program's Go memory and stay alive through the `Arg` and the `Request`
(TinyGo's GC does not move objects): keep the `Request` until it completes, also after a `Wait` that timed out. The
`TRequestStatus` is a slot of the runtime's request table (`symrt.cpp`), so a goroutine in `Wait` sleeps in the
scheduler's event wait and the others run. Channels belong to the Go thread (`EOwnerThread`); at most 16 at once.
`examples/golchan/goclient` runs the golchan checks this way.

#### Kernel objects by name

| Symbian | `package kernel` |
|---|---|
| `Kern::Containers()[TObjectType]->OpenByFullName(obj, name)` | `OpenObject(container, fullName)` (`EThread` .. `ECondVar`; exact names, case-insensitive), then `Release(obj)` |
| `DObject::FullName(TDes&)` | `ObjectFullName(obj)`; a client thread's: `Thread.FullName()` |
| `DObject::SetName(const TDesC*)` | `SetObjectName(obj, name)` (`Kern::ValidateName` rules) |

Both kernel calls take their own locks (the container's mutex, the object's fast mutex), so no field of a kernel object
is read. The kernel does not keep names unique and a lookup takes the first match: to take over a logical device's
name, first rename the device that has it, then rename one of your own `kdevices` to it (`examples/golchan`, controls
12 and 13). Channels that are open stay on their device; new `DoCreate`s find the new owner of the name. Give every
function that renames something a `Require`.

#### Publish and Subscribe from the kernel side

`kernel.DeleteProperty(category, key)` is `RPropertyRef::Delete(NULL)`: it deletes a property without the owner check.
A process that defined a property and was killed leaves it defined, and a new instance of the same program then fails
to define it again (KErrAlreadyExists). Example: restarting the phone's USB stack (UsbWatcher, usblcif) in
symbian-usbip.
Not done yet (research notes in the symbian-5800 project, `work/GOLANG.md` section 9):

- PDDs and hardware: Go cannot run in an interrupt. The BTrace handler (section "gotrace") shows the pattern: C in
  the interrupt, a ring, Go reads it; a DFC that signals the Go semaphore would wake Go at once instead of on a timer.
- A timeout for a Go thread that does not answer, a signed package for the real
  phone, kernel-side gdb symbols.

## godbg: gdb on the phone

`tools/godbg` is a gdb server that runs on the phone: gdb on the PC debugs a program on the phone over the network
(gdb's remote protocol over TCP), on qembian and, when the driver is on it, on a real 5800. It is built on the kernel
debugger of `gosym/symbian/kernel` (section "Kernel drivers"); the driver is `tools/godbg/driver` (`godbg.ldd`).

```
gosym build tools/godbg/driver; gosym build tools/godbg            # godbg.ldd and godbg.exe (AllFiles, NetworkServices)
gosym build tools/godbg/testprog                                   # a test program; debug = true: build/gdbtest.debug.elf
# copy godbg.ldd, godbg.exe and the program to C:\sys\bin, then on the phone:
godbg [-p PORT] PROGRAM [ARGS]                                     # default port 2345
# on the PC:
gdb PROGRAM.debug.elf -ex "target remote PHONE:2345"
```

- godbg starts the program without running it, attaches the driver to it, puts a breakpoint on its entry point (ARM or
  Thumb by the instruction there), runs it to that point, then waits for gdb. gdb gets the code and data addresses
  through `qOffsets` (`TextSeg`, `DataSeg`: the load addresses), so the program's debug ELF needs no
  `add-symbol-file`.
- Supported: registers (`g`, `G`, `p`, `P`; the target description `org.gnu.gdb.arm.core`), memory (`m`, `M`; reads
  show the original bytes where breakpoints are), software breakpoints (`Z0`, `z0`: Thumb `0xde01`, ARM `0xe7f001f0`,
  both permanently undefined), continue (`c`, `C`, `vCont`), detach (`D`), kill (`k`). `vCont?` offers no step, so
  gdb steps in software (temporary breakpoints at the next instruction).
- On exit or detach the driver removes every breakpoint and lets stopped threads go on.
- Limits: gdb sees one thread (the one that stopped last); other threads run on while one is stopped. No interrupt
  (Ctrl-C). Breakpoints only in the program's own code: the code modifier writes them for every process that runs
  that code, and only the debugged process's threads are caught. No attach to a running process yet.
- The connection needs the phone's network (`iap = 0` in `gosym.toml`: the phone asks). In qembian: a Wi-Fi ROM
  session with a port forward, `SYDB_WLAN_SLIRP_EXTRA="hostfwd=tcp:127.0.0.1:12345-:2345"`, and gdb to
  `127.0.0.1:12345` (the symbian-5800 project's `work/emulation/WLAN-5800.md` has the Wi-Fi session settings).

Verified (2026-12-16, qembian, 5800 v60.0.003 Wi-Fi ROM, on qembian's kernel and on Nokia's own 9.4 kernel; gdb 17 on
the PC): stop at `_E32Startup`; `break main.work`, `continue` -> `Breakpoint 1, main.work (n=1) at main.go:15`, Go
backtrace down to `tinygo_startTask`, `print n`, `print 'main.counter'`; `continue` steps over the breakpoint and stops
there again (`n=4`); `set var 'main.counter' = 1000`, `detach`: the program goes on with `counter=1001`, `1002`, ...;
a program that ends is reported to gdb (`W00`). No kernel fault.

## gocrash: crash reports

`tools/gocrash` writes a report for every crash of a user thread on the phone, without a debugger attached: the
driver (`tools/gocrash/driver`, `gocrash.ldd`, `kernel.WatchCrashes`) takes the thread's state in the kernel's
exception event, before the kernel panics the thread; the program names the addresses (a ROM file and offset from the
XIP ROM directory, or the RAM code segment and offset) and saves one text file per crash.

```
gosym build tools/gocrash/driver; gosym build tools/gocrash        # gocrash.ldd and gocrash.exe (ReadDeviceData)
gosym build tools/gocrash/testcrash                                # a program that crashes on purpose ("rom": in euser.dll)
gocrash [-d DIR] [-n COUNT] [-t SECONDS]                           # default E:\crashes; until COUNT reports or SECONDS (0: no end)
```

A report: thread, tick, exception (`data abort at 0x8 (fault status 0x805)`), pc and lr with their place (`RAM code
0x78724000+0x5f62 (Thumb)`, `sys\bin\euser.dll+0x5280 (ARM)`), sp, cpsr, r0 to r12, the code bytes at the pc, and the
stack words that point into code. The driver keeps at most 8 crashes until the program takes them; more are counted
as lost.

Verified (2026-12-16, qembian, 5800 v60.0.003, qembian's kernel and Nokia's own 9.4 kernel): `testcrash` (a write to
address 8 in its own code) and `testcrash rom` (the same write in `Mem::Copy` of `euser.dll`) each give one report with
the right fault address, pc place and registers (r0 = 0x1234 in the first); the thread still gets KERN-EXEC 3. No
kernel fault.

## gotrace: BTrace analysed in the kernel

`tools/gotrace` captures kernel trace (BTrace) for some seconds and lets Go in the kernel analyse it
(`tools/gotrace/driver`, `gotrace.ldd`, `kernel.Trace*`): CPU time and thread switches per thread, interrupts and
IDFCs, records per second and dropped records.

```
gosym build tools/gotrace/driver; gosym build tools/gotrace        # gotrace.ldd and gotrace.exe (ReadDeviceData)
gotrace [SECONDS [CATEGORY,...]]                                    # default 10 s, categories 3,4 (names, CPU usage)
```

- The handler is C (`kglue.cpp`, "BTrace capture"): it runs in any context, so it allocates nothing, takes only the
  interrupt lock and wakes nobody. Go reads the ring every 20 ms (`TraceRead`); a 1 MB ring holds several seconds of
  categories 3 and 4.
- Records have the kernel trace buffer's format with a timestamp (`NKern::FastCounter`): the same as qembian's
  `btcap.ldd` and its `btrace-timeline.py`.
- When the fast counter does not move, the report has switch counts only.

Verified (2026-12-16, qembian, 5800 v60.0.003, 10 s of categories 3 and 4 while the menu opens):

| | qembian's kernel | Nokia's 9.4 kernel |
|---|---|---|
| Records | 67452 (6734/s), 0 dropped | 83022 (8292/s), 0 dropped |
| Threads named / ran | 156 / 69 | 166 / 104 |
| CPU per thread | Null 69.6%, AknIconServer 4.9%, ALF 3.9%, Menu 3.8%, ... | none: the fast counter stood still (cause not known yet); switch counts only |
| Interrupts, IDFCs | 10112, 1135 | 11774, 2393 |
| Go's own thread | 0.5% of the CPU | |

So Nokia's 9.4 kernel has BTrace with categories 3 and 4 compiled in. With `console = true`, one run on Nokia's kernel
right after first boot stopped after the first report line (cause not known); gotrace writes to the debug log only.

## goprof: a sampling profiler

`tools/goprof` shows where the phone's CPU time goes, down to Go functions: the driver (`tools/goprof/driver`,
`goprof.ldd`) samples the interrupted pc and thread every nanokernel tick (1 ms), the program writes a profile, and
`goprof-report` on the PC names the functions from the program's ELF.

```
gosym build tools/goprof/driver; gosym build tools/goprof          # goprof.ldd and goprof.exe (ReadDeviceData)
goprof [-t SECONDS] [-p TICKS] [-o FILE] [PROGRAM [ARGS...]]       # on the phone; default E:\goprof\prof-N.txt
cd tools/goprof/report && go run . -elf ../../../PROJECT/build/gosym/sym/build/NAME.elf [-thread gosym] PROFILE
```

- Without PROGRAM goprof samples the whole phone for SECONDS (default 10); with PROGRAM it starts it and samples
  until it ends (at most SECONDS, default 60). On the phone it prints the samples per code segment and per thread.
- Method (as Symbian's own sampler, `kerneltest/e32utils/profiler`): an `NTimer` with an interrupt callback; the
  variant's IRQ entry has pushed r0-r3, r12 and the interrupted pc on the IRQ stack, so the pc is the word below the
  IRQ stack's top (read once, in IRQ mode, at the start), and `spsr` is the interrupted cpsr. Thread, process and
  code segment names come from BTrace categories 3 and 9 (`Prime` gives the current state), so no kernel structure
  is read by field. `NTimer`'s layout is the same in Nokia's 9.4 `ekern.exe` (its `OneShot`, checked 2026-12-16).
- `goprof-report`: a pc in a code segment whose file matches an ELF given with `-elf` (by base name) is named by the
  ELF's symbols (gosym builds: `build/gosym/sym/build/NAME.elf`); other code is shown as file + offset (`-bucket`).
  ROM code has no symbols here.
- Limits: a flat profile (no call stacks); samples during an IDFC count for the thread it interrupted; 1 kHz at most.
  In QEMU the time per function is QEMU's, not the ARM11's; which functions are hot still shows.

Verified (2026-12-16, qembian, 5800 v60.0.003, qembian's kernel and Nokia's own 9.4 kernel): `goprof vfptest soak
6`: 6103 / 6110 samples, none dropped, all in known code; `main.work (vfpprof.exe)` 96.8% / 93.1% (the soak loop);
the whole idle phone on qembian's kernel: 99.3% in the kernel's Null thread. No kernel fault.

## Limits

- The worker thread has 80 KB of stack (the kernel maximum). wasm2c stops a program at call depth 200 with
  `gosym: trap: ...` on stderr (`runtime/symbian-wasm.h`). Go keeps goroutine stacks in its heap, so this
  matters mostly for TinyGo.
- In qembian the console text shows as broken glyphs (the layout is correct). Not checked on the real phone.
- Not tested on the real 5800 yet.
- symdev ignores `EPOCSTACKSIZE`, `EPOCHEAPSIZE`, `STATICLIBRARY` and `ALWAYS_BUILD_AS_ARM`; gosym works
  around each one (worker thread, own `E32Main`, `#pragma GCC target("arm")`).

## How it works (files)

| File | Role |
|---|---|
| `gosym` | The CLI (bash) |
| `runtime/wasi.c` | All WASI preview 1 functions and the `symbian` import module; also the PC `main` |
| `runtime/e32glue.cpp` | `E32Main`, worker thread, console, debug log, clocks, sleep, random, arguments |
| `runtime/hwrmglue.cpp` | Native backend: `CHWRMVibra` and `CHWRMLight` for `gosym/symbian/hwrm` |
| `runtime/telglue.cpp` | Native backend: `CTelephony` for `gosym/symbian/telephony` (one slot per operation; callbacks run in the Go thread while Go waits) |
| `runtime/soundglue.cpp` | Native backend: `CMdaAudioToneUtility` and `CMdaAudioPlayerUtility` for `gosym/symbian/sound` (callbacks run in the Go thread's active scheduler while Go waits) |
| `runtime/undglue.cpp` | Native backend: `RUndertaker` for `proc.WatchExits` |
| `runtime/connmonglue.cpp` | Native backend: `RConnectionMonitor` for `gosym/symbian/connmon` (events through connmon's active object in the Go thread) |
| `runtime/cbsglue.cpp` | Native backend: ETel's broadcast messaging subsession for `gosym/symbian/cbs` (through `etel.lib`'s `RTelSubSessionBase`) |
| `runtime/uiglue.cpp` | `ui = true`: the Avkon app (own `E32Main`), the call pump and the event queue for `gosym/symbian/ui`; stand-ins in other builds |
| `runtime/gosym-host.h` | The platform functions between the two files above |
| `runtime/symbian-wasm.h` | wasm2c runtime settings for Symbian (setjmp, call depth, inline aligned memory access) |
| `runtime/native.c` | Native backend: Linux system calls on Open C, libc calls of TinyGo's runtime, GC roots, `gosym_run` |
| `runtime/native_svc.S` | Native backend: the target of the rewritten `svc #0` (saves registers, calls `gosym_linux_syscall`) |
| `runtime/net.cpp` | Native backend: networking (RConnection, RSocket, RHostResolver) for the netdev in `go/symbian/net_native.go` |
| `runtime/httpglue.cpp` | `http = "system"`: `RHTTPSession` per network for `symbian.HTTPTransport` (`go/symbian/http_native.go`); framework callbacks run in the Go thread while Go waits |
| `runtime/symrt.cpp` | Native backend: generic services for the Go packages: asynchronous requests, Publish & Subscribe, IPC server (helper thread) and client, process start |
| `go/symbian/internal/sys/` | The one cgo package over `symrt.cpp` (and its weak stand-ins); `property`, `ipc`, `metrics` are pure Go on it |
| `runtime/tls-cache.go` | Native backend: replaces `crypto/tls/cache.go` in the private TinyGo root (Go's real `crypto/tls`) |
| `runtime/modpatches/` | Native backend: patches to third-party Go modules for TinyGo (grpc-go, protobuf-go), applied at build time |
| `runtime/tinygo-patches.sh` | Native backend: the changes to TinyGo in the private root: Go's real `crypto/tls`, the list of all goroutines (`internal/task.allTasks`), the Go heap committed on demand (`runtime/heap_gosym.go`), d8-d15 in the goroutine switch (section "Floating point") |
| `runtime/heap_gosym.go` | Native backend: the Go heap committed on demand, the goroutine stack report at the end (patches 9 and 11) |
| `runtime/vfp-fminmax.ll` | `fpu = "vfp"`: Go's `min` and `max` of float64, which LLVM 20 cannot compile for VFP (section "Floating point") |
| `gdb/gosym.py` | gdb extension: `info goroutines`, `goroutine N bt`, `go-global`, Go value printers (loaded by `gosym debug`) |
| `runtime/alloca.h` | Open C has no `alloca.h` |
| `runtime/ld-bigtext.sh` | `ld` wrapper: `.data` at 0x1000000 instead of 0x400000 (full Go has ~8 MB of code); adds `GOSYM_EXTRA_OBJS` and `GOSYM_LDFLAGS` |
| `runtime/cc-cache.sh` | Compiler wrapper (`SYMDEV_GXX`): caches objects by flags + preprocessed source, because symdev recompiles everything on every build |
| `runtime/kernel/kglue.cpp` | `kind = "ldd"`, `"kext"`: the LDD (factory, channel, HAL group; extension entry), the Go thread, the OnSys trampoline, kernel events, memory and ROM hooks, and TinyGo's libc and Linux system calls on the kernel API (section "Kernel drivers") |
| `runtime/kernel/gokern.h` | The contract between a gosym driver and its clients (`RGoKern`) |
| `runtime/kernel/build-ldd.sh` | Links the driver in qembian's legacy container (the kernel SDK) |
| `go/symbian/kernel/` | The Go side of a driver: calls, capability checks, handle arguments, kernel events, memory and ROM, the debugger, log, ticks |
| `go/symbian/kdriver/`, `runtime/kdriverglue.cpp` | The user side: open a gosym driver's channel and call it, any logical channel (`LogicalChannel`: RBusLogicalChannel with DoRequest), HAL calls, ROM addresses |
| `tools/godbg/` | gdb server for the phone (section "godbg"): the user program, its driver (`driver/`), a test program (`testprog/`) |
| `tools/gocrash/` | crash reports (section "gocrash"): the program, its driver (`driver/`), a program that crashes (`testcrash/`) |
| `tools/gotrace/` | BTrace capture and analysis in the kernel (section "gotrace"): the program and its driver (`driver/`) |
| `tools/goprof/` | a sampling profiler (section "goprof"): the program, its driver (`driver/`), the PC report (`report/`) |
| `tools/insncount/` | executed instructions per function in qembian: a QEMU plugin and the report (`tools/insncount/README.md`) |
| `go/symbian/` | The Go package |
| `template/` | Files for `gosym new` |

Generated per project in `DIR/build/gosym/`: `app.wasm`, `w2c/` (wasm2c output), `native/` (IR, `app.o`, assembly
objects), `sym/` (the symdev
project: `symdev.toml`, `group/NAME.mmp`, `src/`, `inc/`), `host/`, `objcache/` (the 30 most recently used
objects). gosym copies a file into `sym/` only when its content changes, and skips wasm2c when `app.wasm`
did not change.

Example projects: `examples/`.

## Block devices

`gosym/symbian/blockdev` puts a Symbian file system (Nokia's FAT, `ELocal.fsy`) on a block device that a Go program
serves: an image, a RAM disk, a USB stick over the network. The C++ part is gosym's file server extension
`goblk.fxt` (`runtime/fs/goblk.cpp`), built once with `gosym bridge goblk` against the S60 5th Edition SDK
(`GOSYM_FS_EPOCROOT`); the program itself is Go only.

```
efile.exe -> ELocal.fsy (FAT) -> goblk.fxt -> IPC "goblk.E" -> blockdev.Serve -> your Device (ReadAt/WriteAt)
```

```go
srv, err := blockdev.Serve(fileserver.DriveE, dev, blockdev.Options{})   // dev: Size, ReadAt, WriteAt, Flush
fs, err := blockdev.Mount(fileserver.DriveE, "")                          // "": the drive's file system (Fat)
// ... other programs use E: ...
err = blockdev.Unmount(fileserver.DriveE, fs)                             // finalise, dismount, the drive's own media back
srv.Stop()                                                                 // stops after the last session
```

- Install `goblk.fxt` in `\sys\bin`. It has exactly the file server's capabilities (TCB CommDD PowerMgmt ProtServ
  DiskAdmin AllFiles): it needs a signature from a root that grants them. `Mount` and `Unmount` need DiskAdmin.
- The drive needs a local drive (a letter mapped at boot, such as E:, the memory card slot): the file system takes
  the drive's description from it.
- A program must not use files on a drive it serves itself: Go's file calls block the program's one Go thread, and
  the file server's call back to `Serve` would wait for it. Use the drive from another process. `Mount` and
  `Unmount` may run in the serving program: `gosym/symbian/fileserver` runs every file server call off the Go thread.
- Rules inside `goblk.fxt` (`runtime/fs/goblk.cpp`), each found by a fault or a hang in qembian: calls the file server
  can make from its main thread (Initialise, Dismounted, Caps) never wait for something that needs the file server;
  the factory refuses `RemoveExtension` while a drive object lives (a dismounted mount calls it later); writes come
  from the client's thread and go through its IPC message (`RMessagePtr2::Read`/`Write`).
- A plain dismount leaves FAT's clean-shutdown flag unset: `Unmount` finalises first (`RFs::FinaliseDrive`, looked up
  by ordinal: 9.4 API) and, when clients keep files open (the thumbnail server), dismounts with the client notice,
  mounts once more and finalises.

Verified in qembian with the Nokia 5800 ROM: `examples/goramdisk` (a 1 MiB RAM disk on E:; files through `os` in a
child process; 300 KB written and read back; the drive's own volume back after `Unmount`). Speed with an image file
as the device: about 6 MB/s write, 9 MB/s read.
