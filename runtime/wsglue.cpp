// gosym: the window server and the application architecture for gosym/symbian/wserv and gosym/symbian/apps.
// Native backend.
//
// wserv: the screen as pixels (CWsScreenDevice::CopyScreenToBitmap), simulated input (RWsSession::SimulateRawEvent:
// key presses and touches as the drivers make them; SendEventToWindowGroup: characters to the focused app) and the
// window groups (which app is in front, their names). apps: the installed applications (RApaLsSession), starting one,
// and the running ones (TApaTaskList). Simulated input needs the capability SwEvent; the rest needs none.
//
// One window server session, font and bitmap server session and screen device for the process, opened at the first
// call on the calling thread. Go calls these from its one worker thread.
#include <e32base.h>
#include <e32svr.h>
#include <w32std.h>
#include <fbs.h>
#include <apgcli.h>
#include <apgtask.h>
#include <apacmdln.h>
#include <utf.h>

namespace {

RWsSession gWs;
TBool gWsOpen = EFalse;
TBool gFbsOpen = EFalse;
CWsScreenDevice* gDev = NULL;

TInt Ws() {
  if (gWsOpen) return KErrNone;
  TInt r = gWs.Connect();
  if (r == KErrNone) gWsOpen = ETrue;
  return r;
}

TInt Dev() {
  TInt r = Ws();
  if (r != KErrNone) return r;
  if (!gFbsOpen) {
    r = RFbsSession::Connect();
    if (r != KErrNone) return r;
    gFbsOpen = ETrue;
  }
  // A new screen device each time: one kept from an earlier call keeps the screen mode it was made in (seen
  // 2026-12-16 on the S24's 5800: 640x360 from an access point query in landscape, later a portrait screen copied
  // as a black and a white half).
  delete gDev;
  gDev = NULL;
  {
    CWsScreenDevice* d = new CWsScreenDevice(gWs);
    if (!d) return KErrNoMemory;
    r = d->Construct();
    if (r != KErrNone) { delete d; return r; }
    gDev = d;
  }
  return KErrNone;
}

// UTF-16 -> UTF-8 into out (max bytes); returns the length or a negative error.
TInt Utf8(const TDesC& aIn, char* aOut, TInt aMax) {
  TPtr8 o((TUint8*)aOut, 0, aMax);
  TInt r = CnvUtfConverter::ConvertFromUnicodeToUtf8(o, aIn);
  if (r < 0) return r;
  return o.Length();
}

// The window server takes raw pointer positions as the panel reports them and turns them by the screen mode's
// rotation (WsPointer::PreProcessEvent). Callers give screen pixels as they see them: undo the turn here.
void PhysicalPos(int& aX, int& aY) {
  if (Dev() != KErrNone) return;
  TPixelsAndRotation pr;
  gDev->GetScreenModeSizeAndRotation(gDev->CurrentScreenMode(), pr);
  const TInt w = pr.iPixelSize.iWidth, h = pr.iPixelSize.iHeight;  // in the current rotation
  const TInt x = aX, y = aY;
  switch (pr.iRotation) {
    case CFbsBitGc::EGraphicsOrientationRotated90: aX = h - 1 - y; aY = x; break;
    case CFbsBitGc::EGraphicsOrientationRotated180: aX = w - 1 - x; aY = h - 1 - y; break;
    case CFbsBitGc::EGraphicsOrientationRotated270: aX = y; aY = w - 1 - x; break;
    default: break;
  }
}

}  // namespace

