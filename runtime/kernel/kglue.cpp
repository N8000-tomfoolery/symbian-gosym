// gosym kernel drivers: the kernel side of a Go program built as a logical device driver (gosym.toml kind = "ldd").
//
// TinyGo compiles the Go program exactly as for the native backend (linux/arm, GOARM=5, soft float, tasks
// scheduler, gosym's patched runtime). This file replaces native.c and Open C: it gives TinyGo's runtime its few
// libc functions and Linux system calls on top of the Symbian kernel API (Kern::, NKern::), and it is the LDD:
//
//   client thread                          kernel                                   Go thread "<name>-go"
//   RGoKern::Call ---- DoControl ---->  DGoKernChannel::Request (client context)
//                                        copy input, queue TGoReq, signal ----->  gs_idle_wait wakes
//                                        wait on the request's fast semaphore      kernel.Next() takes it,
//                                                                <---- signal ---- kernel.Request.Reply
//                                        copy output to the client
//
// Rules that keep a Go program from hurting the kernel:
// - Go runs only in its own supervisor thread, created when the driver is installed. Goroutines are TinyGo tasks
//   inside that thread; their stacks are objects in the Go heap. The heap is one block from the kernel heap,
//   allocated once at start (GOSYM_KHEAP_KB).
// - Go never touches user memory: the client's own thread copies input in and output out (Kern::KUDesGet/Put).
// - No Go in interrupts, DFCs or other threads. Other contexts hand work over with a semaphore signal.
// - The Go thread stays in a critical section for its life. A client waits in a critical section too, so it cannot
//   die while the Go thread holds its request.
// - A Go panic or the end of main ends the Go thread (Kern::Exit), never the phone: TinyGo checks nil pointers and
//   bounds itself. Every waiting and later call then returns KErrDied. Faults in C code or unsafe Go code still
//   stop the kernel.
//
// Kernel API used: only exports that Nokia's 9.4 ekern.exe (5800 v60.0.003) has too, checked by ordinal (README
// "Kernel drivers"). No __e32_atomic_* (Symbian^3 only): also not through inline header functions such as DObject::Open.
#include <kernel/kern_priv.h>
#include "gosym-config.h"   // GOSYM_KDRV_NAME ("name"), GOSYM_KHEAP_KB, GOSYM_KPRIORITY (gosym.toml)
#include "gokern.h"

#ifndef GOSYM_KHEAP_KB
#define GOSYM_KHEAP_KB 2048
#endif
#ifndef GOSYM_KSTACK_KB
#define GOSYM_KSTACK_KB 8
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
	TInt iFunction;
	TUint8* iIn;
	TInt iInLen;
	TUint8* iOut;
	TInt iOutMax;
	TInt iOutLen;
	TInt iResult;
	NFastSemaphore iDone;
	};

static NFastMutex gLock;           // protects gReqs and gState
static TGoReq* gReqs;              // all requests not yet completed, oldest first
static DSemaphore* gGoSem;         // signalled for each new request: wakes the Go thread
static volatile TInt gState;       // 0 starting, 1 running, 2 ended
static volatile TInt gExitCode;
static DThread* gGoThread;
static volatile TUint gWakeups;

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
static TUint gEvMask;              // bit per TKernelEvent
static DKernelEventHandler* gEvHandler;

