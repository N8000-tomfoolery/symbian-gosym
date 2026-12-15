// gosym: Go's net/http through the phone's own HTTP framework (RHTTPSession). Native backend, built in when
// gosym.toml has http = "system" (the default) and the program uses net/http; Go side: go/symbian/http_native.go
// (symbian.HTTPTransport, http.DefaultTransport).
//
// Requests then take the system path, as the stock browser's do: with symbian-gohttp installed they go through
// gohttpd (one connection pool for all apps, HTTP/2, TLS through symbian-gotls, a log line per request); without it
// through the ROM's HTTP/TCP handler and the phone's own TLS.
//
// One RHTTPSession per network of net.cpp, on that network's RConnection (so gohttp uses the program's access
// point), opened at the first request. Every callback of the framework runs in the Go worker thread: its active
// objects run while Go waits (symrt.cpp Classify: CActiveScheduler::RunIfReady), so nothing here needs a lock. Go
// polls a transaction's state after each event.
//
// Flow control: a body part is held (not released to the framework) until Go has read all of it; the framework
// delivers nothing more meanwhile. Redirects are Go's (the framework's redirect filter is removed), so a Go
// http.Client sees 3xx responses and follows them itself. Certificates that the phone does not trust fail the
// request; no dialog (HTTP::EDialogNoPrompt).
#include <e32base.h>
#include <es_sock.h>
#include <http.h>
#include <http/rhttpsession.h>
#include <http/rhttptransaction.h>
#include <http/rhttpheaders.h>
#include <http/rhttpfiltercollection.h>
#include <http/mhttptransactioncallback.h>
#include <http/mhttpdatasupplier.h>
#include <http/thttphdrfielditer.h>
#include <http/thttphdrval.h>
#include <httpstringconstants.h>
#include <uri8.h>

TInt GsNetHandles(TInt aNet, RSocketServ*& aSs, RConnection*& aConn);   // net.cpp

namespace {

const TInt KMaxSessions = 4;    // net.cpp's networks
const TInt KMaxTx = 16;
const TInt KStateSent = 0, KStateHeaders = 1, KStateDone = 2;

// The request body: all of it in one part (Go reads the request body before it starts the transaction).
class CGsBody : public CBase, public MHTTPDataSupplier {
public:
  static CGsBody* New(const TDesC8& aData) {
    CGsBody* b = new CGsBody;
    if (b && !(b->iData = aData.Alloc())) { delete b; b = NULL; }
    return b;
  }
  ~CGsBody() { delete iData; }
  TBool GetNextDataPart(TPtrC8& aPart) { aPart.Set(*iData); return ETrue; }
  void ReleaseData() {}
  TInt OverallDataSize() { return iData->Length(); }
  TInt Reset() { return KErrNone; }
private:
  HBufC8* iData;
};

struct TSes {
  RHTTPSession iS;
  TBool iOpen;
  TBool iStale;   // the network was reset: open a new session when no transaction uses this one
};

class CGsTx : public CBase, public MHTTPTransactionCallback {
public:
  CGsTx(TInt aNet) : iNet(aNet), iState(KStateSent) {}
  ~CGsTx() {
    if (iOpen) { iTx.Cancel(); iTx.Close(); }
    delete iBody;
    delete iHead;
  }
  void MHFRunL(RHTTPTransaction aTx, const THTTPEvent& aEvent);
  TInt MHFRunError(TInt aError, RHTTPTransaction aTx, const THTTPEvent& aEvent);
  void HeadL(RHTTPTransaction aTx);

