// gosym kernel drivers: the kernel side of a Go program built as a logical device driver (gosym.toml kind = "ldd"),
// or as a kernel extension that is also such a driver (kind = "kext": GOSYM_KEXT, the entry points at the end).
//
// TinyGo compiles the Go program exactly as for the native backend (linux/arm, GOARM=5, soft float, tasks
// scheduler, gosym's patched runtime). This file replaces native.c and Open C: it gives TinyGo's runtime its few
// libc functions and Linux system calls on top of the Symbian kernel API (Kern::, NKern::), and it is the LDD:
//
//   client thread                          kernel                                   Go thread "<name>-go"
//   RGoKern::Call ---- DoControl ---->  DGoKernChannel::Request --+
//   UserSvr::HalFunction ------------>  HalHandler ----------------+-> CallGo (caller context)
//                                        copy input, queue TGoReq, signal ----->  gs_idle_wait wakes
//                                        wait on the request's fast semaphore      kernel.Next() takes it,
//                                                                <---- signal ---- kernel.Request.Reply
//                                        copy output to the client
//
// Rules that keep a Go program from hurting the kernel:
// - Go runs only in its own supervisor thread, created when the driver is installed. Goroutines are TinyGo tasks
//   inside that thread; their stacks are objects in the Go heap. The heap is one block from the kernel heap,
//   allocated once at start (GOSYM_KHEAP_KB).
// - Go never touches user memory: the caller's own thread copies input in and output out (Kern::ThreadDesRead/Write,
//   which fail with KErrBadDescriptor instead of panicking, so the whole call can run in a critical section).
// - No Go in interrupts, DFCs or other threads. Other contexts hand work over with a semaphore signal (kernel events).
// - Kernel calls that can take an exception run on the Go thread's supervisor stack (OnSys): the abort handler faults
//   the kernel when sp is outside it, and goroutine stacks are in the Go heap.
// - The Go thread stays in a critical section for its life. A client waits in a critical section too, so it cannot
//   die while the Go thread holds its request.
// - A Go panic or the end of main ends the Go thread (Kern::Exit), never the phone: TinyGo checks nil pointers and
//   bounds itself. Every waiting and later call then returns KErrDied. Faults in C code or unsafe Go code still
//   stop the kernel.
//
// Kernel API used: only exports that Nokia's 9.4 ekern.exe (5800 v60.0.003) has too, checked by ordinal (README
// "Kernel drivers"). No __e32_atomic_* (Symbian^3 only): also not through inline header functions such as DObject::Open.
// Capability checks of callers without diagnostic text (Kern::DoCurrentThreadHasCapability(TCapability), ord 327).
#define __REMOVE_PLATSEC_DIAGNOSTIC_STRINGS__
#include <kernel/kern_priv.h>
#include <kernel/cache.h>
#include <arm.h>                 // TArmExcInfo (kernel.Debug*)
#include <e32rom.h>              // TRomHeader, TRomImageHeader (FillEhdr: an extension in ROM)
#include <platform.h>            // Epoc::RomHeader, the shadow pages
#include "gosym-config.h"   // GOSYM_KDRV_NAME ("name"), GOSYM_KHEAP_KB, GOSYM_KPRIORITY (gosym.toml)
#include "gokern.h"

#ifndef GOSYM_KHEAP_KB
#define GOSYM_KHEAP_KB 2048
#endif
#ifndef GOSYM_KSTACK_KB
#define GOSYM_KSTACK_KB 16   // the Go thread's supervisor stack: the scheduler (top KSchedReserve) and OnSys calls
#endif
#ifndef GOSYM_KPRIORITY
#define GOSYM_KPRIORITY 12   // absolute; = a foreground app's normal thread (system servers: 21). Not above the UI
#endif

_LIT8(KDrvName8, GOSYM_KDRV_NAME);
_LIT(KDrvName, GOSYM_KDRV_NAME);
_LIT(KGoThreadName, GOSYM_KDRV_NAME "-go");

extern "C" int main(int argc, char** argv);   // TinyGo's runtime entry (runtime_unix.go)

// ---- the request queue ----
struct TGoReq
	{
	TGoReq* iNext;
	TInt iState;            // 0 queued, 1 taken by Go
	TInt iFunction;         // calls: the function number; logical channels: the message id (TThreadMessage::iValue)
	TInt iSource;           // ESrcCall, ESrcHal, ESrcLogical (below)
	TUint32 iCaps;          // the caller's capabilities, bit per TCapability
	TUint8* iIn;
	TInt iInLen;
	TUint8* iOut;
	TInt iOutMax;
	TInt iOutLen;
	TInt iResult;
	NFastSemaphore iDone;
	// Logical channels (kchannel = "logical") only:
	TUint32 iChannel;       // the channel's id (DGoLogicalChannel::iId)
	TInt iDevice;           // the logical device's index in kdevices
	TUint32 iArg[3];        // TThreadMessage::iArg: DoControl a1, a2; DoRequest status, a1, a2; DoCancel mask
	DThread* iClient;       // the calling thread (it waits in a critical section while Go has the message)
	TInt iTaken;            // DoRequest: Go took the request (gk_lreq_take); else a failure completes it here
	};

// Sources of requests; Go takes each source only once it asked for it (gConsumers), so a source nobody serves never
// wakes the Go thread, and a client waits (at most 10 s) until the Go program is ready for it.
enum { ESrcCall = 0, ESrcHal = 1, ESrcLogical = 2, ESrcCount = 3 };

static NFastMutex gLock;           // protects gReqs and gState
static TGoReq* gReqs;              // all requests not yet completed, oldest first
static DSemaphore* gGoSem;         // signalled for each new request: wakes the Go thread
static volatile TInt gState;       // 0 starting, 1 running, 2 ended
static volatile TInt gExitCode;
static DThread* gGoThread;
static volatile TUint gWakeups;
static volatile TUint gConsumers;  // bit per source: Go asked for it once, so its Require and HandleArgs are registered

// The Go thread's supervisor stack (OnSys, below): sp near its top at GoThread entry, and the sp for OnSys calls.
const TInt KSchedReserve = 6 * 1024;
static TLinAddr gSysTop;
extern "C" { TLinAddr gk_tramp_sp; }         // gSysTop - KSchedReserve, 8-byte aligned (also read by gk_call_on_stack)

static void Log8(const TDesC8& aMsg)
	{
	TInt pos = 0;
	do
		{
		TBuf8<200> line;
		line.Append(KDrvName8);
		line.Append(_L8(": "));
		TInt n = aMsg.Length() - pos;
		if (n > line.MaxLength() - line.Length())
			n = line.MaxLength() - line.Length();
		line.Append(aMsg.Mid(pos, n));
		pos += n;
		Kern::Printf("%S", &line);
		} while (pos < aMsg.Length());
	}

// Kern::Printf with the driver name in front (kernel descriptors have no Format).
static void Logf(const char* aFmt, ...)
	{
	VA_LIST list;
	VA_START(list, aFmt);
	TBuf8<160> m;
	Kern::AppendFormat(m, aFmt, list);
	VA_END(list);
	Log8(m);
	}

// Completes every request with aResult (the Go program has ended).
static void FailAll(TInt aResult)
	{
	NKern::FMWait(&gLock);
	TGoReq* r = gReqs;
	gReqs = NULL;
	gState = 2;
	while (r)
		{
		TGoReq* next = r->iNext;
		r->iResult = aResult;
		r->iOutLen = 0;
		NKern::FSSignal(&r->iDone, &gLock);   // signals and releases gLock
		NKern::FMWait(&gLock);
		r = next;
		}
	NKern::FMSignal(&gLock);
	}

// ---- kernel events (kernel.WatchEvents): a DKernelEventHandler callback copies each event into a ring and wakes
// the Go thread. The callback runs in the thread that causes the event (thread context, no fast mutex held: the
// TKernelEvent documentation in kernel.h), so it takes gLock and signals the semaphore like a client does. It
// reads objects only through exported functions (DObject::FullName): field offsets differ between 9.4 and ^3. ----
struct TGoEvent
	{
	TInt iKind;            // TKernelEvent
	TUint iTicks;
	TBuf8<80> iName;       // full name of the thread or process
	};
const TInt KEventRing = 64;
static TGoEvent gEvents[KEventRing];
static TInt gEvHead, gEvCount;     // under gLock
static TUint gEvLost;
static TInt gCrashHead, gCrashCount;    // the crash report ring (kernel.WatchCrashes, below), under gLock
static TUint gCrashLost;
static TUint gEvMask;              // bit per TKernelEvent
static DKernelEventHandler* gEvHandler;

static TUint DebugExc(TArmExcInfo* aInfo);   // below: kernel.Debug*
static void FailClientReqs(TInt aReason);    // below: logical channels

static TUint EventCb(TKernelEvent aEvent, TAny* a1, TAny*, TAny*)
	{
	if (aEvent == EEventHwExc)
		return DebugExc((TArmExcInfo*)a1);
	if (aEvent >= 32 || !(gEvMask & (1u << aEvent)) || gState != 1 || !a1)
		return DKernelEventHandler::ERunNext;
	TBuf8<80> name;
	((DObject*)a1)->FullName(name);
	NKern::FMWait(&gLock);
	if (gEvCount == KEventRing)
		{
		gEvLost++;
		NKern::FMSignal(&gLock);
		return DKernelEventHandler::ERunNext;
		}
	TGoEvent& e = gEvents[(gEvHead + gEvCount) % KEventRing];
	e.iKind = aEvent;
	e.iTicks = NKern::TickCount();
	e.iName = name;
	gEvCount++;
	NKern::FMSignal(&gLock);
	Kern::SemaphoreSignal(*gGoSem);
	return DKernelEventHandler::ERunNext;
	}

