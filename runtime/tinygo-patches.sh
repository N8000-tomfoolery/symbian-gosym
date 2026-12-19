#!/usr/bin/env bash
# gosym: changes to TinyGo's sources in gosym's private TinyGo root (the gosym script, tinygo_root).
#   tinygo-patches.sh ROOT_SRC GOROOT GOSYM_RUNTIME [NETHTTP]
# ROOT_SRC is a symlink copy of TinyGo's src; a patched file is first made a real file. Each patch checks that it
# applied, so a TinyGo update that moves the code fails the build instead of silently losing the patch.
set -euo pipefail
src=$1 goroot=$2 rt=$3 nethttp=${4:-tinygo}
fail() { echo "tinygo-patches.sh: $*" >&2; exit 1; }
own() { [ -L "$1" ] || return 0; cp --remove-destination "$(readlink -f "$1")" "$1"; chmod u+w "$1"; }   # a link into the store becomes a real file (once)

# 1. Go's real crypto/tls instead of TinyGo's netdev stub. A real directory of file links: TinyGo's GOROOT merge
#    treats a directory symlink as a file. cache.go needs sync.Map.CompareAndSwap, which TinyGo lacks.
rm -rf "$src/crypto/tls"
cp -rs "$goroot/src/crypto/tls" "$src/crypto/tls"
chmod -R u+w "$src/crypto/tls"   # cp -rs keeps the store's read-only directories
rm "$src/crypto/tls/cache.go"
cp "$rt/tls-cache.go" "$src/crypto/tls/cache.go"

# 2. A list of all live goroutines for gdb (gdb/gosym.py: info goroutines). TinyGo keeps none: a goroutine
#    that waits on a channel is only reachable from the channel. The stack scheduler (task_stack.go) links each new
#    task into internal/task.allTasks and unlinks it when it exits.
f=$src/internal/task/task.go
own "$f"
perl -0pi -e 's{(type Task struct \{\n(?:\s*//[^\n]*\n)*\s*Next \*Task\n)}{$1\n\t// gosym: all live goroutines (internal/task.allTasks), for gdb.\n\tAllNext, AllPrev *Task\n}' "$f"
grep -q 'AllNext, AllPrev \*Task' "$f" || fail "task.go: Task.Next not found"

f=$src/internal/task/task_stack.go
own "$f"
perl -0pi -e 's{(\tt := &Task\{\}\n\tt\.state\.initialize\(fn, args, stackSize\)\n)(\tscheduleTask\(t\))}{$1\tt.AllNext = allTasks\n\tif allTasks != nil {\n\t\tallTasks.AllPrev = t\n\t}\n\tallTasks = t\n$2}' "$f"
perl -0pi -e 's{(func taskExit\(\) \{\n(?:\s*//[^\n]*\n)*)(\tPause\(\))}{$1\tif t := Current(); t != nil {\n\t\tif t.AllPrev != nil {\n\t\t\tt.AllPrev.AllNext = t.AllNext\n\t\t} else {\n\t\t\tallTasks = t.AllNext\n\t\t}\n\t\tif t.AllNext != nil {\n\t\t\tt.AllNext.AllPrev = t.AllPrev\n\t\t}\n\t}\n$2}' "$f"
printf '\n// gosym: the list of all live goroutines (head), for gdb.\nvar allTasks *Task\n' >> "$f"
grep -q 'allTasks = t$' "$f" || fail "task_stack.go: start() not found"
grep -q 'allTasks = t.AllNext' "$f" || fail "task_stack.go: taskExit() not found"

# 3. nethttp = "go" (gosym.toml): Go's own net/http instead of TinyGo's reduced copy. TinyGo's lacks HTTP/2 (no
#    h2_bundle.go) and much of http.Transport (golang.org/x/net/http2 does not build against it). Go's runs on
#    TinyGo's netdev net package; it needs concurrent send and receive on a socket (runtime/net.cpp has them).
if [ "$nethttp" = go ]; then
  rm -rf "$src/net/http"
  cp -rs "$goroot/src/net/http" "$src/net/http"
  chmod -R u+w "$src/net/http"
  [ -e "$src/net/http/h2_bundle.go" ] || fail "net/http: h2_bundle.go missing in $goroot"