  TInt iNet;
  RHTTPTransaction iTx;
  TBool iOpen;
  TInt iState;            // KStateSent, KStateHeaders, KStateDone, or a Symbian error
  TInt iLastError;        // the last negative event, for EFailed
  TInt iStatus;           // HTTP status code
  HBufC8* iHead;          // "reason\n" then "Name: value\r\n" per header field
  MHTTPDataSupplier* iPart;   // the body part Go is reading (held until all of it is read)
  TPtrC8 iData;
  TInt iOff;
  CGsBody* iBody;
};

TSes gSes[KMaxSessions];
CGsTx* gTx[KMaxTx];

RStringF Str(RHTTPSession& aS, TInt aIndex) { return aS.StringPool().StringF(aIndex, RHTTPSession::GetTable()); }

TInt OpenSessionL(TInt aNet) {
  TSes& ses = gSes[aNet];
  RSocketServ* ss = NULL;
  RConnection* conn = NULL;
  User::LeaveIfError(GsNetHandles(aNet, ss, conn));
  ses.iS.OpenL();
  ses.iOpen = ETrue;
  RHTTPSession& s = ses.iS;
  RHTTPConnectionInfo info = s.ConnectionInfo();
  info.SetPropertyL(Str(s, HTTP::EHttpSocketServ), THTTPHdrVal(ss->Handle()));
  info.SetPropertyL(Str(s, HTTP::EHttpSocketConnection), THTTPHdrVal(reinterpret_cast<TInt>(conn)));
  info.SetPropertyL(Str(s, HTTP::ESecureDialog), THTTPHdrVal(Str(s, HTTP::EDialogNoPrompt)));
  // No pipelining: a response that Go reads slowly would hold up the requests queued behind it (navi5800 saw it).
  info.SetPropertyL(Str(s, HTTP::EHttpPipelining), THTTPHdrVal(Str(s, HTTP::EDisablePipelining)));
  info.SetPropertyL(Str(s, HTTP::EMaxNumTransportHandlers), THTTPHdrVal(6));
  s.FilterCollection().RemoveFilter(Str(s, HTTP::ERedirect));   // Go's client follows redirects
  RDebug::Printf("gosym http: session on network %d (system HTTP)", aNet);
  return KErrNone;
}

TBool NetInUse(TInt aNet) {
  for (TInt i = 0; i < KMaxTx; i++) if (gTx[i] && gTx[i]->iNet == aNet) return ETrue;
  return EFalse;
}

void CloseSession(TInt aNet) {
  if (gSes[aNet].iOpen) gSes[aNet].iS.Close();
  gSes[aNet].iOpen = EFalse;
  gSes[aNet].iStale = EFalse;
}

TInt Session(TInt aNet, RHTTPSession*& aS) {
  if (aNet < 0 || aNet >= KMaxSessions) return KErrArgument;
  if (gSes[aNet].iStale && !NetInUse(aNet)) CloseSession(aNet);
  if (!gSes[aNet].iOpen) {
    TRAPD(r, OpenSessionL(aNet));
    if (r != KErrNone) { CloseSession(aNet); return r; }
  }
  aS = &gSes[aNet].iS;
  return KErrNone;
}

}  // namespace

void CGsTx::HeadL(RHTTPTransaction aTx) {
  RHTTPResponse resp = aTx.Response();
  iStatus = resp.StatusCode();
  RHTTPHeaders headers = resp.GetHeaderCollection();
  RStringPool pool = aTx.Session().StringPool();
  const TDesC8& reason = resp.StatusText().DesC();
  TInt size = reason.Length() + 1;
  THTTPHdrFieldIter it = headers.Fields();
  for (it.First(); !it.AtEnd(); ++it) {
    RStringF name = pool.StringF(it());
    TPtrC8 raw;
    if (headers.GetRawField(name, raw) == KErrNone) size += name.DesC().Length() + 2 + raw.Length() + 2;
  }
  delete iHead;
  iHead = NULL;
  iHead = HBufC8::NewL(size);
  TPtr8 p = iHead->Des();
  p.Append(reason);
  p.Append('\n');
  for (it.First(); !it.AtEnd(); ++it) {
    RStringF name = pool.StringF(it());
    TPtrC8 raw;
    if (headers.GetRawField(name, raw) != KErrNone) continue;
    if (p.Length() + name.DesC().Length() + raw.Length() + 4 > p.MaxLength()) break;
    p.Append(name.DesC());
    p.Append(_L8(": "));
    p.Append(raw);
    p.Append(_L8("\r\n"));
  }
}

void CGsTx::MHFRunL(RHTTPTransaction aTx, const THTTPEvent& aEvent) {
  switch (aEvent.iStatus) {
    case THTTPEvent::EGotResponseHeaders:
      HeadL(aTx);
      if (iState == KStateSent) iState = KStateHeaders;
      break;
    case THTTPEvent::EGotResponseBodyData:
      iPart = aTx.Response().Body();
      iPart->GetNextDataPart(iData);
      iOff = 0;
      break;
    case THTTPEvent::ESucceeded:
      if (iState == KStateSent) iState = KErrCorrupt;   // no response headers
      else if (iState == KStateHeaders) iState = KStateDone;
      break;
    case THTTPEvent::EFailed:
      // The framework ends a transaction whose status is not 2xx with EFailed, without an error event, also when the
      // whole response came (qembian 2026-12-15: 302 and 404). For Go that is a response like any other.
      if (iState == KStateHeaders && iLastError == KErrNone) iState = KStateDone;
      else if (iState >= 0 && iState != KStateDone) iState = iLastError < 0 ? iLastError : KErrGeneral;
      break;
    default:
      if (aEvent.iStatus < 0) {
        iLastError = aEvent.iStatus;
        RDebug::Printf("gosym http: transaction event %d", aEvent.iStatus);
      }
      break;
  }
}

TInt CGsTx::MHFRunError(TInt aError, RHTTPTransaction aTx, const THTTPEvent& /*aEvent*/) {
  aTx.Cancel();   // a leave in MHFRunL (no memory): end the transaction with that error
  if (iState >= 0) iState = aError;
  return KErrNone;
}

