//go:build gosym_native

// gosym: the Go heap committed on demand (copied into TinyGo's runtime by tinygo-patches.sh, patch 9), and the
// goroutine stack report (patch 11).
//
// TinyGo maps one heap region at start and grows its heap inside it (128 KB first, then by about 33%). On Linux the
// region is virtual memory that becomes RAM when touched; Symbian has no such paging, so gosym's mmap (native.c)
// only reserves the region (a chunk with nothing committed) and the patched allocateHeap and growHeap commit up to
// the new heap end through gs_heap_commit before TinyGo uses it.

package runtime

import (
	"internal/task"
	"unsafe"
)

//export gs_heap_commit
func gs_heap_commit(size uintptr) int32

// gosymHeapCommit makes the first size bytes of the heap region usable (committed and zero); false when the phone
// has no RAM for it.
func gosymHeapCommit(size uintptr) bool { return gs_heap_commit(size) == 0 }

// gosymStackReport gives the goroutine stack size and the deepest stack use (TinyGo patch 11) to C: native.c logs
// them when the program ends (README "Goroutine stacks").
//
//export gosym_stack_report
func gosymStackReport(size, used *uint32) {
	s, m, _ := task.StackStats()
	*size, *used = uint32(s), uint32(m)
}

// ---- the GC (tinygo-patches.sh patch 12) ----

// gs_gc_percent (gosym.toml gc_percent, e32glue.cpp): after a collection the heap grows until its free space is at
// least this percentage of the live data (Go's GOGC). 0: TinyGo's own rule (grow once when less than a third of the
// heap is free, about 50).
//
//go:extern gs_gc_percent
var gsGCPercent int32

func gosymGrowAfterGC(free, size uintptr) {
	p := uint64(gsGCPercent)
	if p == 0 {
		if free < size/3 {
			growHeap()
		}
		return
	}
	for uint64(free)*100 < uint64(size-free)*p {
		before := heapSize
		if !growHeap() {
			return
		}
		free += heapSize - before
		size += heapSize - before
	}
}

// gosym_nogc: (address, size) of pointer-free globals the GC does not scan (runtime/irgc, appended to the IR).
type gosymNoGCRange struct {
	start uintptr
	size  uint32
}

//go:extern gosym_nogc
var gosymNoGC [0]gosymNoGCRange

//go:extern gosym_nogc_n
var gosymNoGCLen uint32

var (
	gosymSkip  [64]struct{ lo, hi uintptr } // the table sorted by address (at most 64 ranges: the largest come first)
	gosymSkipN = -1
)

// gosymMarkGlobals scans the writable globals [start, end) without the gosym_nogc ranges.
func gosymMarkGlobals(start, end uintptr) {
	if gosymSkipN < 0 {
		tab := unsafe.Slice((*gosymNoGCRange)(unsafe.Pointer(&gosymNoGC)), gosymNoGCLen)
		n := 0
		for _, r := range tab {
			if n == len(gosymSkip) {
				break
			}
			lo, hi := r.start, r.start+uintptr(r.size)
			i := n
			for i > 0 && gosymSkip[i-1].lo > lo { // insertion sort, once
				gosymSkip[i] = gosymSkip[i-1]
				i--
			}
			gosymSkip[i].lo, gosymSkip[i].hi = lo, hi
			n++
		}
		gosymSkipN = n
	}
	const align = unsafe.Alignof(uintptr(0))
	p := start
	for i := 0; i < gosymSkipN; i++ {
		lo, hi := gosymSkip[i].lo&^(align-1), (gosymSkip[i].hi+align-1)&^(align-1)
		if hi <= p || lo >= end {
			continue
		}
		if lo > p {
			markRoots(p, lo)
		}
		p = hi
	}
	if p < end {
		markRoots(p, end)
	}
}