// ---- the C functions of the Go side (go/symbian/kernel) ----
extern "C" {

// The one kernel event handler of the driver (object events for kernel.WatchEvents, exceptions for kernel.Debug*).
static TInt EnsureEventHandler()
	{
	if (gEvHandler)
		return KErrNone;
	gEvHandler = new DKernelEventHandler(EventCb, NULL);
	if (!gEvHandler)
		return KErrNoMemory;
	TInt r = gEvHandler->Add();
	if (r != KErrNone)
		{
		gEvHandler->Close();
		gEvHandler = NULL;
		}
	return r;
	}

// Starts (or changes) the event watch: aMask has bit (1 << TKernelEvent) for each wanted event. Go thread only.
int gk_watch(unsigned aMask)
	{
	// Only events whose a1 is a DObject (FullName): not exceptions, user traces, code segments, devices, and not the
	// update events (they can come with the process lock held).
	const TUint KObjectEvents = (1u << EEventAddProcess) | (1u << EEventRemoveProcess) | (1u << EEventAddThread) |
		(1u << EEventStartThread) | (1u << EEventKillThread) | (1u << EEventRemoveThread) | (1u << EEventNewChunk) |
		(1u << EEventDeleteChunk) | (1u << EEventAddLibrary) | (1u << EEventRemoveLibrary);
	if (aMask & ~KObjectEvents)
		return KErrNotSupported;
	gEvMask = aMask;
	return aMask ? EnsureEventHandler() : KErrNone;
	}

// Takes the oldest event: returns 1 and fills in kind, ticks and name (up to aMax bytes), or returns 0.
int gk_next_event(int* aKind, unsigned* aTicks, void* aName, int aMax, int* aLen, unsigned* aLost)
	{
	NKern::FMWait(&gLock);
	if (!gEvCount)
		{
		NKern::FMSignal(&gLock);
		return 0;
		}
	TGoEvent& e = gEvents[gEvHead];
	*aKind = e.iKind;
	*aTicks = e.iTicks;
	TInt n = e.iName.Length() < aMax ? e.iName.Length() : aMax;
	memcpy(aName, e.iName.Ptr(), n);
	*aLen = n;
	*aLost = gEvLost;
	gEvHead = (gEvHead + 1) % KEventRing;
	gEvCount--;
	NKern::FMSignal(&gLock);
	return 1;
	}

void gk_log(const void* aPtr, unsigned aLen)
	{
	Log8(TPtrC8((const TUint8*)aPtr, aLen));
	}

unsigned gk_ticks(void) { return NKern::TickCount(); }
int gk_tick_us(void) { return NKern::TickPeriod(); }
int gk_free_ram(void) { return Kern::FreeRamInBytes(); }
unsigned gk_wakeups(void) { return gWakeups; }

// Takes the oldest queued request of the sources in aSources (bit per source): returns its handle and fills in its
// numbers, or returns 0. The first call for a source marks it served (gConsumers).
unsigned gk_next(unsigned aSources, int* aFunction, int* aInLen, int* aOutMax, int* aSource, unsigned* aCaps)
	{
	NKern::FMWait(&gLock);
	gConsumers |= aSources;
	TGoReq* r = gReqs;
	while (r && (r->iState != 0 || !(aSources & (1u << r->iSource))))
		r = r->iNext;
	if (r)
		{
		r->iState = 1;
		*aFunction = r->iFunction;
		*aInLen = r->iInLen;
		*aOutMax = r->iOutMax;
		*aSource = r->iSource;
		*aCaps = r->iCaps;
		}
	NKern::FMSignal(&gLock);
	return (unsigned)r;
	}

// Copies the input of a taken request (the buffer is the driver's, in the kernel heap).
void gk_read_in(unsigned aReq, void* aDst, int aLen)
	{
	TGoReq* r = (TGoReq*)aReq;
	if (aLen > r->iInLen)
		aLen = r->iInLen;
	if (aLen > 0)
		memcpy(aDst, r->iIn, aLen);
	}

// Completes a taken request; the client thread copies the output to its descriptor.
void gk_complete(unsigned aReq, const void* aOut, int aLen, int aResult)
	{
	TGoReq* r = (TGoReq*)aReq;
	if (aLen > r->iOutMax)
		{
		aLen = r->iOutMax;
		if (aResult == KErrNone)
			aResult = KErrOverflow;
		}
	if (aLen > 0)
		memcpy(r->iOut, aOut, aLen);
	r->iOutLen = aLen < 0 ? 0 : aLen;
	r->iResult = aResult;
	NKern::FMWait(&gLock);
	TGoReq** pp = &gReqs;
	while (*pp && *pp != r)
		pp = &(*pp)->iNext;
	if (*pp)
		*pp = r->iNext;
	NKern::FSSignal(&r->iDone, &gLock);   // releases gLock
	}

// ---- TinyGo's scheduler (gosym patch 7, runtime/events_gosym.go): wait for an event ----
// us < 0: no time limit; 0: only look; else at most us microseconds. Returns 1 when a request came.
// A call is queued or an event waits (gEvCount; the ring is defined above).
static TInt Queued()
	{
	NKern::FMWait(&gLock);
	TGoReq* r = gReqs;
	while (r && (r->iState != 0 || !(gConsumers & (1u << r->iSource))))
		r = r->iNext;
	TInt events = gEvCount + gCrashCount;
	NKern::FMSignal(&gLock);
	return r != NULL || events > 0;   // a new call, a kernel event or a crash report
	}

int gs_idle_wait(long long aUs)
	{
	if (aUs == 0)
		return Queued();
	TInt ticks = 0;   // 0 = for ever
	if (aUs > 0)
		{
		TInt per = NKern::TickPeriod();
		long long t = (aUs + per - 1) / per;
		ticks = t > 0x3fffffff ? 0x3fffffff : (t < 1 ? 1 : (TInt)t);
		}
	TInt r = Kern::SemaphoreWait(*gGoSem, ticks);
	gWakeups++;
	return r == KErrNone ? 1 : 0;
	}

int gs_events_pending(void) { return Queued(); }

// ---- libc for TinyGo's Linux runtime ----
static void GoEnd(TInt aCode)
	{
	gExitCode = aCode;
	Logf("Go program ended (%d); calls now return KErrDied", aCode);
	FailAll(KErrDied);
	FailClientReqs(KErrDied);   // asynchronous requests Go took (logical channels)
	NKern::ThreadLeaveCS();
	Kern::Exit(aCode);
	}

void exit(int aCode) { GoEnd(aCode); for (;;) {} }
void abort(void) { Log8(_L8("abort (Go panic)")); GoEnd(134); for (;;) {} }
int raise(int) { return -1; }
void tinygo_register_fatal_signals(void) {}

static char* gNoEnv[1] = { 0 };
char** environ = gNoEnv;

unsigned int strlen(const char* s) { const char* p = s; while (*p) p++; return p - s; }

// Output: fd 1 and 2 to the kernel's debug output, one Kern::Printf per line.
static TBuf8<200> gOutLine;
static void Out(const TUint8* p, TInt n)
	{
	for (TInt i = 0; i < n; i++)
		{
		if (p[i] == '\n' || gOutLine.Length() == gOutLine.MaxLength())
			{
			Log8(gOutLine);
			gOutLine.Zero();
			if (p[i] == '\n')
				continue;
			}
		gOutLine.Append(p[i]);
		}
	}
int write(int fd, const void* buf, unsigned n)
	{
	if (fd == 1 || fd == 2) { Out((const TUint8*)buf, n); return n; }
	return -1;
	}

// Clocks. Monotonic: the nanokernel tick count extended past its 32-bit wrap (called often enough by the scheduler).
static TUint gLastTick;
static TUint64 gTickHigh;
static TUint64 MonotonicUs()
	{
	TUint t = NKern::TickCount();
	if (t < gLastTick)
		gTickHigh += 0x100000000ULL;
	gLastTick = t;
	return (gTickHigh + t) * (TUint64)NKern::TickPeriod();
	}
static const TInt64 KUs1970 = 62168256000000000LL;   // microseconds from 0 AD (Kern::SystemTime) to 1970
static TUint64 NowNs(int aClock)
	{
	if (aClock == 0)
		return (TUint64)(Kern::SystemTime() - KUs1970) * 1000ULL;
	return MonotonicUs() * 1000ULL;
	}
struct ts64 { long long sec; long long nsec; };
struct ts32 { int sec; int nsec; };
int __clock_gettime64(int aClock, ts64* t)
	{
	TUint64 ns = NowNs(aClock);
	t->sec = ns / 1000000000ULL; t->nsec = ns % 1000000000ULL;
	return 0;
	}
static void Random(TUint8* p, TInt n)
	{
	while (n > 0)
		{
		TUint32 v = Kern::Random();
		for (TInt i = 0; i < 4 && n > 0; i++, n--)
			*p++ = (TUint8)(v >> (8 * i));
		}
	}
long getrandom(void* buf, unsigned len, unsigned) { Random((TUint8*)buf, len); return len; }

static void SleepNs(TUint64 ns)
	{
	TUint64 us = (ns + 999) / 1000;
	TInt per = NKern::TickPeriod();
	TUint64 t = (us + per - 1) / per;
	if (t < 1) t = 1;
	if (t > 0x3fffffff) t = 0x3fffffff;
	NKern::Sleep((TUint32)t);
	}

int gs_gc_percent = 0;   // runtime/heap_gosym.go: TinyGo's own heap growth rule in drivers

// The heap: TinyGo asks for 1 GB and halves until it gets a region; one block from the kernel heap, zeroed. All of it
// is there at once, so the commit hook of tinygo-patches.sh patch 9 (on demand in user programs) has nothing to do.
int gs_heap_commit(unsigned)
	{
	return KErrNone;
	}

void* mmap(void*, unsigned len, int, int, int, long long)
	{
	if (len > (unsigned)GOSYM_KHEAP_KB * 1024)
		return (void*)-1;
	void* p = Kern::AllocZ(len);
	if (!p)
		return (void*)-1;
	Logf("Go heap 0x%08x +0x%x", p, len);
	return p;
	}

// One Go thread and cooperative goroutines: plain operations are atomic enough. GCC does not let C++ define the
// __sync builtins by name, hence the asm labels.
#define GK_SYNC(N, T) \
	T gk_tas##N(volatile T* p, T v) __asm__("__sync_lock_test_and_set_" #N); \
	T gk_tas##N(volatile T* p, T v) { T o = *p; *p = v; return o; } \
	T gk_cas##N(volatile T* p, T o, T n) __asm__("__sync_val_compare_and_swap_" #N); \
	T gk_cas##N(volatile T* p, T o, T n) { T c = *p; if (c == o) *p = n; return c; } \
	int gk_bcas##N(volatile T* p, T o, T n) __asm__("__sync_bool_compare_and_swap_" #N); \
	int gk_bcas##N(volatile T* p, T o, T n) { if (*p == o) { *p = n; return 1; } return 0; } \
	T gk_faa##N(volatile T* p, T v) __asm__("__sync_fetch_and_add_" #N); \
	T gk_faa##N(volatile T* p, T v) { T o = *p; *p = o + v; return o; } \
	T gk_fas##N(volatile T* p, T v) __asm__("__sync_fetch_and_sub_" #N); \
	T gk_fas##N(volatile T* p, T v) { T o = *p; *p = o - v; return o; } \
	T gk_fao##N(volatile T* p, T v) __asm__("__sync_fetch_and_or_" #N); \
	T gk_fao##N(volatile T* p, T v) { T o = *p; *p = o | v; return o; } \
	T gk_fan##N(volatile T* p, T v) __asm__("__sync_fetch_and_and_" #N); \
	T gk_fan##N(volatile T* p, T v) { T o = *p; *p = o & v; return o; } \
	T gk_fax##N(volatile T* p, T v) __asm__("__sync_fetch_and_xor_" #N); \
	T gk_fax##N(volatile T* p, T v) { T o = *p; *p = o ^ v; return o; }
GK_SYNC(1, TUint8)
GK_SYNC(2, TUint16)
GK_SYNC(4, TUint32)
GK_SYNC(8, TUint64)
void gk_sync(void) __asm__("__sync_synchronize");
void gk_sync(void) {}
void tinygo_futex_wait_timeout(TUint32* addr, TUint32 cmp, TUint64 ns) { if (*addr == cmp) SleepNs(ns); }
void tinygo_futex_wait(TUint32*, TUint32) {}
void tinygo_futex_wake(TUint32*) {}
void tinygo_futex_wake_all(TUint32*) {}

// Exception tables: TinyGo's object refers to the ARM EHABI personality routine; Go code does not unwind with it.
void __aeabi_unwind_cpp_pr0(void) {}

// ---- Linux system calls (runtime/native_svc.S sends TinyGo's "svc #0" here): output, clocks, random, exit.
// Everything else (files, sockets) returns -ENOSYS: a kernel driver has no file system of its own.
long gosym_linux_syscall(long nr, long a0, long a1, long a2, long, long, long)
	{
	switch (nr)
		{
		case 4:   // write
			if (a0 == 1 || a0 == 2) { Out((const TUint8*)a1, a2); return a2; }
			return -9;   // EBADF
		case 3: return a0 == 0 ? 0 : -9;           // read: stdin is empty
		case 6: return 0;                          // close
		case 1: case 248: exit(a0); return 0;      // exit, exit_group
		case 20: case 224: return 1;               // getpid, gettid
		case 158: return 0;                        // sched_yield
		case 384: Random((TUint8*)a0, a1); return a1;   // getrandom
		case 403: { TUint64 ns = NowNs(a0); ts64* t = (ts64*)a1; t->sec = ns / 1000000000ULL; t->nsec = ns % 1000000000ULL; return 0; }
		case 263: { TUint64 ns = NowNs(a0); ts32* t = (ts32*)a1; t->sec = ns / 1000000000ULL; t->nsec = ns % 1000000000ULL; return 0; }
		case 162: { const ts32* t = (const ts32*)a0; SleepNs((TUint64)t->sec * 1000000000ULL + t->nsec); return 0; }
		case 197: { memset((void*)a1, 0, 104); ((TUint8*)a1)[17] = 0x20; return 0; }   // fstat64: a character device
		case 221: return 0;                        // fcntl64
		case 54: return -25;                       // ioctl: ENOTTY
		default: return -38;                       // ENOSYS
		}
	}

// ---- GC roots: TinyGo reads ELF program headers at __ehdr_start and scans writable PT_LOAD segments. One
// segment: this driver's .data + .bss, from its code segment (RAM-loaded and XIP alike). ----
struct elf_hdr
	{
	TUint32 magic; TUint8 cls, data, ver, osabi, abiver, pad[7];
	TUint16 type, machine; TUint32 version; TUint32 entry, phoff, shoff; TUint32 flags;
	TUint16 ehsize, phentsize, phnum, shentsize, shnum, shstrndx;
	};
struct elf_phdr { TUint32 type, offset, vaddr, paddr, filesz, memsz, flags, align; };
struct fake_elf { elf_hdr h; elf_phdr ph; };
fake_elf __ehdr_start;

} // extern "C"