// Open, fill and submit the transaction of t.
void StartL(CGsTx& aT, RHTTPSession& aS, const char* method, int mlen, const char* url, int ulen, const char* hdrs,
            int hlen, const void* body, int blen) {
  CGsTx* t = &aT;
  RHTTPSession* s = &aS;
  TUriParser8 uri;
  User::LeaveIfError(uri.Parse(TPtrC8((const TUint8*)url, ulen)));
  RStringF m = s->StringPool().OpenFStringL(TPtrC8((const TUint8*)method, mlen));
  CleanupClosePushL(m);
  t->iTx = s->OpenTransactionL(uri, *t, m);
  t->iOpen = ETrue;
  CleanupStack::PopAndDestroy(&m);
  RHTTPHeaders headers = t->iTx.Request().GetHeaderCollection();
  TPtrC8 rest((const TUint8*)hdrs, hlen);
  while (rest.Length() > 0) {
    TInt end = rest.Find(_L8("\r\n"));
    TPtrC8 line = end < 0 ? rest : rest.Left(end);
    rest.Set(end < 0 ? TPtrC8() : rest.Mid(end + 2));
    TInt colon = line.Locate(':');
    if (colon <= 0) continue;
    TPtrC8 value = line.Mid(colon + 1);
    while (value.Length() > 0 && value[0] == ' ') value.Set(value.Mid(1));
    RStringF name = s->StringPool().OpenFStringL(line.Left(colon));
    CleanupClosePushL(name);
    headers.SetRawFieldL(name, value, _L8(","));
    CleanupStack::PopAndDestroy(&name);
  }
  if (blen > 0) {
    t->iBody = CGsBody::New(TPtrC8((const TUint8*)body, blen));
    if (!t->iBody) User::Leave(KErrNoMemory);
    t->iTx.Request().SetBody(*t->iBody);
  }
  t->iTx.SubmitL();
}

extern "C" {

// Start a request on network net (net.cpp; Go brings it up first). hdrs: "Name: value\r\n" lines (Go leaves out
// the ones the framework writes itself). Returns a transaction id or a Symbian error.
int gs_http_start(int net, const char* method, int mlen, const char* url, int ulen, const char* hdrs, int hlen,
                  const void* body, int blen) {
  RHTTPSession* s = NULL;
  TInt r = Session(net, s);
  if (r != KErrNone) return r;
  TInt id = -1;
  for (TInt i = 0; i < KMaxTx; i++) if (!gTx[i]) { id = i; break; }
  if (id < 0) return KErrOverflow;
  CGsTx* t = new CGsTx(net);
  if (!t) return KErrNoMemory;
  TRAP(r, StartL(*t, *s, method, mlen, url, ulen, hdrs, hlen, body, blen));
  if (r != KErrNone) { delete t; return r; }
  gTx[id] = t;
  return id;
}

// The transaction's state: 0 waiting for the response, 1 headers there (the body may follow), 2 complete, or a
// Symbian error.
int gs_http_state(int id) {
  if (id < 0 || id >= KMaxTx || !gTx[id]) return KErrBadHandle;
  return gTx[id]->iState;
}

// After state 1: the status code, and the reason and header lines into buf. Returns their length (more than max:
// call again with a larger buffer).
int gs_http_head(int id, int* status, void* buf, int max) {
  if (id < 0 || id >= KMaxTx || !gTx[id]) return KErrBadHandle;
  CGsTx* t = gTx[id];
  *status = t->iStatus;
  if (!t->iHead) return 0;
  TInt n = t->iHead->Length();
  if (n <= max) Mem::Copy(buf, t->iHead->Ptr(), n);
  return n;
}

// Copy body bytes: n > 0 bytes copied, 0 none yet (wait for an event), KErrEof the body is complete, or an error.
int gs_http_read(int id, void* buf, int max) {
  if (id < 0 || id >= KMaxTx || !gTx[id]) return KErrBadHandle;
  CGsTx* t = gTx[id];
  if (t->iPart) {
    TInt n = Min(max, t->iData.Length() - t->iOff);
    if (n > 0) Mem::Copy(buf, t->iData.Ptr() + t->iOff, n);
    t->iOff += n;
    if (t->iOff >= t->iData.Length()) {
      MHTTPDataSupplier* part = t->iPart;
      t->iPart = NULL;
      part->ReleaseData();   // the framework may deliver the next part
    }
    if (n > 0) return n;
  }
  if (t->iState == KStateDone) return KErrEof;
  if (t->iState < 0) return t->iState;
  return 0;
}

// End the transaction (cancelled if it still runs) and free its id.
void gs_http_close(int id) {
  if (id < 0 || id >= KMaxTx || !gTx[id]) return;
  CGsTx* t = gTx[id];
  gTx[id] = NULL;
  t->iPart = NULL;
  delete t;
}

// Network net was reset (net.cpp gs_net_reset_on): its session is closed as soon as no transaction uses it.
void gs_http_reset(int net) {
  if (net < 0 || net >= KMaxSessions || !gSes[net].iOpen) return;
  if (NetInUse(net)) gSes[net].iStale = ETrue;
  else CloseSession(net);
}

}  // extern "C"