static TUint EventCb(TKernelEvent aEvent, TAny* a1, TAny*, TAny*)
	{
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
	if (gEvHandler || !aMask)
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

// Takes the oldest queued request: returns its handle and fills in its numbers, or returns 0.
unsigned gk_next(int* aFunction, int* aInLen, int* aOutMax)
	{
	NKern::FMWait(&gLock);
	TGoReq* r = gReqs;
	while (r && r->iState != 0)
		r = r->iNext;
	if (r)
		{
		r->iState = 1;
		*aFunction = r->iFunction;
		*aInLen = r->iInLen;
		*aOutMax = r->iOutMax;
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
	while (r && r->iState != 0)
		r = r->iNext;
	TInt events = gEvCount;
	NKern::FMSignal(&gLock);
	return r != NULL || events > 0;   // a new call or a kernel event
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

// The heap: TinyGo asks for 1 GB and halves until it gets a region; one block from the kernel heap, zeroed.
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
		return KErrNotFound;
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

// ---- the logical channel ----
class DGoKernChannel : public DLogicalChannelBase
	{
public:
	virtual ~DGoKernChannel();
	virtual TInt DoCreate(TInt aUnit, const TDesC8* anInfo, const TVersion& aVer);
	virtual TInt Request(TInt aFunction, TAny* a1, TAny* a2);
private:
	TUint8* iBuf;          // input + output of the current call; freed with the channel (also when the client dies)
	TInt iBufSize;
	volatile TInt iBusy;   // one call at a time per channel
	};

DGoKernChannel::~DGoKernChannel()
	{
	Kern::Free(iBuf);
	}

TInt DGoKernChannel::DoCreate(TInt, const TDesC8*, const TVersion& aVer)
	{
	if (!Kern::QueryVersionSupported(TVersion(KGoKernMajor, KGoKernMinor, KGoKernBuild), aVer))
		return KErrNotSupported;
	return KErrNone;
	}

// Runs in the client's thread. Kern::KUDesGet/Put may panic the client on a bad descriptor, so they run outside a
// critical section; the buffer belongs to the channel, so nothing leaks then. The wait for Go runs inside one.
TInt DGoKernChannel::Request(TInt aFunction, TAny* a1, TAny* a2)
	{
	if (aFunction < 0 || aFunction == KMaxTInt)
		return KErrNotSupported;           // DoRequest, DoCancel
	if (gState == 2)
		return KErrDied;
	TInt inLen = 0, inMax = 0, outLen = 0, outMax = 0;
	if (a1)
		{
		Kern::KUDesInfo(*(const TDesC8*)a1, inLen, inMax);
		if (inLen > KGoKernMaxIn)
			return KErrTooBig;
		}
	if (a2)
		{
		Kern::KUDesInfo(*(const TDesC8*)a2, outLen, outMax);
		if (outMax < 0)
			return KErrArgument;           // not a modifiable descriptor
		if (outMax > KGoKernMaxIn)
			outMax = KGoKernMaxIn;
		}
	NKern::FMWait(&gLock);           // not __e32_atomic_*: Nokia's 9.4 kernel does not have them
	TInt busy = iBusy;
	iBusy = 1;
	NKern::FMSignal(&gLock);
	if (busy)
		return KErrInUse;
	TInt need = inLen + outMax + 1;
	if (need > iBufSize)
		{
		NKern::ThreadEnterCS();
		Kern::Free(iBuf);
		iBuf = (TUint8*)Kern::Alloc(need);
		iBufSize = iBuf ? need : 0;
		NKern::ThreadLeaveCS();
		if (!iBuf)
			{
			iBusy = 0;
			return KErrNoMemory;
			}
		}
	if (a1)
		{
		TPtr8 in(iBuf, inLen);
		Kern::KUDesGet(in, *(const TDesC8*)a1);
		}
	TGoReq req;
	req.iNext = NULL;
	req.iState = 0;
	req.iFunction = aFunction;
	req.iIn = iBuf;
	req.iInLen = inLen;
	req.iOut = iBuf + inLen;
	req.iOutMax = outMax;
	req.iOutLen = 0;
	req.iResult = KErrDied;
	req.iDone.iCount = 0;
	NKern::FSSetOwner(&req.iDone, NULL);   // NULL: the current thread
	NKern::ThreadEnterCS();                // the client cannot die while Go holds req (on this stack)
	TBool queued = EFalse;
	NKern::FMWait(&gLock);
	if (gState != 2)
		{
		TGoReq** pp = &gReqs;
		while (*pp)
			pp = &(*pp)->iNext;
		*pp = &req;
		queued = ETrue;
		}
	NKern::FMSignal(&gLock);
	if (queued)
		{
		Kern::SemaphoreSignal(*gGoSem);
		NKern::FSWait(&req.iDone);
		}
	NKern::ThreadLeaveCS();
	TInt result = req.iResult;
	if (a2 && result != KErrDied)
		{
		TPtrC8 out(req.iOut, req.iOutLen);
		Kern::KUDesPut(*(TDes8*)a2, out);
		}
	iBusy = 0;
	return result;
	}

// ---- the logical device ----
class DGoKernFactory : public DLogicalDevice
	{
public:
	DGoKernFactory();
	virtual TInt Install();
	virtual void GetCaps(TDes8& aDes) const;
	virtual TInt Create(DLogicalChannelBase*& aChannel);
	};

DGoKernFactory::DGoKernFactory()
	{
	iVersion = TVersion(KGoKernMajor, KGoKernMinor, KGoKernBuild);
	iParseMask = 0;
	}

TInt DGoKernFactory::Install()
	{
	if (gState == 0 && !gGoThread)
		{
		TInt r = StartGo();
		if (r != KErrNone)
			return r;
		}
	TInt r = SetName(&KDrvName);
	if (r == KErrNone)
		{
		// Never destroyed: User::FreeLogicalDevice must not unload code that the Go thread runs. CheckedOpen, not
		// Open: Open is inline with __e32_atomic_* calls, which Nokia's 9.4 kernel does not export.
		NKern::LockSystem();             // CheckedOpen's precondition
		CheckedOpen();
		NKern::UnlockSystem();
		}
	return r;
	}

void DGoKernFactory::GetCaps(TDes8&) const {}

TInt DGoKernFactory::Create(DLogicalChannelBase*& aChannel)
	{
	aChannel = new DGoKernChannel;
	return aChannel ? KErrNone : KErrNoMemory;
	}

DECLARE_STANDARD_LDD()
	{
	return new DGoKernFactory;
	}