fi

# 4. Unconnected UDP in TinyGo's net (ListenUDP, ReadFrom, WriteTo, the Msg variants, Set*Buffer) for netdevs
#    with SendTo/RecvFrom (gosym's Symbian netdev; runtime/udpsock_gosym.go). quic-go (HTTP/3) needs them.
cp "$rt/udpsock_gosym.go" "$src/net/udpsock_gosym.go"
f=$src/net/udpsock.go
own "$f"
perl -0pi -e 's{return 0, nil, errors\.New\("ReadFrom not implemented"\)}{n, a, err := c.gosymReadFrom(b)\n\tif a == nil {\n\t\treturn n, nil, err\n\t}\n\treturn n, a, err}' "$f"
perl -0pi -e 's{\terr = errors\.New\("ReadMsgUDP not implemented"\)\n\treturn}{\tn, addr, err = c.gosymReadFrom(b)\n\treturn}' "$f"
perl -0pi -e 's{return 0, errors\.New\("WriteTo not implemented"\)}{return c.gosymWriteTo(b, addr)}' "$f"
perl -0pi -e 's{return 0, 0, errors\.New\("WriteMsgUDP not implemented"\)}{if addr == nil {\n\t\tn, err = c.gosymWriteTo(b, nil)\n\t\treturn n, 0, err\n\t}\n\tn, err = c.gosymWriteTo(b, addr)\n\treturn n, 0, err}' "$f"
for m in gosymReadFrom gosymWriteTo; do grep -q "$m" "$f" || fail "udpsock.go: $m not patched in"; done
[ "$(grep -c 'not implemented' "$f")" = 1 ] || fail "udpsock.go: unexpected 'not implemented' left (only SyscallConn should stay)"

# 5. runtime.NumGoroutine counts the live goroutines (TinyGo's returns 1): the list of patch 2.
printf '\n// gosym: the number of live goroutines (runtime.NumGoroutine).\nfunc NumTasks() int {\n\tn := 0\n\tfor t := allTasks; t != nil; t = t.AllNext {\n\t\tn++\n\t}\n\treturn n\n}\n' >> "$src/internal/task/task_stack.go"
f=$src/runtime/debug.go
own "$f"
perl -0pi -e 's{func NumGoroutine\(\) int \{\n\treturn 1\n\}}{func NumGoroutine() int {\n\treturn task.NumTasks()\n}}' "$f"
perl -0pi -e 's{\Apackage runtime\n}{package runtime\n\nimport "internal/task"\n}' "$f"
grep -q 'return task.NumTasks()' "$f" || fail "runtime/debug.go: NumGoroutine not patched"


# 6. Goroutine stacks and the GC (gosym leak hunt 2026-12-15, README "Memory"). TinyGo allocates a goroutine stack as
#    a heap object without layout and marks it as a whole: every word of all 64 KB is a possible pointer, also the
#    stale area below the stack pointer, and the whole stack of an ended goroutine that something still points to.
#    On 32 bits random data (TLS, QUIC) and big tables in .data hit the small heap often; old frames then keep old
#    connections and other dead stacks alive, and memory grows with every goroutine (HTTP/3: about 1 MB per
#    connection). With gc = "precise": stacks are pointer-free objects and the runtime scans only the part in use
#    of live goroutines (current: from the stack pointer; paused: from the saved one). Any GC: the stack of an
#    ending goroutine is cleared below its last frames.
f=$src/internal/task/task_stack.go
perl -0pi -e 's{\tstack := runtime_alloc\(stackSize, nil\)}{\t// gosym: pointer-free (precise GC layout 3); runtime/gc_stack_raw.go scans the part in use.\n\tstack := runtime_alloc(stackSize, unsafe.Pointer(uintptr(3)))}' "$f"
perl -0pi -e 's{(\t\tif t\.AllNext != nil \{\n\t\t\tt\.AllNext\.AllPrev = t\.AllPrev\n\t\t\}\n)(\t\}\n\tPause\(\))}{$1\t\tclearDeadStack(t)\n$2}' "$f"
cat >> "$f" <<'EOF'

// gosym: for the GC (runtime/gc_stack_raw.go): the list of live goroutines, a goroutine's saved stack pointer and
// the start of its stack (the canary).
func AllTasksHead() *Task { return allTasks }

