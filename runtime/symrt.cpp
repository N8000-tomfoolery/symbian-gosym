// gosym: generic Symbian services for pure-Go packages (native backend; Go side: gosym/symbian/internal/sys).
//
//   - asynchronous requests: a table of TRequestStatus slots; Go starts an operation (gets a request id) and polls
//     it with gs_req_poll(id, 0) between goroutine switches (the poll model of net.cpp)
//   - Publish & Subscribe (RProperty): define, set, get, subscribe
//   - IPC servers: a C++ thread with its own active scheduler runs a CServer2 and queues connects, messages and
//     disconnects; Go takes them with gs_srv_next and reads, writes and completes the messages (any thread of the
//     server process may)
//   - IPC clients: RSessionBase sessions and asynchronous SendReceive with int / input / output descriptor args
//   - processes: start an EXE and wait for its rendezvous; rendezvous for this process
// Handles and ids are small ints; errors are Symbian error codes (< 0).
#include <e32base.h>
#include <e32debug.h>
#include <e32property.h>

extern "C" {
const int GS_PENDING = -1000000;
}

// ---- waking the Go thread (from the server thread and the UI main thread) ----

extern TThreadId gGsWorkerId;                // e32glue.cpp
static volatile TInt gWakeTokens = 0;        // wakes sent and not yet taken by gs_idle_wait

// Called from another thread of the process: one signal on the Go thread's request semaphore, counted as a token so
// that the event wait knows whose signal it is.
void GsWakeWorker() {
  User::LockedInc((TInt&)gWakeTokens);
  RThread w;
  if (w.Open(gGsWorkerId) == KErrNone) { w.RequestSignal(); w.Close(); }
  else User::LockedDec((TInt&)gWakeTokens);
}

// ---- asynchronous requests ----

const TInt KMaxReqs = 64;
enum TReqKind { EReqFree, EReqIpc, EReqProp, EReqExt };   // EReqExt: started by another runtime file (GsReqStart)

struct TReq {
  TReqKind iKind;
  TRequestStatus iStatus;
  TBool iDone;
  TBool iConsumed;     // its signal was taken (by gs_req_poll or by the event wait)
  TBool iReleased;     // Go released it while it ran: free it when it completes
  TInt iResult;
  TPtrC8* iIn[4];      // input descriptors of an IPC call (kept until it completes)
  TPtr8* iOut[4];      // output descriptors of an IPC call
  TInt iProp;          // property handle of a subscription
};
static TReq gReq[KMaxReqs];

static TInt ReqAlloc(TReqKind aKind) {
  for (TInt i = 0; i < KMaxReqs; i++)
    if (gReq[i].iKind == EReqFree) {
      TReq& r = gReq[i];
      r.iKind = aKind; r.iDone = EFalse; r.iConsumed = EFalse; r.iReleased = EFalse; r.iResult = 0; r.iProp = -1;
      for (TInt k = 0; k < 4; k++) { r.iIn[k] = NULL; r.iOut[k] = NULL; }
      return i;
    }
  return KErrOverflow;
}
static TBool ReqValid(TInt aId) { return aId >= 0 && aId < KMaxReqs && gReq[aId].iKind != EReqFree; }

// Complete request aId (taken with GsReqStart, not yet started) at once with aErr.
static void gs_req_release_failed(TInt aId, TInt aErr) {
  TRequestStatus* st = &gReq[aId].iStatus;
  *st = KRequestPending;
  User::RequestComplete(st, aErr);
}
// For the other runtime files (cbsglue.cpp): take a request slot and start the operation on *aStatus; Go polls and
// releases it like any other request (gs_req_poll, gs_req_release), and the event wait accounts for its signal. The
// caller keeps its buffers alive until the request completes. Returns the request id, or KErrOverflow.
TInt GsReqStart(TRequestStatus*& aStatus) {
  TInt id = ReqAlloc(EReqExt);
  if (id >= 0) aStatus = &gReq[id].iStatus;
  return id;
}

