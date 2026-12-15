// gosym: the ETel third-party telephony API (CTelephony, etel3rdparty.lib) for gosym/symbian/telephony. Native
// backend.
//
// One CTelephony per process, made in the Go worker thread at the first use; its active objects run while Go waits
// (symrt.cpp Classify: CActiveScheduler::RunIfReady) and complete the requests of symrt.cpp's table (GsReqStart).
// CTelephony takes one outstanding request per operation, so each operation has one slot here: its request id and
// its data package. Go serialises the calls of a slot. After the request completed, gs_tel_take copies the result
// into numbers and UTF-8 strings ('\n' between strings) and frees the slot.
//
// Capabilities (CTelephony's documentation in the Symbian source, telephonyutils/etel3rdpartyapi/src/Telephony.cpp):
// none for all slots but EGetSubscriberId and the two network info slots (ReadDeviceData).
#include <e32base.h>
#include <etel3rdparty.h>
#include <utf.h>

TInt GsReqStart(TRequestStatus*& aStatus);   // symrt.cpp

namespace {

// Slots; the same numbers in go/symbian/telephony/telephony.go.
enum TSlotId {
  ESlotPhoneId, ESlotSubscriberId, ESlotFlightMode, ESlotIndicator, ESlotBattery, ESlotSignal, ESlotRegistration,
  ESlotNetworkInfo, ESlotNetworkName, ESlotOperatorName,
  // NotifyChange
  ESlotNotifyFlightMode, ESlotNotifyIndicator, ESlotNotifyBattery, ESlotNotifySignal, ESlotNotifyRegistration,
  ESlotNotifyNetworkInfo,
  ESlots
};

struct TSlot {
  TInt iReq;        // request id while one is outstanding, else -1
  TDes8* iPckg;     // the package CTelephony writes into (owned)
};

CTelephony* gTel = NULL;
TSlot gSlot[ESlots];
TBool gInit = EFalse;

// The data of each slot (CTelephony writes into them through the package until the request completes).
CTelephony::TPhoneIdV1 gPhoneId;
CTelephony::TSubscriberIdV1 gSubscriberId;
CTelephony::TFlightModeV1 gFlightMode[2];
CTelephony::TIndicatorV1 gIndicator[2];
CTelephony::TBatteryInfoV1 gBattery[2];
CTelephony::TSignalStrengthV1 gSignal[2];
CTelephony::TNetworkRegistrationV1 gRegistration[2];
CTelephony::TNetworkInfoV1 gNetworkInfo[2];
CTelephony::TNetworkNameV1 gNetworkName;
CTelephony::TOperatorNameV1 gOperatorName;

void Init() {
  if (gInit) return;
  for (TInt i = 0; i < ESlots; i++) { gSlot[i].iReq = -1; gSlot[i].iPckg = NULL; }
  gInit = ETrue;
}

const CTelephony::TCancellationRequest KCancel[ESlots] = {
  CTelephony::EGetPhoneIdCancel, CTelephony::EGetSubscriberIdCancel, CTelephony::EGetFlightModeCancel,
  CTelephony::EGetIndicatorCancel, CTelephony::EGetBatteryInfoCancel, CTelephony::EGetSignalStrengthCancel,
  CTelephony::EGetNetworkRegistrationStatusCancel, CTelephony::EGetCurrentNetworkInfoCancel,
  CTelephony::EGetCurrentNetworkNameCancel, CTelephony::EGetOperatorNameCancel,
  CTelephony::EFlightModeChangeCancel, CTelephony::EIndicatorChangeCancel, CTelephony::EBatteryInfoChangeCancel,
  CTelephony::ESignalStrengthChangeCancel, CTelephony::ENetworkRegistrationStatusChangeCancel,
  CTelephony::ECurrentNetworkInfoChangeCancel,
};

// Make the package for slot s and start its request on st.
TInt Issue(TInt s, TRequestStatus& st) {
  TDes8* p = NULL;
  switch (s) {
    case ESlotPhoneId: p = new CTelephony::TPhoneIdV1Pckg(gPhoneId); break;
    case ESlotSubscriberId: p = new CTelephony::TSubscriberIdV1Pckg(gSubscriberId); break;
    case ESlotFlightMode: p = new CTelephony::TFlightModeV1Pckg(gFlightMode[0]); break;
    case ESlotIndicator: p = new CTelephony::TIndicatorV1Pckg(gIndicator[0]); break;
    case ESlotBattery: p = new CTelephony::TBatteryInfoV1Pckg(gBattery[0]); break;
    case ESlotSignal: p = new CTelephony::TSignalStrengthV1Pckg(gSignal[0]); break;
    case ESlotRegistration: p = new CTelephony::TNetworkRegistrationV1Pckg(gRegistration[0]); break;
    case ESlotNetworkInfo: p = new CTelephony::TNetworkInfoV1Pckg(gNetworkInfo[0]); break;
    case ESlotNetworkName: p = new CTelephony::TNetworkNameV1Pckg(gNetworkName); break;
    case ESlotOperatorName: p = new CTelephony::TOperatorNameV1Pckg(gOperatorName); break;
    case ESlotNotifyFlightMode: p = new CTelephony::TFlightModeV1Pckg(gFlightMode[1]); break;
    case ESlotNotifyIndicator: p = new CTelephony::TIndicatorV1Pckg(gIndicator[1]); break;
    case ESlotNotifyBattery: p = new CTelephony::TBatteryInfoV1Pckg(gBattery[1]); break;
    case ESlotNotifySignal: p = new CTelephony::TSignalStrengthV1Pckg(gSignal[1]); break;
    case ESlotNotifyRegistration: p = new CTelephony::TNetworkRegistrationV1Pckg(gRegistration[1]); break;
    case ESlotNotifyNetworkInfo: p = new CTelephony::TNetworkInfoV1Pckg(gNetworkInfo[1]); break;
    default: return KErrArgument;
  }
  if (!p) return KErrNoMemory;
  gSlot[s].iPckg = p;
  switch (s) {
    case ESlotPhoneId: gTel->GetPhoneId(st, *p); break;
    case ESlotSubscriberId: gTel->GetSubscriberId(st, *p); break;
    case ESlotFlightMode: gTel->GetFlightMode(st, *p); break;
    case ESlotIndicator: gTel->GetIndicator(st, *p); break;
    case ESlotBattery: gTel->GetBatteryInfo(st, *p); break;
    case ESlotSignal: gTel->GetSignalStrength(st, *p); break;
    case ESlotRegistration: gTel->GetNetworkRegistrationStatus(st, *p); break;
    case ESlotNetworkInfo: gTel->GetCurrentNetworkInfo(st, *p); break;
    case ESlotNetworkName: gTel->GetCurrentNetworkName(st, *p); break;
    case ESlotOperatorName: gTel->GetOperatorName(st, *p); break;
    case ESlotNotifyFlightMode: gTel->NotifyChange(st, CTelephony::EFlightModeChange, *p); break;
    case ESlotNotifyIndicator: gTel->NotifyChange(st, CTelephony::EIndicatorChange, *p); break;
    case ESlotNotifyBattery: gTel->NotifyChange(st, CTelephony::EBatteryInfoChange, *p); break;
    case ESlotNotifySignal: gTel->NotifyChange(st, CTelephony::ESignalStrengthChange, *p); break;
    case ESlotNotifyRegistration: gTel->NotifyChange(st, CTelephony::ENetworkRegistrationStatusChange, *p); break;
    case ESlotNotifyNetworkInfo: gTel->NotifyChange(st, CTelephony::ECurrentNetworkInfoChange, *p); break;
  }
  return KErrNone;
}

// Append a UTF-16 descriptor as UTF-8 and a '\n' to out.
void Str(TDes8& aOut, const TDesC& aText) {
  TBuf8<160> u;
  CnvUtfConverter::ConvertFromUnicodeToUtf8(u, aText.Left(50));
  if (aOut.Length() + u.Length() + 1 <= aOut.MaxLength()) { aOut.Append(u); aOut.Append('\n'); }
}

}  // namespace

