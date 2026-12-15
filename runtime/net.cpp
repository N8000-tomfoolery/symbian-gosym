// gosym: networking for the native backend (TinyGo's net package through a netdev, gosym/go/symbian/net_native.go).
//
// One RConnection for the process (one access point query per process, not one per socket): started on first use, with
// the access point query (ECommDbDialogPrefPrompt) when no IAP is set, or the given IAP without a query. Sockets
// and DNS run on it. Everything runs in the worker thread that runs Go.
//
// Operations are asynchronous: Go starts one (it returns GS_PENDING), then calls gs_net_poll(h, ms) until it
// completes, and yields to other goroutines between polls. gs_net_poll waits at most ms for the completion.
// Handles: GS_H_CONN (the connection), GS_H_DNS (the resolver), 0..KMaxSocks-1 (sockets: receive, connect, accept),
// socket | GS_TX (the socket's send). Send and receive are separate operations, so one goroutine can send while
// another waits in a receive (Go's net/http does: a read loop and a write loop per connection).
// Results: >= 0 success, < 0 a Symbian error code (KErrNotFound -1, KErrCancel -3, KErrEof -25,
// KErrCouldNotConnect -34, KErrTimedOut -33, KErrDisconnected -36, ...), GS_PENDING while running.
#include <e32base.h>
#include <e32debug.h>
#include <es_sock.h>
#include <in_sock.h>
#include <commdbconnpref.h>

const TInt GS_PENDING = -1000000;
const TInt GS_H_CONN = -1;
const TInt GS_H_DNS = -2;
const TInt KMaxSocks = 32;
const TInt GS_TX = 0x10000;
const TInt KRecvBuf = 4096;
const TInt KSendBuf = 8192;

enum TOpKind { EOpNone, EOpConnStart, EOpDns, EOpConnect, EOpSend, EOpRecv, EOpAccept };

struct TOp {
  TRequestStatus iStatus;
  TOpKind iKind;
  TBool iPending;
  TBool iConsumed;     // the thread's request signal for iStatus is already taken
  TInt iResult;        // result of the last finished operation
};

struct TSock {
  TSock() : iOpen(EFalse), iStream(EFalse), iRecvLen(0), iAccepted(-1) {
    iOp.iKind = EOpNone; iOp.iPending = EFalse; iOp.iConsumed = EFalse; iOp.iResult = 0;
    iTx.iKind = EOpNone; iTx.iPending = EFalse; iTx.iConsumed = EFalse; iTx.iResult = 0;
  }
  TBool iOpen;
  TBool iStream;
  RSocket iSock;
  TOp iOp;             // receive, connect, accept
  TOp iTx;             // send
  TSockXfrLength iXfr;
  TBuf8<KRecvBuf> iRecv;
  TInt iRecvLen;       // bytes in iRecv not yet taken
  TBuf8<KSendBuf> iSend;
  TInt iAccepted;      // accept: handle of the new socket
};

static RSocketServ gSs;
static RConnection gConn;
static TBool gSsOpen = EFalse, gConnUp = EFalse;
static TInt gIap = 0;
static TCommDbConnPref gPref;
static TOp gConnOp;
static RHostResolver gDns;
static TBool gDnsOpen = EFalse;
static TOp gDnsOp;
static TNameEntry gDnsEntry;
static TBuf<256> gDnsName;
static TSock* gSocks[KMaxSocks];

static TOp* OpFor(TInt h) {
  if (h == GS_H_CONN) return &gConnOp;
  if (h == GS_H_DNS) return &gDnsOp;
  if (h >= 0 && h < KMaxSocks && gSocks[h]) return &gSocks[h]->iOp;
  TInt s = h & ~GS_TX;
  if ((h & GS_TX) && s >= 0 && s < KMaxSocks && gSocks[s]) return &gSocks[s]->iTx;
  return NULL;
}
static void Begin(TOp& aOp, TOpKind aKind) { aOp.iKind = aKind; aOp.iPending = ETrue; aOp.iConsumed = EFalse; }

// Wait at most aMs for aOp. Returns ETrue when it has completed (its signal taken).
static TBool Wait(TOp& aOp, TInt aMs) {
  if (aOp.iStatus == KRequestPending && aMs > 0) {
    RTimer t;
    if (t.CreateLocal() == KErrNone) {
      TRequestStatus ts;
      t.After(ts, aMs * 1000);
      User::WaitForRequest(aOp.iStatus, ts);   // takes one signal: ours or the timer's
      if (aOp.iStatus != KRequestPending) {
        aOp.iConsumed = ETrue;
        t.Cancel();
        User::WaitForRequest(ts);
      }
      t.Close();
    }
  }
  if (aOp.iStatus == KRequestPending) return EFalse;
  if (!aOp.iConsumed) { User::WaitForRequest(aOp.iStatus); aOp.iConsumed = ETrue; }
  return ETrue;
}