// For the other runtime files (fsglue.cpp): run a blocking Symbian call aFn(aArg) on a short-lived worker thread and
// complete a request with its result, so the Go thread (and every goroutine) keeps running meanwhile: a call that
// makes another process call back into this program (the file server mounting a drive whose block device this
// program serves) would deadlock otherwise. Go polls, awaits and releases the request id as any other. aArg must
// stay valid until the request completes; the worker does not free it. Returns the request id or an error.
struct TGsOffThread { TInt (*iFn)(TAny*); TAny* iArg; TRequestStatus* iStatus; TThreadId iOwner; };
static TInt GsOffThreadMain(TAny* aJob) {
  TGsOffThread* j = (TGsOffThread*)aJob;
  CTrapCleanup* tc = CTrapCleanup::New();
  TInt r = tc ? j->iFn(j->iArg) : KErrNoMemory;
  delete tc;
  RThread owner;
  TRequestStatus* st = j->iStatus;
  TInt err = owner.Open(j->iOwner);
  delete j;
  if (err == KErrNone) { owner.RequestComplete(st, r); owner.Close(); }
  return KErrNone;
}
TInt GsRunOffThread(TInt (*aFn)(TAny*), TAny* aArg) {
  TRequestStatus* st = NULL;
  TInt id = GsReqStart(st);
  if (id < 0) return id;
  TGsOffThread* j = new TGsOffThread;
  if (!j) { gs_req_release_failed(id, KErrNoMemory); return id; }
  j->iFn = aFn; j->iArg = aArg; j->iStatus = st; j->iOwner = RThread().Id();
  *st = KRequestPending;
  RThread t;
  // Shares this thread's heap (NULL), as the IPC server threads do; a unique name per call (KNullDesC: anonymous).
  TInt err = t.Create(KNullDesC, GsOffThreadMain, 0x2000, NULL, j);
  if (err != KErrNone) { delete j; gs_req_release_failed(id, err); return id; }
  t.Resume(); t.Close();
  return id;
}

// ---- Publish & Subscribe handles (for subscriptions) ----

const TInt KMaxProps = 32;
static RProperty gProp[KMaxProps];
static TBool gPropUsed[KMaxProps];

extern "C" {

// Poll a request: GS_PENDING while it runs, else its result (kept until gs_req_release).
int gs_req_poll(int id) {
  if (!ReqValid(id)) return KErrBadHandle;
  TReq& r = gReq[id];
  if (r.iDone) return r.iResult;
  if (r.iStatus == KRequestPending) return GS_PENDING;
  if (!r.iConsumed) { User::WaitForRequest(r.iStatus); r.iConsumed = ETrue; }   // take its signal (no wait)
  r.iDone = ETrue; r.iResult = r.iStatus.Int();
  return r.iResult;
}
// Length of output descriptor i after an IPC call completed.
int gs_req_outlen(int id, int i) {
  if (!ReqValid(id) || i < 0 || i > 3 || !gReq[id].iOut[i]) return KErrArgument;
  return gReq[id].iOut[i]->Length();
}
void gs_req_release(int id) {
  if (!ReqValid(id)) return;
  TReq& r = gReq[id];
  if (!r.iDone && r.iStatus == KRequestPending) { r.iReleased = ETrue; return; }   // freed when it completes
  if (!r.iDone && !r.iConsumed) User::WaitForRequest(r.iStatus);
  for (TInt k = 0; k < 4; k++) { delete r.iIn[k]; delete r.iOut[k]; r.iIn[k] = NULL; r.iOut[k] = NULL; }
  r.iKind = EReqFree;
}
// Cancel a running property subscription (IPC calls are cancelled through the server's own protocol).
void gs_req_cancel(int id) {
  if (!ReqValid(id) || gReq[id].iDone) return;
  if (gReq[id].iKind == EReqProp && gReq[id].iProp >= 0) gProp[gReq[id].iProp].Cancel();
}

// ---- Publish & Subscribe ----

unsigned gs_own_sid(void) { return RProcess().SecureId().iId; }

// Define a property. type 0 int, 1 byte array (max 512 bytes), 2 large byte array (max 65536).
// read: 0 anyone, 1 this process only. Writes: this process only. Own category needs no capability.
int gs_prop_define(unsigned cat, unsigned key, int type, int read) {
  _LIT_SECURITY_POLICY_PASS(KPass);
  TSecureId sid = RProcess().SecureId();
  TSecurityPolicy own(sid);
  RProperty::TType t = type == 0 ? RProperty::EInt : type == 1 ? RProperty::EByteArray : RProperty::ELargeByteArray;
  TInt r = RProperty::Define(TUid::Uid(cat), key, t, read == 0 ? TSecurityPolicy(KPass) : own, own);
  return r == KErrAlreadyExists ? KErrNone : r;
}
int gs_prop_delete(unsigned cat, unsigned key) { return RProperty::Delete(TUid::Uid(cat), key); }
int gs_prop_set_int(unsigned cat, unsigned key, int v) { return RProperty::Set(TUid::Uid(cat), key, v); }
int gs_prop_get_int(unsigned cat, unsigned key, int* v) { TInt x = 0; TInt r = RProperty::Get(TUid::Uid(cat), key, x); *v = x; return r; }
int gs_prop_set_bytes(unsigned cat, unsigned key, const void* p, int len) {
  return RProperty::Set(TUid::Uid(cat), key, TPtrC8((const TUint8*)p, len));
}
// Returns the length, or an error (KErrOverflow: the buffer is too small).
int gs_prop_get_bytes(unsigned cat, unsigned key, void* p, int max) {
  TPtr8 b((TUint8*)p, max);
  TInt r = RProperty::Get(TUid::Uid(cat), key, b);
  return r == KErrNone ? b.Length() : r;
}
// Subscriptions: attach (handle), subscribe (request; completes when the value changes), close.
int gs_prop_attach(unsigned cat, unsigned key) {
  TInt h = 0;
  while (h < KMaxProps && gPropUsed[h]) h++;
  if (h == KMaxProps) return KErrOverflow;
  TInt r = gProp[h].Attach(TUid::Uid(cat), key);
  if (r != KErrNone) return r;
  gPropUsed[h] = ETrue;
  return h;
}
int gs_prop_subscribe(int h) {
  if (h < 0 || h >= KMaxProps || !gPropUsed[h]) return KErrBadHandle;
  TInt id = ReqAlloc(EReqProp);
  if (id < 0) return id;
  gReq[id].iProp = h;
  gProp[h].Subscribe(gReq[id].iStatus);
  return id;
}
void gs_prop_close(int h) {
  if (h < 0 || h >= KMaxProps || !gPropUsed[h]) return;
  gProp[h].Cancel(); gProp[h].Close(); gPropUsed[h] = EFalse;
}

}  // extern "C"