extern "C" {

// Wake the phone as user activity does (User::ResetInactivityTime: the light comes on, the screen saver goes). While
// the display is off the window server copies a black screen and Avkon drops touches (seen 2026-12-16 on the S24's
// 5800). Returns 1 when the phone had been idle for at least idle_s seconds: the caller then gives the light time.
int gs_ws_wake(int idle_s) {
  TInt idle = User::InactivityTime().Int();
  User::ResetInactivityTime();
  return idle >= idle_s ? 1 : 0;
}

// The screen size in pixels (the current screen mode).
int gs_ws_screen(int* w, int* h) {
  TInt r = Dev();
  if (r != KErrNone) return r;
  TSize s = gDev->SizeInPixels();
  *w = s.iWidth;
  *h = s.iHeight;
  return KErrNone;
}

// Copy the screen into buf as rows of 32-bit pixels (B, G, R, unused), w*4 bytes per row, no padding. buf must hold
// w*h*4 bytes of the size gs_ws_screen gave; w and h return the size copied (KErrOverflow when it grew).
int gs_ws_shot(void* buf, int max, int* w, int* h) {
  TInt r = Dev();
  if (r != KErrNone) return r;
  TSize s = gDev->SizeInPixels();
  *w = s.iWidth;
  *h = s.iHeight;
  if (s.iWidth * s.iHeight * 4 > max) return KErrOverflow;
  CFbsBitmap* bmp = new CFbsBitmap;
  if (!bmp) return KErrNoMemory;
  r = bmp->Create(s, EColor16MU);
  if (r == KErrNone) r = gDev->CopyScreenToBitmap(bmp);
  if (r == KErrNone) {
    const TInt stride = CFbsBitmap::ScanLineLength(s.iWidth, EColor16MU);
    bmp->LockHeap();
    const TUint8* p = (const TUint8*)bmp->DataAddress();
    TUint8* o = (TUint8*)buf;
    for (TInt y = 0; y < s.iHeight; y++)
      Mem::Copy(o + y * s.iWidth * 4, p + y * stride, s.iWidth * 4);
    bmp->UnlockHeap();
  }
  delete bmp;
  return r;
}

// A raw event as a driver makes it (capability SwEvent). kind: 1 key down, 2 key up (a = scan code); 3 pointer down,
// 4 pointer up, 5 pointer move (a, b = screen x, y).
int gs_ws_raw(int kind, int a, int b) {
  TInt r = Ws();
  if (r != KErrNone) return r;
  if (kind >= 3 && kind <= 5) PhysicalPos(a, b);
  TRawEvent ev;
  switch (kind) {
    case 1: ev.Set(TRawEvent::EKeyDown, a); break;
    case 2: ev.Set(TRawEvent::EKeyUp, a); break;
    case 3: ev.Set(TRawEvent::EButton1Down, a, b); break;
    case 4: ev.Set(TRawEvent::EButton1Up, a, b); break;
    case 5: ev.Set(TRawEvent::EPointerMove, a, b); break;
    default: return KErrArgument;
  }
  gWs.SimulateRawEvent(ev);
  gWs.Flush();
  return KErrNone;
}

// A character event (EEventKey: code, no scan code) to the focused window group: text into editors without the FEP's
// key mapping (capability SwEvent).
int gs_ws_char(int code) {
  TInt r = Ws();
  if (r != KErrNone) return r;
  TWsEvent ev;
  ev.SetType(EEventKey);
  ev.SetTimeNow();
  TKeyEvent* k = ev.Key();
  k->iCode = code;
  k->iScanCode = 0;
  k->iModifiers = 0;
  k->iRepeats = 0;
  return gWs.SendEventToWindowGroup(gWs.GetFocusWindowGroup(), ev);
}

// The focused window group's id.
int gs_ws_focus(void) {
  TInt r = Ws();
  if (r != KErrNone) return r;
  return gWs.GetFocusWindowGroup();
}

// The window group ids, front first, into ids (max); returns the count (more than max: only max were written).
int gs_ws_groups(int* ids, int max) {
  TInt r = Ws();
  if (r != KErrNone) return r;
  CArrayFixFlat<TInt>* a = new CArrayFixFlat<TInt>(16);
  if (!a) return KErrNoMemory;
  r = gWs.WindowGroupList(a);
  if (r == KErrNone) {
    r = a->Count();
    for (TInt i = 0; i < r && i < max; i++) ids[i] = (*a)[i];
  }
  delete a;
  return r;
}

// Window group id's name in UTF-8 (CApaWindowGroupName: fields separated by NUL); returns the length.
int gs_ws_group_name(int id, char* out, int max) {
  TInt r = Ws();
  if (r != KErrNone) return r;
  TBuf<KMaxFileName> n;
  r = gWs.GetWindowGroupNameFromIdentifier(id, n);
  if (r != KErrNone) return r;
  return Utf8(n, out, max);
}

// The installed applications as UTF-8 lines "uid-hex TAB caption TAB short caption TAB full name LF"; returns the
// length needed (more than max: call again with a larger buffer).
int gs_app_list(char* out, int max) {
  RApaLsSession ls;
  TInt r = ls.Connect();
  if (r != KErrNone) return r;
  // The list is built in the background after a boot: wait for it (up to 10 s).
  for (TInt i = 0; i < 50; i++) {
    r = ls.GetAllApps();
    if (r == KErrNone) break;
    User::After(200000);
  }
  TInt len = 0;
  TApaAppInfo* info = new TApaAppInfo;
  HBufC* line = HBufC::New(KMaxFileName * 2 + 2 * 256 + 16);
  if (!info || !line) r = KErrNoMemory;
  while (r == KErrNone) {
    TInt e = ls.GetNextApp(*info);
    if (e == RApaLsSession::EAppListInvalid) { User::After(200000); r = ls.GetAllApps(); len = 0; continue; }
    if (e != KErrNone) break;  // ENoMoreAppsInList
    TPtr l = line->Des();
    l.Zero();
    l.AppendNumFixedWidth(info->iUid.iUid, EHex, 8);
    l.Append('\t');
    l.Append(info->iCaption);
    l.Append('\t');
    l.Append(info->iShortCaption);
    l.Append('\t');
    l.Append(info->iFullName);
    l.Append('\n');
    TBuf8<4 * (KMaxFileName + 2 * 256 + 16)>* b8 = new TBuf8<4 * (KMaxFileName + 2 * 256 + 16)>;
    if (!b8) { r = KErrNoMemory; break; }
    CnvUtfConverter::ConvertFromUnicodeToUtf8(*b8, l);
    if (len + b8->Length() <= max) Mem::Copy(out + len, b8->Ptr(), b8->Length());
    len += b8->Length();
    delete b8;
  }
  delete line;
  delete info;
  ls.Close();
  return r != KErrNone ? r : len;
}

// Start application uid (its main view, command "run"); args is a UTF-8 command line tail (may be empty).
int gs_app_start(unsigned uid, const char* args, int alen) {
  RApaLsSession ls;
  TInt r = ls.Connect();
  if (r != KErrNone) return r;
  TApaAppInfo* info = new TApaAppInfo;
  if (!info) { ls.Close(); return KErrNoMemory; }
  r = ls.GetAppInfo(*info, TUid::Uid(uid));
  if (r == KErrNone) {
    TRAP(r, {
      CApaCommandLine* cmd = CApaCommandLine::NewLC();
      cmd->SetExecutableNameL(info->iFullName);
      cmd->SetCommandL(EApaCommandRun);
      if (alen > 0) cmd->SetTailEndL(TPtrC8((const TUint8*)args, alen));
      User::LeaveIfError(ls.StartApp(*cmd));
      CleanupStack::PopAndDestroy(cmd);
    });
  }
  delete info;
  ls.Close();
  return r;
}

// A running application by uid (TApaTaskList). op: 0 its window group id (KErrNotFound: not running), 1 bring it to
// the foreground, 2 ask it to close (EndTask: as the task switcher does), 3 kill it.
int gs_app_task(unsigned uid, int op) {
  TInt r = Ws();
  if (r != KErrNone) return r;
  TApaTaskList tl(gWs);
  TApaTask t = tl.FindApp(TUid::Uid(uid));
  if (!t.Exists()) return KErrNotFound;
  switch (op) {
    case 0: return t.WgId();
    case 1: t.BringToForeground(); return KErrNone;
    case 2: t.EndTask(); return KErrNone;
    case 3: t.KillTask(); return KErrNone;
    default: return KErrArgument;
  }
}

}  // extern "C"