static TInt FillEhdr()
	{
	TModuleMemoryInfo mi;
	Kern::AccessCode();
	DCodeSeg* seg = Kern::CodeSegFromAddress((TLinAddr)&FillEhdr, &Kern::CurrentProcess());
	if (seg)
		Kern::CodeSegGetMemoryInfo(*seg, mi, &Kern::CurrentProcess());
	Kern::EndAccessCode();
	if (!seg)
		{
		// A kernel extension in ROM has no code segment at boot (CodeSegFromAddress gives NULL [verified in qembian]):
		// find this image in the ROM's extension chain and take its data and bss from the TRomImageHeader.
		const TRomHeader& rh = Epoc::RomHeader();
		TLinAddr me = (TLinAddr)&FillEhdr, ent = rh.iExtensionFile;
		for (TInt n = 0; ent && n < 512 && !seg; n++)
			{
			const TRomImageHeader* h = (const TRomImageHeader*)((const TRomEntry*)ent)->iAddressLin;
			if (me >= h->iCodeAddress && me < h->iCodeAddress + (TUint32)h->iCodeSize)
				{
				mi.iCodeBase = h->iCodeAddress;
				mi.iCodeSize = h->iCodeSize;
				mi.iInitialisedDataBase = h->iDataBssLinearBase;
				mi.iInitialisedDataSize = h->iDataSize;
				mi.iUninitialisedDataSize = h->iBssSize;
				seg = (DCodeSeg*)1;          // found (not used as a pointer)
				}
			ent = h->iNextExtension;
			}
		if (!seg)
			return KErrNotFound;
		}
	fake_elf* e = &__ehdr_start;
	memclr(e, sizeof *e);
	e->h.magic = 0x464c457f; e->h.cls = 1;
	e->h.phoff = _FOFF(fake_elf, ph); e->h.phentsize = sizeof(elf_phdr); e->h.phnum = 1;
	e->ph.type = 1; e->ph.flags = 2 | 4;   // PT_LOAD, writable + readable
	e->ph.vaddr = mi.iInitialisedDataBase;
	e->ph.memsz = mi.iInitialisedDataSize + mi.iUninitialisedDataSize;
	Logf("code 0x%08x +0x%x, gc globals 0x%08x +0x%x", mi.iCodeBase, mi.iCodeSize, e->ph.vaddr, e->ph.memsz);
	return KErrNone;
	}

// ---- the Go thread ----
static TInt GoThread(TAny*)
	{
	NKern::ThreadEnterCS();
	TUint32 marker;
	gSysTop = (TLinAddr)&marker;
	gk_tramp_sp = (gSysTop - KSchedReserve) & ~7u;
	TInt r = FillEhdr();
	if (r != KErrNone)
		{
		Log8(_L8("cannot find the driver's data segment"));
		FailAll(KErrDied);
		NKern::ThreadLeaveCS();
		return r;
		}
	gState = 1;
	static char* argv[2] = { (char*)GOSYM_KDRV_NAME, 0 };
	TInt code = main(1, argv);   // returns only if TinyGo's main returns instead of calling exit
	GoEnd(code);
	return code;
	}

static TInt StartGo()
	{
	TInt r = Kern::SemaphoreCreate(gGoSem, KDrvName8, 0);
	if (r != KErrNone)
		return r;
	SThreadCreateInfo info;
	memclr(&info, sizeof info);
	info.iType = EThreadSupervisor;
	info.iFunction = GoThread;
	info.iPtr = NULL;
	info.iSupervisorStack = NULL;
	info.iSupervisorStackSize = GOSYM_KSTACK_KB * 1024;   // the scheduler's stack; goroutines run on heap stacks
	info.iInitialThreadPriority = GOSYM_KPRIORITY;
	info.iName.Set(KGoThreadName);
	info.iTotalSize = sizeof info;
	r = Kern::ThreadCreate(info);
	if (r != KErrNone)
		return r;
	gGoThread = (DThread*)info.iHandle;
	Kern::ThreadResume(*gGoThread);
	return KErrNone;
	}

// Capabilities a caller needs per function (kernel.Require): [0] channel calls, [1] HAL functions; functions 0..63.
// Logical channels: [0] is also DoControl, [2] DoRequest (by request number), [3] opening a channel (function 0).
const TInt KReqFunctions = 64;
enum { EReqControl = 0, EReqHal = 1, EReqRequest = 2, EReqOpen = 3, EReqTables = 4 };
static TUint32 gRequired[EReqTables][KReqFunctions];

// The capabilities in aMask that the current thread lacks are checked one by one (each failure is a PlatSec
// diagnostic): KErrPermissionDenied when one is missing.
static TInt CheckCaps(TUint32 aMask)
	{
	for (TInt c = 0; c < ECapability_Limit; c++)
		if ((aMask & (1u << c)) && !Kern::CurrentThreadHasCapability((TCapability)c))
			return KErrPermissionDenied;
	return KErrNone;
	}

// Waits in the caller's thread (at most 10 s) until the Go program asked for requests of aSource: before that its
// kernel.Require and kernel.HandleArgs may not be registered, and the call would skip them. Found on Nokia's kernel,
// where a client's first call came before the new Go thread had run [verified].
static TInt WaitForConsumer(TInt aSource)
	{
	for (TInt waited = 0; !(gConsumers & (1u << aSource)); waited++)
		{
		if (gState == 2)
			return KErrDied;
		if (waited >= 1000)
			return KErrNotReady;
		NKern::Sleep(10000 / NKern::TickPeriod() + 1);   // about 10 ms
		}
	return gState == 2 ? KErrDied : KErrNone;
	}

// Queues aReq for the Go thread and waits until Go completes it (or the Go program ends: KErrDied). The caller is in
// a critical section and aReq is on its stack.
static void QueueAndWait(TGoReq& aReq)
	{
	aReq.iNext = NULL;
	aReq.iState = 0;
	aReq.iResult = KErrDied;
	aReq.iDone.iCount = 0;
	NKern::FSSetOwner(&aReq.iDone, NULL);   // NULL: the current thread
	TBool queued = EFalse;
	NKern::FMWait(&gLock);
	if (gState != 2)
		{
		TGoReq** pp = &gReqs;
		while (*pp)
			pp = &(*pp)->iNext;
		*pp = &aReq;
		queued = ETrue;
		}
	NKern::FMSignal(&gLock);
	if (queued)
		{
		Kern::SemaphoreSignal(*gGoSem);
		NKern::FSWait(&aReq.iDone);
		}
	}

// Handle arguments (kernel.HandleArgs): for a function, up to 4 leading input words that are handles of the caller
// (thread or process). The caller's thread turns each into an opened kernel object (Kern::ObjectFromHandle and
// CheckedOpen under the system lock) and puts the object's address in its place; Go releases it (kernel.Release).
// So Go gets kernel objects without field access or container mutexes, the same way on 9.4 and Symbian^3.
static TUint8 gHandleTypes[2][KReqFunctions][4];   // 0 none, 1 + TObjectType (EThread 0, EProcess 1)

static TInt ResolveHandles(DThread* aMe, TInt aSource, TInt aFunction, TUint8* aBuf, TInt aLen)
	{
	if (aFunction < 0 || aFunction >= KReqFunctions)
		return KErrNone;
	const TUint8* types = gHandleTypes[aSource][aFunction];
	DObject* done[4] = { 0, 0, 0, 0 };
	for (TInt i = 0; i < 4 && types[i]; i++)
		{
		if (aLen < 4 * (i + 1))
			return KErrArgument;
		TInt h;
		memcpy(&h, aBuf + 4 * i, 4);
		NKern::LockSystem();
		DObject* o = Kern::ObjectFromHandle(aMe, h, types[i] - 1);
		if (o)
			o->CheckedOpen();
		NKern::UnlockSystem();
		if (!o)
			{
			for (TInt j = 0; j < i; j++)
				done[j]->Close(NULL);
			return KErrBadHandle;
			}
		done[i] = o;
		memcpy(aBuf + 4 * i, &o, 4);
		}
	return KErrNone;
	}

// ---- calls into Go: channel DoControl and HAL functions (the same contract, runtime/kernel/gokern.h) ----
// Runs in the caller's thread, all of it in a critical section (the caller cannot die while Go holds req, which is
// on this stack). The user descriptors are read and written with Kern::ThreadDesRead/ThreadDesWrite: they return
// KErrBadDescriptor instead of panicking the caller, so they are allowed in a critical section and nothing leaks.
static TInt CallGo(TInt aFunction, TAny* a1, TAny* a2, TInt aSource)
	{
	TInt result = WaitForConsumer(aSource);
	if (result != KErrNone)
		return result;
	DThread* me = &Kern::CurrentThread();
	TInt inLen = 0, outMax = 0;
	if (a1)
		{
		inLen = Kern::ThreadGetDesLength(me, a1);
		if (inLen < 0)
			return inLen;                  // KErrBadDescriptor
		if (inLen > KGoKernMaxIn)
			return KErrTooBig;
		}
	if (a2)
		{
		outMax = Kern::ThreadGetDesMaxLength(me, a2);
		if (outMax < 0)
			return outMax;
		if (outMax > KGoKernMaxIn)
			outMax = KGoKernMaxIn;
		}
	// The capabilities the Go program requires for this function (kernel.Require), checked here in the caller's
	// thread: a caller without them gets KErrPermissionDenied (and a PlatSec diagnostic) and Go never sees the call.
	TUint32 caps = (aFunction >= 0 && aFunction < KReqFunctions) ? gRequired[aSource][aFunction] : 0;
	result = CheckCaps(caps);
	if (result != KErrNone)
		return result;
	NKern::ThreadEnterCS();
	TUint8* buf = (TUint8*)Kern::Alloc(inLen + outMax + 1);
	if (!buf)
		{
		NKern::ThreadLeaveCS();
		return KErrNoMemory;
		}
	if (a1)
		{
		TPtr8 in(buf, inLen);
		result = Kern::ThreadDesRead(me, a1, in, 0, 0);
		}
	if (result == KErrNone)
		result = ResolveHandles(me, aSource, aFunction, buf, inLen);
	if (result == KErrNone)
		{
		TGoReq req;
		memclr(&req, sizeof req);
		req.iFunction = aFunction;
		req.iSource = aSource;
		req.iCaps = caps;
		req.iIn = buf;
		req.iInLen = inLen;
		req.iOut = buf + inLen;
		req.iOutMax = outMax;
		req.iClient = me;
		QueueAndWait(req);
		result = req.iResult;
		if (a2 && result != KErrDied)
			{
			TPtrC8 out(req.iOut, req.iOutLen);
			TInt w = Kern::ThreadDesWrite(me, a2, out, 0, 0, me);
			if (w != KErrNone)
				result = w;
			}
		}
	Kern::Free(buf);
	NKern::ThreadLeaveCS();
	return result;
	}