// ---- IPC servers ----

const TInt KMaxServers = 4;
const TInt KMaxSlots = 256;
const TInt KQueueLen = 512;
const TInt KEvConnect = -1, KEvDisconnect = -2;

struct TQItem { TInt iSession; TInt iFn; TInt iSlot; };
struct TSrvQueue {
  TBool iUsed;
  TQItem iItems[KQueueLen];
  TInt iHead, iCount;
  TBuf<64> iName;
  TInt iServer;   // index
  TInt iSharing;  // CServer2::TServerType: EUnsharableSessions, ESharableSessions, EGlobalSharableSessions
};

static RFastLock gLock;
static TBool gLockMade = EFalse;
static TSrvQueue gSrv[KMaxServers];
static RMessage2 gMsg[KMaxSlots];
static TBool gMsgUsed[KMaxSlots];
static TInt gMsgSes[KMaxSlots];   // the session that sent the message in this slot
static TInt gMsgGen[KMaxSlots];   // bumped each time the slot is taken or freed
static TInt gNextSession = 1;

// A message handle for Go is (generation << 8) | slot (KMaxSlots is 256): a handle of a freed or reused slot no
// longer matches, so a stale Message can never touch another request. Callers hold gLock.
static TInt HandleOf(TInt aSlot) { return ((gMsgGen[aSlot] & 0x7FFFFF) << 8) | aSlot; }
static TInt SlotOf(TInt aHandle) {
  TInt s = aHandle & 0xFF;
  if (aHandle < 0 || s >= KMaxSlots || !gMsgUsed[s] || (aHandle >> 8) != (gMsgGen[s] & 0x7FFFFF)) return -1;
  return s;
}
static void FreeSlot(TInt aSlot) { gMsgUsed[aSlot] = EFalse; gMsgGen[aSlot]++; }

static void Push(TInt aSrv, TInt aSession, TInt aFn, TInt aSlot) {
  gLock.Wait();
  TSrvQueue& q = gSrv[aSrv];
  if (q.iCount < KQueueLen) {
    TQItem& it = q.iItems[(q.iHead + q.iCount) % KQueueLen];
    it.iSession = aSession; it.iFn = aFn; it.iSlot = aSlot;
    q.iCount++;
  }
  gLock.Signal();
  GsWakeWorker();   // the server thread: wake the Go thread (gs_idle_wait)
}

