//go:build !gosym_native && (gc.conservative || gc.precise)

// gosym: stand-in of heap_gosym.go's gosymGrowAfterGC for builds without the native backend (patch 12): TinyGo's
// own rule.

package runtime

func gosymGrowAfterGC(free, size uintptr) {
	if free < size/3 {
		growHeap()
	}
}
