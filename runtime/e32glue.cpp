// gosym: the Symbian side of a Go program (the gs_* functions of gosym-host.h, and E32Main).
//
// E32Main starts a worker thread: 80 KB stack (the kernel maximum, PP::MaxUserThreadStack; the main thread
// of a symdev EXE has 8 KB) and its own heap of up to GOSYM_HEAP_MB for the wasm linear memory. The worker
// opens a text console (GOSYM_CONSOLE), runs the Go program, and at the end waits for a key unless the
// command line has the token "gosym:nowait" (gosym run passes it). Every output line also goes to RDebug.
#include <e32base.h>
#include <e32cons.h>
#include <e32debug.h>
#include <e32math.h>
#include <e32property.h>
#include <hal.h>
#include <random.h>
#include <utf.h>
#include <string.h>
#include "gosym-config.h"
#include "gosym-host.h"
#ifndef GOSYM_UI
#define GOSYM_UI 0
#endif

static CConsoleBase* gCons = NULL;
static TBool gWait = ETrue;
static TBool gDebugWait = EFalse;
// gosym debug: with "gosym:debugwait" on the command line the worker waits (up to 120 s) until the debugger sets
// this to 1, so that symbols and breakpoints are in place before Go starts.
extern "C" { volatile int gosym_debug_go = 0; }
const TUint KGosymDebugKey = 0xD0;
// A UI build started with "gosym:background" runs Go without its window (uiglue.cpp E32Main), with the heap of
// background_heap_mb. gs_heap_mb is the worker's heap limit; native.c caps the Go heap at a quarter of it.
extern "C" {
int gs_background = 0;
int gs_heap_mb = GOSYM_HEAP_MB;
#ifndef GOSYM_GC_PERCENT
#define GOSYM_GC_PERCENT 0
#endif
int gs_gc_percent = GOSYM_GC_PERCENT;   // runtime/heap_gosym.go gosymGrowAfterGC (gosym.toml gc_percent)
int gs_ui_background(void) { return gs_background; }
}

// ---- arguments: argv[0] = GOSYM_NAME, the rest from the process command line (spaces, "quotes") ----
const TInt KMaxArgs = 32;
static char* gArgv[KMaxArgs];
static TInt gArgc = 1;

static void ParseArgs() {
  gArgv[0] = (char*)GOSYM_NAME;
  TInt len = User::CommandLineLength();
  if (len <= 0) return;
  HBufC* cl = HBufC::New(len);
  char* buf = (char*)User::Alloc(len * 3 + 1);
  if (!cl || !buf) { delete cl; User::Free(buf); return; }
  TPtr clp = cl->Des();
  User::CommandLine(clp);
  TPtr8 u((TUint8*)buf, len * 3);
  CnvUtfConverter::ConvertFromUnicodeToUtf8(u, *cl);
  delete cl;
  buf[u.Length()] = 0;
  char* p = buf;
  while (*p && gArgc < KMaxArgs) {
    while (*p == ' ') p++;
    if (!*p) break;
    char* start; char* end;
    if (*p == '"') { start = ++p; while (*p && *p != '"') p++; }
    else { start = p; while (*p && *p != ' ') p++; }
    end = p;
    if (*p) p++;
    *end = 0;
    if (strcmp(start, "gosym:nowait") == 0) gWait = EFalse;
    else if (strcmp(start, "gosym:debugwait") == 0) gDebugWait = ETrue;
    else if (strcmp(start, "gosym:background") == 0) gs_background = 1;
    else gArgv[gArgc++] = start;
  }
}
extern "C" int gs_argc(void) { return gArgc; }
extern "C" const char* gs_argv(int i) { return (i >= 0 && i < gArgc) ? gArgv[i] : ""; }

// ---- output: line buffers for stdout/stderr, to the console and RDebug ----
struct TLine { TUint8 iBuf[256]; TInt iLen; };
static TLine gLine[3];