class CGsSession : public CSession2 {
public:
  CGsSession(TInt aSrv, TInt aId) : iSrv(aSrv), iId(aId) {}
  // The session ends (client closed it or died). Its messages are valid only until the framework completes the
  // disconnect, right after this destructor: complete them now (KErrCancel) and free their slots. Go learns of
  // the disconnect later; its calls on these messages then fail with KErrBadHandle instead of a KERN-EXEC 44
  // panic (EBadMessageHandle) of the server process.
  ~CGsSession() {
    gLock.Wait();
    for (TInt s = 0; s < KMaxSlots; s++)
      if (gMsgUsed[s] && gMsgSes[s] == iId) { gMsg[s].Complete(KErrCancel); FreeSlot(s); }
    gLock.Signal();
    Push(iSrv, iId, KEvDisconnect, -1);
  }
  void ServiceL(const RMessage2& aMsg) {
    gLock.Wait();
    TInt s = 0;
    while (s < KMaxSlots && gMsgUsed[s]) s++;
    if (s == KMaxSlots) { gLock.Signal(); aMsg.Complete(KErrServerBusy); return; }
    gMsg[s] = aMsg; gMsgUsed[s] = ETrue; gMsgSes[s] = iId; gMsgGen[s]++;
    TInt h = HandleOf(s);
    gLock.Signal();
    Push(iSrv, iId, aMsg.Function(), h);
  }
private:
  TInt iSrv, iId;
};

class CGsServer : public CServer2 {
public:
  CGsServer(TInt aSrv, TInt aSharing) : CServer2(EPriorityStandard, (CServer2::TServerType)aSharing), iSrv(aSrv) {}
  CSession2* NewSessionL(const TVersion&, const RMessage2&) const {
    gLock.Wait(); TInt id = gNextSession++; gLock.Signal();
    CGsSession* s = new (ELeave) CGsSession(iSrv, id);
    Push(iSrv, id, KEvConnect, -1);
    return s;
  }
private:
  TInt iSrv;
};

static TInt ServerThread(TAny* aArg) {
  TInt srv = (TInt)aArg;
  CTrapCleanup* tc = CTrapCleanup::New();
  CActiveScheduler* as = new CActiveScheduler;
  if (!tc || !as) { RThread::Rendezvous(KErrNoMemory); return KErrNoMemory; }
  CActiveScheduler::Install(as);
  CGsServer* s = new CGsServer(srv, gSrv[srv].iSharing);
  TInt err = s ? s->Start(gSrv[srv].iName) : KErrNoMemory;
  RThread::Rendezvous(err);
  if (err == KErrNone) CActiveScheduler::Start();
  delete s; delete as; delete tc;
  return err;
}

