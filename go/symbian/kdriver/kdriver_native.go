//go:build gosym_native && !gosym_kernel

package kdriver

/*
int gs_kd_open(const char *name, int len);
void gs_kd_close(int h);
int gs_kd_call(int h, int fn, const void *in, int inlen, void *out, int outmax, int *outlen);
int gs_kd_hal(int group, int fn, const void *in, int inlen, void *out, int outmax, int *outlen);
unsigned int gs_kd_rom_root(void);
unsigned int gs_kd_rom_header(void);
void gs_kd_peek(unsigned int addr, void *dst, int n);
*/
import "C"

import "unsafe"

func open(name string) int {
	if name == "" {
		return -6
	}
	return int(C.gs_kd_open((*C.char)(unsafe.Pointer(unsafe.StringData(name))), C.int(len(name))))
}

func closeCh(h int) { C.gs_kd_close(C.int(h)) }

func ptr(b []byte) unsafe.Pointer {
	if len(b) == 0 {
		return nil
	}
	return unsafe.Pointer(&b[0])
}

func call(h, fn int, in []byte, outMax int) ([]byte, int) {
	out := make([]byte, outMax+1)
	var n C.int
	r := C.gs_kd_call(C.int(h), C.int(fn), ptr(in), C.int(len(in)), unsafe.Pointer(&out[0]), C.int(outMax), &n)
	return out[:int(n)], int(r)
}

func hal(group, fn int, in []byte, outMax int) ([]byte, int) {
	out := make([]byte, outMax+1)
	var n C.int
	r := C.gs_kd_hal(C.int(group), C.int(fn), ptr(in), C.int(len(in)), unsafe.Pointer(&out[0]), C.int(outMax), &n)
	return out[:int(n)], int(r)
}

func romRoot() uint32   { return uint32(C.gs_kd_rom_root()) }
func romHeader() uint32 { return uint32(C.gs_kd_rom_header()) }

func peek(addr uint32, n int) []byte {
	b := make([]byte, n)
	if n > 0 {
		C.gs_kd_peek(C.uint(addr), unsafe.Pointer(&b[0]), C.int(n))
	}
	return b
}