// HAL: UserSvr::HalFunction(group, function, a1, a2) of a group that the Go program serves (kernel.ServeHAL).
static TInt HalHandler(TAny*, TInt aFunction, TAny* a1, TAny* a2)
	{
	if (aFunction < 0)
		return KErrNotSupported;
	return CallGo(aFunction, a1, a2, 1);
	}

// ---- running kernel code that can take an exception: on the Go thread's own supervisor stack ----
// The ARM abort handler (nkern/arm/vectors.cia) checks that sp is inside the current thread's supervisor stack before
// it handles anything; otherwise the kernel faults ("FAULT: Exception"). Goroutines run on stacks in the Go heap, so
// an exception there is fatal even when the kernel would recover from it: Kern::SafeRead's "magic" instruction on an
// unmapped address [verified in qembian, 2026-12-16], and a demand-paging fault on paged ROM [inferred: same check].
// OnSys runs such calls on the lower part of the Go thread's supervisor stack. The upper KSchedReserve bytes belong to
// the TinyGo scheduler, which waits in tinygo_swapTask while a goroutine runs (one Go thread: no other user).
extern "C" TInt gk_call_on_stack(TInt (*aFn)(TAny*), TAny* aArg);
asm(
	".text\n"
	".align 2\n"
	".arm\n"
	".global gk_call_on_stack\n"
	".hidden gk_call_on_stack\n"          // not an export of the driver (elf2e32 exports global symbols)
	".type gk_call_on_stack, %function\n"
	"gk_call_on_stack:\n"
	"	stmfd sp!, {r4, lr}\n"
	"	mov r4, sp\n"                // the goroutine's sp
	"	ldr r12, =gk_tramp_sp\n"
	"	ldr sp, [r12]\n"             // the supervisor stack's lower part
	"	mov r12, r0\n"
	"	mov r0, r1\n"
	"	blx r12\n"
	"	mov sp, r4\n"
	"	ldmfd sp!, {r4, pc}\n"
	".ltorg\n");

static TInt OnSys(TInt (*aFn)(TAny*), TAny* aArg)
	{
	TLinAddr here = (TLinAddr)&aArg;
	if (!gk_tramp_sp || (here <= gSysTop && here > gSysTop - GOSYM_KSTACK_KB * 1024))
		return aFn(aArg);                    // already on the supervisor stack (or before GoThread set it up)
	return gk_call_on_stack(aFn, aArg);
	}

struct TMemArgs { TUint iAddr; TUint8* iBuf; TInt iLen; };

// Kern::SafeRead wants word-aligned addresses and a multiple of 4 bytes: read the covering words into a buffer.
static TInt SafeReadOnSys(TAny* aArgs)
	{
	TMemArgs* a = (TMemArgs*)aArgs;
	TUint start = a->iAddr & ~3u, end = (a->iAddr + a->iLen + 3) & ~3u;
	TUint8* tmp = (TUint8*)Kern::Alloc(end - start);
	if (!tmp)
		return KErrNoMemory;
	TInt r = Kern::SafeRead((const TAny*)start, tmp, end - start) == NULL ? a->iLen : KErrArgument;
	if (r > 0)
		memcpy(a->iBuf, tmp + (a->iAddr - start), a->iLen);
	Kern::Free(tmp);
	return r;
	}

static TInt RomPatchOnSys(TAny* aArgs)
	{
	TMemArgs* a = (TMemArgs*)aArgs;
	TUint page = Kern::RoundToPageSize(1);
	TUint first = a->iAddr & ~(page - 1), last = (a->iAddr + a->iLen - 1) & ~(page - 1);
	for (TUint p = first; p <= last; p += page)
		{
		TInt r = Epoc::AllocShadowPage(p);
		if (r != KErrNone && r != KErrAlreadyExists)
			return r;
		}
	// At most 32 bytes per CopyToShadowMemory (mmubase.cpp). No FreezeShadowPage: on the ARM1136 (no memory type
	// remapping) CopyToShadowMemory is a plain memcpy to the ROM address, so a frozen (read-only) page faults the kernel
	// at the next patch in it [verified in qembian]. The shadow page stays writable for the kernel only.
	TInt r = KErrNone;
	for (TInt done = 0; done < a->iLen && r == KErrNone; done += 32)
		{
		TInt n = a->iLen - done < 32 ? a->iLen - done : 32;
		r = Epoc::CopyToShadowMemory(a->iAddr + done, (TLinAddr)(a->iBuf + done), n);
		}
	Cache::IMB_Range(a->iAddr, a->iLen);
	return r;
	}

// Kernel RAM (kernel.WriteKernel): read-modify-write of the covering words with Kern::SafeRead/SafeWrite, after
// checking that the old bytes are there (KErrNotFound if not, KErrArgument if the range is not mapped).
struct TWriteArgs { TUint iAddr; const TUint8* iOld; const TUint8* iNew; TInt iLen; };
static TInt SafeWriteOnSys(TAny* aArgs)
	{
	TWriteArgs* a = (TWriteArgs*)aArgs;
	TUint start = a->iAddr & ~3u, end = (a->iAddr + a->iLen + 3) & ~3u, off = a->iAddr - start;
	TUint8* tmp = (TUint8*)Kern::Alloc(end - start);
	if (!tmp)
		return KErrNoMemory;
	TInt r = KErrNone;
	if (Kern::SafeRead((const TAny*)start, tmp, end - start) != NULL)
		r = KErrArgument;
	else if (memcompare(tmp + off, a->iLen, a->iOld, a->iLen) != 0)
		r = KErrNotFound;
	else
		{
		memcpy(tmp + off, a->iNew, a->iLen);
		if (Kern::SafeWrite((TAny*)start, tmp, end - start) != NULL)
			r = KErrArgument;
		}
	Kern::Free(tmp);
	return r;
	}

static TInt RomRestoreOnSys(TAny* aArgs)
	{
	TMemArgs* a = (TMemArgs*)aArgs;
	TUint page = Kern::RoundToPageSize(1);
	TInt r = Epoc::FreeShadowPage(a->iAddr & ~(page - 1));
	Cache::IMB_Range(a->iAddr & ~(page - 1), page);
	return r;
	}

extern "C" {

// Registers the HAL group for Go (kernel.ServeHAL). Go thread only (in a critical section).
int gk_hal(int aGroup)
	{
	return Kern::AddHalEntry(aGroup, HalHandler, NULL);
	}

// The capabilities a caller needs for a function (kernel.Require): aSource 0 channel call or DoControl, 1 HAL,
// 2 DoRequest, 3 opening a channel of logical device aFunction (its index in kdevices); aMask bit per TCapability.
int gk_require(int aSource, int aFunction, unsigned aMask)
	{
	if (aSource < 0 || aSource >= EReqTables || aFunction < 0 || aFunction >= KReqFunctions)
		return KErrArgument;
	NKern::FMWait(&gLock);
	gRequired[aSource][aFunction] = aMask;
	NKern::FMSignal(&gLock);
	return KErrNone;
	}

// Reads kernel-visible memory without faulting (kernel.Read): the number of bytes read, or KErrArgument when part of
// the range is not mapped.
int gk_safe_read(unsigned aAddr, void* aDst, int aLen)
	{
	if (aLen <= 0)
		return KErrArgument;
	TMemArgs a = { aAddr, (TUint8*)aDst, aLen };
	return OnSys(SafeReadOnSys, &a);
	}

// ROM patching through RAM shadow pages (kernel.PatchROM): shadows every page of [aAddr, aAddr+aLen), copies the
// bytes in (32 at a time) and syncs the instruction cache. The change is global (every process sees it)
// and lasts until RestoreROM or a restart.
int gk_rom_patch(unsigned aAddr, const void* aSrc, int aLen)
	{
	if (aLen <= 0)
		return KErrArgument;
	TMemArgs a = { aAddr, (TUint8*)aSrc, aLen };
	return OnSys(RomPatchOnSys, &a);
	}

// Writes kernel RAM (not ROM: kernel.PatchROM) where the old bytes are (kernel.WriteKernel).
int gk_kernel_write(unsigned aAddr, const void* aOld, const void* aNew, int aLen)
	{
	if (aLen <= 0)
		return KErrArgument;
	TWriteArgs a = { aAddr, (const TUint8*)aOld, (const TUint8*)aNew, aLen };
	return OnSys(SafeWriteOnSys, &a);
	}

// The XIP ROM's address range (kernel.ROM) and the super page's address (kernel.SuperPage).
void gk_rom_range(unsigned* aBase, unsigned* aSize)
	{
	const TRomHeader& h = Epoc::RomHeader();
	*aBase = h.iRomBase;
	*aSize = h.iRomSize;
	}

unsigned gk_superpage(void) { return (unsigned)&Kern::SuperPage(); }

// Gives the ROM page back (drops the shadow page with every patch in it).
int gk_rom_restore(unsigned aAddr)
	{
	TMemArgs a = { aAddr, NULL, 0 };
	return OnSys(RomRestoreOnSys, &a);
	}

} // extern "C"


// ---- kernel objects by name (kernel.OpenObject, ObjectFullName, SetObjectName): only exported functions, which
// take the container's mutex (DObjectCon::OpenByFullName) and the object's lock (DObject::SetName) themselves ----
extern "C" {

// Opens the object of container aType (TObjectType, EThread..ECondVar: the containers 9.4 has) whose full name
// matches aName (case-insensitive; DObjectCon::OpenByFullName). *aObj gets an opened reference (kernel.Release).
int gk_obj_open(int aType, const void* aName, int aLen, unsigned* aObj)
	{
	*aObj = 0;
	if (aType < 0 || aType > ECondVar || aLen <= 0 || aLen > KMaxFullName)
		return KErrArgument;
	TPtrC8 name((const TUint8*)aName, aLen);
	DObject* o = NULL;
	TInt r = Kern::Containers()[aType]->OpenByFullName(o, name);
	*aObj = (unsigned)o;
	return r;
	}

// The object's full name (DObject::FullName), at most aMax bytes: the length.
int gk_obj_name(unsigned aObj, void* aBuf, int aMax)
	{
	if (!aObj)
		return KErrArgument;
	TBuf8<KMaxFullName> n;
	((DObject*)aObj)->FullName(n);
	TInt len = n.Length() < aMax ? n.Length() : aMax;
	memcpy(aBuf, n.Ptr(), len);
	return len;
	}

// Renames the object (DObject::SetName; the name is checked with Kern::ValidateName). Names need not be unique to
// the kernel: a lookup by name finds the first match, so free a name before another object takes it.
int gk_obj_set_name(unsigned aObj, const void* aName, int aLen)
	{
	if (!aObj || aLen <= 0 || aLen > KMaxKernelName)
		return KErrArgument;
	TPtrC8 name((const TUint8*)aName, aLen);
	return ((DObject*)aObj)->SetName(&name);
	}

} // extern "C"

// ---- Publish and Subscribe from the kernel side (kernel.DeleteProperty): RPropertyRef, the kernel's own API ----
extern "C" {

// Deletes property aCategory/aKey without the owner check (RPropertyRef::Delete(NULL)): a process that defined a
// property and died leaves it defined, and a new instance of that process then fails to define it again.
int gk_prop_delete(unsigned aCategory, unsigned aKey)
	{
	RPropertyRef p;
	TInt r = p.Open(TUid::Uid(aCategory), aKey);
	if (r != KErrNone)
		return r;
	r = p.Delete(NULL);
	p.Close();
	return r;
	}

} // extern "C"
// ---- logical channels (gosym.toml kchannel = "logical"; go/symbian/kernel ServeChannels) ----
// A channel follows DLogicalChannel's message model, with the Go thread in the place of the driver's DFC thread:
// DGoLogicalChannel::Request turns each DoControl, DoRequest and DoCancel into a message whose id is
// TThreadMessage::iValue (>= 0 DoControl, < 0 DoRequest ~reqNo, KMaxTInt DoCancel, ECloseMsg) and whose arguments are
// TThreadMessage::iArg (DoRequest: the TRequestStatus*, then a1 and a2 read from the client with kumemget32, as
// DLogicalChannel::Request does). The client thread waits in a critical section until Go completes the message.
// Go reads and writes the client's memory from its own thread with Kern::ThreadRawRead/Write and
// Kern::ThreadDesRead/Write (the client's address space, user permissions only), and completes asynchronous
// requests with the 9.4 Kern::RequestComplete(DThread*, TRequestStatus*&, TInt) (TClientRequest is Symbian^3 only).