extern "C" {

// Start an IPC server with this name and session sharing (CServer2::TServerType). Returns a server id, or
// KErrAlreadyExists when the name is taken.
int gs_srv_start_sharing(const char* name, int len, int sharing) {
  if (sharing < CServer2::EUnsharableSessions || sharing > CServer2::EGlobalSharableSessions) return KErrArgument;
  if (!gLockMade) { TInt e = gLock.CreateLocal(); if (e != KErrNone) return e; gLockMade = ETrue; }
  TInt id = 0;
  while (id < KMaxServers && gSrv[id].iUsed) id++;
  if (id == KMaxServers) return KErrOverflow;
  TSrvQueue& q = gSrv[id];
  q.iName.Copy(TPtrC8((const TUint8*)name, Min(len, q.iName.MaxLength())));
  q.iHead = q.iCount = 0; q.iUsed = ETrue; q.iSharing = sharing;
  RThread t;
  TBuf<80> tn; tn.Copy(_L("gosym-ipc-")); tn.Append(q.iName.Left(60));
  // Shares this thread's heap (NULL); a small stack is enough for queueing.
  TInt err = t.Create(tn, ServerThread, 0x4000, NULL, (TAny*)id);
  if (err != KErrNone) { q.iUsed = EFalse; return err; }
  TRequestStatus st;
  t.Rendezvous(st); t.Resume(); User::WaitForRequest(st);
  t.Close();
  if (st.Int() != KErrNone) { q.iUsed = EFalse; return st.Int(); }
  return id;
}
int gs_srv_start(const char* name, int len) { return gs_srv_start_sharing(name, len, CServer2::EUnsharableSessions); }
// Next event of server id: returns 1 with the session, function (-1 connect, -2 disconnect, else the message
// function) and message handle (-1 for connect/disconnect); 0 when none is queued.
int gs_srv_next(int id, int* session, int* fn, int* slot) {
  if (id < 0 || id >= KMaxServers || !gSrv[id].iUsed) return KErrBadHandle;
  gLock.Wait();
  TSrvQueue& q = gSrv[id];
  if (q.iCount == 0) { gLock.Signal(); return 0; }
  TQItem it = q.iItems[q.iHead];
  q.iHead = (q.iHead + 1) % KQueueLen; q.iCount--;
  gLock.Signal();
  *session = it.iSession; *fn = it.iFn; *slot = it.iSlot;
  return 1;
}

// Message calls take a handle from gs_srv_next. Each runs under gLock, so a disconnect (which frees the session's
// slots under the same lock) cannot invalidate the message in the middle of a call.
#define MSG_BEGIN(h, bad) gLock.Wait(); TInt s = SlotOf(h); if (s < 0) { gLock.Signal(); return bad; }
#define MSG_END(v) { TInt v_ = (v); gLock.Signal(); return v_; }
int gs_msg_int(int h, int i) {
  MSG_BEGIN(h, 0)
  TInt v;
  switch (i) { case 0: v = gMsg[s].Int0(); break; case 1: v = gMsg[s].Int1(); break;
               case 2: v = gMsg[s].Int2(); break; default: v = gMsg[s].Int3(); }
  MSG_END(v)
}
int gs_msg_deslen(int h, int i) { MSG_BEGIN(h, KErrBadHandle) MSG_END(gMsg[s].GetDesLength(i)) }
int gs_msg_desmax(int h, int i) { MSG_BEGIN(h, KErrBadHandle) MSG_END(gMsg[s].GetDesMaxLength(i)) }
int gs_msg_read(int h, int i, void* buf, int max, int off) {
  MSG_BEGIN(h, KErrBadHandle)
  TPtr8 p((TUint8*)buf, max);
  TInt r = gMsg[s].Read(i, p, off);
  MSG_END(r == KErrNone ? p.Length() : r)
}
int gs_msg_write(int h, int i, const void* buf, int len, int off) {
  MSG_BEGIN(h, KErrBadHandle) MSG_END(gMsg[s].Write(i, TPtrC8((const TUint8*)buf, len), off))
}
int gs_msg_write_int(int h, int i, int v) {
  MSG_BEGIN(h, KErrBadHandle)
  TPckgBuf<TInt> p(v);
  MSG_END(gMsg[s].Write(i, p))
}
unsigned gs_msg_client_sid(int h) { MSG_BEGIN(h, 0) MSG_END((TInt)gMsg[s].SecureId().iId) }
int gs_msg_has_cap(int h, int cap) { MSG_BEGIN(h, 0) MSG_END(gMsg[s].HasCapability((TCapability)cap) ? 1 : 0) }
void gs_msg_complete(int h, int code) {
  gLock.Wait();
  TInt s = SlotOf(h);
  if (s >= 0) { gMsg[s].Complete(code); FreeSlot(s); }
  gLock.Signal();
}
void gs_msg_drop(int h) {
  gLock.Wait();
  TInt s = SlotOf(h);
  if (s >= 0) FreeSlot(s);
  gLock.Signal();
}

}  // extern "C"

// ---- IPC clients ----

class RGsSession : public RSessionBase {
public:
  TInt Open(const TDesC& aName, const TVersion& aVer, TInt aSlots) { return CreateSession(aName, aVer, aSlots); }
  void Call(TInt aFn, const TIpcArgs& aArgs, TRequestStatus& aStatus) const { SendReceive(aFn, aArgs, aStatus); }
};
const TInt KMaxSessions = 32;
static RGsSession gSes[KMaxSessions];
static TBool gSesUsed[KMaxSessions];

