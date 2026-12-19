//go:build gosym_native

package main

/*
int glc_run(void *out, int max, int *len);
*/
import "C"

import "unsafe"

func run() (int, string) {
	out := make([]byte, 8192)
	var n C.int
	f := C.glc_run(unsafe.Pointer(&out[0]), C.int(len(out)), &n)
	return int(f), string(out[:int(n)])
}
