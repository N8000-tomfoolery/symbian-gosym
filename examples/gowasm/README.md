# gowasm: the gosym test program

A gosym project (`../../README.md`) that checks the runtime parts a Go program needs on the 5800:
goroutines and channels, maps, `fmt`, `time.Sleep`, the clocks, `os.Args`, `crypto/rand` and `crypto/sha256`,
the `gosym/symbian` package, and files (a missing file, then a write, stat, read and remove round trip).
(The name dates from the first, wasm-only version.)

UID3 0xE5800A90. No capabilities. Default backend: `tinygo-native`.

## Build and run

```
./gosym host examples/gowasm -- x "y z"                  # on the PC
./gosym run examples/gowasm -- x "y z"                   # in qembian, native TinyGo (about 10 s)
./gosym run examples/gowasm --compiler tinygo -- x       # TinyGo through wasm
./gosym run examples/gowasm --compiler go -- x           # full Go runtime through wasm (about 3 min to build)
```

Expected output in qembian (2026-12-14, tinygo-native):

```
gosym: start gowasm, 2 args
gosym log: gc globals 0x00400000 +0x0000113c
gosym log: heap 0x009001a0 +0x01000000
gosym log: linux syscall 369 -> ENOSYS
hello from Go on wasm: sum=64079 map=map[5800:5800]
args: ["gowasm" "x" "y z"]
time: 2026-12-14T19:56:22Z (year ok: true)
sleep 250ms: 251ms by time.Since, 251 ms by symbian.Ticks
random: 7489f4fce962a79717f7c9403cbbd1de
sha256("5800"): 5246272819cf9d3f50bdf7d03ac84ed65e5604ae8b4cd831e027813a258e03fc
missing file: open E:/no-such-file.txt: file does not exist
files: size=11 read="hello 5800\n" errs=<nil> <nil> <nil>
gosym log: gowasm done
done, on phone: true
gosym: exit 0 after 3977 ticks
```

The `random` line differs per run; the `sha256` line must match. The wasm backends print
`files: open E:/gosym-test.txt: file does not exist` (no files there yet) and no `gosym log:` lines for the heap.