func (t *Task) StackInUse() (sp, start uintptr) {
	return t.state.sp, uintptr(unsafe.Pointer(t.state.canaryPtr))
}

//go:linkname getCurrentStackPointer runtime.getCurrentStackPointer
func getCurrentStackPointer() uintptr

// gosym: clear the stack of an ending goroutine below its last frames (taskExit and its caller), so that the stack
// keeps nothing alive if something still points to it (with the conservative GC it is scanned word by word).
func clearDeadStack(t *Task) {
	lo := uintptr(unsafe.Pointer(t.state.canaryPtr)) + unsafe.Sizeof(uintptr(0)) // keep the canary
	hi := getCurrentStackPointer() - 256                                       // a margin below our frames
	for p := lo; p < hi; p += unsafe.Sizeof(uintptr(0)) {
		*(*uintptr)(unsafe.Pointer(p)) = 0
	}
}
EOF
grep -q 'runtime_alloc(stackSize, unsafe.Pointer(uintptr(3)))' "$f" || fail "task_stack.go: stack allocation not patched"
grep -q '^		clearDeadStack(t)$' "$f" || fail "task_stack.go: taskExit not patched"
f=$src/runtime/gc_blocks.go
own "$f"
perl -0pi -e 's{func markCurrentGoroutineStack\(sp uintptr\) \{\n(?:\t//[^\n]*\n)*\tmarkRoot\(0, sp\)\n\}}{func markCurrentGoroutineStack(sp uintptr) {\n\t// gosym: keep the stack object alive and scan only the part in use (goroutine stacks are pointer-free).\n\tmarkRoot(0, sp)\n\tif isOnHeap(sp) {\n\t\tmarkRoots(sp, gosymObjectEnd(sp))\n\t}\n}\n\n// gosymObjectEnd is the end address of the heap object that contains addr.\nfunc gosymObjectEnd(addr uintptr) uintptr {\n\treturn blockFromAddr(addr).findNext().address()\n}}' "$f"
grep -q 'func gosymObjectEnd' "$f" || fail "gc_blocks.go: markCurrentGoroutineStack not patched"
f=$src/runtime/gc_stack_raw.go
own "$f"
perl -0pi -e 's{(\t// Scan the current stack, and all current registers\.\n\tscanCurrentStack\(\)\n)}{$1\n\t// gosym: the stacks of paused goroutines, from their saved stack pointer up (pointer-free stack objects).\n\tfor t := task.AllTasksHead(); t != nil; t = t.AllNext {\n\t\tif t == task.Current() {\n\t\t\tcontinue\n\t\t}\n\t\tsp, start := t.StackInUse()\n\t\tif sp == 0 || !isOnHeap(start) {\n\t\t\tcontinue\n\t\t}\n\t\tmarkRoot(0, start)\n\t\tmarkRoots(sp, gosymObjectEnd(start))\n\t}\n}' "$f"
grep -q 'task.AllTasksHead()' "$f" || fail "gc_stack_raw.go: markStack not patched"

# 7. Waiting for Symbian events without polling (README "Waiting"). When no goroutine can run, the scheduler blocks in
#    gs_idle_wait (runtime/symrt.cpp) on the thread's request semaphore instead of sleeping until the next timer, as
#    long as goroutines wait for events (runtime/events_gosym.go); between task switches it takes pending signals.
cp "$rt/events_gosym.go" "$src/runtime/events_gosym.go"
cp "$rt/events_other.go" "$src/runtime/events_other.go"
f=$src/runtime/scheduler_cooperative.go
own "$f"
perl -0pi -e 's{(\n\t\tt := runqueue\.Pop\(\)\n\t\tif t == nil \{\n)}{\n\t\tgosymPoll() // gosym: signals that came while goroutines ran$1}' "$f"
perl -0pi -e 's{(\t\t\t\t\treturn\n\t\t\t\t\}\n)(\t\t\t\twaitForEvents\(\)\n)}{$1\t\t\t\tif gosymEventWaiters > 0 { // gosym: goroutines wait for Symbian events\n\t\t\t\t\tgosymIdle(-1)\n\t\t\t\t\tcontinue\n\t\t\t\t}\n$2}' "$f"
perl -0pi -e 's{\t\t\t\tsleepTicks\(timeLeft\)\n}{\t\t\t\tif gosymEventWaiters > 0 { // gosym: a Symbian event may come before the timer\n\t\t\t\t\tgosymIdle((ticksToNanoseconds(timeLeft) + 999) / 1000)\n\t\t\t\t} else {\n\t\t\t\t\tsleepTicks(timeLeft)\n\t\t\t\t}\n}' "$f"
grep -q 'gosymPoll() // gosym' "$f" || fail "scheduler_cooperative.go: gosymPoll not patched"
grep -q 'gosymIdle(-1)' "$f" || fail "scheduler_cooperative.go: waitForEvents not patched"
grep -q 'gosymIdle((ticksToNanoseconds' "$f" || fail "scheduler_cooperative.go: sleepTicks not patched"

