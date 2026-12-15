// gosym: vibration and lights through HWRM (S60 Hardware Resource Manager; native backend; Go side:
// gosym/symbian/hwrm). The client objects are made at the first use and kept. Calls are synchronous; the HWRM server
// times the vibration and the light by itself. hwrmvibraclient.lib and hwrmlightclient.lib are on every S60 3rd and
// 5th Edition phone, so every native program links them.
#include <e32base.h>
#include <hwrmvibra.h>
#include <hwrmlight.h>

namespace {
CHWRMVibra* gVibra = NULL;
CHWRMLight* gLight = NULL;

TInt Vibra() {
  if (gVibra) return KErrNone;
  TRAPD(r, gVibra = CHWRMVibra::NewL());
  return r;
}
TInt Light() {
  if (gLight) return KErrNone;
  TRAPD(r, gLight = CHWRMLight::NewL());
  return r;
}
}  // namespace

extern "C" {

// Vibrate for ms milliseconds; intensity -100..100 (0: the phone's default). The user's profile setting "Vibrating
// alert" off gives KErrAccessDenied (HWRM's rule; it cannot be overridden by an application).
int gs_vibra_start(int ms, int intensity) {
  TInt r = Vibra();
  if (r != KErrNone) return r;
  if (intensity == 0) { TRAP(r, gVibra->StartVibraL(ms)); }
  else { TRAP(r, gVibra->StartVibraL(ms, intensity)); }
  return r;
}

int gs_vibra_stop(void) {
  TInt r = Vibra();
  if (r != KErrNone) return r;
  TRAP(r, gVibra->StopVibraL());
  return r;
}

// The profile's vibration setting: 1 on, 0 off, or a Symbian error (unknown).
int gs_vibra_enabled(void) {
  TInt r = Vibra();
  if (r != KErrNone) return r;
  switch (gVibra->VibraSettings()) {
    case CHWRMVibra::EVibraModeON: return 1;
    case CHWRMVibra::EVibraModeOFF: return 0;
    default: return KErrUnknown;
  }
}

// Lights of target (CHWRMLight::TLightTarget bits: 1 display, 2 keyboard). mode 0 off, 1 on, 2 blink. duration ms
// (0: until changed); intensity 1..100 (0: the phone's default); onMs/offMs: the blink cycle (0: the default).
int gs_light(int target, int mode, int duration, int intensity, int onMs, int offMs) {
  TInt r = Light();
  if (r != KErrNone) return r;
  switch (mode) {
    case 0: TRAP(r, gLight->LightOffL(target, duration, ETrue)); break;
    case 1: TRAP(r, gLight->LightOnL(target, duration, intensity, EFalse)); break;
    case 2:
      if (onMs > 0 && offMs > 0) { TRAP(r, gLight->LightBlinkL(target, duration, onMs, offMs, intensity)); }
      else { TRAP(r, gLight->LightBlinkL(target, duration)); }
      break;
    default: r = KErrArgument;
  }
  return r;
}

}  // extern "C"
