// gosym: thread exits of the whole phone through the kernel's undertaker (native backend; Go side:
// gosym/symbian/proc, WatchExits).
//
// RUndertaker::Logon completes with KErrDied and a handle to the thread that died, for every thread of every process
// (panics, kills, terminations and normal ends). No capability is needed. The kernel completes only an outstanding
// logon: a thread that dies while none is outstanding is not reported, so Go starts the next logon at once after it
// took a record.
//
// One watcher per process. Go starts a logon (gs_und_start: a request id of symrt.cpp's table), polls it, then takes
// the record (gs_und_take), which closes the handle.
#include <e32base.h>
#include <e32std.h>

TInt GsReqStart(TRequestStatus*& aStatus);   // symrt.cpp

namespace {

RUndertaker gUnd;
TBool gOpen = EFalse;
TInt gReq = -1;          // the outstanding logon's request id
TInt gHandle = 0;        // set by the kernel when the logon completes with KErrDied

// Record layout for Go (little-endian, 300 bytes), see go/symbian/proc/exits.go.
const TInt KRecSize = 300;
const TInt KCatMax = 16;
const TInt KNameMax = 256;

void Put32(TUint8* p, TUint32 v) { p[0] = (TUint8)v; p[1] = (TUint8)(v >> 8); p[2] = (TUint8)(v >> 16); p[3] = (TUint8)(v >> 24); }

}  // namespace

extern "C" {

int gs_und_rec_size(void) { return KRecSize; }

int gs_und_open(void) {
  if (gOpen) return KErrInUse;
  TInt r = gUnd.Create();
  if (r == KErrNone) gOpen = ETrue;
  return r;
}

// Start a logon. Returns a request id (poll with gs_req_poll; it completes with KErrDied) or a Symbian error.
int gs_und_start(void) {
  if (!gOpen) return KErrNotReady;
  if (gReq >= 0) return KErrInUse;
  TRequestStatus* st = NULL;
  TInt id = GsReqStart(st);
  if (id < 0) return id;
  gHandle = 0;
  TInt r = gUnd.Logon(*st, gHandle);
  if (r != KErrNone) {   // Logon did not start the request: complete it so that Go can release the slot
    User::RequestComplete(st, r);
  }
  gReq = id;
  return id;
}

// After the logon completed with KErrDied: write the record of the dead thread into out (KRecSize bytes) and close
// the handle. Returns KRecSize, or a Symbian error. Call before gs_req_release.
//   0 thread id, 4 process id, 8 process secure id, 12 exit type (TExitType), 16 exit reason,
//   20 category length, 24 category (16 bytes, 8-bit), 40 name length, 44 full thread name (256 bytes, 8-bit)
int gs_und_take(void* out, int max) {
  gReq = -1;
  if (gHandle == 0) return KErrNotFound;
  if (max < KRecSize) return KErrOverflow;
  TUint8* p = (TUint8*)out;
  Mem::FillZ(p, KRecSize);
  RThread t;
  t.SetHandle(gHandle);
  gHandle = 0;
  Put32(p, (TUint32)t.Id());
  RProcess pr;
  if (t.Process(pr) == KErrNone) {
    Put32(p + 4, (TUint32)pr.Id());
    Put32(p + 8, pr.SecureId().iId);
    pr.Close();
  }
  Put32(p + 12, (TUint32)t.ExitType());
  Put32(p + 16, (TUint32)t.ExitReason());
  TExitCategoryName cat = t.ExitCategory();
  TInt cl = Min(cat.Length(), KCatMax);
  for (TInt i = 0; i < cl; i++) p[24 + i] = (TUint8)cat[i];
  Put32(p + 20, (TUint32)cl);
  TFullName name = t.FullName();
  TInt nl = Min(name.Length(), KNameMax);
  for (TInt i = 0; i < nl; i++) p[44 + i] = (TUint8)name[i];
  Put32(p + 40, (TUint32)nl);
  t.Close();
  return KRecSize;
}

// Cancel the outstanding logon (it then completes with KErrCancel; Go still polls and releases it).
void gs_und_cancel(void) {
  if (gOpen && gReq >= 0) gUnd.LogonCancel();
}

// Close the watcher. Cancel and release a running logon first.
void gs_und_close(void) {
  if (gHandle != 0) { RThread t; t.SetHandle(gHandle); t.Close(); gHandle = 0; }
  if (gOpen) gUnd.Close();
  gOpen = EFalse;
  gReq = -1;
}

}  // extern "C"