extern "C" {

// Make the process's CTelephony (once). Returns 0 or a Symbian error.
int gs_tel_open(void) {
  Init();
  if (gTel) return KErrNone;
  TRAPD(r, gTel = CTelephony::NewL());
  return r;
}

// Start the request of slot s. Returns a request id (poll it with gs_req_poll) or a Symbian error (KErrInUse while
// the slot has one outstanding).
int gs_tel_start(int s) {
  if (!gTel) return KErrNotReady;
  if (s < 0 || s >= ESlots) return KErrArgument;
  if (gSlot[s].iReq >= 0) return KErrInUse;
  TRequestStatus* st = NULL;
  TInt id = GsReqStart(st);
  if (id < 0) return id;
  TInt r = Issue(s, *st);
  if (r != KErrNone) {
    TRequestStatus* p = st;
    User::RequestComplete(p, r);   // the request table entry ends with the error; Go releases it
    return id;
  }
  gSlot[s].iReq = id;
  return id;
}

// After slot s's request completed: up to 8 numbers into w, the strings (UTF-8, each ended by '\n') into buf.
// Returns the length of the strings. Frees the slot (call before gs_req_release of its request).
int gs_tel_take(int s, int* w, void* buf, int max) {
  if (s < 0 || s >= ESlots) return KErrArgument;
  for (TInt i = 0; i < 8; i++) w[i] = 0;
  TPtr8 out((TUint8*)buf, 0, max);
  TInt k = s >= ESlotNotifyFlightMode ? 1 : 0;
  switch (s) {
    case ESlotPhoneId:
      Str(out, gPhoneId.iManufacturer); Str(out, gPhoneId.iModel); Str(out, gPhoneId.iSerialNumber);
      break;
    case ESlotSubscriberId: Str(out, gSubscriberId.iSubscriberId); break;
    case ESlotFlightMode: case ESlotNotifyFlightMode: w[0] = gFlightMode[k].iFlightModeStatus; break;
    case ESlotIndicator: case ESlotNotifyIndicator:
      w[0] = gIndicator[k].iIndicator; w[1] = gIndicator[k].iCapabilities;
      break;
    case ESlotBattery: case ESlotNotifyBattery: w[0] = gBattery[k].iStatus; w[1] = gBattery[k].iChargeLevel; break;
    case ESlotSignal: case ESlotNotifySignal: w[0] = gSignal[k].iSignalStrength; w[1] = gSignal[k].iBar; break;
    case ESlotRegistration: case ESlotNotifyRegistration: w[0] = gRegistration[k].iRegStatus; break;
    case ESlotNetworkInfo: case ESlotNotifyNetworkInfo: {
      CTelephony::TNetworkInfoV1& n = gNetworkInfo[k];
      w[0] = n.iMode; w[1] = n.iStatus; w[2] = n.iBandInfo; w[3] = n.iAccess; w[4] = n.iAreaKnown;
      w[5] = n.iLocationAreaCode; w[6] = n.iCellId;
      Str(out, n.iCountryCode); Str(out, n.iNetworkId); Str(out, n.iDisplayTag); Str(out, n.iShortName);
      Str(out, n.iLongName);
      break;
    }
    case ESlotNetworkName: Str(out, gNetworkName.iNetworkName); break;
    case ESlotOperatorName: Str(out, gOperatorName.iOperatorName); break;
  }
  delete gSlot[s].iPckg;
  gSlot[s].iPckg = NULL;
  gSlot[s].iReq = -1;
  return out.Length();
}

// Cancel slot s's outstanding request: it then completes (KErrCancel); Go still polls it, takes it and releases it.
void gs_tel_cancel(int s) {
  if (!gTel || s < 0 || s >= ESlots || gSlot[s].iReq < 0) return;
  gTel->CancelAsync(KCancel[s]);
}

}  // extern "C"
