//go:build gosym_kernel

package kernel

// The C functions of runtime/kernel/kglue.cpp. kernel_kernel.c has weak stand-ins only for TinyGo's check link.

/*
void gk_log(const void *p, unsigned int n);
unsigned int gk_ticks(void);
int gk_tick_us(void);
int gk_free_ram(void);
unsigned int gk_wakeups(void);
unsigned int gk_next(int *fn, int *inlen, int *outmax, int *source, unsigned int *caps);
int gk_hal(int group);
int gk_require(int source, int fn, unsigned int mask);
int gk_safe_read(unsigned int addr, void *dst, int n);
int gk_rom_patch(unsigned int addr, const void *src, int n);
int gk_rom_restore(unsigned int addr);
void gk_read_in(unsigned int req, void *dst, int n);
void gk_complete(unsigned int req, const void *out, int n, int result);
int gk_watch(unsigned int mask);
int gk_next_event(int *kind, unsigned int *ticks, void *name, int max, int *len, unsigned int *lost);
*/
import "C"

import (
	"unsafe"
	_ "unsafe" // go:linkname
)

// InKernel is true when the program runs as a gosym kernel driver.
const InKernel = true

// Log writes msg to the kernel's debug output (Kern::Printf: the serial log in qembian), prefixed with the
// driver's name. Long messages are split into lines of about 190 bytes.
func Log(msg string) {
	if len(msg) == 0 {
		return
	}
	C.gk_log(unsafe.Pointer(unsafe.StringData(msg)), C.uint(len(msg)))
}

// Ticks returns the nanokernel tick count (see TickPeriod).
func Ticks() uint32 { return uint32(C.gk_ticks()) }

// FreeRAM returns the free RAM of the phone in bytes (Kern::FreeRamInBytes).
func FreeRAM() int { return int(C.gk_free_ram()) }

// Wakeups counts how often the Go thread came back from a kernel wait.
func Wakeups() uint32 { return uint32(C.gk_wakeups()) }

func tickUs() int { return int(C.gk_tick_us()) }

func take() *Request {
	var fn, inLen, outMax, source C.int
	var caps C.uint
	h := C.gk_next(&fn, &inLen, &outMax, &source, &caps)
	if h == 0 {
		return nil
	}
	r := &Request{Func: int(fn), OutMax: int(outMax), HAL: source == 1, Caps: uint32(caps), h: uint32(h)}
	r.In = make([]byte, int(inLen))
	if inLen > 0 {
		C.gk_read_in(h, unsafe.Pointer(&r.In[0]), inLen)
	}
	return r
}

func complete(h uint32, out []byte, result int) {
	var p unsafe.Pointer
	if len(out) > 0 {
		p = unsafe.Pointer(&out[0])
	}
	C.gk_complete(C.uint(h), p, C.int(len(out)), C.int(result))
}

//go:linkname eventChan runtime.gosymEventChan
func eventChan() chan struct{}

//go:linkname eventDone runtime.gosymEventDone
func eventDone()

// waitEvent blocks the goroutine until the driver's semaphore is signalled (a new call); when no goroutine can run,
// the Go thread sleeps in Kern::SemaphoreWait (gosym's TinyGo patch 7).
func waitEvent() {
	ch := eventChan()
	defer eventDone()
	<-ch
}

func watch(mask uint32) int { return int(C.gk_watch(C.uint(mask))) }

func takeEvent() (Event, bool) {
	var kind, n C.int
	var ticks, lost C.uint
	var name [80]byte
	if C.gk_next_event(&kind, &ticks, unsafe.Pointer(&name[0]), C.int(len(name)), &n, &lost) == 0 {
		return Event{}, false
	}
	return Event{Kind: EventKind(kind), Ticks: uint32(ticks), Name: string(name[:int(n)]), Lost: uint32(lost)}, true
}

// Requests and kernel events wake the Go thread through the same semaphore.
func waitKernelEvent() { waitEvent() }

func halRegister(group int) int { return int(C.gk_hal(C.int(group))) }

func safeRead(addr uint32, b []byte) int {
	return int(C.gk_safe_read(C.uint(addr), unsafe.Pointer(&b[0]), C.int(len(b))))
}

func romPatch(addr uint32, b []byte) int {
	return int(C.gk_rom_patch(C.uint(addr), unsafe.Pointer(&b[0]), C.int(len(b))))
}

func romRestore(addr uint32) int { return int(C.gk_rom_restore(C.uint(addr))) }

func setRequired(source, fn int, mask uint32) int {
	return int(C.gk_require(C.int(source), C.int(fn), C.uint(mask)))
}