static void Emit(TInt aFd, const TUint8* aP, TInt aN, TBool aNewline) {
  HBufC* w = HBufC::New(aN + 1);
  if (!w) return;
  TPtr wp = w->Des();
  if (CnvUtfConverter::ConvertToUnicodeFromUtf8(wp, TPtrC8(aP, aN)) < 0) wp.Copy(TPtrC8(aP, aN));
  for (TInt i = 0; i < wp.Length(); i += 200) {   // RDebug::Print formats into 256 characters
    TPtrC part = wp.Mid(i, Min(200, wp.Length() - i));
    RDebug::Print(_L("gosym %d: %S"), aFd, &part);
  }
  if (aN == 0) RDebug::Print(_L("gosym %d: "), aFd);
  if (gCons) { gCons->Write(wp); if (aNewline) gCons->Write(_L("\n")); }
  delete w;
}
static void Flush(TInt aFd) {
  TLine& l = gLine[aFd];
  if (l.iLen) { Emit(aFd, l.iBuf, l.iLen, EFalse); l.iLen = 0; }
}
extern "C" void gs_out(int fd, const unsigned char* p, unsigned n) {
  if (fd != 1 && fd != 2) return;
  TLine& l = gLine[fd];
  for (unsigned i = 0; i < n; i++) {
    if (p[i] == '\n') { Emit(fd, l.iBuf, l.iLen, ETrue); l.iLen = 0; continue; }
    if (p[i] == '\f') { Flush(fd); if (gCons) gCons->ClearScreen(); continue; }   // form feed: clear the console
    if (l.iLen == (TInt)sizeof l.iBuf) Flush(fd);
    l.iBuf[l.iLen++] = p[i];
  }
}
extern "C" void gs_log(const unsigned char* p, unsigned n) {
  HBufC* w = HBufC::New(n + 1);
  if (!w) return;
  TPtr wp = w->Des();
  if (CnvUtfConverter::ConvertToUnicodeFromUtf8(wp, TPtrC8(p, n)) < 0) wp.Copy(TPtrC8(p, n));
  TPtrC part = wp.Left(200);
  RDebug::Print(_L("gosym log: %S"), &part);
  delete w;
}

// ---- the Go heap (native backend): reserved at start, committed as TinyGo grows it (tinygo-patches.sh patch 9) ----
// A local chunk of the region's size with nothing committed; gs_heap_commit commits from its bottom. Symbian fills
// new pages with its clear byte (0x03, KChunkClearByteDefault), and TinyGo expects zero: the new part is cleared.
static RChunk gGoHeap;
static TUint8* gGoBase = NULL;
static TInt gGoCommitted = 0;
extern "C" void* gs_heap_reserve(unsigned aMax) {
  if (gGoBase || gGoHeap.CreateLocal(0, (TInt)aMax) != KErrNone) return NULL;
  gGoBase = gGoHeap.Base();
  return gGoBase;
}
extern "C" int gs_heap_commit(unsigned aSize) {
  if (!gGoBase || aSize > (unsigned)gGoHeap.MaxSize()) return KErrArgument;
  if ((TInt)aSize <= gGoCommitted) return KErrNone;
  TInt r = gGoHeap.Adjust((TInt)aSize);
  if (r != KErrNone) {
    RDebug::Printf("gosym: Go heap %d KB -> %u KB: %d", gGoCommitted / 1024, aSize / 1024, r);
    return r;
  }
  TInt size = gGoHeap.Size();   // whole pages
  memset(gGoBase + gGoCommitted, 0, size - gGoCommitted);
  gGoCommitted = size;
  return KErrNone;
}

// ---- time ----
extern "C" unsigned long long gs_realtime_ns(void) {
  TTime now; now.UniversalTime();
  TTime epoch(TDateTime(1970, EJanuary, 0, 0, 0, 0, 0));
  return (unsigned long long)now.MicroSecondsFrom(epoch).Int64() * 1000ull;
}
static TInt TickPeriodUs() {
  static TInt period = 0;
  if (!period && (HAL::Get(HAL::ENanoTickPeriod, period) != KErrNone || period <= 0)) period = 1000;
  return period;
}
extern "C" unsigned long long gs_monotonic_ns(void) {
  static TUint32 last = 0, high = 0;   // NTickCount is 32 bits: extend it across wraps
  TUint32 t = User::NTickCount();
  if (t < last) high++;
  last = t;
  return ((((unsigned long long)high) << 32) | t) * (unsigned long long)TickPeriodUs() * 1000ull;
}
extern "C" unsigned gs_ticks_ms(void) { return (unsigned)(gs_monotonic_ns() / 1000000ull); }
// Wakeups: how often the Go thread came back from a kernel wait (a sleep, a wait for a request). Each one takes
// the CPU out of its sleep state: the number per second while idle is what costs battery (metrics "wakeups").
extern "C" { volatile unsigned gs_wakeup_count = 0; }
extern "C" unsigned gs_wakeups(void) { return gs_wakeup_count; }
extern "C" void gs_sleep_ns(unsigned long long ns) {
  unsigned long long us = (ns + 999) / 1000;
  while (us > 0) {
    TInt chunk = us > 1000000000ull ? 1000000000 : (TInt)us;
    User::AfterHighRes(chunk);
    gs_wakeup_count++;
    us -= chunk;
  }
}

