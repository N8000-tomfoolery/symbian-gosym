//go:build !gosym_native

// gosym: stand-in of heap_gosym.go for builds without the native backend (the heap patch calls it).

package runtime

func gosymHeapCommit(size uintptr) bool { return true }