// What a finished operation returns to Go.
static TInt Finish(TInt aH, TOp& aOp) {
  TInt err = aOp.iStatus.Int();
  aOp.iPending = EFalse;
  switch (aOp.iKind) {
    case EOpConnStart:
      if (err == KErrNone) {
        TUint32 iap = 0;
        gConn.GetIntSetting(_L("IAP\\Id"), iap);
        gIap = (TInt)iap; gConnUp = ETrue;
        RDebug::Printf("gosym net: connection up, IAP %d", gIap);
        return gIap;
      }
      RDebug::Printf("gosym net: connection start failed %d", err);
      gConn.Close();
      return err;
    case EOpDns:
      if (err != KErrNone) return err;
      {
        TInetAddr a(gDnsEntry().iAddr);
        if (a.Family() == KAfInet6 && a.IsV4Mapped()) a.ConvertToV4();
        return a.Family() == KAfInet ? KErrNone : KErrNotSupported;
      }
    case EOpRecv:
      if (err == KErrEof) return 0;                 // end of stream
      if (err != KErrNone) return err;
      { TSock* s = gSocks[aH]; s->iRecvLen = s->iRecv.Length(); return s->iRecvLen; }
    case EOpSend:
      if (err != KErrNone) return err;
      return gSocks[aH & ~GS_TX]->iSend.Length();
    case EOpAccept:
      if (err != KErrNone) {
        TSock* n = gSocks[gSocks[aH]->iAccepted];
        n->iSock.Close(); delete n; gSocks[gSocks[aH]->iAccepted] = NULL;
        return err;
      }
      return gSocks[aH]->iAccepted;
    default:
      return err;
  }
}