// ---- random: TRandom (random.dll, the platform's generator); a time-seeded fallback if it leaves ----
extern "C" void gs_random(unsigned char* p, unsigned n) {
  TPtr8 d(p, n, n);
  TRAPD(err, TRandom::RandomL(d));
  if (err != KErrNone) {
    RDebug::Printf("gosym: TRandom::RandomL %d, weak fallback", err);
    TInt64 seed = User::FastCounter() ^ (TInt64)User::NTickCount() << 20;
    for (unsigned i = 0; i < n; i++) p[i] = (unsigned char)Math::Rand(seed);
  }
}

// ---- the EXE's writable data (.data + .bss), for the native backend's GC ----
extern "C" void gs_data_range(unsigned long* aStart, unsigned long* aEnd) {
  TModuleMemoryInfo info;
  *aStart = *aEnd = 0;
  if (RProcess().GetMemoryInfo(info) != KErrNone) return;
  TUint32 s = info.iInitialisedDataBase, e = s + info.iInitialisedDataSize;
  if (info.iUninitialisedDataSize) {
    if (!info.iInitialisedDataSize) s = info.iUninitialisedDataBase;
    e = info.iUninitialisedDataBase + info.iUninitialisedDataSize;
  }
  *aStart = s; *aEnd = e;
}

// ---- threads ----
TThreadId gGsWorkerId;   // the Go thread: other threads wake it (symrt.cpp, GsWakeWorker)
static TInt Worker(TAny*) {
  gGsWorkerId = RThread().Id();
  CTrapCleanup* tc = CTrapCleanup::New();
  if (!tc) return KErrNoMemory;
  // An active scheduler for libraries that work through active objects (CSecureSocket and ssl.dll): Go never
  // starts it; net.cpp runs ready active objects while it waits for a request (CActiveScheduler::RunIfReady).
  CActiveScheduler* as = new CActiveScheduler;
  if (as) CActiveScheduler::Install(as);
  ParseArgs();
  if (GOSYM_CONSOLE) {
    TBuf<64> title; title.Copy(TPtrC8((const TUint8*)GOSYM_NAME).Left(64));
    TRAPD(err, gCons = Console::NewL(title, TSize(KConsFullScreen, KConsFullScreen)));
    if (err != KErrNone) { gCons = NULL; RDebug::Printf("gosym: no console (%d)", err); }
  }
  if (gDebugWait) {
    // Released by the debugger (gosym_debug_go) or, simpler, by P&S key 0xD0 = 1 in the own category (any process
    // may write it in debug mode; gosym debug sets it through the agent: gdb cannot write this process's memory
    // while another process is current).
    _LIT_SECURITY_POLICY_PASS(KPass);
    TUid cat = TUid::Uid(RProcess().SecureId().iId);
    RProperty::Define(cat, KGosymDebugKey, RProperty::EInt, KPass, KPass);
    RProperty::Set(cat, KGosymDebugKey, 0);
    RDebug::Printf("gosym: waiting for the debugger (P&S 0x%08x/0x%x = 1)", (TUint)cat.iUid, KGosymDebugKey);
    TInt go = 0;
    for (TInt i = 0; i < 1200 && !gosym_debug_go && !go; i++) { User::After(100000); RProperty::Get(cat, KGosymDebugKey, go); }
    RDebug::Printf("gosym: debugger %s", (gosym_debug_go || go) ? "released the program" : "did not come, starting anyway");
  }
  RDebug::Printf("gosym: start %s, %d args", GOSYM_NAME, gArgc - 1);
  TUint32 t0 = User::NTickCount();
  TInt code = gosym_run();
  Flush(1); Flush(2);
  RDebug::Printf("gosym: exit %d after %u ticks", code, User::NTickCount() - t0);
  if (gCons) {
    if (gWait) { gCons->Printf(_L("\n[exit %d] Press a key"), code); gCons->Getch(); }
    delete gCons; gCons = NULL;
  }
  delete as;
  delete tc;
  return code;
}

// The worker thread, suspended. A UI build (GOSYM_UI, uiglue.cpp) starts it from its app UI and has its own E32Main.
TInt GosymCreateWorker(RThread& aThread) {
  return aThread.Create(_L("gosym"), Worker, 0x14000, 0x10000, gs_heap_mb * 0x100000, NULL);
}

#if !GOSYM_UI
GLDEF_C TInt E32Main() {
  RThread t;
  TInt r = GosymCreateWorker(t);
  if (r != KErrNone) { RDebug::Printf("gosym: worker thread %d", r); return r; }
  TRequestStatus s;
  t.Logon(s); t.Resume(); User::WaitForRequest(s);
  TInt code = t.ExitReason();
  if (t.ExitType() == EExitPanic) {
    TExitCategoryName cat = t.ExitCategory();
    RDebug::Print(_L("gosym: worker panic %S %d"), &cat, code);
  }
  t.Close();
  return code;
}
#endif
