//go:build gosym_native

package main

/*
int gkc_open(const char *name, int len);
int gkc_call(int fn, const void *in, int inlen, void *out, int outmax, int *outlen);
int gkc_hal(int group, int fn, const void *in, int inlen, void *out, int outmax, int *outlen);
unsigned gkc_rom_header(void);
void gkc_peek(unsigned addr, void *dst, int n);
*/
import "C"

import "unsafe"

func open(name string) int {
	return int(C.gkc_open((*C.char)(unsafe.Pointer(unsafe.StringData(name))), C.int(len(name))))
}

func call(fn int, in []byte, outMax int) (int, []byte) {
	out := make([]byte, outMax+1)
	var ip unsafe.Pointer
	if len(in) > 0 {
		ip = unsafe.Pointer(&in[0])
	}
	var n C.int
	r := C.gkc_call(C.int(fn), ip, C.int(len(in)), unsafe.Pointer(&out[0]), C.int(outMax), &n)
	return int(r), out[:int(n)]
}

func hal(group, fn int, in []byte, outMax int) (int, []byte) {
	out := make([]byte, outMax+1)
	var ip unsafe.Pointer
	if len(in) > 0 {
		ip = unsafe.Pointer(&in[0])
	}
	var n C.int
	r := C.gkc_hal(C.int(group), C.int(fn), ip, C.int(len(in)), unsafe.Pointer(&out[0]), C.int(outMax), &n)
	return int(r), out[:int(n)]
}

func romHeader() uint32 { return uint32(C.gkc_rom_header()) }

func peek(addr uint32, n int) []byte {
	b := make([]byte, n)
	C.gkc_peek(C.uint(addr), unsafe.Pointer(&b[0]), C.int(n))
	return b
}
