// gosym: cell broadcast pages from ETel (native backend; Go side: gosym/symbian/cbs).
//
// ETel's broadcast messaging subsession (RMobileBroadcastMessaging in etelmm) is opened here through the public
// RTelSubSessionBase of etel.lib, with the subsession name and request numbers of the multimode API, because the
// public S60 SDKs have no etelmm import library. Every page arrives as the 88 bytes of 3GPP TS 23.041 9.4.1 (serial
// number, message identifier, data coding scheme, page parameter, 82 bytes of content). ETel completes a receive
// for every client that has one outstanding (the TSY marks it "multiple completion"), so this works next to the
// phone's own cell broadcast server. If the TSY has no cell broadcast routing set, a receive sets it (common TSY
// CMmBroadcastTsy::ReceiveMessageL) [inferred from the source; checked in qembian].
//
// One receiver per process. Go starts a receive (gs_cbs_start: a request id of symrt.cpp's table), polls it, then
// takes the page (gs_cbs_take).
#include <e32base.h>
#include <etel.h>

TInt GsReqStart(TRequestStatus*& aStatus);   // symrt.cpp

namespace {

const TInt KIpcOpenFromSubSession = 1;   // ET_CLSVR.H EEtelOpenFromSubSession
const TInt KIpcClose = 4;                // ET_CLSVR.H EEtelClose
const TInt KIpcReceive = 20002;          // EMobileBroadcastMessagingReceiveMessage
_LIT(KBroadcastName, "S20");             // KETelBroadcastMessaging
const TInt KPageSize = 88;               // KBroadcastPageSize: the TSY refuses another buffer size
const TInt KAttrSize = 16;               // TMobileBroadcastAttributesV1: extension id, flags, format, service category
const TInt KExtMultimodeV1 = 3000;       // KETelExtMultimodeV1

class RGsBroadcast : public RTelSubSessionBase {
public:
  TInt Open(RPhone& aPhone) {
    RSessionBase& session = aPhone.SessionHandle();
    TPtrC name(KBroadcastName);
    SetSessionHandle(session);
    TIpcArgs args(&name, TIpcArgs::ENothing, aPhone.SubSessionHandle());
    return CreateSubSession(session, KIpcOpenFromSubSession, args);
  }
  void Close() { CloseSubSession(KIpcClose); }
  void Receive(TRequestStatus& aStatus, TDes8& aPage, TDes8& aAttr) const { Get(KIpcReceive, aStatus, aPage, aAttr); }
};

RTelServer gTel;
RPhone gPhone;
RGsBroadcast gCbs;
TInt gState = 0;                 // 0 closed, 1 server, 2 phone, 3 broadcast subsession open
TInt gReq = -1;                  // the outstanding receive's request id
TBuf8<KPageSize> gPage;
TBuf8<KAttrSize> gAttr;

void CloseAll() {
  if (gState >= 3) gCbs.Close();
  if (gState >= 2) gPhone.Close();
  if (gState >= 1) gTel.Close();
  gState = 0;
}

}  // namespace

extern "C" {

// Open the broadcast subsession of the first phone. tsy: the phone module to load when ETel has none loaded yet
// (for example "phonetsy"; empty = do not load). Returns 0 or a Symbian error.
int gs_cbs_open(const char* tsy, int len) {
  if (gState == 3) return KErrInUse;
  TInt r = gTel.Connect();
  if (r != KErrNone) return r;
  gState = 1;
  TInt phones = 0;
  r = gTel.EnumeratePhones(phones);
  if ((r != KErrNone || phones == 0) && len > 0) {
    TBuf<32> name; name.Copy(TPtrC8((const TUint8*)tsy, Min(len, 32)));
    r = gTel.LoadPhoneModule(name);
    if (r == KErrNone || r == KErrAlreadyExists) r = gTel.EnumeratePhones(phones);
  }
  if (r == KErrNone && phones == 0) r = KErrNotFound;
  RTelServer::TPhoneInfo info;
  if (r == KErrNone) r = gTel.GetPhoneInfo(0, info);
  if (r == KErrNone) r = gPhone.Open(gTel, info.iName);
  if (r == KErrNone) { gState = 2; r = gCbs.Open(gPhone); }
  if (r != KErrNone) { CloseAll(); return r; }
  gState = 3;
  return KErrNone;
}

// Start a receive. Returns a request id (poll with gs_req_poll) or a Symbian error.
int gs_cbs_start(void) {
  if (gState != 3) return KErrNotReady;
  if (gReq >= 0) return KErrInUse;
  TRequestStatus* st = NULL;
  TInt id = GsReqStart(st);
  if (id < 0) return id;
  gPage.Zero();
  gAttr.FillZ(KAttrSize);
  TInt ext = KExtMultimodeV1;
  Mem::Copy(&gAttr[0], &ext, 4);
  gReq = id;
  gCbs.Receive(*st, gPage, gAttr);
  return id;
}

// After the receive completed: copy the page (at most max bytes) and its data format (TMobileBroadcastDataFormat:
// 1 GSM, 3 WCDMA). Returns the page length. Call before gs_req_release.
int gs_cbs_take(void* out, int max, int* format) {
  TInt n = Min(gPage.Length(), max);
  if (n > 0) Mem::Copy(out, gPage.Ptr(), n);
  TInt f = 0;
  if (gAttr.Length() >= 12) Mem::Copy(&f, &gAttr[8], 4);
  *format = f;
  gReq = -1;
  return n;
}

// Cancel the outstanding receive (it then completes with KErrCancel; Go still polls and releases it).
void gs_cbs_cancel(void) {
  if (gState == 3 && gReq >= 0) gCbs.CancelAsyncRequest(KIpcReceive);   // ETel cancels by the request's number
}

// Close everything. Cancel and release a running receive first.
void gs_cbs_close(void) {
  gReq = -1;
  CloseAll();
}

}  // extern "C"
