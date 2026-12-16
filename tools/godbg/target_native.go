//go:build gosym_native

package main

/*
int gd_create(const char *path, int pathlen, const char *args, int argslen, int *process, int *thread);
void gd_resume(void);
void gd_kill(void);
int gd_pid(void);
int gd_exited(int *type, int *reason);
int gd_meminfo(unsigned int *code, unsigned int *codesize, unsigned int *data);
*/
import "C"

import "unsafe"

func cstr(s string) (*C.char, C.int) {
	if s == "" {
		return nil, 0
	}
	return (*C.char)(unsafe.Pointer(unsafe.StringData(s))), C.int(len(s))
}

func createProcess(path, args string) (proc, thread int, err int) {
	p, pl := cstr(path)
	a, al := cstr(args)
	var ph, th C.int
	r := C.gd_create(p, pl, a, al, &ph, &th)
	return int(ph), int(th), int(r)
}

func resumeProcess() { C.gd_resume() }
func killProcess()   { C.gd_kill() }
func processID() int { return int(C.gd_pid()) }

func processExited() (bool, int, int) {
	var t, r C.int
	if C.gd_exited(&t, &r) == 0 {
		return false, 0, 0
	}
	return true, int(t), int(r)
}

func memInfo() (code, codeSize, data uint32, err int) {
	var c, cs, d C.uint
	r := C.gd_meminfo(&c, &cs, &d)
	return uint32(c), uint32(cs), uint32(d), int(r)
}
