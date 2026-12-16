# insncount: executed instructions per function

Counts the guest instructions a gosym program executes, per function, in qembian. QEMU's timings are not the ARM11's,
but instruction counts are exact and repeatable, so they compare builds (code generation, runtime changes) well.
Clock cycles need the real phone.

| Part | What |
|---|---|
| `plugin/insncount.c` | A QEMU TCG plugin (plugin API 7, QEMU 11): counts executed instructions per translated block start address; writes `total N` and `ADDR COUNT` lines at exit |
| `report/` | `insncount-report` (PC, standard library only): keeps the counts inside one program's code, names them by the build's ELF symbols, and puts several builds side by side with the change against the first |

## Use (qembian)

qembian's QEMU is built without plugins (they cost speed). A second build with them, from the prepared source tree
(qembian `scripts/build-qemu-modern.sh --container` first), in its modern container:

```
cd build/qemu-plugins && ../qemu-modern-ct/qemu-11.1.3/configure --target-list=arm-softmmu --disable-docs \
  --disable-werror --enable-plugins --enable-slirp && ninja qemu-system-arm
gcc -O2 -shared -fPIC -I../qemu-plugins/qemu-bundle/usr/local/include $(pkg-config --cflags --libs glib-2.0) \
  insncount.c -o insncount.so
```

Then a session with it, the program run once, and QEMU stopped (the plugin writes the counts at exit):

```
SYBORG_CT_QEMU=$PWD/build/qemu-plugins/qemu-system-arm SYDB_QEMU_EXTRA="-plugin $PWD/insncount.so,out=$PWD/counts.txt" \
  sydb --session S start ...; sydb push ...; sydb run 'C:\sys\bin\PROGRAM.exe' ...; sydb stop
go run ./report NAME=counts.txt,CODEBASE,build/gosym/sym/build/PROGRAM.elf [NAME2=...]
```

CODEBASE is the program's code address from qembian's serial log (`SYBCODE: C:\sys\bin\PROGRAM.exe code=ADDR+SIZE`).
Use a program that does a fixed amount of work (`tests/workload -count`); the GC's share still varies a little from
run to run (how often it runs depends on the heap's state).

## Results (2026-12-16, `tests/workload -count all`)

Build variants (gosym's `GOSYM_ARCH`, `GOSYM_TUNE`, `GOSYM_LOWER_ATOMIC`): ARMv6 instead of ARMv5TE, plain atomics
instead of `__sync_*` calls and LLVM's ARM1136 scheduling change the program's 8540 million instructions by -0.0 to
+0.1% (the crypto loops are the same instructions; LLVM uses no UMAAL there). The GC (`runtime.scanConservative`,
`alloc`, `buildFreeRanges`) took about 14%. ARMv5TE stays; the cycle effect of the tuning needs the phone.