// An asynchronous request that Go took (gk_lreq_take): the client's DThread stays open until Go completes it.
struct TGoClientReq
	{
	TGoClientReq* iNext;
	TUint32 iChannel;
	DThread* iClient;
	TRequestStatus* iStatus;
	};
static TGoClientReq* gClientReqs;   // under gLock

struct TCompleteArgs { DThread* iThread; TRequestStatus* iStatus; TInt iReason; };
static TInt CompleteOnSys(TAny* aArgs)
	{
	TCompleteArgs* c = (TCompleteArgs*)aArgs;
	Kern::RequestComplete(c->iThread, c->iStatus, c->iReason);   // nothing happens when the thread is dead
	return KErrNone;
	}

// Completes and frees a taken request that is already out of gClientReqs. Go thread (or the Go program's end).
static void CompleteClientReq(TGoClientReq* aReq, TInt aReason)
	{
	TCompleteArgs c = { aReq->iClient, aReq->iStatus, aReason };
	OnSys(CompleteOnSys, &c);
	aReq->iClient->Close(NULL);
	Kern::Free(aReq);
	}

// The Go program ended: every taken request gets aReason.
static void FailClientReqs(TInt aReason)
	{
	for (;;)
		{
		NKern::FMWait(&gLock);
		TGoClientReq* r = gClientReqs;
		if (r)
			gClientReqs = r->iNext;
		NKern::FMSignal(&gLock);
		if (!r)
			break;
		CompleteClientReq(r, aReason);
		}
	}

// Client memory, from the Go thread: aOp 0 raw read, 1 raw write, 2 descriptor length, 3 descriptor maximum length,
// 4 descriptor read (from aOffset), 5 descriptor write (at aOffset; aMode 0 or KTruncateToMaxLength).
struct TClientMem { DThread* iThread; TInt iOp; TUint32 iAddr; TUint8* iBuf; TInt iLen; TInt iOffset; TInt iMode; };
static TInt ClientMemOnSys(TAny* aArgs)
	{
	TClientMem* m = (TClientMem*)aArgs;
	switch (m->iOp)
		{
		case 0: return Kern::ThreadRawRead(m->iThread, (const TAny*)m->iAddr, m->iBuf, m->iLen);
		case 1: return Kern::ThreadRawWrite(m->iThread, (TAny*)m->iAddr, m->iBuf, m->iLen, m->iThread);
		case 2: return Kern::ThreadGetDesLength(m->iThread, (const TAny*)m->iAddr);
		case 3: return Kern::ThreadGetDesMaxLength(m->iThread, (const TAny*)m->iAddr);
		case 4:
			{
			TPtr8 d(m->iBuf, 0, m->iLen);
			TInt r = Kern::ThreadDesRead(m->iThread, (const TAny*)m->iAddr, d, m->iOffset, KChunkShiftBy0);
			return r < 0 ? r : d.Length();
			}
		case 5:
			{
			TPtrC8 s(m->iBuf, m->iLen);
			return Kern::ThreadDesWrite(m->iThread, (TAny*)m->iAddr, s, m->iOffset, m->iMode, m->iThread);
			}
		}
	return KErrArgument;
	}

extern "C" {

// The channel, device and arguments of a taken logical-channel message (gk_next with ESrcLogical).
void gk_lmsg_info(unsigned aReq, unsigned* aChannel, int* aDevice, unsigned* aArgs)
	{
	TGoReq* r = (TGoReq*)aReq;
	*aChannel = r->iChannel;
	*aDevice = r->iDevice;
	aArgs[0] = r->iArg[0];
	aArgs[1] = r->iArg[1];
	aArgs[2] = r->iArg[2];
	}

// Takes the asynchronous request of a DoRequest message that Go has not completed yet: the client thread is opened
// and stays open until gk_lreq_complete. Returns the request's handle, or 0 (not a DoRequest, or already taken).
unsigned gk_lreq_take(unsigned aReq)
	{
	TGoReq* r = (TGoReq*)aReq;
	if (r->iSource != ESrcLogical || r->iFunction >= 0 || r->iFunction < (TInt)DLogicalChannel::EMinRequestId || r->iTaken)
		return 0;
	TGoClientReq* c = (TGoClientReq*)Kern::Alloc(sizeof(TGoClientReq));
	if (!c)
		return 0;
	// The client waits in the kernel for this message, so its count is not 0 (CheckedOpen's condition).
	NKern::LockSystem();
	r->iClient->CheckedOpen();
	NKern::UnlockSystem();
	c->iChannel = r->iChannel;
	c->iClient = r->iClient;
	c->iStatus = (TRequestStatus*)r->iArg[0];
	r->iTaken = 1;
	NKern::FMWait(&gLock);
	c->iNext = gClientReqs;
	gClientReqs = c;
	NKern::FMSignal(&gLock);
	return (unsigned)c;
	}

// Completes a taken request with aReason (the client's TRequestStatus gets it; its request semaphore is signalled).
// KErrNotFound when the handle is not (or no longer) a taken request.
int gk_lreq_complete(unsigned aHandle, int aReason)
	{
	NKern::FMWait(&gLock);
	TGoClientReq** pp = &gClientReqs;
	while (*pp && *pp != (TGoClientReq*)aHandle)
		pp = &(*pp)->iNext;
	TGoClientReq* c = *pp;
	if (c)
		*pp = c->iNext;
	NKern::FMSignal(&gLock);
	if (!c)
		return KErrNotFound;
	CompleteClientReq(c, aReason);
	return KErrNone;
	}

// The client thread of a message Go has not completed (aKind 0: its client waits) or of a taken request (aKind 1).
// A request's handle is only used while it is in the list: only the Go thread removes entries, and this is the Go
// thread. NULL when there is none.
static DThread* ClientThread(TInt aKind, TUint aHandle)
	{
	if (aKind == 0)
		return aHandle ? ((TGoReq*)aHandle)->iClient : NULL;
	DThread* t = NULL;
	NKern::FMWait(&gLock);
	TGoClientReq* c = gClientReqs;
	while (c && c != (TGoClientReq*)aHandle)
		c = c->iNext;
	if (c)
		t = c->iClient;
	NKern::FMSignal(&gLock);
	return t;
	}

// Client memory (TClientMem above). Returns a byte count or length (>= 0) or an error (KErrBadDescriptor, ...).
int gk_client_mem(int aKind, unsigned aHandle, int aOp, unsigned aAddr, void* aBuf, int aLen, int aOffset, int aMode)
	{
	if (aOp < 0 || aOp > 5 || aLen < 0 || aOffset < 0 || (aMode != 0 && aMode != KTruncateToMaxLength))
		return KErrArgument;
	DThread* t = ClientThread(aKind, aHandle);
	if (!t)
		return KErrNotFound;
	TClientMem m = { t, aOp, aAddr, (TUint8*)aBuf, aLen, aOffset, aMode };
	return OnSys(ClientMemOnSys, &m);
	}

// The client thread's full name ("process[uid]0001::thread"), at most aMax bytes: the length.
int gk_client_name(int aKind, unsigned aHandle, void* aBuf, int aMax)
	{
	DThread* t = ClientThread(aKind, aHandle);
	return t ? gk_obj_name((unsigned)t, aBuf, aMax) : KErrNotFound;
	}

} // extern "C"

// ---- debugging (kernel.Debug*): a run-mode debugger for one user process ----
// An exception of a thread of the attached process (a breakpoint: an undefined instruction that DebugSupport::
// ModifyCode wrote; or any fault) reaches DebugExc through the kernel event handler, in that thread, with no lock held
// (kernel/arm/ckernel.cpp, EEventHwExc). DebugExc parks the thread there and reports a stop to Go. Go reads and
// changes the saved registers (TArmExcInfo) and resumes it: handled (the thread goes on with those registers) or
// passed on (the kernel's normal handling: usually a panic). Other threads of the process keep running.
struct TDbgStop
	{
	TDbgStop* iNext;
	TInt iState;             // 0 new, 1 reported to Go
	TArmExcInfo* iInfo;
	TInt iPass;
	NFastSemaphore iGo;
	};
static DProcess* gDbgProcess;        // attached process (an opened reference), or NULL
static DThread* gDbgThread;          // a thread of it (an opened reference): the address space for memory and code
static TDbgStop* gStops;             // under gLock
static TBool gCodeModifier;

static void RecordCrash(TArmExcInfo* aInfo);
static volatile TInt gCrashWatch;

static TUint DebugExc(TArmExcInfo* aInfo)
	{
	if (gState != 1)
		return DKernelEventHandler::ERunNext;
	if (!gDbgProcess || &Kern::CurrentProcess() != gDbgProcess)
		{
		if (gCrashWatch)
			RecordCrash(aInfo);          // then the kernel's normal handling (a panic)
		return DKernelEventHandler::ERunNext;
		}
	TDbgStop s;
	s.iNext = NULL;
	s.iState = 0;
	s.iInfo = aInfo;
	s.iPass = 0;
	s.iGo.iCount = 0;
	NKern::FSSetOwner(&s.iGo, NULL);
	NKern::ThreadEnterCS();                  // the thread cannot die while Go holds s (on this stack)
	NKern::FMWait(&gLock);
	TBool queued = EFalse;
	if (gDbgProcess && gState == 1)
		{
		TDbgStop** pp = &gStops;
		while (*pp)
			pp = &(*pp)->iNext;
		*pp = &s;
		queued = ETrue;
		}
	NKern::FMSignal(&gLock);
	if (!queued)
		{
		NKern::ThreadLeaveCS();
		return DKernelEventHandler::ERunNext;
		}
	Kern::SemaphoreSignal(*gGoSem);
	NKern::FSWait(&s.iGo);
	NKern::ThreadLeaveCS();
	return s.iPass ? (TUint)DKernelEventHandler::ERunNext : (TUint)DKernelEventHandler::EExcHandled;
	}

// Takes a stop out of the list and wakes its thread (gLock held by the caller; released here).
static void ResumeStop(TDbgStop* aStop, TInt aPass)
	{
	TDbgStop** pp = &gStops;
	while (*pp && *pp != aStop)
		pp = &(*pp)->iNext;
	if (*pp)
		*pp = aStop->iNext;
	aStop->iPass = aPass;
	NKern::FSSignal(&aStop->iGo, &gLock);    // releases gLock
	}

static TDbgStop* FindStop(TUint aToken)
	{
	for (TDbgStop* s = gStops; s; s = s->iNext)
		if ((TUint)s == aToken)
			return s;
	return NULL;
	}

// The saved registers in gdb's order: r0..r12, sp, lr, pc, cpsr.
static void GetRegs(const TArmExcInfo* a, TUint32* r)
	{
	r[0] = a->iR0; r[1] = a->iR1; r[2] = a->iR2; r[3] = a->iR3; r[4] = a->iR4; r[5] = a->iR5; r[6] = a->iR6;
	r[7] = a->iR7; r[8] = a->iR8; r[9] = a->iR9; r[10] = a->iR10; r[11] = a->iR11; r[12] = a->iR12;
	r[13] = a->iR13; r[14] = a->iR14; r[15] = a->iR15; r[16] = a->iCpsr;
	}

static void SetRegs(TArmExcInfo* a, const TUint32* r)
	{
	a->iR0 = r[0]; a->iR1 = r[1]; a->iR2 = r[2]; a->iR3 = r[3]; a->iR4 = r[4]; a->iR5 = r[5]; a->iR6 = r[6];
	a->iR7 = r[7]; a->iR8 = r[8]; a->iR9 = r[9]; a->iR10 = r[10]; a->iR11 = r[11]; a->iR12 = r[12];
	a->iR13 = r[13]; a->iR14 = r[14]; a->iR15 = r[15];
	// Only the flags and the Thumb bit of the user CPSR may change (not the mode or the interrupt masks).
	a->iCpsr = (a->iCpsr & ~0xf0000020u) | (r[16] & 0xf0000020u);
	}

