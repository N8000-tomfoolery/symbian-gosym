// gosym: the Connection Monitor server (native backend; Go side: gosym/symbian/connmon).
//
// RConnectionMonitor (connmon.dll) reports connections (packet data, WLAN, CSD) and the cellular network: a
// connection created or deleted (with its data volumes), its status (nifvar.h progress), bearer, network status and
// registration, signal strength, packet data available. Events and the connection list need no capability; reading
// attributes passes the server's policy too (only KConnectionStop/KConnectionStopAll need NetworkServices +
// NetworkControl) [ConnMonServ.h/.cpp of the Symbian^3 source; inferred the same on 9.4].
//
// Events: NotifyEventL makes connmon's own active object in the Go thread; the runtime runs it while Go waits
// (symrt.cpp, CActiveScheduler::RunIfReady), and EventL queues a fixed record here. Go polls the queue
// (gs_cm_next). Attributes: one request at a time through symrt.cpp's request table (GsReqStart).
#include <e32base.h>
#include <rconnmon.h>

TInt GsReqStart(TRequestStatus*& aStatus);   // symrt.cpp

namespace {

const TInt KQueue = 64;
const TInt KRecWords = 7;   // type, connection id, subconnection id, value, downlink, uplink, extra

class CGsConnMonObserver : public MConnectionMonitorObserver {
public:
  void EventL(const CConnMonEventBase& aEvent);
};

RConnectionMonitor gMon;
TBool gOpen = EFalse;
TBool gWatching = EFalse;
CGsConnMonObserver gObs;
TUint32 gQueue[KQueue][KRecWords];
TInt gHead = 0, gCount = 0;
TUint gDropped = 0;

// The one attribute request.
TInt gReq = -1;
TInt gKind = 0;
TInt gInt = 0;
TUint gUint = 0;
TBool gBool = EFalse;
TBuf<KConnMonMaxStringAttributeLength> gStr;
TBuf8<256> gPckg;

void CGsConnMonObserver::EventL(const CConnMonEventBase& aEvent) {
  TUint32 r[KRecWords];
  Mem::FillZ(r, sizeof r);
  TInt type = aEvent.EventType();
  r[0] = (TUint32)type;
  r[1] = aEvent.ConnectionId();
  switch (type) {
    case EConnMonDeleteConnection: {
      const CConnMonDeleteConnection& e = static_cast<const CConnMonDeleteConnection&>(aEvent);
      r[3] = e.AuthoritativeDelete(); r[4] = e.DownlinkData(); r[5] = e.UplinkData();
      break;
    }
    case EConnMonCreateSubConnection:
      r[2] = static_cast<const CConnMonCreateSubConnection&>(aEvent).SubConnectionId();
      break;
    case EConnMonDeleteSubConnection: {
      const CConnMonDeleteSubConnection& e = static_cast<const CConnMonDeleteSubConnection&>(aEvent);
      r[2] = e.SubConnectionId(); r[3] = e.AuthoritativeDelete(); r[4] = e.DownlinkData(); r[5] = e.UplinkData();
      break;
    }
    case EConnMonDownlinkDataThreshold: {
      const CConnMonDownlinkDataThreshold& e = static_cast<const CConnMonDownlinkDataThreshold&>(aEvent);
      r[2] = e.SubConnectionId(); r[4] = e.DownlinkData();
      break;
    }
    case EConnMonUplinkDataThreshold: {
      const CConnMonUplinkDataThreshold& e = static_cast<const CConnMonUplinkDataThreshold&>(aEvent);
      r[2] = e.SubConnectionId(); r[5] = e.UplinkData();
      break;
    }
    case EConnMonNetworkStatusChange:
      r[3] = (TUint32)static_cast<const CConnMonNetworkStatusChange&>(aEvent).NetworkStatus();
      break;
    case EConnMonConnectionStatusChange: {
      const CConnMonConnectionStatusChange& e = static_cast<const CConnMonConnectionStatusChange&>(aEvent);
      r[2] = e.SubConnectionId(); r[3] = (TUint32)e.ConnectionStatus();
      break;
    }
    case EConnMonConnectionActivityChange: {
      const CConnMonConnectionActivityChange& e = static_cast<const CConnMonConnectionActivityChange&>(aEvent);
      r[2] = e.SubConnectionId(); r[3] = e.ConnectionActivity() ? 1 : 0;
      break;
    }
    case EConnMonNetworkRegistrationChange:
      r[3] = (TUint32)static_cast<const CConnMonNetworkRegistrationChange&>(aEvent).RegistrationStatus();
      break;
    case EConnMonBearerChange:
      r[3] = (TUint32)static_cast<const CConnMonBearerChange&>(aEvent).Bearer();
      break;
    case EConnMonSignalStrengthChange:
      r[3] = (TUint32)static_cast<const CConnMonSignalStrengthChange&>(aEvent).SignalStrength();
      break;
    case EConnMonBearerAvailabilityChange:
      r[3] = static_cast<const CConnMonBearerAvailabilityChange&>(aEvent).Availability() ? 1 : 0;
      break;
    case EConnMonTransmitPowerChange:
      r[3] = static_cast<const CConnMonTransmitPowerChange&>(aEvent).TransmitPower();
      break;
    case EConnMonBearerInfoChange:
      r[3] = (TUint32)static_cast<const CConnMonBearerInfoChange&>(aEvent).BearerInfo();
      break;
    case EConnMonBearerGroupChange: {
      const CConnMonBearerGroupChange& e = static_cast<const CConnMonBearerGroupChange&>(aEvent);
      TUint g1 = 0, g2 = 0;
      e.BearerGroups(g1, g2);
      r[3] = g1; r[6] = e.Internal() ? 1 : 0;
      break;
    }
    default:   // create connection, availability changes, packet data (un)available: type and id only
      break;
  }
  if (gCount == KQueue) { gDropped++; return; }
  Mem::Copy(gQueue[(gHead + gCount) % KQueue], r, sizeof r);
  gCount++;
}

}  // namespace

