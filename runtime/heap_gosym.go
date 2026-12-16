//go:build gosym_native

// gosym: the Go heap committed on demand (copied into TinyGo's runtime by tinygo-patches.sh, patch 9).
//
// TinyGo maps one heap region at start and grows its heap inside it (128 KB first, then by about 33%). On Linux the
// region is virtual memory that becomes RAM when touched; Symbian has no such paging, so gosym's mmap (native.c)
// only reserves the region (a chunk with nothing committed) and the patched allocateHeap and growHeap commit up to
// the new heap end through gs_heap_commit before TinyGo uses it.

package runtime

//export gs_heap_commit
func gs_heap_commit(size uintptr) int32

// gosymHeapCommit makes the first size bytes of the heap region usable (committed and zero); false when the phone
// has no RAM for it.
func gosymHeapCommit(size uintptr) bool { return gs_heap_commit(size) == 0 }