struct TDbgMem { TUint iAddr; TUint8* iBuf; TInt iLen; TUint iValue; };
static TInt DbgReadOnSys(TAny* aArgs)
	{
	TDbgMem* m = (TDbgMem*)aArgs;
	return Kern::ThreadRawRead(gDbgThread, (const TAny*)m->iAddr, m->iBuf, m->iLen);
	}
static TInt DbgWriteOnSys(TAny* aArgs)
	{
	TDbgMem* m = (TDbgMem*)aArgs;
	return Kern::ThreadRawWrite(gDbgThread, (TAny*)m->iAddr, m->iBuf, m->iLen, NULL);
	}
static TInt DbgBreakOnSys(TAny* aArgs)
	{
	TDbgMem* m = (TDbgMem*)aArgs;
	// Exactly EBreakpointGlobal: the code modifier refuses any other type value (KErrNotSupported) [verified].
	TInt r = DebugSupport::ModifyCode(gDbgThread, m->iAddr, m->iLen, m->iValue, DebugSupport::EBreakpointGlobal);
	if (r > 0)
		Cache::IMB_Range(m->iAddr, m->iLen);
	return r < 0 ? r : KErrNone;
	}
static TInt DbgUnbreakOnSys(TAny* aArgs)
	{
	TDbgMem* m = (TDbgMem*)aArgs;
	TInt r = DebugSupport::RestoreCode(gDbgThread, m->iAddr);
	Cache::IMB_Range(m->iAddr & ~3u, 4);
	return r;
	}

extern "C" {

// Marks function aFunction's leading input words as handles (kernel.HandleArgs): aTypes[i] = 1 + TObjectType.
int gk_handle_args(int aSource, int aFunction, const unsigned char* aTypes, int aCount)
	{
	if (aSource < 0 || aSource > 1 || aFunction < 0 || aFunction >= KReqFunctions || aCount < 0 || aCount > 4)
		return KErrArgument;
	for (TInt i = 0; i < 4; i++)
		gHandleTypes[aSource][aFunction][i] = i < aCount ? aTypes[i] : 0;
	return KErrNone;
	}

// Releases an object from a handle argument (kernel.Release).
void gk_release(unsigned aObject)
	{
	if (aObject)
		((DObject*)aObject)->Close(NULL);
	}

// Attaches to a process (kernel.DebugAttach): takes over the two references.
int gk_dbg_attach(unsigned aThread, unsigned aProcess)
	{
	if (gDbgProcess)
		return KErrInUse;
	if (!gCodeModifier)
		{
		TUint caps = 0;
		TInt r = DebugSupport::InitialiseCodeModifier(caps, 64);
		if (r != KErrNone && r != KErrAlreadyExists)
			return r;
		gCodeModifier = ETrue;
		}
	TInt r = EnsureEventHandler();
	if (r != KErrNone)
		return r;
	NKern::FMWait(&gLock);
	gDbgThread = (DThread*)aThread;
	gDbgProcess = (DProcess*)aProcess;
	NKern::FMSignal(&gLock);
	return KErrNone;
	}

// Detaches: every parked thread goes on (handled, with its registers as they are now); the references are released.
// Breakpoints must be removed before (kernel.DebugUnbreak).
void gk_dbg_detach(void)
	{
	NKern::FMWait(&gLock);
	DProcess* p = gDbgProcess;
	DThread* t = gDbgThread;
	gDbgProcess = NULL;
	gDbgThread = NULL;
	while (gStops)
		{
		ResumeStop(gStops, 0);
		NKern::FMWait(&gLock);
		}
	NKern::FMSignal(&gLock);
	if (t)
		t->Close(NULL);
	if (p)
		p->Close(NULL);
	}

// The next stop not reported yet: its token, registers (17 words) and exception code (0 prefetch abort, 1 data
// abort, 2 undefined instruction) and fault address; or 0.
unsigned gk_dbg_next_stop(unsigned* aRegs, int* aExc, unsigned* aFault)
	{
	NKern::FMWait(&gLock);
	TDbgStop* s = gStops;
	while (s && s->iState != 0)
		s = s->iNext;
	if (s)
		{
		s->iState = 1;
		GetRegs(s->iInfo, (TUint32*)aRegs);
		*aExc = s->iInfo->iExcCode;
		*aFault = s->iInfo->iFaultAddress;
		}
	NKern::FMSignal(&gLock);
	return (unsigned)s;
	}

int gk_dbg_set_regs(unsigned aToken, const unsigned* aRegs)
	{
	NKern::FMWait(&gLock);
	TDbgStop* s = FindStop(aToken);
	if (s)
		SetRegs(s->iInfo, (const TUint32*)aRegs);
	NKern::FMSignal(&gLock);
	return s ? KErrNone : KErrNotFound;
	}

int gk_dbg_resume(unsigned aToken, int aPass)
	{
	NKern::FMWait(&gLock);
	TDbgStop* s = FindStop(aToken);
	if (!s)
		{
		NKern::FMSignal(&gLock);
		return KErrNotFound;
		}
	ResumeStop(s, aPass);
	return KErrNone;
	}

// Memory of the attached process (Kern::ThreadRawRead/Write: KErrBadDescriptor for a bad address).
int gk_dbg_read(unsigned aAddr, void* aDst, int aLen)
	{
	if (!gDbgThread || aLen <= 0)
		return KErrNotReady;
	TDbgMem m = { aAddr, (TUint8*)aDst, aLen, 0 };
	return OnSys(DbgReadOnSys, &m);
	}

int gk_dbg_write(unsigned aAddr, const void* aSrc, int aLen)
	{
	if (!gDbgThread || aLen <= 0)
		return KErrNotReady;
	TDbgMem m = { aAddr, (TUint8*)aSrc, aLen, 0 };
	return OnSys(DbgWriteOnSys, &m);
	}

// A breakpoint: aSize bytes (2 Thumb, 4 ARM) of aValue at aAddr, through the kernel's code modifier (RAM code and
// ROM alike; global: every process that runs this code takes the exception, so set breakpoints only in code that only
// the attached process runs).
int gk_dbg_break(unsigned aAddr, int aSize, unsigned aValue)
	{
	if (!gDbgThread)
		return KErrNotReady;
	TDbgMem m = { aAddr, NULL, aSize, aValue };
	return OnSys(DbgBreakOnSys, &m);
	}

int gk_dbg_unbreak(unsigned aAddr)
	{
	if (!gDbgThread)
		return KErrNotReady;
	TDbgMem m = { aAddr, NULL, 0, 0 };
	return OnSys(DbgUnbreakOnSys, &m);
	}

} // extern "C"

// ---- crash reports (kernel.WatchCrashes): every user-mode exception of every process (but the debugged one) ----
// DebugExc calls RecordCrash in the crashing thread, on its own supervisor stack, before the kernel's normal handling
// (a KERN-EXEC 3 panic). It copies the registers, the thread's full name, the code segment that holds the pc (base and
// size: kernel code segments have no exported name; the Go side names ROM code from the ROM directory), the code
// around the pc and the top of the user stack (Kern::KUSafeRead: with user rights, a bad address ends the copy and
// does not fault). Reports go into a ring of 8; the Go thread is woken.
struct TCrash
	{
	TUint iTicks;
	TInt iExc;
	TUint32 iFault, iFsr;
	TUint32 iRegs[17];
	TUint32 iCodeBase, iCodeSize;    // 0 when the pc is in no code segment
	TUint32 iCodeAt;                 // address of iCode (pc - 8, word aligned)
	TUint32 iCode[4];
	TInt iCodeLen;                   // bytes of iCode read
	TInt iStackLen;                  // bytes of iStack read (from sp)
	TUint32 iStack[64];
	TBuf8<128> iName;
	};
const TInt KCrashRing = 8;
__ASSERT_COMPILE(_FOFF(TCrash, iName) == 376);   // = crashFixed in go/symbian/kernel/crash.go
static TCrash gCrashes[KCrashRing];

// Reads aLen bytes (a multiple of 4) of the current thread's user memory: the number read before a bad address.
static TInt UserRead(TUint32 aAddr, TUint32* aDst, TInt aLen)
	{
	TInt done = 0;
	for (; done < aLen; done += 4)
		if (Kern::KUSafeRead((const TAny*)(aAddr + done), (TUint8*)aDst + done, 4) != NULL)
			break;
	return done;
	}

static void RecordCrash(TArmExcInfo* aInfo)
	{
	TCrash c;
	c.iTicks = NKern::TickCount();
	c.iExc = aInfo->iExcCode;
	c.iFault = aInfo->iFaultAddress;
	c.iFsr = aInfo->iFaultStatus;
	GetRegs(aInfo, c.iRegs);
	Kern::CurrentThread().FullName(c.iName);
	c.iCodeBase = c.iCodeSize = 0;
	NKern::ThreadEnterCS();
	Kern::AccessCode();
	DCodeSeg* seg = Kern::CodeSegFromAddress(c.iRegs[15], &Kern::CurrentProcess());
	if (seg)
		{
		TModuleMemoryInfo mi;
		Kern::CodeSegGetMemoryInfo(*seg, mi, &Kern::CurrentProcess());
		c.iCodeBase = mi.iCodeBase;
		c.iCodeSize = mi.iCodeSize + mi.iConstDataSize;
		}
	Kern::EndAccessCode();
	NKern::ThreadLeaveCS();
	c.iCodeAt = (c.iRegs[15] - 8) & ~3u;
	c.iCodeLen = UserRead(c.iCodeAt, c.iCode, sizeof c.iCode);
	c.iStackLen = UserRead(c.iRegs[13] & ~3u, c.iStack, sizeof c.iStack);
	NKern::FMWait(&gLock);
	if (gCrashCount == KCrashRing)
		gCrashLost++;
	else
		{
		gCrashes[(gCrashHead + gCrashCount) % KCrashRing] = c;
		gCrashCount++;
		}
	NKern::FMSignal(&gLock);
	Kern::SemaphoreSignal(*gGoSem);
	}

extern "C" {

// Starts or stops the crash reports (kernel.WatchCrashes).
int gk_crash_watch(int aOn)
	{
	TInt r = aOn ? EnsureEventHandler() : KErrNone;
	if (r == KErrNone)
		gCrashWatch = aOn;
	return r;
	}

// Takes the oldest report into aOut (the layout of TCrash up to iName, then the name): its size, or 0.
int gk_crash_next(void* aOut, int aMax, unsigned* aLost)
	{
	NKern::FMWait(&gLock);
	if (!gCrashCount)
		{
		NKern::FMSignal(&gLock);
		return 0;
		}
	TCrash& c = gCrashes[gCrashHead];
	TInt fixed = _FOFF(TCrash, iName);
	TInt n = fixed + c.iName.Length();
	if (n > aMax)
		n = aMax;
	memcpy(aOut, &c, fixed < n ? fixed : n);
	if (n > fixed)
		memcpy((TUint8*)aOut + fixed, c.iName.Ptr(), n - fixed);
	*aLost = gCrashLost;
	gCrashHead = (gCrashHead + 1) % KCrashRing;
	gCrashCount--;
	NKern::FMSignal(&gLock);
	return n;
	}

} // extern "C"

