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
#include <securesocket.h>

const TInt GS_PENDING = -1000000;
const TInt GS_H_CONN = -1;
const TInt GS_H_DNS = -2;
const TInt KMaxSocks = 32;
const TInt GS_TX = 0x10000;
const TInt KRecvBuf = 4096;
const TInt KSendBuf = 8192;

enum TOpKind { EOpNone, EOpConnStart, EOpDns, EOpConnect, EOpSend, EOpRecv, EOpAccept, EOpTlsHandshake };
// Unconnected UDP uses EOpSend (SendTo) and EOpRecv (RecvFrom; the sender in TSock::iFrom).

// gosym's ALPN option for CSecureSocket (sslgo/gotlsd understand it; the stock ssl.dll returns an error):
// SetOpt with a comma-separated protocol list before the handshake, GetOpt for the negotiated protocol after it.
const TUint KSoGosymAlpn = 0xE58A;

struct TOp {
  TRequestStatus iStatus;
  TOpKind iKind;
  TBool iPending;
  TBool iConsumed;     // the thread's request signal for iStatus is already taken
  TInt iResult;        // result of the last finished operation
};

struct TSock {
  TSock() : iOpen(EFalse), iStream(EFalse), iRecvLen(0), iAccepted(-1), iTls(NULL) {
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
  TInetAddr iFrom;     // RecvFrom: the sender
  TInetAddr iTo;       // SendTo: the destination (must live until the send completes)
  CSecureSocket* iTls; // after gs_sock_tls_start: send and receive go through the phone's TLS (ssl.dll)
  TBuf8<256> iHost;
};

// Networks: one connection (RConnection) with its own DNS resolver each. Network 0 is the default connection of the
// program (gs_net_start: gosym.toml "iap" or the access point query); networks 1.. are one per access point that the
// program asks for (Go: symbian.Network), so that, for example, gohttpd sends each app's requests over the app's own
// access point. Handles: network n's connection start polls as -1-2n, its DNS lookup as -2-2n (GS_H_CONN, GS_H_DNS
// for network 0).
const TInt KMaxNets = 4;
struct TNet {
  RConnection iConn;
  TBool iUp;
  TInt iIap;
  TCommDbConnPref iPref;
  TOp iConnOp;
  RHostResolver iDns;
  TBool iDnsOpen;
  TOp iDnsOp;
  TNameEntry iDnsEntry;
  TBuf<256> iDnsName;
};
static RSocketServ gSs;
static TBool gSsOpen = EFalse;
static TNet gNets[KMaxNets];
static TSock* gSocks[KMaxSocks];

static TInt NetOfHandle(TInt h) { return (h < 0 && h >= -2 * KMaxNets) ? (-h - 1) / 2 : -1; }
static TBool ValidNet(TInt n) { return n >= 0 && n < KMaxNets; }

static TOp* OpFor(TInt h) {
  TInt n = NetOfHandle(h);
  if (n >= 0) return ((-h) & 1) ? &gNets[n].iConnOp : &gNets[n].iDnsOp;
  if (h >= 0 && h < KMaxSocks && gSocks[h]) return &gSocks[h]->iOp;
  TInt s = h & ~GS_TX;
  if ((h & GS_TX) && s >= 0 && s < KMaxSocks && gSocks[s]) return &gSocks[s]->iTx;
  return NULL;
}
static void Begin(TOp& aOp, TOpKind aKind) { aOp.iKind = aKind; aOp.iPending = ETrue; aOp.iConsumed = EFalse; }

extern "C" { extern volatile unsigned gs_wakeup_count; }   // e32glue.cpp

// For the event wait (symrt.cpp, gs_idle_wait): one signal was taken from the thread's request semaphore; if an
// operation here has completed and its signal is not yet taken, mark it taken (its owner then does not wait for it).
static TBool TakeOne(TOp& aOp) {
  if (aOp.iPending && !aOp.iConsumed && aOp.iStatus != KRequestPending) { aOp.iConsumed = ETrue; return ETrue; }
  return EFalse;
}
extern "C" int gs_net_take_signal(void) {
  for (TInt n = 0; n < KMaxNets; n++)
    if (TakeOne(gNets[n].iConnOp) || TakeOne(gNets[n].iDnsOp)) return 1;
  for (TInt i = 0; i < KMaxSocks; i++)
    if (gSocks[i] && (TakeOne(gSocks[i]->iOp) || TakeOne(gSocks[i]->iTx))) return 1;
  return 0;
}

// Wait at most aMs for aOp. Returns ETrue when it has completed (its signal taken).
static TBool Wait(TOp& aOp, TInt aMs) {
  if (aOp.iStatus == KRequestPending && aMs > 0) {
    RTimer t;
    if (t.CreateLocal() == KErrNone) {
      TRequestStatus ts;
      t.After(ts, aMs * 1000);
      // Wait for our request or the timer, and run the active objects that become ready meanwhile:
      // CSecureSocket and ssl.dll work through active objects in this thread. Signals for anything else
      // (another operation of this file) are put back for their owner.
      TInt stray = 0;
      for (;;) {
        User::WaitForAnyRequest();
        gs_wakeup_count++;
        if (aOp.iStatus != KRequestPending) { aOp.iConsumed = ETrue; break; }
        if (ts != KRequestPending) break;               // the timer's signal
        TInt err;
        if (!CActiveScheduler::RunIfReady(err, CActive::EPriorityIdle)) stray++;
      }
      if (ts == KRequestPending) { t.Cancel(); User::WaitForRequest(ts); }
      t.Close();
      while (stray-- > 0) RThread().RequestSignal();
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
    case EOpConnStart: {
      TNet& t = gNets[NetOfHandle(aH)];
      if (err == KErrNone) {
        TUint32 iap = 0;
        t.iConn.GetIntSetting(_L("IAP\\Id"), iap);
        t.iIap = (TInt)iap; t.iUp = ETrue;
        RDebug::Printf("gosym net: network %d up, IAP %d", NetOfHandle(aH), t.iIap);
        return t.iIap;
      }
      RDebug::Printf("gosym net: network %d start failed %d", NetOfHandle(aH), err);
      t.iConn.Close();
      return err;
    }
    case EOpDns:
      if (err != KErrNone) return err;
      {
        TInetAddr a(gNets[NetOfHandle(aH)].iDnsEntry().iAddr);
        if (a.Family() == KAfInet6 && a.IsV4Mapped()) a.ConvertToV4();
        return a.Family() == KAfInet ? KErrNone : KErrNotSupported;
      }
    case EOpRecv:
      if (err == KErrEof || err == KErrSSLAlertCloseNotify) return 0;   // end of stream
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
  TInt n = NetOfHandle(h);
  if (n >= 0 && ((-h) & 1)) gNets[n].iConn.Close();   // cancels Start
  else if (n >= 0) gNets[n].iDns.Cancel();
  else {
    RSocket& so = gSocks[h & ~GS_TX]->iSock;
    switch (op->iKind) {                            // only this direction: the other one may still run
      case EOpSend: if (gSocks[h & ~GS_TX]->iTls) gSocks[h & ~GS_TX]->iTls->CancelSend(); else so.CancelSend(); break;
      case EOpRecv: if (gSocks[h]->iTls) gSocks[h]->iTls->CancelRecv(); else so.CancelRecv(); break;
      case EOpTlsHandshake: gSocks[h]->iTls->CancelHandshake(); break;
      case EOpConnect: so.CancelConnect(); break;
      case EOpAccept: so.CancelAccept(); break;
      default: so.CancelAll();
    }
  }
  Wait(*op, 0x7fffffff / 1000);
  op->iPending = EFalse; op->iResult = KErrCancel;
}

// Start network n. aIap > 0: that access point, no query. Otherwise the access point query.
// Returns the IAP when it is already up, else GS_PENDING (poll -1-2n).
int gs_net_start_on(int n, int aIap) {
  if (!ValidNet(n)) return KErrArgument;
  TNet& t = gNets[n];
  if (t.iUp) return t.iIap;
  if (t.iConnOp.iPending) return GS_PENDING;
  if (!gSsOpen) {
    TInt err = gSs.Connect();
    if (err != KErrNone) return err;
    gSsOpen = ETrue;
  }
  TInt err = t.iConn.Open(gSs);
  if (err != KErrNone) return err;
  t.iPref = TCommDbConnPref();
  if (aIap > 0) { t.iPref.SetIapId(aIap); t.iPref.SetDialogPreference(ECommDbDialogPrefDoNotPrompt); }
  else t.iPref.SetDialogPreference(ECommDbDialogPrefPrompt);
  RDebug::Printf("gosym net: starting network %d, IAP %d (0 = ask)", n, aIap);
  Begin(t.iConnOp, EOpConnStart);
  t.iConn.Start(t.iPref, t.iConnOp.iStatus);
  return GS_PENDING;
}
int gs_net_iap_on(int n) { return ValidNet(n) && gNets[n].iUp ? gNets[n].iIap : 0; }
// Network n went down (KErrNotReady from a socket or DNS after a network change): forget it, so that the next
// gs_net_start_on starts a new one. Sockets on the old connection fail from now on; Go closes them.
void gs_net_reset_on(int n) {
  if (!ValidNet(n)) return;
  TNet& t = gNets[n];
  if (t.iConnOp.iPending) return;                    // a start runs: it decides
  if (t.iDnsOpen) { t.iDns.Close(); t.iDnsOpen = EFalse; }
  if (t.iUp) { t.iConn.Close(); t.iUp = EFalse; }
  RDebug::Printf("gosym net: network %d reset (IAP %d): the next use starts a new one", n, t.iIap);
}
// For tests (net_test.go): stop network n's interface, as a network change does (every client of it). NetworkControl.
int gs_net_stop_on(int n) { return ValidNet(n) && gNets[n].iUp ? gNets[n].iConn.Stop(RConnection::EStopNormal) : KErrNotReady; }

// DNS on network n: start, poll -2-2n, then gs_dns_addr_on(n) gives the IPv4 address (host byte order).
int gs_dns_start_on(int n, const char* aName, int aLen) {
  if (!ValidNet(n) || !gNets[n].iUp) return KErrNotReady;
  TNet& t = gNets[n];
  if (t.iDnsOp.iPending) return KErrInUse;          // one lookup at a time per network (Go serializes; never panic)
  if (!t.iDnsOpen) {
    TInt err = t.iDns.Open(gSs, KAfInet, KProtocolInetUdp, t.iConn);
    if (err != KErrNone) return err;
    t.iDnsOpen = ETrue;
  }
  t.iDnsName.Copy(TPtrC8((const TUint8*)aName, Min(aLen, t.iDnsName.MaxLength())));
  Begin(t.iDnsOp, EOpDns);
  t.iDns.GetByName(t.iDnsName, t.iDnsEntry, t.iDnsOp.iStatus);
  return GS_PENDING;
}
unsigned gs_dns_addr_on(int n) {
  if (!ValidNet(n)) return 0;
  TInetAddr a(gNets[n].iDnsEntry().iAddr);
  if (a.Family() == KAfInet6 && a.IsV4Mapped()) a.ConvertToV4();
  return a.Address();
}

// Sockets on network n.
int gs_sock_open_on(int n, int aStream) {
  if (!ValidNet(n) || !gNets[n].iUp) return KErrNotReady;
  RConnection& conn = gNets[n].iConn;
  TInt h = 0;
  while (h < KMaxSocks && gSocks[h]) h++;
  if (h == KMaxSocks) return KErrOverflow;
  TSock* s = new TSock;
  if (!s) return KErrNoMemory;
  TInt err = aStream ? s->iSock.Open(gSs, KAfInet, KSockStream, KProtocolInetTcp, conn)
                     : s->iSock.Open(gSs, KAfInet, KSockDatagram, KProtocolInetUdp, conn);
  if (err != KErrNone) { delete s; return err; }
  s->iOpen = ETrue; s->iStream = aStream;
  gSocks[h] = s;
  return h;
}

// Network 0, the program's default connection (the functions before networks).
int gs_net_start(int aIap) { return gs_net_start_on(0, aIap); }
int gs_net_iap(void) { return gs_net_iap_on(0); }
void gs_net_reset(void) { gs_net_reset_on(0); }
int gs_net_stop(void) { return gs_net_stop_on(0); }
int gs_dns_start(const char* aName, int aLen) { return gs_dns_start_on(0, aName, aLen); }
unsigned gs_dns_addr(void) { return gs_dns_addr_on(0); }
int gs_sock_open(int aStream) { return gs_sock_open_on(0, aStream); }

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
  if (aPort != 0) gSocks[h]->iSock.SetOpt(KSoReuseAddr, KSolInetIp, 1);   // needs NetworkControl; pointless for 0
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
  if (s->iTls) s->iTls->Send(s->iSend, s->iTx.iStatus);
  else s->iSock.Send(s->iSend, 0, s->iTx.iStatus);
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
  if (s->iTls) s->iTls->RecvOneOrMore(s->iRecv, s->iOp.iStatus, s->iXfr);
  else if (s->iStream) s->iSock.RecvOneOrMore(s->iRecv, 0, s->iOp.iStatus, s->iXfr);
  else s->iSock.Recv(s->iRecv, 0, s->iOp.iStatus);
  return GS_PENDING;
}
// Unconnected UDP. Send up to KSendBuf bytes to aIp:aPort; poll h | GS_TX (returns the bytes sent).
int gs_sock_sendto(int h, const void* aBuf, int aLen, unsigned aIp, int aPort) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TSock* s = gSocks[h];
  if (s->iTx.iPending) return KErrInUse;
  s->iSend.Copy(TPtrC8((const TUint8*)aBuf, Min(aLen, KSendBuf)));
  s->iTo = TInetAddr(aIp, aPort);
  Begin(s->iTx, EOpSend);
  s->iSock.SendTo(s->iSend, s->iTo, 0, s->iTx.iStatus);
  return GS_PENDING;
}
// Receive one datagram (poll h: its length); gs_sock_take copies it, gs_sock_from gives the sender.
int gs_sock_recvfrom(int h, int aMax) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TSock* s = gSocks[h];
  if (s->iRecvLen > 0) return s->iRecvLen;
  if (s->iOp.iPending) return KErrInUse;
  s->iRecv.SetMax();
  s->iRecv.SetLength(Min(Max(aMax, 1), KRecvBuf));
  Begin(s->iOp, EOpRecv);
  s->iSock.RecvFrom(s->iRecv, s->iFrom, 0, s->iOp.iStatus);
  return GS_PENDING;
}
int gs_sock_from(int h, unsigned* aIp, int* aPort) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TInetAddr a = gSocks[h]->iFrom;
  if (a.Family() == KAfInet6 && a.IsV4Mapped()) a.ConvertToV4();
  *aIp = a.Address(); *aPort = (int)a.Port();
  return KErrNone;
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
  if (s->iTls) { s->iTls->Close(); delete s->iTls; s->iTls = NULL; }   // Close also closes the socket
  s->iSock.Close();
  delete s; gSocks[h] = NULL;
  return KErrNone;
}
// TLS through the phone's own stack (CSecureSocket, which loads ssl.dll: the ROM's or a replacement such as
// sslgo). On a connected TCP socket; poll h for the handshake. aAlpn: comma-separated protocols or empty.
int gs_sock_tls_start(int h, const char* aHost, int aHostLen, const char* aAlpn, int aAlpnLen) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h]) return KErrBadHandle;
  TSock* s = gSocks[h];
  if (s->iTls) return KErrAlreadyExists;
  if (s->iOp.iPending || s->iTx.iPending) return KErrInUse;
  TRAPD(err, s->iTls = CSecureSocket::NewL(s->iSock, _L("TLS1.0")));
  if (err != KErrNone) { s->iTls = NULL; return err; }
  s->iTls->SetDialogMode(EDialogModeUnattended);   // a bad certificate fails; no dialog from a background program
  s->iHost.Copy(TPtrC8((const TUint8*)aHost, Min(aHostLen, s->iHost.MaxLength())));
  s->iTls->SetOpt(KSoSSLDomainName, KSolInetSSL, s->iHost);   // SNI and the host name check
  if (aAlpnLen > 0) {
    TPtrC8 alpn((const TUint8*)aAlpn, aAlpnLen);
    s->iTls->SetOpt(KSoGosymAlpn, KSolInetSSL, alpn);          // ignored by a stack without ALPN
  }
  Begin(s->iOp, EOpTlsHandshake);
  s->iTls->StartClientHandshake(s->iOp.iStatus);
  return GS_PENDING;
}
// The protocol ALPN chose (copied to aBuf), 0 when none, < 0 when the TLS stack has no ALPN.
int gs_sock_tls_alpn(int h, char* aBuf, int aMax) {
  if (h < 0 || h >= KMaxSocks || !gSocks[h] || !gSocks[h]->iTls) return KErrBadHandle;
  TBuf8<32> p;
  TInt err = gSocks[h]->iTls->GetOpt(KSoGosymAlpn, KSolInetSSL, p);
  if (err != KErrNone) return err;
  TInt n = Min(p.Length(), aMax);
  Mem::Copy(aBuf, p.Ptr(), n);
  return n;
}
// The phone's IPv4 address on the connection (host byte order), 0 when unknown.
unsigned gs_net_local_ip_on(int n) {
  if (!ValidNet(n) || !gNets[n].iUp) return 0;
  RConnection& gConn = gNets[n].iConn;
  RSocket u;
  if (u.Open(gSs, KAfInet, KSockDatagram, KProtocolInetUdp, gConn) != KErrNone) return 0;
  TInetAddr peer(INET_ADDR(10, 0, 0, 1), 9);
  TRequestStatus st; u.Connect(peer, st); User::WaitForRequest(st);
  TInetAddr me; u.LocalName(me);
  u.Close();
  if (me.Family() == KAfInet6 && me.IsV4Mapped()) me.ConvertToV4();
  return st.Int() == KErrNone ? me.Address() : 0;
}
unsigned gs_net_local_ip(void) { return gs_net_local_ip_on(0); }

}  // extern "C"

#include "gosym-config.h"
#ifndef GOSYM_IAP
#define GOSYM_IAP 0
#endif
extern "C" int gs_net_default_iap(void) { return GOSYM_IAP; }

// For httpglue.cpp (the system HTTP session of network n runs on its connection): the socket server and network n's
// RConnection, while the network is up.
TInt GsNetHandles(TInt aNet, RSocketServ*& aSs, RConnection*& aConn) {
  if (!ValidNet(aNet) || !gNets[aNet].iUp) return KErrNotReady;
  aSs = &gSs;
  aConn = &gNets[aNet].iConn;
  return KErrNone;
}
