//go:build !gosym_native && (gc.conservative || gc.precise || gc.boehm) && !tinygo.wasm && !scheduler.threads && !scheduler.cores

// gosym: stand-in of heap_gosym.go's gosymMarkGlobals for builds without the native backend (patch 12): all globals.

package runtime

func gosymMarkGlobals(start, end uintptr) { markRoots(start, end) }