// ---- BTrace capture (kernel.Trace*) ----
// TraceHandler is put in front of the kernel's BTrace handler (and chains to it). It runs in any context: thread,
// IDFC, interrupt, inside the scheduler. So it allocates nothing, takes no lock but the interrupt lock, and never
// wakes anyone: Go drains the ring on a timer (kernel.TraceRead). Each record is rebuilt in the format of the kernel's
// trace buffer with a timestamp (NKern::FastCounter) and put whole into a ring of words, or counted as dropped.
static TUint32* gTrRing;             // a power of two words
static TUint32 gTrWords;
static volatile TUint32 gTrHead, gTrTail;   // free-running word counts (head: handler, tail: Go)
static TUint32 gTrRecords, gTrDropped;
static volatile TInt gTrRunning;     // read and written under the interrupt lock
static TUint32 gTrMask;
static TInt gTrOldFilter[32];
static BTrace::THandler gTrOldHandler;
static BTrace::TControlFunction gTrOldControl;
static TBool gTrInstalled;           // our handler is in the chain (it stays once installed: see TraceStop)

static TBool TraceHandler(TUint32 aHeader, TUint32 aHeader2, const TUint32 aContext, const TUint32 a1,
	const TUint32 a2, const TUint32 a3, const TUint32 aExtra, const TUint32 aPc)
	{
	TBool r = gTrOldHandler ? gTrOldHandler(aHeader, aHeader2, aContext, a1, a2, a3, aExtra, aPc) : ETrue;
	TUint category = (aHeader >> (BTrace::ECategoryIndex * 8)) & 0xff;
	if (!gTrRunning || category >= 32 || !(gTrMask & (1u << category)))
		return r;
	TUint32 rec[72];
	aHeader += 4;                                                   // size + the timestamp word
	aHeader |= (TUint32)BTrace::ETimestampPresent << (BTrace::EFlagsIndex * 8);
	TInt words = ((aHeader & 0xff) + 3) >> 2;
	if (words > 64)
		{
		words = 64;
		aHeader = (aHeader & ~0xffu) | (64 * 4);
		aHeader |= (TUint32)BTrace::ERecordTruncated << (BTrace::EFlagsIndex * 8);
		}
	TUint flags = (aHeader >> (BTrace::EFlagsIndex * 8)) & 0xff;
	TInt n = 0;
	rec[n++] = aHeader;
	if (flags & BTrace::EHeader2Present)
		rec[n++] = aHeader2;
	TInt stamp = n++;
	if (flags & BTrace::EContextIdPresent)
		rec[n++] = aContext;
	if (flags & BTrace::EPcPresent)
		rec[n++] = aPc;
	if (flags & BTrace::EExtraPresent)
		rec[n++] = aExtra;
	// The data: a1, a2, then either a3 itself (exactly one word left) or the words a3 points to.
	if (n < words)
		rec[n++] = a1;
	if (n < words)
		rec[n++] = a2;
	if (n == words - 1)
		rec[n++] = a3;
	else
		for (const TUint32* p = (const TUint32*)a3; n < words; )
			rec[n++] = *p++;
	TInt irq = NKern::DisableAllInterrupts();
	if (gTrRunning)
		{
		rec[stamp] = NKern::FastCounter();          // under the lock: records in the ring are in time order
		if (gTrWords - (gTrHead - gTrTail) < (TUint32)n)
			gTrDropped++;
		else
			{
			for (TInt i = 0; i < n; i++)
				gTrRing[(gTrHead + i) & (gTrWords - 1)] = rec[i];
			gTrHead += n;
			gTrRecords++;
			}
		}
	NKern::RestoreInterrupts(irq);
	return r;
	}

extern "C" {

// Starts a capture of the categories in aMask with a ring of aRingWords (a power of two, 1K..1M words). Go thread.
int gk_trace_start(unsigned aMask, int aRingWords)
	{
	if (gTrRunning)
		return KErrInUse;
	if (!aMask || aRingWords < 1024 || aRingWords > (1 << 20) || (aRingWords & (aRingWords - 1)))
		return KErrArgument;
	Kern::Free(gTrRing);                  // the ring of the last capture (kept for its last reads)
	gTrRing = (TUint32*)Kern::Alloc(aRingWords * 4);
	if (!gTrRing)
		return KErrNoMemory;
	gTrWords = aRingWords;
	gTrHead = gTrTail = gTrRecords = gTrDropped = 0;
	gTrMask = aMask;
	if (!gTrInstalled)
		{
		// SetHandlers sets both the handler and the control function: install ours, then put the old control back.
		BTrace::THandler h;
		BTrace::TControlFunction c;
		BTrace::SetHandlers(&TraceHandler, NULL, gTrOldHandler, gTrOldControl);
		BTrace::SetHandlers(&TraceHandler, gTrOldControl, h, c);
		gTrInstalled = ETrue;
		}
	TInt irq = NKern::DisableAllInterrupts();
	gTrRunning = 1;
	NKern::RestoreInterrupts(irq);
	for (TUint cat = 0; cat < 32; cat++)
		gTrOldFilter[cat] = (aMask & (1u << cat)) ? BTrace::SetFilter(cat, 1) : KErrNotSupported;
	for (TUint cat = 0; cat < 32; cat++)   // the state now: names of threads and processes, ...
		if (aMask & (1u << cat))
			BTrace::Prime(cat);
	return KErrNone;
	}

// Copies whole records from the ring into aDst (at most aMax words): the number of words. Go thread.
int gk_trace_read(unsigned* aDst, int aMax)
	{
	if (!gTrRing)
		return 0;
	TUint32 head;
	TInt irq = NKern::DisableAllInterrupts();
	head = gTrHead;
	NKern::RestoreInterrupts(irq);
	TUint32 tail = gTrTail, mask = gTrWords - 1;
	TInt n = 0;
	while (tail != head)
		{
		TUint32 w = (((gTrRing[tail & mask] & 0xff) + 3) >> 2);
		if (!w)
			w = 1;
		if (n + (TInt)w > aMax)
			break;
		for (TUint32 i = 0; i < w; i++)
			aDst[n + i] = gTrRing[(tail + i) & mask];
		n += w;
		tail += w;
		}
	irq = NKern::DisableAllInterrupts();
	gTrTail = tail;
	NKern::RestoreInterrupts(irq);
	return n;
	}

// Stops the capture: the categories' filters as they were, no more records. Our handler stays in the chain (another
// handler may have been put in front of it since, and chains to it); stopped, it only passes records on.
void gk_trace_stop(void)
	{
	if (!gTrRunning)
		return;
	for (TUint cat = 0; cat < 32; cat++)
		if ((gTrMask & (1u << cat)) && gTrOldFilter[cat] >= 0)
			BTrace::SetFilter(cat, gTrOldFilter[cat]);
	TInt irq = NKern::DisableAllInterrupts();
	gTrRunning = 0;
	NKern::RestoreInterrupts(irq);
	}

// Records put, records dropped (ring full), words waiting, fast counter frequency.
void gk_trace_status(unsigned* aRecords, unsigned* aDropped, unsigned* aQueued, unsigned* aHz)
	{
	TInt irq = NKern::DisableAllInterrupts();
	*aRecords = gTrRecords;
	*aDropped = gTrDropped;
	*aQueued = gTrHead - gTrTail;
	NKern::RestoreInterrupts(irq);
	*aHz = NKern::FastCounterFrequency();
	}

} // extern "C"

// ---- sampling profiler (kernel.Profile*) ----
// As Symbian's own sampler (kerneltest/e32utils/profiler): an NTimer with an ISR callback fires every period; the
// variant's IRQ entry has pushed r0-r3, r12 and the interrupted pc on the IRQ stack (the layout __ArmVectorIrq
// expects), so the interrupted pc is the word below the IRQ stack's top, and spsr_irq is the interrupted cpsr. The
// callback puts (pc, cpsr, NThread*) into a ring of words; Go drains it. NTimer's layout (iPtr 8, iFunction 12,
// iTriggerTime 16, iCompleteInDfc 20, iState 21) is the same in Nokia's 9.4 ekern (its OneShot, 2026-12-16).
static TUint32* gPfRing;             // 3 words per sample; a power of two samples
static TUint32 gPfSamples;           // ring size in samples
static volatile TUint32 gPfHead, gPfTail;   // free-running sample counts
static TUint32 gPfTaken, gPfDropped;
static volatile TInt gPfRunning;
static TInt gPfPeriod;
static const TUint32* gPfIrqTop;
static TUint32 gPfTimerMem[(sizeof(NTimer) + 3) / 4];   // no global constructor: set up in gk_prof_start

// sp_irq, read in thread context (the IRQ stack is empty then): the top of the IRQ stack.
static TUint32 IrqStackTop()
	{
	TUint32 sp;
	asm volatile("mrs r1, cpsr\n\tbic r2, r1, #0x1f\n\torr r2, r2, #0xd2\n\tmsr cpsr_c, r2\n\tmov %0, sp\n\tmsr cpsr_c, r1"
		: "=r"(sp) : : "r1", "r2", "memory");
	return sp;
	}

static void PfTick(TAny*)
	{
	if (!gPfRunning)
		return;
	((NTimer*)gPfTimerMem)->Again(gPfPeriod);
	TUint32 spsr;
	asm volatile("mrs %0, spsr" : "=r"(spsr));
	TUint32 pc = gPfIrqTop[-1];
	NThread* t = NKern::CurrentThread();
	if (gPfSamples - (gPfHead - gPfTail) == 0)
		{
		gPfDropped++;
		return;
		}
	TUint32* p = gPfRing + 3 * (gPfHead & (gPfSamples - 1));
	p[0] = pc;
	p[1] = spsr;
	p[2] = (TUint32)t;
	gPfHead++;
	gPfTaken++;
	}

extern "C" {

// Starts sampling every aPeriod nanokernel ticks into a ring of aRingSamples (a power of two, 256..262144). Go thread.
int gk_prof_start(int aPeriod, int aRingSamples)
	{
	if (gPfRunning)
		return KErrInUse;
	if (aPeriod < 1 || aRingSamples < 256 || aRingSamples > (1 << 18) || (aRingSamples & (aRingSamples - 1)))
		return KErrArgument;
	Kern::Free(gPfRing);
	gPfRing = (TUint32*)Kern::Alloc(aRingSamples * 12);
	if (!gPfRing)
		return KErrNoMemory;
	gPfSamples = aRingSamples;
	gPfHead = gPfTail = gPfTaken = gPfDropped = 0;
	gPfPeriod = aPeriod;
	gPfIrqTop = (const TUint32*)IrqStackTop();
	memclr(gPfTimerMem, sizeof(gPfTimerMem));
	NTimer* t = (NTimer*)gPfTimerMem;
	t->iFunction = PfTick;
	t->iPtr = NULL;
	gPfRunning = 1;
	TInt r = t->OneShot(aPeriod);
	if (r != KErrNone)
		gPfRunning = 0;
	return r;
	}

// Copies whole samples (3 words each) into aDst (at most aMax words): the number of words. Go thread.
int gk_prof_read(unsigned* aDst, int aMax)
	{
	if (!gPfRing)
		return 0;
	TInt irq = NKern::DisableAllInterrupts();
	TUint32 head = gPfHead;
	NKern::RestoreInterrupts(irq);
	TUint32 tail = gPfTail;
	TInt n = 0;
	while (tail != head && n + 3 <= aMax)
		{
		const TUint32* p = gPfRing + 3 * (tail & (gPfSamples - 1));
		aDst[n] = p[0];
		aDst[n + 1] = p[1];
		aDst[n + 2] = p[2];
		n += 3;
		tail++;
		}
	irq = NKern::DisableAllInterrupts();
	gPfTail = tail;
	NKern::RestoreInterrupts(irq);
	return n;
	}

// Stops sampling (the samples still in the ring can be read).
void gk_prof_stop(void)
	{
	TInt irq = NKern::DisableAllInterrupts();
	TBool was = gPfRunning;
	gPfRunning = 0;
	NKern::RestoreInterrupts(irq);
	if (was)
		((NTimer*)gPfTimerMem)->Cancel();
	}

// Samples taken, samples dropped (ring full), the nanokernel tick in microseconds.
void gk_prof_status(unsigned* aTaken, unsigned* aDropped, unsigned* aTickUs)
	{
	TInt irq = NKern::DisableAllInterrupts();
	*aTaken = gPfTaken;
	*aDropped = gPfDropped;
	NKern::RestoreInterrupts(irq);
	*aTickUs = NKern::TickPeriod();
	}

} // extern "C"