# 8. t.Fatal, t.FailNow and t.Skip end the test (README "Tests"). TinyGo's testing runs every test in the caller's
#    goroutine and only marks it ("FailNow is incomplete, requires runtime.Goexit()"): the test ran on after a failed
#    check or a skip and crashed or failed on what followed. Now each test runs in its own goroutine, FailNow and
#    SkipNow end it with runtime.Goexit, and the report is deferred so that it comes also then.
f=$src/testing/testing.go
own "$f"
perl -0pi -e 's{(func \(c \*common\) FailNow\(\) \{\n\tc\.Fail\(\)\n)\n\tc\.finished = true\n\tc\.Error\("FailNow is incomplete, requires runtime\.Goexit\(\)"\)\n\}}{$1\tc.finished = true\n\truntime.Goexit() // gosym: each test runs in its own goroutine (Run)\n\}}' "$f"
perl -0pi -e 's{(func \(c \*common\) SkipNow\(\) \{\n\tc\.skip\(\)\n\tc\.finished = true\n)\tc\.Error\("SkipNow is incomplete, requires runtime\.Goexit\(\)"\)\n\}}{$1\truntime.Goexit() // gosym: each test runs in its own goroutine (Run)\n\}}' "$f"
perl -0pi -e 's{\t// Run the test\.\n\tt\.start = time\.Now\(\)\n\tfn\(t\)\n\tt\.duration \+= time\.Since\(t\.start\) // TODO: capture cleanup time, too\.\n\n\tt\.report\(\) // Report after all subtests have finished\.\n\tif t\.parent != nil && !t\.hasSub \{\n\t\tt\.setRan\(\)\n\t\}\n\}}{\t// Run the test. gosym: report also when it ends with runtime.Goexit (FailNow, SkipNow).\n\tt.start = time.Now()\n\tdefer func() {\n\t\tt.duration += time.Since(t.start)\n\t\tt.report() // Report after all subtests have finished.\n\t\tif t.parent != nil && !t.hasSub {\n\t\t\tt.setRan()\n\t\t}\n\t}()\n\tfn(t)\n\}}' "$f"
perl -0pi -e 's{\n\ttRunner\(&sub, f\)\n\treturn !sub\.failed\n}{\n\tdone := make(chan struct{}) // gosym: its own goroutine, so that FailNow and SkipNow can end it\n\tgo func() {\n\t\tdefer close(done)\n\t\ttRunner(&sub, f)\n\t}()\n\t<-done\n\treturn !sub.failed\n}' "$f"
[ "$(grep -c 'runtime.Goexit() // gosym' "$f")" = 2 ] || fail "testing.go: FailNow/SkipNow not patched"
grep -q 'report also when it ends with runtime.Goexit' "$f" || fail "testing.go: tRunner not patched"
grep -q 'its own goroutine, so that FailNow' "$f" || fail "testing.go: Run not patched"