extern "C" {

// Connect to server name. slots: async message slots (-1: the system pool). Returns a session handle.
int gs_ses_connect(const char* name, int len, int major, int minor, int build, int slots) {
  TInt h = 0;
  while (h < KMaxSessions && gSesUsed[h]) h++;
  if (h == KMaxSessions) return KErrOverflow;
  TBuf<64> n; n.Copy(TPtrC8((const TUint8*)name, Min(len, 64)));
  TInt r = gSes[h].Open(n, TVersion(major, minor, build), slots);
  if (r != KErrNone) return r;
  gSesUsed[h] = ETrue;
  return h;
}
void gs_ses_close(int h) {
  if (h < 0 || h >= KMaxSessions || !gSesUsed[h]) return;
  gSes[h].Close(); gSesUsed[h] = EFalse;
}
// Asynchronous SendReceive. For each of the 4 args: kind 0 none, 1 int (val), 2 input bytes (ptr, len),
// 3 output buffer (ptr, max; the server writes it; gs_req_outlen gives the length). Returns a request id.
int gs_ses_call(int h, int fn, const int* kind, const int* val, const unsigned* ptr, const int* len) {
  if (h < 0 || h >= KMaxSessions || !gSesUsed[h]) return KErrBadHandle;
  TInt id = ReqAlloc(EReqIpc);
  if (id < 0) return id;
  TReq& r = gReq[id];
  TIpcArgs a;
  for (TInt i = 0; i < 4; i++) {
    switch (kind[i]) {
      case 1: a.Set(i, val[i]); break;
      case 2: r.iIn[i] = new TPtrC8((const TUint8*)ptr[i], len[i]); if (!r.iIn[i]) goto nomem; a.Set(i, r.iIn[i]); break;
      case 3: r.iOut[i] = new TPtr8((TUint8*)ptr[i], 0, len[i]); if (!r.iOut[i]) goto nomem; a.Set(i, r.iOut[i]); break;
      default: break;
    }
  }
  gSes[h].Call(fn, a, r.iStatus);
  return id;
nomem:
  r.iDone = ETrue; r.iResult = KErrNoMemory;
  return id;
}

// ---- processes ----

// Start exe (for example "gotlsd.exe") with args and wait until it calls RProcess::Rendezvous (or dies).
int gs_proc_start(const char* exe, int elen, const char* args, int alen) {
  TFileName e; e.Copy(TPtrC8((const TUint8*)exe, Min(elen, e.MaxLength())));
  HBufC* a = HBufC::New(alen + 1);
  if (!a) return KErrNoMemory;
  a->Des().Copy(TPtrC8((const TUint8*)args, alen));
  RProcess p;
  TInt err = p.Create(e, *a);
  delete a;
  if (err != KErrNone) return err;
  TRequestStatus st;
  p.Rendezvous(st);
  if (st != KRequestPending) p.Kill(KErrNone); else p.Resume();
  User::WaitForRequest(st);
  err = p.ExitType() == EExitPanic ? KErrGeneral : st.Int();
  p.Close();
  return err;
}
void gs_proc_rendezvous(int err) { RProcess::Rendezvous(err); }
// Run exe with args and wait until it ends (RProcess::Logon). The result is KErrNone with *aType (TExitType) and
// *aReason set, or a negative error when the process could not be started.
int gs_proc_run(const char* exe, int elen, const char* args, int alen, int* aType, int* aReason) {
  TFileName e; e.Copy(TPtrC8((const TUint8*)exe, Min(elen, e.MaxLength())));
  HBufC* a = HBufC::New(alen + 1);
  if (!a) return KErrNoMemory;
  a->Des().Copy(TPtrC8((const TUint8*)args, alen));
  RProcess p;
  TInt err = p.Create(e, *a);
  delete a;
  if (err != KErrNone) return err;
  TRequestStatus st;
  p.Logon(st);
  if (st != KRequestPending) p.Kill(KErrNone); else p.Resume();
  User::WaitForRequest(st);
  *aType = p.ExitType();
  *aReason = p.ExitReason();
  p.Close();
  return KErrNone;
}
// The full names of the running processes that match the pattern, '\n'-separated into out (at most max bytes): the
// length written.
int gs_proc_find(const char* pat, int plen, char* out, int max) {
  TFullName p; p.Copy(TPtrC8((const TUint8*)pat, Min(plen, p.MaxLength())));
  TFindProcess find(p);
  TFullName name;
  TPtr8 o((TUint8*)out, 0, max);
  while (find.Next(name) == KErrNone) {
    RProcess proc;
    if (proc.Open(find) != KErrNone) continue;
    TBool live = proc.ExitType() == EExitPending;
    proc.Close();
    if (!live || o.Length() + name.Length() + 1 > max) continue;
    TBuf8<KMaxFullName> n8; n8.Copy(name);
    o.Append(n8); o.Append('\n');
  }
  return o.Length();
}
// Starts an EXE without waiting for it (RProcess::Create, Resume).
int gs_proc_spawn(const char* exe, int elen, const char* args, int alen) {
  TFileName e; e.Copy(TPtrC8((const TUint8*)exe, Min(elen, e.MaxLength())));
  HBufC* a = HBufC::New(alen + 1);
  if (!a) return KErrNoMemory;
  a->Des().Copy(TPtrC8((const TUint8*)args, alen));
  RProcess p;
  TInt err = p.Create(e, *a);
  delete a;
  if (err != KErrNone) return err;
  p.Resume();
  p.Close();
  return KErrNone;
}
// Kills the processes whose full name matches the pattern (TFindProcess; RProcess::Kill needs PowerMgmt): the number
// killed, or an error.
// Kills the processes that match when it is called: their ids are collected first, so a process that starts while
// they die (a server that a client restarts at once) is not chased; a walk that killed as it went found each new
// instance and killed it too, for ever.
int gs_proc_kill(const char* pat, int plen, int reason) {
  TFullName p; p.Copy(TPtrC8((const TUint8*)pat, Min(plen, p.MaxLength())));
  const TInt KMaxKill = 32;
  TProcessId ids[KMaxKill];
  TInt count = 0;
  TFindProcess find(p);
  TFullName name;
  while (count < KMaxKill && find.Next(name) == KErrNone) {
    RProcess proc;
    TInt r = proc.Open(find);
    if (r != KErrNone) continue;       // ended meanwhile
    if (proc.ExitType() == EExitPending) ids[count++] = proc.Id();
    proc.Close();
  }
  TInt n = 0;
  for (TInt i = 0; i < count; i++) {
    RProcess proc;
    if (proc.Open(ids[i]) != KErrNone) continue;
    if (proc.ExitType() == EExitPending) { proc.Kill(reason); n++; }
    proc.Close();
  }
  return n;
}

}  // extern "C"