// ---- the channels ----
// kchannel = "calls" (default): DGoKernChannel, the RGoKern contract (gokern.h). kchannel = "logical": DGoLogicalChannel,
// DLogicalChannel's messages for the Go program (kernel.ServeChannels).
class DGoKernChannel : public DLogicalChannelBase
	{
public:
	virtual TInt DoCreate(TInt aUnit, const TDesC8* anInfo, const TVersion& aVer);
	virtual TInt Request(TInt aFunction, TAny* a1, TAny* a2);
	};

TInt DGoKernChannel::DoCreate(TInt, const TDesC8*, const TVersion& aVer)
	{
	if (!Kern::QueryVersionSupported(TVersion(KGoKernMajor, KGoKernMinor, KGoKernBuild), aVer))
		return KErrNotSupported;
	return KErrNone;
	}

TInt DGoKernChannel::Request(TInt aFunction, TAny* a1, TAny* a2)
	{
	if (aFunction < 0 || aFunction == KMaxTInt)
		return KErrNotSupported;           // DoRequest, DoCancel
	return CallGo(aFunction, a1, a2, 0);
	}

#ifdef GOSYM_KLOGICAL
// The message id of DoCreate. Not a Symbian value: DLogicalChannel creates channels without a message. It is below
// DLogicalChannel::EMinRequestId, so no DoRequest has it, and it is not ECloseMsg.
const TInt KGoCreateMsg = (TInt)0x80000001;
const TInt KGoMaxInfo = 4096;                // the largest anInfo of DoCreate that Go gets
#define KLogicalVersion TVersion(GOSYM_KVERSION_MAJOR, GOSYM_KVERSION_MINOR, GOSYM_KVERSION_BUILD)   // no global constructors
static TUint32 gNextChannelId;
static TBool gExtrasDone;                    // the factories after the first are installed

class DGoLogicalChannel : public DLogicalChannelBase
	{
public:
	DGoLogicalChannel(TInt aDevice) : iDevice(aDevice), iId(0), iCreated(EFalse) {}
	virtual ~DGoLogicalChannel();
	virtual TInt DoCreate(TInt aUnit, const TDesC8* anInfo, const TVersion& aVer);
	virtual TInt Request(TInt aReqNo, TAny* a1, TAny* a2);
private:
	TInt Send(TInt aId, TUint32 aArg0, TUint32 aArg1, TUint32 aArg2, TUint32 aCaps, TUint8* aIn, TInt aInLen,
		TInt* aTaken = NULL);
	TInt iDevice;
	TUint32 iId;
	TBool iCreated;
	};

// Sends one message to the Go program and waits for its completion. Client thread.
TInt DGoLogicalChannel::Send(TInt aId, TUint32 aArg0, TUint32 aArg1, TUint32 aArg2, TUint32 aCaps, TUint8* aIn,
	TInt aInLen, TInt* aTaken)
	{
	TGoReq req;
	memclr(&req, sizeof req);
	req.iFunction = aId;
	req.iSource = ESrcLogical;
	req.iCaps = aCaps;
	req.iIn = aIn;
	req.iInLen = aInLen;
	req.iChannel = iId;
	req.iDevice = iDevice;
	req.iArg[0] = aArg0;
	req.iArg[1] = aArg1;
	req.iArg[2] = aArg2;
	req.iClient = &Kern::CurrentThread();
	NKern::ThreadEnterCS();
	QueueAndWait(req);
	NKern::ThreadLeaveCS();
	if (aTaken)
		*aTaken = req.iTaken;
	return req.iResult;
	}

// In the client thread, in a critical section (ExecHandler::ChannelCreate). The version is checked here, as in
// most drivers' DoCreate; Go gets unit, info and version in the create message and decides.
TInt DGoLogicalChannel::DoCreate(TInt aUnit, const TDesC8* anInfo, const TVersion& aVer)
	{
	if (!Kern::QueryVersionSupported(KLogicalVersion, aVer))
		return KErrNotSupported;
	TInt r = WaitForConsumer(ESrcLogical);
	if (r != KErrNone)
		return r;
	TUint32 openCaps = iDevice < KReqFunctions ? gRequired[EReqOpen][iDevice] : 0;   // per device (kernel.RequireOpenDevice)
	r = CheckCaps(openCaps);
	if (r != KErrNone)
		return r;
	DThread* me = &Kern::CurrentThread();
	TUint8* info = NULL;
	TInt infoLen = 0;
	if (anInfo)
		{
		infoLen = Kern::ThreadGetDesLength(me, anInfo);
		if (infoLen < 0)
			return infoLen;
		if (infoLen > KGoMaxInfo)
			return KErrTooBig;
		info = (TUint8*)Kern::Alloc(infoLen + 1);
		if (!info)
			return KErrNoMemory;
		TPtr8 d(info, infoLen);
		r = Kern::ThreadDesRead(me, anInfo, d, 0, KChunkShiftBy0);
		if (r != KErrNone)
			{
			Kern::Free(info);
			return r;
			}
		}
	NKern::FMWait(&gLock);
	iId = ++gNextChannelId;
	NKern::FMSignal(&gLock);
	TUint32 ver = ((TUint32)aVer.iMajor << 24) | ((TUint32)aVer.iMinor << 16) | (TUint16)aVer.iBuild;
	r = Send(KGoCreateMsg, aUnit, ver, 0, openCaps, info, infoLen);
	Kern::Free(info);
	iCreated = (r == KErrNone);
	return r;
	}

// DLogicalChannel::Request's contract, in the client thread (not in a critical section).
TInt DGoLogicalChannel::Request(TInt aReqNo, TAny* a1, TAny* a2)
	{
	if (aReqNo < (TInt)DLogicalChannel::EMinRequestId)
		Kern::PanicCurrentThread(_L8("KERN-EXEC"), 10);   // ERequestNoInvalid, as DLogicalChannel::Request
	if (!iCreated)
		return KErrNotReady;
	if (aReqNo == KMaxTInt)                         // DoCancel(mask)
		return Send(KMaxTInt, (TUint32)a1, 0, 0, 0, NULL, 0);
	if (aReqNo >= 0)                                // DoControl(fn, a1, a2)
		{
		TUint32 caps = aReqNo < KReqFunctions ? gRequired[EReqControl][aReqNo] : 0;
		TInt r = CheckCaps(caps);
		return r != KErrNone ? r : Send(aReqNo, (TUint32)a1, (TUint32)a2, 0, caps, NULL, 0);
		}
	// DoRequest(~aReqNo, status, a1, a2): a1 is the TRequestStatus*, a2 points at the client's two arguments.
	TAny* args[2];
	kumemget32(args, a2, sizeof args);              // a bad pointer panics the client, as in DLogicalChannel
	TRequestStatus* status = (TRequestStatus*)a1;
	TInt reqNo = ~aReqNo;
	TUint32 caps = reqNo < KReqFunctions ? gRequired[EReqRequest][reqNo] : 0;
	TInt r = CheckCaps(caps);
	TInt taken = 0;
	if (r == KErrNone)
		r = Send(aReqNo, (TUint32)status, (TUint32)args[0], (TUint32)args[1], caps, NULL, 0, &taken);
	// Go did not take the request (it failed it, or the Go program has ended): complete it here, as a driver's
	// HandleMsg does with Kern::RequestComplete when its DoRequest fails.
	if (!taken)
		{
		NKern::ThreadEnterCS();
		Kern::RequestComplete(&Kern::CurrentThread(), status, r == KErrNone ? KErrNotSupported : r);
		NKern::ThreadLeaveCS();
		}
	return KErrNone;
	}

// In the closing thread, in a critical section (DObject::Close). The Go program gets ECloseMsg and cancels what the
// channel has outstanding, as a DLogicalChannel driver does when its DFC thread gets ECloseMsg.
DGoLogicalChannel::~DGoLogicalChannel()
	{
	if (iCreated)
		Send(DLogicalChannel::ECloseMsg, 0, 0, 0, 0, NULL, 0);
	}
#endif

// ---- the logical device(s) ----
// kchannel = "logical": one factory per name in kdevices; the first is the one the loader installs, the others are
// installed by it (Kern::InstallLogicalDevice). Version, units and info from gosym.toml (kversion, kunits, kinfo).
#ifdef GOSYM_KLOGICAL
static const char* const KDeviceNames[] = { GOSYM_KDEVICES };
const TInt KDeviceCount = sizeof(KDeviceNames) / sizeof(KDeviceNames[0]);
#endif

class DGoKernFactory : public DLogicalDevice
	{
public:
	DGoKernFactory(TInt aIndex);
	virtual TInt Install();
	virtual void GetCaps(TDes8& aDes) const;
	virtual TInt Create(DLogicalChannelBase*& aChannel);
private:
	TInt iIndex;
	};

DGoKernFactory::DGoKernFactory(TInt aIndex) : iIndex(aIndex)
	{
#ifdef GOSYM_KLOGICAL
	iVersion = KLogicalVersion;
	iParseMask = (GOSYM_KUNITS ? KDeviceAllowUnit : 0) | (GOSYM_KINFO ? KDeviceAllowInfo : 0);
	iUnitsMask = GOSYM_KUNITS;
#else
	iVersion = TVersion(KGoKernMajor, KGoKernMinor, KGoKernBuild);
	iParseMask = 0;
#endif
	}

TInt DGoKernFactory::Install()
	{
	if (gState == 0 && !gGoThread)
		{
		TInt r = StartGo();
		if (r != KErrNone)
			return r;
		}
#ifdef GOSYM_KLOGICAL
	TPtrC8 name((const TUint8*)KDeviceNames[iIndex], strlen(KDeviceNames[iIndex]));
	TInt r = SetName(&name);
#else
	TInt r = SetName(&KDrvName);
#endif
	if (r == KErrNone)
		{
		// Never destroyed: User::FreeLogicalDevice must not unload code that the Go thread runs. CheckedOpen, not
		// Open: Open is inline with __e32_atomic_* calls, which Nokia's 9.4 kernel does not export.
		NKern::LockSystem();             // CheckedOpen's precondition
		CheckedOpen();
		NKern::UnlockSystem();
		}
#ifdef GOSYM_KLOGICAL
	// The first factory installs the others, once (a second load of the driver fails at the first name anyway).

	if (r == KErrNone && iIndex == 0 && !gExtrasDone)
		{
		gExtrasDone = ETrue;
		for (TInt i = 1; i < KDeviceCount; i++)
			{
			DGoKernFactory* f = new DGoKernFactory(i);
			TInt e = f ? Kern::InstallLogicalDevice(f) : KErrNoMemory;
			if (e != KErrNone)
				Logf("logical device %d not installed: %d", i, e);   // f stays (opened in its Install)
			}
		}
#endif
	return r;
	}

void DGoKernFactory::GetCaps(TDes8&) const {}

TInt DGoKernFactory::Create(DLogicalChannelBase*& aChannel)
	{
#ifdef GOSYM_KLOGICAL
	aChannel = new DGoLogicalChannel(iIndex);
#else
	aChannel = new DGoKernChannel;
#endif
	return aChannel ? KErrNone : KErrNoMemory;
	}

#ifdef GOSYM_KEXT
// kind = "kext": a kernel extension in the ROM's extension chain (also an LDD for its clients). The kernel calls this
// at boot in the supervisor thread, in extension order; Go starts then. It never fails the boot.
DECLARE_STANDARD_EXTENSION()
	{
	NKern::ThreadEnterCS();
	TInt r = StartGo();
	NKern::ThreadLeaveCS();
	Logf("extension started at tick %d: %d", NKern::TickCount(), r);
	return KErrNone;
	}

DECLARE_EXTENSION_LDD()
	{
	return new DGoKernFactory(0);
	}
#else
DECLARE_STANDARD_LDD()
	{
	return new DGoKernFactory(0);
	}
#endif
