//go:build gosym_native

package main

/*
int gp_start(const char *exe, const char *args);
int gp_running(void);
*/
import "C"

import "unsafe"

func startProgram(exe, args string) int {
	ce, ca := append([]byte(exe), 0), append([]byte(args), 0)
	return int(C.gp_start((*C.char)(unsafe.Pointer(&ce[0])), (*C.char)(unsafe.Pointer(&ca[0]))))
}

func programRunning() bool { return C.gp_running() != 0 }