# 9. The Go heap committed on demand (README "Memory"). TinyGo maps its heap region at start and touches it only up to
#    heapEnd, but on Symbian mapped memory is committed memory: gosym's mmap committed the whole region (16 MB with
#    heap_mb = 64) for every program. Now mmap only reserves it (runtime/native.c, e32glue.cpp gs_heap_reserve), and
#    allocateHeap and growHeap commit up to the new heap size first (runtime/heap_gosym.go); a failed commit is a
#    failed growHeap (TinyGo then collects or reports out of memory).
cp "$rt/heap_gosym.go" "$src/runtime/heap_gosym.go"
cp "$rt/heap_other.go" "$src/runtime/heap_other.go"
f=$src/runtime/runtime_unix.go
own "$f"
perl -0pi -e 's{(\t\theapStart = uintptr\(addr\)\n\t\theapEnd = heapStart \+ heapSize\n)}{$1\t\tif !gosymHeapCommit(heapSize) { // gosym: the region is only reserved\n\t\t\truntimePanic("cannot commit heap memory")\n\t\t}\n}' "$f"
perl -0pi -e 's{(\tsetHeapEnd\(heapStart \+ heapSize\)\n\treturn true\n)}{\tif !gosymHeapCommit(heapSize) { // gosym: commit the new part first\n\t\theapSize = heapEnd - heapStart\n\t\treturn false\n\t}\n$1}' "$f"
grep -q 'runtimePanic("cannot commit heap memory")' "$f" || fail "runtime_unix.go: allocateHeap not patched"
grep -q 'gosym: commit the new part first' "$f" || fail "runtime_unix.go: growHeap not patched"

# 10. The 5800's VFP (README "Floating point"). gosym builds programs for ARMv6 with VFP (fpu = "vfp"); the goroutine
#     switch must then keep the callee-saved VFP registers d8-d15, which TinyGo's ARM switch does not save. The first
#     frame of a goroutine (calleeSavedRegs) gets 16 words for them in every build, so that the struct and the
#     assembly always agree: VFP builds (GOSYM_VFP from gosym, or __ARM_FP from TinyGo's own GOARM=6 builds) push and
#     pop d8-d15, soft-float builds (kernel drivers, which must not touch the VFP) only move sp.
f=$src/internal/task/task_stack_arm.go
own "$f"
perl -0pi -e 's|type calleeSavedRegs struct \{\n|type calleeSavedRegs struct {\n\td [16]uintptr // gosym: d8-d15 (VFP builds; unused space in soft-float builds)\n\n|' "$f"
grep -q 'd \[16\]uintptr // gosym' "$f" || fail "task_stack_arm.go: calleeSavedRegs not patched"
f=$src/internal/task/task_stack_arm.S
own "$f"
perl -0pi -e 's{(\n\s*)push \{r4-r11, lr\}\n}{$1push {r4-r11, lr}\n#if defined(GOSYM_VFP) || defined(__ARM_FP)\n    .fpu vfp\n    vpush {d8-d15} // gosym: callee-saved VFP registers\n#else\n    sub sp, sp, #64 // gosym: the same frame without VFP\n#endif\n}; s{(\n\s*)pop \{r4-r11, pc\}}{\n#if defined(GOSYM_VFP) || defined(__ARM_FP)\n    vpop {d8-d15}\n#else\n    add sp, sp, #64\n#endif$1pop {r4-r11, pc}}' "$f"
[ "$(grep -c 'GOSYM_VFP' "$f")" = 2 ] || fail "task_stack_arm.S: tinygo_swapTask not patched"

# 11. Goroutine stack use (README "Goroutine stacks"). TinyGo gives every goroutine the same fixed stack (stack_kb)
#     and finds an overflow only afterwards, when the canary at the stack's bottom has changed. Stacks start zeroed,
#     so the lowest non-zero word above the canary marks the deepest point a goroutine reached: task.StackStats gives
#     the deepest use of all goroutines (ended and live; symbian.StackStats), and the first time a goroutine comes
#     within 512 bytes of its stack's end Pause prints a warning (the canary check still stops a real overflow).
f=$src/internal/task/task_stack.go
own "$f"
cat >> "$f" <<'GO'

// gosym: goroutine stack use (tinygo-patches.sh patch 11). Stacks start zeroed (runtime.alloc), so the lowest
// non-zero word above the canary marks the deepest point a goroutine reached.
var gosymStackSize uintptr // the stack size of goroutines (-stack-size: the same for all)
var gosymStackMax uintptr  // the deepest use of an ended goroutine

// gosymRedZone: a goroutine that writes this close to its stack's end gets a warning (Pause).
const gosymRedZone = 512