// ---- other gosym programs (gosym/symbian/proc) ----

// One record per gosym program: every gosym EXE runs Go in a thread named "gosym" (e32glue.cpp), so
// TFindThread("*::gosym") finds them all, with or without gosym/symbian/metrics. Fixed layout (Go reads it):
struct TGsProcRec {
  TUint32 iPid, iSid, iTid;
  TInt32 iThreads;          // threads of the process
  TInt32 iPriority;         // process priority (TProcessPriority)
  TInt32 iThreadPriority;   // the gosym thread's priority (TThreadPriority)
  TInt64 iCpuUs;            // CPU time of the gosym thread, -1 when the kernel does not count it
  TUint32 iCode, iData;     // code size, initialised + uninitialised data size (RProcess::GetMemoryInfo)
  TInt32 iNameLen;
  TUint8 iName[84];         // process full name, for example "golib[e5800a96]0001" (UTF-8 is ASCII here)
};

extern "C" {

int gs_proc_rec_size(void) { return sizeof(TGsProcRec); }
unsigned gs_own_pid(void) { return (TUint32)RProcess().Id(); }

// Fill buf (max records) with the gosym programs. Returns the number found (may be more than max).
int gs_proc_list(void* buf, int max) {
  TGsProcRec* out = (TGsProcRec*)buf;
  TInt n = 0;
  TFullName tn;
  TFindThread ft(_L("*::gosym"));
  while (ft.Next(tn) == KErrNone) {
    if (n < max) {
      TGsProcRec& r = out[n];
      Mem::FillZ(&r, sizeof r);
      r.iCpuUs = -1;
      RThread t;
      if (t.Open(ft) == KErrNone) {
        r.iTid = (TUint32)t.Id();
        r.iThreadPriority = t.Priority();
        TTimeIntervalMicroSeconds cpu;
        if (t.GetCpuTime(cpu) == KErrNone) r.iCpuUs = cpu.Int64();
        RProcess p;
        if (t.Process(p) == KErrNone) {
          r.iPid = (TUint32)p.Id();
          r.iSid = p.SecureId().iId;
          r.iPriority = p.Priority();
          TModuleMemoryInfo mi;
          if (p.GetMemoryInfo(mi) == KErrNone) {
            r.iCode = mi.iCodeSize;
            r.iData = mi.iInitialisedDataSize + mi.iUninitialisedDataSize;
          }
          TFullName pn = p.FullName();
          TPtr8 name(r.iName, sizeof r.iName);
          name.Copy(pn.Left(sizeof r.iName));
          r.iNameLen = name.Length();
          pn.Append(_L("::*"));
          TFindThread all(pn);
          TFullName x;
          while (all.Next(x) == KErrNone) r.iThreads++;
          p.Close();
        }
        t.Close();
      }
    }
    n++;
  }
  return n;
}

}  // extern "C"