extern "C" {

int gs_cm_open(void) {
  if (gOpen) return KErrInUse;
  TRAPD(r, gMon.ConnectL());
  if (r == KErrNone) gOpen = ETrue;
  return r;
}

// Start the event notifications (connmon's active object in this thread).
int gs_cm_watch(void) {
  if (!gOpen) return KErrNotReady;
  if (gWatching) return KErrNone;
  TInt err = KErrNone;
  TRAPD(r, err = gMon.NotifyEventL(gObs));
  if (r == KErrNone) r = err;
  if (r == KErrNone) gWatching = ETrue;
  return r;
}

// Take the oldest queued event into out (7 words). Returns 1, or 0 when the queue is empty.
int gs_cm_next(unsigned* out) {
  if (gCount == 0) return 0;
  Mem::Copy(out, gQueue[gHead], sizeof gQueue[0]);
  gHead = (gHead + 1) % KQueue;
  gCount--;
  return 1;
}

unsigned gs_cm_dropped(void) { return gDropped; }

// Set an unsigned attribute (synchronous), for example a threshold that switches events on.
int gs_cm_set_uint(unsigned conn, unsigned sub, unsigned attr, unsigned v) {
  if (!gOpen) return KErrNotReady;
  return gMon.SetUintAttribute(conn, sub, attr, v);
}

// Connection count (asynchronous on the server): a request id; the count comes from gs_cm_take.
int gs_cm_count(void) {
  if (!gOpen) return KErrNotReady;
  if (gReq >= 0) return KErrInUse;
  TRequestStatus* st = NULL;
  TInt id = GsReqStart(st);
  if (id < 0) return id;
  gKind = 5; gUint = 0;
  gReq = id;
  gMon.GetConnectionCount(gUint, *st);
  return id;
}

// The connection at index (1-based, after gs_cm_count): its id and subconnection count.
int gs_cm_info(unsigned index, unsigned* id, unsigned* subs) {
  if (!gOpen) return KErrNotReady;
  TUint c = 0, s = 0;
  TInt r = gMon.GetConnectionInfo(index, c, s);
  *id = c; *subs = s;
  return r;
}

// Read an attribute. kind: 0 int, 1 uint, 2 bool, 3 string, 4 package (bytes). Returns a request id; the value
// comes from gs_cm_take.
int gs_cm_get(int kind, unsigned conn, unsigned sub, unsigned attr) {
  if (!gOpen) return KErrNotReady;
  if (gReq >= 0) return KErrInUse;
  if (kind < 0 || kind > 4) return KErrArgument;
  TRequestStatus* st = NULL;
  TInt id = GsReqStart(st);
  if (id < 0) return id;
  gKind = kind; gInt = 0; gUint = 0; gBool = EFalse; gStr.Zero(); gPckg.Zero();
  gReq = id;
  switch (kind) {
    case 0: gMon.GetIntAttribute(conn, sub, attr, gInt, *st); break;
    case 1: gMon.GetUintAttribute(conn, sub, attr, gUint, *st); break;
    case 2: gMon.GetBoolAttribute(conn, sub, attr, gBool, *st); break;
    case 3: gMon.GetStringAttribute(conn, sub, attr, gStr, *st); break;
    default: gMon.GetPckgAttribute(conn, sub, attr, gPckg, *st); break;
  }
  return id;
}

// After a request of gs_cm_count or gs_cm_get completed: the number in *v (int, uint or bool), a string (UTF-16LE)
// or package into buf (at most max bytes). Returns the byte length of buf's content. Call before gs_req_release.
int gs_cm_take(int* v, void* buf, int max) {
  gReq = -1;
  TInt n = 0;
  switch (gKind) {
    case 0: *v = gInt; break;
    case 1: case 5: *v = (TInt)gUint; break;
    case 2: *v = gBool ? 1 : 0; break;
    case 3: n = Min(gStr.Size(), max); Mem::Copy(buf, gStr.Ptr(), n); break;
    case 4: n = Min(gPckg.Length(), max); Mem::Copy(buf, gPckg.Ptr(), n); break;
  }
  return n;
}

// Cancel the outstanding attribute request (it completes with KErrCancel; Go still polls and releases it).
void gs_cm_cancel(void) {
  if (!gOpen || gReq < 0) return;
  static const TInt kReq[] = { EConnMonGetIntAttribute, EConnMonGetUintAttribute, EConnMonGetBoolAttribute,
                               EConnMonGetStringAttribute, EConnMonGetPckgAttribute };
  gMon.CancelAsyncRequest(gKind == 5 ? (TInt)EConnMonGetConnectionCount : kReq[gKind]);
}

void gs_cm_close(void) {
  if (gWatching) gMon.CancelNotifications();
  gWatching = EFalse;
  if (gOpen) gMon.Close();
  gOpen = EFalse;
  gReq = -1; gCount = 0; gHead = 0;
}

}  // extern "C"