func stackUsed(t *Task) uintptr {
	base := uintptr(unsafe.Pointer(t.state.canaryPtr))
	for p := base + unsafe.Sizeof(uintptr(0)); p < base+gosymStackSize; p += unsafe.Sizeof(uintptr(0)) {
		if *(*uintptr)(unsafe.Pointer(p)) != 0 {
			return base + gosymStackSize - p
		}
	}
	return 0
}

// StackStats returns the goroutine stack size, the deepest stack use of any goroutine so far (ended or live) and
// the number of live goroutines. It reads every live stack: call it now and then, not in a loop.
func StackStats() (size, max uintptr, live int) {
	max = gosymStackMax
	for t := allTasks; t != nil; t = t.AllNext {
		live++
		if u := stackUsed(t); u > max {
			max = u
		}
	}
	return gosymStackSize, max, live
}

// gosymNearEnd reports (once true, it stays) whether the goroutine has written into the last gosymRedZone bytes.
func gosymNearEnd(t *Task) bool {
	base := uintptr(unsafe.Pointer(t.state.canaryPtr))
	for p := base + unsafe.Sizeof(uintptr(0)); p < base+gosymRedZone; p += 16 * unsafe.Sizeof(uintptr(0)) {
		if *(*uintptr)(unsafe.Pointer(p)) != 0 {
			return true
		}
	}
	return false
}

var gosymStackWarned bool
GO
perl -0pi -e 's{(\n\t\*s\.canaryPtr = stackCanary\n)}{$1\tgosymStackSize = stackSize // gosym (patch 11)\n}' "$f"
perl -0pi -e 's{(\t\tclearDeadStack\(t\)\n)}{\t\tif u := stackUsed(t); u > gosymStackMax { // gosym (patch 11): before the clearing\n\t\t\tgosymStackMax = u\n\t\t}\n$1}' "$f"
grep -q 'gosymStackSize = stackSize' "$f" || fail "task_stack.go: initialize not patched (11)"
grep -q 'u > gosymStackMax { // gosym' "$f" || fail "task_stack.go: taskExit not patched (11)"
f=$src/internal/task/task_stack_unicore.go
own "$f"
perl -0pi -e 's{(\tif \*currentTask\.state\.canaryPtr != stackCanary \{\n\t\truntimePanic\("goroutine stack overflow"\)\n\t\}\n)}{$1\tif !gosymStackWarned \&\& gosymNearEnd(currentTask) { // gosym (patch 11)\n\t\tgosymStackWarned = true\n\t\tprintln("gosym: a goroutine came within", gosymRedZone, "bytes of the end of its stack of", int(gosymStackSize/1024), "KB: raise stack_kb in gosym.toml")\n\t}\n}' "$f"
grep -q 'gosymNearEnd(currentTask)' "$f" || fail "task_stack_unicore.go: Pause not patched (11)"