// ---- the event wait: the Go scheduler's idle hook (runtime/events_gosym.go) ----
//
// When no goroutine can run, TinyGo's scheduler calls gs_idle_wait instead of sleeping: it blocks on the thread's
// request semaphore until a request completes, another thread wakes it, or the scheduler's next timer is due. Every
// signal is accounted for (Classify): a completed request of the tables here or in net.cpp is marked as taken (its
// owner then does not wait for the signal again), a wake token is taken, or a ready active object runs (CSecureSocket
// and ssl.dll). Signals are interchangeable, so only the count has to match.

extern "C" { extern volatile unsigned gs_wakeup_count; int gs_net_take_signal(void); void gs_sleep_ns(unsigned long long); }

static RTimer gIdleTimer;
static TBool gIdleTimerMade = EFalse, gIdleTimerArmed = EFalse;
static TRequestStatus gIdleTs;
static TInt gOrphans = 0;

static TBool ReqTakeSignal() {
  for (TInt i = 0; i < KMaxReqs; i++) {
    TReq& r = gReq[i];
    if (r.iKind == EReqFree || r.iDone || r.iConsumed || r.iStatus == KRequestPending) continue;
    r.iConsumed = ETrue;
    if (r.iReleased) {   // Go no longer waits for it
      for (TInt k = 0; k < 4; k++) { delete r.iIn[k]; delete r.iOut[k]; r.iIn[k] = NULL; r.iOut[k] = NULL; }
      r.iKind = EReqFree;
    }
    return ETrue;
  }
  return EFalse;
}

// One signal was taken. Returns 1 for an event (goroutines that wait should look again), 0 for the idle timer.
static TInt Classify() {
  if (gIdleTimerArmed && gIdleTs != KRequestPending) { gIdleTimerArmed = EFalse; return 0; }
  if (gs_net_take_signal() || ReqTakeSignal()) return 1;
  if (gWakeTokens > 0) { User::LockedDec((TInt&)gWakeTokens); return 1; }
  TInt err;
  if (CActiveScheduler::Current() && CActiveScheduler::RunIfReady(err, CActive::EPriorityIdle)) return 1;
  gOrphans++;
  if ((gOrphans & (gOrphans - 1)) == 0) RDebug::Printf("gosym: %d signal(s) of unknown requests", gOrphans);
  return 1;
}

extern "C" {

// 1 when the thread has signals that gs_idle_wait(0) would take.
int gs_events_pending(void) { return RThread().RequestCount() > 0; }

// us < 0: wait for an event; 0: only take the signals that are there; > 0: wait at most us microseconds.
// Returns 1 when an event came (not only the timeout).
int gs_idle_wait(long long us) {
  TInt ev = 0;
  if (RThread().RequestCount() <= 0 && us != 0) {
    if (us > 0) {
      if (!gIdleTimerMade) {
        if (gIdleTimer.CreateLocal() != KErrNone) { gs_sleep_ns((unsigned long long)us * 1000ull); return 0; }
        gIdleTimerMade = ETrue;
      }
      gIdleTimer.HighRes(gIdleTs, us > 2000000000LL ? 2000000000 : (TInt)us);
      gIdleTimerArmed = ETrue;
    }
    User::WaitForAnyRequest();
    gs_wakeup_count++;
    ev |= Classify();
  }
  while (RThread().RequestCount() > 0) { User::WaitForAnyRequest(); ev |= Classify(); }
  if (gIdleTimerArmed) { gIdleTimer.Cancel(); User::WaitForRequest(gIdleTs); gIdleTimerArmed = EFalse; }
  return ev;
}

}  // extern "C"