extern "C" {

int gs_net_poll(int h, int ms) {
  TOp* op = OpFor(h);
  if (!op) return KErrBadHandle;
  if (!op->iPending) return op->iResult;
  if (!Wait(*op, ms)) return GS_PENDING;
  op->iResult = Finish(h, *op);
  return op->iResult;
}

void gs_net_cancel(int h) {
  TOp* op = OpFor(h);
  if (!op || !op->iPending) return;
  if (h == GS_H_CONN) gConn.Close();                // cancels Start
  else if (h == GS_H_DNS) gDns.Cancel();
  else {
    RSocket& so = gSocks[h & ~GS_TX]->iSock;
    switch (op->iKind) {                            // only this direction: the other one may still run
      case EOpSend: so.CancelSend(); break;
      case EOpRecv: so.CancelRecv(); break;
      case EOpConnect: so.CancelConnect(); break;
      case EOpAccept: so.CancelAccept(); break;
      default: so.CancelAll();
    }
  }
  Wait(*op, 0x7fffffff / 1000);
  op->iPending = EFalse; op->iResult = KErrCancel;
}

// Start the connection. aIap > 0: that access point, no query. Otherwise the access point query.
// Returns the IAP when it is already up, else GS_PENDING (poll GS_H_CONN).
int gs_net_start(int aIap) {
  if (gConnUp) return gIap;
  if (gConnOp.iPending) return GS_PENDING;
  if (!gSsOpen) {
    TInt err = gSs.Connect();
    if (err != KErrNone) return err;
    gSsOpen = ETrue;
  }
  TInt err = gConn.Open(gSs);
  if (err != KErrNone) return err;
  gPref = TCommDbConnPref();
  if (aIap > 0) { gPref.SetIapId(aIap); gPref.SetDialogPreference(ECommDbDialogPrefDoNotPrompt); }
  else gPref.SetDialogPreference(ECommDbDialogPrefPrompt);
  RDebug::Printf("gosym net: starting connection, IAP %d (0 = ask)", aIap);
  Begin(gConnOp, EOpConnStart);
  gConn.Start(gPref, gConnOp.iStatus);
  return GS_PENDING;
}
int gs_net_iap(void) { return gConnUp ? gIap : 0; }

// DNS: start, poll GS_H_DNS, then gs_dns_addr() gives the IPv4 address (host byte order).
int gs_dns_start(const char* aName, int aLen) {
  if (!gConnUp) return KErrNotReady;
  if (gDnsOp.iPending) return KErrInUse;            // one lookup at a time (Go serializes; never panic)
  if (!gDnsOpen) {
    TInt err = gDns.Open(gSs, KAfInet, KProtocolInetUdp, gConn);
    if (err != KErrNone) return err;
    gDnsOpen = ETrue;
  }
  gDnsName.Copy(TPtrC8((const TUint8*)aName, Min(aLen, gDnsName.MaxLength())));
  Begin(gDnsOp, EOpDns);
  gDns.GetByName(gDnsName, gDnsEntry, gDnsOp.iStatus);
  return GS_PENDING;
}
unsigned gs_dns_addr(void) {
  TInetAddr a(gDnsEntry().iAddr);
  if (a.Family() == KAfInet6 && a.IsV4Mapped()) a.ConvertToV4();
  return a.Address();
}

// Sockets.
int gs_sock_open(int aStream) {
  if (!gConnUp) return KErrNotReady;
  TInt h = 0;
  while (h < KMaxSocks && gSocks[h]) h++;
  if (h == KMaxSocks) return KErrOverflow;
  TSock* s = new TSock;
  if (!s) return KErrNoMemory;
  TInt err = aStream ? s->iSock.Open(gSs, KAfInet, KSockStream, KProtocolInetTcp, gConn)
                     : s->iSock.Open(gSs, KAfInet, KSockDatagram, KProtocolInetUdp, gConn);
  if (err != KErrNone) { delete s; return err; }
  s->iOpen = ETrue; s->iStream = aStream;
  gSocks[h] = s;
  return h;
}
int gs_sock_connect(int h, unsigned aIp, int aPort) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TSock* s = gSocks[h];
  TInetAddr a(aIp, aPort);
  Begin(s->iOp, EOpConnect);
  s->iSock.Connect(a, s->iOp.iStatus);
  return GS_PENDING;
}
int gs_sock_bind(int h, int aPort) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  gSocks[h]->iSock.SetOpt(KSoReuseAddr, KSolInetIp, 1);
  TInetAddr a(KInetAddrAny, aPort);
  return gSocks[h]->iSock.Bind(a);
}
int gs_sock_listen(int h, int aBacklog) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  return gSocks[h]->iSock.Listen(aBacklog > 0 ? aBacklog : 5);
}
int gs_sock_accept(int h) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TInt n = 0;
  while (n < KMaxSocks && gSocks[n]) n++;
  if (n == KMaxSocks) return KErrOverflow;
  TSock* b = new TSock;
  if (!b) return KErrNoMemory;
  TInt err = b->iSock.Open(gSs);                     // blank socket for Accept
  if (err != KErrNone) { delete b; return err; }
  b->iOpen = ETrue; b->iStream = ETrue;
  gSocks[n] = b;
  gSocks[h]->iAccepted = n;
  Begin(gSocks[h]->iOp, EOpAccept);
  gSocks[h]->iSock.Accept(b->iSock, gSocks[h]->iOp.iStatus);
  return GS_PENDING;
}
// The peer of a connected or accepted socket.
int gs_sock_remote(int h, unsigned* aIp, int* aPort) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TInetAddr a; gSocks[h]->iSock.RemoteName(a);
  if (a.Family() == KAfInet6 && a.IsV4Mapped()) a.ConvertToV4();
  *aIp = a.Address(); *aPort = (int)a.Port();
  return KErrNone;
}
// Send up to KSendBuf bytes (copied). Poll h | GS_TX; it returns the number of bytes sent.
int gs_sock_send(int h, const void* aBuf, int aLen) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TSock* s = gSocks[h];
  s->iSend.Copy(TPtrC8((const TUint8*)aBuf, Min(aLen, KSendBuf)));
  if (s->iTx.iPending) return KErrInUse;            // one send at a time per socket
  Begin(s->iTx, EOpSend);
  s->iSock.Send(s->iSend, 0, s->iTx.iStatus);
  return GS_PENDING;
}
// Receive up to KRecvBuf bytes. Poll returns the length (0 = end of stream); gs_sock_take copies it out.
int gs_sock_recv(int h, int aMax) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TSock* s = gSocks[h];
  if (s->iRecvLen > 0) return s->iRecvLen;          // data from an earlier receive is still there
  if (s->iOp.iPending) return KErrInUse;             // one receive at a time per socket
  s->iRecv.SetMax();
  s->iRecv.SetLength(Min(Max(aMax, 1), KRecvBuf));
  Begin(s->iOp, EOpRecv);
  if (s->iStream) s->iSock.RecvOneOrMore(s->iRecv, 0, s->iOp.iStatus, s->iXfr);
  else s->iSock.Recv(s->iRecv, 0, s->iOp.iStatus);
  return GS_PENDING;
}
int gs_sock_take(int h, void* aDst, int aMax) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TSock* s = gSocks[h];
  TInt n = Min(aMax, s->iRecvLen);
  TInt off = s->iRecv.Length() - s->iRecvLen;
  Mem::Copy(aDst, s->iRecv.Ptr() + off, n);
  s->iRecvLen -= n;
  return n;
}
int gs_sock_close(int h) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TSock* s = gSocks[h];
  if (s->iTx.iPending) gs_net_cancel(h | GS_TX);
  if (s->iOp.iPending) gs_net_cancel(h);
  s->iSock.Close();
  delete s; gSocks[h] = NULL;
  return KErrNone;
}
// The phone's IPv4 address on the connection (host byte order), 0 when unknown.
unsigned gs_net_local_ip(void) {
  if (!gConnUp) return 0;
  RSocket u;
  if (u.Open(gSs, KAfInet, KSockDatagram, KProtocolInetUdp, gConn) != KErrNone) return 0;
  TInetAddr peer(INET_ADDR(10, 0, 0, 1), 9);
  TRequestStatus st; u.Connect(peer, st); User::WaitForRequest(st);
  TInetAddr me; u.LocalName(me);
  u.Close();
  if (me.Family() == KAfInet6 && me.IsV4Mapped()) me.ConvertToV4();
  return st.Int() == KErrNone ? me.Address() : 0;
}

}  // extern "C"

#include "gosym-config.h"
#ifndef GOSYM_IAP
#define GOSYM_IAP 0
#endif
extern "C" int gs_net_default_iap(void) { return GOSYM_IAP; }