# 12. The GC's cost (README "Memory"; measured with tools/insncount: about 14% of a TLS workload's instructions). (a)
#     Collections are counted (MemStats.NumGC; TinyGo had no count). (b) After a collection the heap grows until its
#     free space is gs_gc_percent of the live data (gosym.toml gc_percent, Go's GOGC; 0 = TinyGo's own rule).
#     (c) The globals are scanned without the pointer-free ones that runtime/irgc lists (gosym_nogc).
cp "$rt/gc_gosym_roots_other.go" "$src/runtime/gc_gosym_roots_other.go"
cp "$rt/gc_gosym_grow_other.go" "$src/runtime/gc_gosym_grow_other.go"
f=$src/runtime/gc_blocks.go
own "$f"
perl -0pi -e 's{(func runGC\(\) \(freeBytes uintptr\) \{\n)}{var gosymNumGC uint32 // gosym (patch 12)\n\n$1\tgosymNumGC++\n}' "$f"
perl -0pi -e 's{\t\t\tif freeBytes < heapSize/3 \{\n\t\t\t\t// Ensure there is at least 33% headroom\.\n\t\t\t\t// This percentage was arbitrarily chosen, and may need to\n\t\t\t\t// be tuned in the future\.\n\t\t\t\tgrowHeap\(\)\n\t\t\t\}\n}{\t\t\tgosymGrowAfterGC(freeBytes, heapSize) // gosym (patch 12): gc_percent\n}' "$f"
perl -0pi -e 's{(\tm\.TotalAlloc = gcTotalAlloc\n)}{$1\tm.NumGC = gosymNumGC // gosym (patch 12)\n}' "$f"
grep -q 'gosymNumGC++' "$f" || fail "gc_blocks.go: runGC not patched (12)"
grep -q 'gosymGrowAfterGC(freeBytes, heapSize)' "$f" || fail "gc_blocks.go: alloc not patched (12)"
grep -q 'm.NumGC = gosymNumGC' "$f" || fail "gc_blocks.go: ReadMemStats not patched (12)"
f=$src/runtime/gc_stack_raw.go
own "$f"
perl -0pi -e 's{\tfindGlobals\(markRoots\)\n}{\tfindGlobals(gosymMarkGlobals) // gosym (patch 12): without the pointer-free globals\n}' "$f"
grep -q 'findGlobals(gosymMarkGlobals)' "$f" || fail "gc_stack_raw.go: gcMarkReachable not patched (12)"
f=$src/runtime/mstats.go
own "$f"
perl -0pi -e 's{(\n\tTotalAlloc uint64\n)}{$1\n\t// NumGC is the number of completed GC cycles (gosym, patch 12).\n\tNumGC uint32\n}' "$f"
grep -q 'NumGC uint32' "$f" || fail "mstats.go: MemStats not patched (12)"
# 13. File system details of Symbian (README "Files"). (a) os.Chtimes: TinyGo's is a stub ("not yet implemented");
#     this is upstream Go's, through syscall.UtimesNano (utimensat, which runtime/native.c gives to Open C's utime).
#     (b) os.IsPathSeparator also accepts '\', Symbian's separator, as Windows does: os.MkdirAll and os.RemoveAll then
#     find the parents of a path such as C:\Data\a\b. Go's path/filepath keeps '/' (filepath.Join gives C:\Data/x,
#     which Open C accepts too).
f=$src/os/file_posix.go
own "$f"
perl -0pi -e 's{// Chtimes is a stub, not yet implemented\nfunc Chtimes\(name string, atime time\.Time, mtime time\.Time\) error \{\n\treturn ErrNotImplemented\n\}\n}{// Chtimes: os/chtimes_gosym_*.go (gosym, patch 13)\n}' "$f"
grep -q 'Chtimes: os/chtimes_gosym' "$f" || fail "file_posix.go: Chtimes not moved (13)"
# the native backend (GOOS linux) has upstream Go's syscall package; the wasm backend (wasip1) TinyGo's, without
# UtimesNano: there Chtimes stays the stub
cat > "$src/os/chtimes_gosym_linux.go" <<'GO'
//go:build linux

package os

import (
	"syscall"
	"time"
)

// Chtimes changes the access and modification times of the named file (gosym, patch 13: upstream Go's).
func Chtimes(name string, atime time.Time, mtime time.Time) error {
	var utimes [2]syscall.Timespec
	utimes[0] = syscall.NsecToTimespec(atime.UnixNano())
	utimes[1] = syscall.NsecToTimespec(mtime.UnixNano())
	if e := syscall.UtimesNano(name, utimes[0:]); e != nil {
		return &PathError{Op: "chtimes", Path: name, Err: e}
	}
	return nil
}
GO
cat > "$src/os/chtimes_gosym_other.go" <<'GO'
//go:build !linux

package os

import "time"

// Chtimes is a stub, not yet implemented (TinyGo's; gosym, patch 13)
func Chtimes(name string, atime time.Time, mtime time.Time) error {
	return ErrNotImplemented
}
GO
f=$src/os/path_unix.go
own "$f"
perl -0pi -e 's{func IsPathSeparator\(c uint8\) bool \{\n\treturn PathSeparator == c\n\}}{func IsPathSeparator(c uint8) bool {\n\treturn PathSeparator == c || c == '"'"'\\\\'"'"' // gosym (patch 13): Symbian paths use backslashes\n}}' "$f"
grep -q "gosym (patch 13): Symbian paths use backslashes" "$f" || fail "path_unix.go: IsPathSeparator not patched (13)"
