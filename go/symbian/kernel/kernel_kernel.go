//go:build gosym_kernel

package kernel

// The C functions of runtime/kernel/kglue.cpp. kernel_kernel.c has weak stand-ins only for TinyGo's check link.

/*
void gk_log(const void *p, unsigned int n);
unsigned int gk_ticks(void);
int gk_tick_us(void);
int gk_free_ram(void);
unsigned int gk_wakeups(void);
unsigned int gk_next(unsigned int sources, int *fn, int *inlen, int *outmax, int *source, unsigned int *caps);
void gk_lmsg_info(unsigned int req, unsigned int *channel, int *device, unsigned int *args);
unsigned int gk_lreq_take(unsigned int req);
int gk_lreq_complete(unsigned int h, int reason);
int gk_client_mem(int kind, unsigned int h, int op, unsigned int addr, void *buf, int len, int offset, int mode);
int gk_client_name(int kind, unsigned int h, void *buf, int max);
int gk_obj_open(int type, const void *name, int len, unsigned int *obj);
int gk_obj_name(unsigned int obj, void *buf, int max);
int gk_obj_set_name(unsigned int obj, const void *name, int len);
int gk_prop_delete(unsigned int category, unsigned int key);
int gk_hal(int group);
int gk_require(int source, int fn, unsigned int mask);
int gk_handle_args(int source, int fn, const unsigned char *types, int n);
void gk_release(unsigned int obj);
int gk_dbg_attach(unsigned int thread, unsigned int process);
void gk_dbg_detach(void);
unsigned int gk_dbg_next_stop(unsigned int *regs, int *exc, unsigned int *fault);
int gk_dbg_set_regs(unsigned int token, const unsigned int *regs);
int gk_dbg_resume(unsigned int token, int pass);
int gk_dbg_read(unsigned int addr, void *dst, int n);
int gk_dbg_write(unsigned int addr, const void *src, int n);
int gk_dbg_break(unsigned int addr, int size, unsigned int value);
int gk_dbg_unbreak(unsigned int addr);
int gk_crash_watch(int on);
int gk_crash_next(void *out, int max, unsigned int *lost);
int gk_trace_start(unsigned int mask, int words);
int gk_prof_start(int period, int samples);
int gk_prof_read(unsigned int *dst, int max);
void gk_prof_stop(void);
void gk_prof_status(unsigned int *taken, unsigned int *dropped, unsigned int *tick);
int gk_trace_read(unsigned int *dst, int max);
void gk_trace_stop(void);
void gk_trace_status(unsigned int *records, unsigned int *dropped, unsigned int *queued, unsigned int *hz);
int gk_safe_read(unsigned int addr, void *dst, int n);
int gk_rom_patch(unsigned int addr, const void *src, int n);
int gk_rom_restore(unsigned int addr);
int gk_kernel_write(unsigned int addr, const void *old, const void *nw, int n);
void gk_rom_range(unsigned int *base, unsigned int *size);
unsigned int gk_superpage(void);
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
	h := C.gk_next(3, &fn, &inLen, &outMax, &source, &caps) // sources: channel calls, HAL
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

func kernelWrite(addr uint32, old, new []byte) int {
	return int(C.gk_kernel_write(C.uint(addr), unsafe.Pointer(&old[0]), unsafe.Pointer(&new[0]), C.int(len(new))))
}

func romRange() (uint32, uint32) {
	var b, s C.uint
	C.gk_rom_range(&b, &s)
	return uint32(b), uint32(s)
}

func superPage() uint32 { return uint32(C.gk_superpage()) }

func handleArgs(source, fn int, types []byte) int {
	var p *C.uchar
	if len(types) > 0 {
		p = (*C.uchar)(unsafe.Pointer(&types[0]))
	}
	return int(C.gk_handle_args(C.int(source), C.int(fn), p, C.int(len(types))))
}

func release(obj uint32) { C.gk_release(C.uint(obj)) }

func dbgAttach(thread, process uint32) int {
	return int(C.gk_dbg_attach(C.uint(thread), C.uint(process)))
}

func dbgDetach() { C.gk_dbg_detach() }

func dbgNextStop() (DebugStop, bool) {
	var s DebugStop
	var exc C.int
	var fault C.uint
	tok := C.gk_dbg_next_stop((*C.uint)(unsafe.Pointer(&s.Regs[0])), &exc, &fault)
	if tok == 0 {
		return s, false
	}
	s.Token, s.Exc, s.Fault = uint32(tok), int(exc), uint32(fault)
	return s, true
}

func dbgSetRegs(tok uint32, regs [17]uint32) int {
	return int(C.gk_dbg_set_regs(C.uint(tok), (*C.uint)(unsafe.Pointer(&regs[0]))))
}

func dbgResume(tok uint32, pass bool) int {
	p := 0
	if pass {
		p = 1
	}
	return int(C.gk_dbg_resume(C.uint(tok), C.int(p)))
}

func dbgRead(addr uint32, b []byte) int {
	return int(C.gk_dbg_read(C.uint(addr), unsafe.Pointer(&b[0]), C.int(len(b))))
}

func dbgWrite(addr uint32, b []byte) int {
	return int(C.gk_dbg_write(C.uint(addr), unsafe.Pointer(&b[0]), C.int(len(b))))
}

func dbgBreak(addr uint32, size int, value uint32) int {
	return int(C.gk_dbg_break(C.uint(addr), C.int(size), C.uint(value)))
}

func dbgUnbreak(addr uint32) int { return int(C.gk_dbg_unbreak(C.uint(addr))) }

func crashWatch(on bool) int {
	v := 0
	if on {
		v = 1
	}
	return int(C.gk_crash_watch(C.int(v)))
}

func crashNext() ([]byte, uint32) {
	b := make([]byte, crashFixed+128)
	var lost C.uint
	n := int(C.gk_crash_next(unsafe.Pointer(&b[0]), C.int(len(b)), &lost))
	if n < crashFixed {
		return nil, 0
	}
	return b[:n], uint32(lost)
}

func traceStart(mask uint32, words int) int { return int(C.gk_trace_start(C.uint(mask), C.int(words))) }

func traceRead(buf []uint32) int {
	if len(buf) == 0 {
		return 0
	}
	return int(C.gk_trace_read((*C.uint)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
}

func traceStop() { C.gk_trace_stop() }

func traceStatus() (uint32, uint32, uint32, uint32) {
	var r, d, q, hz C.uint
	C.gk_trace_status(&r, &d, &q, &hz)
	return uint32(r), uint32(d), uint32(q), uint32(hz)
}

func profStart(period, samples int) int { return int(C.gk_prof_start(C.int(period), C.int(samples))) }

func profRead(buf []uint32) int {
	if len(buf) < 3 {
		return 0
	}
	return int(C.gk_prof_read((*C.uint)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
}

func profStop() { C.gk_prof_stop() }

func profStatus() (uint32, uint32, uint32) {
	var t, d, tick C.uint
	C.gk_prof_status(&t, &d, &tick)
	return uint32(t), uint32(d), uint32(tick)
}

// ---- logical channels (channel.go) ----

// takeMsg takes the next logical-channel message: the message, its channel id and device index.
func takeMsg() (*Message, uint32, int, bool) {
	var fn, inLen, outMax, source C.int
	var caps C.uint
	h := C.gk_next(4, &fn, &inLen, &outMax, &source, &caps) // source 2: logical channels
	if h == 0 {
		return nil, 0, 0, false
	}
	var ch C.uint
	var dev C.int
	var args [3]C.uint
	C.gk_lmsg_info(h, &ch, &dev, &args[0])
	m := &Message{Id: int(int32(fn)), Caps: uint32(caps), h: uint32(h)}
	m.Arg = [3]uint32{uint32(args[0]), uint32(args[1]), uint32(args[2])}
	if inLen > 0 { // DoCreate's info descriptor
		m.in = make([]byte, int(inLen))
		C.gk_read_in(h, unsafe.Pointer(&m.in[0]), inLen)
	}
	return m, uint32(ch), int(dev), true
}

func msgComplete(h uint32, result int) { complete(h, nil, result) }

func lreqTake(h uint32) uint32 { return uint32(C.gk_lreq_take(C.uint(h))) }

func lreqComplete(h uint32, reason int) int { return int(C.gk_lreq_complete(C.uint(h), C.int(reason))) }

func clientMem(kind int, h uint32, op int, addr uint32, b []byte, offset, mode int) int {
	var p unsafe.Pointer
	if len(b) > 0 {
		p = unsafe.Pointer(&b[0])
	}
	return int(C.gk_client_mem(C.int(kind), C.uint(h), C.int(op), C.uint(addr), p, C.int(len(b)), C.int(offset), C.int(mode)))
}

// waitMsg waits for the next logical-channel message (the same semaphore as calls and events).
func waitMsg() { waitEvent() }

// ---- kernel objects by name (objects.go) ----

func objOpen(c int, name string) (uint32, int) {
	var obj C.uint
	r := C.gk_obj_open(C.int(c), unsafe.Pointer(unsafe.StringData(name)), C.int(len(name)), &obj)
	return uint32(obj), int(r)
}

func objName(obj uint32) string {
	var b [256]byte
	n := C.gk_obj_name(C.uint(obj), unsafe.Pointer(&b[0]), C.int(len(b)))
	if n <= 0 {
		return ""
	}
	return string(b[:int(n)])
}

func objSetName(obj uint32, name string) int {
	return int(C.gk_obj_set_name(C.uint(obj), unsafe.Pointer(unsafe.StringData(name)), C.int(len(name))))
}

func clientName(kind int, h uint32) string {
	var b [256]byte
	n := C.gk_client_name(C.int(kind), C.uint(h), unsafe.Pointer(&b[0]), C.int(len(b)))
	if n <= 0 {
		return ""
	}
	return string(b[:int(n)])
}

func propDelete(category, key uint32) int {
	return int(C.gk_prop_delete(C.uint(category), C.uint(key)))
}
