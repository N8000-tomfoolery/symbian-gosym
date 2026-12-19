//go:build gosym_native && !gosym_kernel

package kdriver

/*
int gs_kd_load_ldd(const char *file, int len);
int gs_kd_load_pdd(const char *file, int len);
int gs_kd_create(const char *device, int len, int major, int minor, int build, int unit, const void *info, int infolen);
int gs_kd_control(int h, int fn, unsigned int a1, unsigned int a2);
int gs_kd_request(int h, int reqno, unsigned int a1, unsigned int a2);
void gs_kd_cancel(int h, unsigned int mask);
void gs_kd_close_logical(int h);
*/
import "C"

import (
	"time"
	"unsafe"

	"gosym/symbian/internal/sys"
)

const pending = sys.Pending

func cstr(s string) (*C.char, C.int) {
	if s == "" {
		return nil, 0
	}
	return (*C.char)(unsafe.Pointer(unsafe.StringData(s))), C.int(len(s))
}

func loadLDD(file string) int {
	p, n := cstr(file)
	return int(C.gs_kd_load_ldd(p, n))
}

func create(device string, v Version, unit int, info []byte) int {
	p, n := cstr(device)
	var ip unsafe.Pointer
	if info != nil { // not NULL even for an empty info: the driver then gets an empty descriptor
		if cap(info) > 0 {
			ip = unsafe.Pointer(&info[:1][0])
		} else {
			ip = unsafe.Pointer(&n)
		}
	}
	return int(C.gs_kd_create(p, n, C.int(v.Major), C.int(v.Minor), C.int(v.Build), C.int(unit), ip, C.int(len(info))))
}

func control(h, fn int, a1, a2 uint32) int {
	return int(C.gs_kd_control(C.int(h), C.int(fn), C.uint(a1), C.uint(a2)))
}

func request(h, reqNo int, a1, a2 uint32) int {
	return int(C.gs_kd_request(C.int(h), C.int(reqNo), C.uint(a1), C.uint(a2)))
}

func cancel(h int, mask uint32) { C.gs_kd_cancel(C.int(h), C.uint(mask)) }
func closeLogical(h int)        { C.gs_kd_close_logical(C.int(h)) }

func reqWait(id int, deadline time.Time) (int, error) { return sys.Await(id, deadline) }
func reqPoll(id int) int                              { return sys.ReqPoll(id) }
func reqRelease(id int)                               { sys.ReqRelease(id) }

func loadPDD(file string) int {
	p, n := cstr(file)
	return int(C.gs_kd_load_pdd(p, n))
}
