// gosym: the Avkon user interface of a UI build (ui = true in gosym.toml; Go side: gosym/symbian/ui).
//
// Avkon runs in the main thread (EikStart::RunApplication). The app UI starts the Go worker thread
// (e32glue.cpp, GosymCreateWorker) and ends the app when the worker ends. Go never touches an Avkon object:
//   - calls: Go queues a call record (gs_ui_call) and signals the pump, an active object of the main thread,
//     with RThread::RequestComplete. The pump runs the call on Avkon and stores the result; Go polls it
//     (gs_ui_poll) and keeps its argument buffer alive until then (the main thread reads it in place).
//   - events: the app UI queues menu commands, list events and softkeys; Go takes them with gs_ui_next.
// In a build without ui = true this file gives stand-ins that return KErrNotSupported.
#include <e32base.h>
#include <e32debug.h>
#include "gosym-config.h"

#ifndef GOSYM_UI
#define GOSYM_UI 0
#endif

extern "C" {
const int GS_UI_PENDING = -1000000;   // = GS_PENDING (symrt.cpp) = sys.Pending
}

#if !GOSYM_UI

extern "C" {
int gs_ui_call(int, int, const void*, int) { return KErrNotSupported; }
int gs_ui_poll(int) { return KErrNotSupported; }
void gs_ui_release(int) {}
int gs_ui_next(int*, int*, int*) { return KErrNotSupported; }
}

#else

#include <aknapp.h>
#include <akndoc.h>
#include <aknappui.h>
#include <aknlists.h>
#include <akntitle.h>
#include <aknnotewrappers.h>
#include <akndef.h>
#include <eikstart.h>
#include <eikspane.h>
#include <eiklbx.h>
#include <eiktxlbm.h>
#include <eikmenup.h>
#include <eikbtgpc.h>
#include <badesca.h>
#include <utf.h>
#include <avkon.hrh>
#include <avkon.rsg>

TInt GosymCreateWorker(RThread& aThread);   // e32glue.cpp

// Calls (Go -> UI). Arguments: a (int), the bytes p[0..len) (UTF-8 text). Result: >= 0 or an error code.
enum TUiOp {
  EOpTitle = 1,      // text
  EOpItems = 2,      // a = style (0 single, 1 double); text = rows separated by '\n', columns by '\t'
  EOpMenu = 3,       // text = items "id\ttext" separated by '\n'
  EOpNote = 4,       // a = kind (0 information, 1 confirmation, 2 error); text
  EOpSetCurrent = 5, // a = row index
  EOpCurrent = 6,    // result: the highlighted row, -1 when the list is empty
  EOpSoftkeys = 7,   // a = 0 Options/Exit, 1 Options/Back
  EOpExit = 8,       // end the app now
};
// Events (UI -> Go).
enum TUiEv { EEvCommand = 1, EEvSelect = 2, EEvOpen = 3, EEvExit = 4, EEvBack = 5 };
const TInt KCmdBase = 0x6000;   // menu item id i has the command KCmdBase + i

const TInt KMaxCalls = 16;
struct TUiCall { TInt iState; TInt iOp; TInt iA; const TUint8* iP; TInt iLen; TInt iResult; };  // state 0 free, 1 queued, 2 running, 3 done
const TInt KMaxEvents = 64;
struct TUiEvent { TInt iKind, iId, iIndex; };

static RFastLock gUiLock;
static TUiCall gCall[KMaxCalls];
static TUint gCallSeq = 0;
static TInt gCallOrder[KMaxCalls];   // sequence number per slot: calls run in the order Go made them
static TUiEvent gEv[KMaxEvents];
static TInt gEvHead = 0, gEvCount = 0;
static TThreadId gMainId;
static TRequestStatus* gPumpStatus = NULL;   // set while the pump waits and nobody signalled it yet
static RThread gMainForWorker;               // the worker's handle to the main thread (thread-relative)
static TBool gMainOpened = EFalse;

static void PushEvent(TInt aKind, TInt aId, TInt aIndex) {
  gUiLock.Wait();
  if (gEvCount < KMaxEvents) {
    TUiEvent& e = gEv[(gEvHead + gEvCount) % KMaxEvents];
    e.iKind = aKind; e.iId = aId; e.iIndex = aIndex;
    gEvCount++;
  }
  gUiLock.Signal();
}

// UTF-8 bytes -> a new 16-bit buffer on the calling (main) thread's heap.
static HBufC* Utf16L(const TUint8* aP, TInt aLen) {
  HBufC* b = HBufC::NewLC(aLen + 1);
  TPtr p = b->Des();
  if (CnvUtfConverter::ConvertToUnicodeFromUtf8(p, TPtrC8(aP, aLen)) < 0) p.Copy(TPtrC8(aP, aLen));
  CleanupStack::Pop(b);
  return b;
}

// ---- the view: one list box ----

class CGsContainer : public CCoeControl, public MEikListBoxObserver {
public:
  ~CGsContainer() { delete iList; }
  void ConstructL(const TRect& aRect) {
    CreateWindowL();
    MakeListL(0);
    SetRect(aRect);
    ActivateL();
  }
  void MakeListL(TInt aStyle) {
    // The two styles have different bases (formatted cell, column); both are text list boxes.
    CEikTextListBox* l;
    if (aStyle == 1) {
      CAknDoubleStyleListBox* d = new (ELeave) CAknDoubleStyleListBox;
      CleanupStack::PushL(d);
      d->ConstructL(this, EAknListBoxSelectionList);
      l = d;
    } else {
      CAknSingleStyleListBox* s = new (ELeave) CAknSingleStyleListBox;
      CleanupStack::PushL(s);
      s->ConstructL(this, EAknListBoxSelectionList);
      l = s;
    }
    CDesCArrayFlat* items = new (ELeave) CDesCArrayFlat(8);
    l->Model()->SetItemTextArray(items);
    l->Model()->SetOwnershipType(ELbmOwnsItemArray);
    l->SetListBoxObserver(this);
    l->CreateScrollBarFrameL(ETrue);
    l->ScrollBarFrame()->SetScrollBarVisibilityL(CEikScrollBarFrame::EOff, CEikScrollBarFrame::EAuto);
    CleanupStack::Pop(l);
    delete iList;
    iList = l;
    iStyle = aStyle;
    if (IsActivated()) { iList->SetRect(Rect()); iList->ActivateL(); DrawDeferred(); }
  }
  // rows: '\n' between rows; a row is "text" or "text\tdetail".
  void SetItemsL(TInt aStyle, const TDesC& aRows) {
    TInt cur = iList->CurrentItemIndex();   // kept across a style change (a new list box)
    if (aStyle != iStyle) MakeListL(aStyle);
    CDesCArray* items = static_cast<CDesCArray*>(iList->Model()->ItemTextArray());
    items->Reset();
    TPtrC rest(aRows);
    HBufC* row = HBufC::NewLC(aRows.Length() + 4);
    while (rest.Length() > 0) {
      TInt nl = rest.Locate('\n');
      TPtrC line = nl < 0 ? rest : rest.Left(nl);
      TPtr r = row->Des();
      r.Zero();
      r.Append('\t');
      TInt tab = line.Locate('\t');
      if (iStyle == 1) {
        r.Append(tab < 0 ? line : line.Left(tab));
        r.Append('\t');
        if (tab >= 0) r.Append(line.Mid(tab + 1));
      } else {
        r.Append(tab < 0 ? line : line.Left(tab));
      }
      items->AppendL(r);
      rest.Set(nl < 0 ? TPtrC() : rest.Mid(nl + 1));
    }
    CleanupStack::PopAndDestroy(row);
    iList->HandleItemAdditionL();
    if (items->Count() > 0) iList->SetCurrentItemIndexAndDraw(cur < 0 ? 0 : Min(cur, items->Count() - 1));
    DrawDeferred();
  }
  TInt Current() const { return iList->Model()->NumberOfItems() > 0 ? iList->CurrentItemIndex() : -1; }
  TInt SetCurrent(TInt aIndex) {
    if (aIndex < 0 || aIndex >= iList->Model()->NumberOfItems()) return KErrArgument;
    iList->SetCurrentItemIndexAndDraw(aIndex);
    return KErrNone;
  }
  TKeyResponse OfferKeyEventL(const TKeyEvent& aKey, TEventCode aType) {
    TInt before = iList->CurrentItemIndex();
    TKeyResponse r = iList->OfferKeyEventL(aKey, aType);
    if (iList->CurrentItemIndex() != before) PushEvent(EEvSelect, 0, iList->CurrentItemIndex());
    return r;
  }
  void HandleListBoxEventL(CEikListBox*, TListBoxEvent aEvent) {
    // S60 5.0 on the 5800: the first tap highlights a row (EEventItemClicked), a tap on the highlighted row
    // gives EEventItemDoubleClicked [inferred: the SDKs here have no single-click event].
    if (aEvent == EEventEnterKeyPressed || aEvent == EEventItemDoubleClicked)
      PushEvent(EEvOpen, 0, iList->CurrentItemIndex());
    else if (aEvent == EEventItemClicked)
      PushEvent(EEvSelect, 0, iList->CurrentItemIndex());
  }
  void SizeChanged() { if (iList) iList->SetRect(Rect()); }
  void HandleResourceChange(TInt aType) {
    CCoeControl::HandleResourceChange(aType);
    if (aType == KEikDynamicLayoutVariantSwitch)
      SetRect(static_cast<CAknAppUi*>(iEikonEnv->AppUi())->ClientRect());
  }
  TInt CountComponentControls() const { return iList ? 1 : 0; }
  CCoeControl* ComponentControl(TInt) const { return iList; }
private:
  CEikTextListBox* iList;
  TInt iStyle;
};

class CGsAppUi;

// The pump: runs Go's queued calls on the main thread.
class CGsPump : public CActive {
public:
  CGsPump(CGsAppUi* aUi) : CActive(EPriorityStandard), iUi(aUi) { CActiveScheduler::Add(this); Arm(); }
  ~CGsPump() { Cancel(); }
  void Arm() {
    gUiLock.Wait();
    iStatus = KRequestPending;
    SetActive();
    gPumpStatus = &iStatus;
    gUiLock.Signal();
  }
  void RunL();
  void DoCancel() {
    gUiLock.Wait();
    TBool waiting = gPumpStatus != NULL;   // NULL: the worker signalled it already
    gPumpStatus = NULL;
    gUiLock.Signal();
    if (waiting) { TRequestStatus* s = &iStatus; User::RequestComplete(s, KErrCancel); }
  }
private:
  CGsAppUi* iUi;
};

// Watches the worker: when Go's main returns (or the worker dies), the app ends.
class CGsWorkerWatch : public CActive {
public:
  CGsWorkerWatch(CGsAppUi* aUi) : CActive(EPriorityStandard), iUi(aUi) { CActiveScheduler::Add(this); }
  ~CGsWorkerWatch() { Cancel(); iThread.Close(); }
  TInt Start() {
    TInt r = GosymCreateWorker(iThread);
    if (r != KErrNone) return r;
    iThread.Logon(iStatus);
    SetActive();
    iThread.Resume();
    return KErrNone;
  }
  void RunL();
  void DoCancel() { iThread.LogonCancel(iStatus); }
  void Kill() { if (iThread.Handle() && iThread.ExitType() == EExitPending) iThread.Kill(KErrNone); }
private:
  CGsAppUi* iUi;
  RThread iThread;
};

class CGsAppUi : public CAknAppUi {
public:
  ~CGsAppUi() {
    if (iWatch) iWatch->Kill();
    delete iWatch;
    delete iPump;
    if (iContainer) { RemoveFromStack(iContainer); delete iContainer; }
    delete iMenu;
  }
  void ConstructL() {
    BaseConstructL(EAknEnableSkin);
    SetTitleL(_L8(GOSYM_NAME));
    iContainer = new (ELeave) CGsContainer;
    iContainer->ConstructL(ClientRect());
    AddToStackL(iContainer);
    iPump = new (ELeave) CGsPump(this);
    iWatch = new (ELeave) CGsWorkerWatch(this);
    TInt r = iWatch->Start();
    if (r != KErrNone) { RDebug::Printf("gosym ui: worker thread %d", r); User::Leave(r); }
  }
  void SetTitleL(const TDesC8& aUtf8) {
    HBufC* t = Utf16L(aUtf8.Ptr(), aUtf8.Length());
    CleanupStack::PushL(t);
    CAknTitlePane* title = static_cast<CAknTitlePane*>(StatusPane()->ControlL(TUid::Uid(EEikStatusPaneUidTitle)));
    title->SetTextL(*t);
    CleanupStack::PopAndDestroy(t);
  }
  TInt RunCallL(const TUiCall& c) {
    TPtrC8 text(c.iP ? c.iP : (const TUint8*)"", c.iLen);
    switch (c.iOp) {
      case EOpTitle: SetTitleL(text); return KErrNone;
      case EOpItems: {
        HBufC* t = Utf16L(text.Ptr(), text.Length());
        CleanupStack::PushL(t);
        iContainer->SetItemsL(c.iA, *t);
        CleanupStack::PopAndDestroy(t);
        return KErrNone;
      }
      case EOpMenu: {
        HBufC* t = Utf16L(text.Ptr(), text.Length());
        delete iMenu; iMenu = t;
        return KErrNone;
      }
      case EOpNote: {
        HBufC* t = Utf16L(text.Ptr(), text.Length());
        CleanupStack::PushL(t);
        CAknResourceNoteDialog* n;
        if (c.iA == 1) n = new (ELeave) CAknConfirmationNote(EFalse);
        else if (c.iA == 2) n = new (ELeave) CAknErrorNote(EFalse);
        else n = new (ELeave) CAknInformationNote(EFalse);
        n->ExecuteLD(*t);
        CleanupStack::PopAndDestroy(t);
        return KErrNone;
      }
      case EOpSetCurrent: return iContainer->SetCurrent(c.iA);
      case EOpCurrent: return iContainer->Current();
      case EOpSoftkeys: {
        CEikButtonGroupContainer* cba = Cba();
        if (!cba) return KErrNotReady;
        cba->SetCommandSetL(c.iA == 1 ? R_AVKON_SOFTKEYS_OPTIONS_BACK : R_AVKON_SOFTKEYS_OPTIONS_EXIT);
        cba->DrawDeferred();
        return KErrNone;
      }
      case EOpExit: iExitAsked = ETrue; return KErrNone;   // after the result is stored (Exit leaves)
    }
    return KErrNotSupported;
  }
  void ExitIfAsked() { if (iExitAsked) Exit(); }
  void WorkerEnded(TExitType aType, TInt aReason, const TDesC& aCategory) {
    if (aType == EExitPanic) RDebug::Print(_L("gosym: worker panic %S %d"), &aCategory, aReason);
    RDebug::Printf("gosym ui: Go program ended (%d), closing the app", aReason);
    Exit();
  }
  void DynInitMenuPaneL(TInt, CEikMenuPane* aPane) {
    // The one menu pane of the app resource (empty there): Go's items. Avkon may call this again for the same
    // pane (seen in qembian 2026-12-15: every item twice), so remove Go's items first.
    for (TInt i = aPane->NumberOfItemsInPane() - 1; i >= 0; i--) {
      TInt cmd = aPane->ItemDataByIndexL(i).iCommandId;
      if (cmd >= KCmdBase && cmd < KCmdBase + 0x1000) aPane->DeleteMenuItem(cmd);
    }
    if (!iMenu) return;
    TPtrC rest(*iMenu);
    while (rest.Length() > 0) {
      TInt nl = rest.Locate('\n');
      TPtrC line = nl < 0 ? rest : rest.Left(nl);
      TInt tab = line.Locate('\t');
      if (tab > 0) {
        TLex lex(line.Left(tab));
        TInt id;
        if (lex.Val(id) == KErrNone) {
          CEikMenuPaneItem::SData d;
          d.iCommandId = KCmdBase + id;
          d.iCascadeId = 0;
          d.iFlags = 0;
          d.iText.Copy(line.Mid(tab + 1).Left(d.iText.MaxLength()));
          d.iExtraText = KNullDesC;
          aPane->AddMenuItemL(d);
        }
      }
      rest.Set(nl < 0 ? TPtrC() : rest.Mid(nl + 1));
    }
  }
  void HandleCommandL(TInt aCommand) {
    switch (aCommand) {
      case EEikCmdExit: Exit(); return;           // the system closes the app (task list, out of memory)
      case EAknSoftkeyExit: case EAknCmdExit: PushEvent(EEvExit, 0, -1); return;   // Go decides
      case EAknSoftkeyBack: PushEvent(EEvBack, 0, -1); return;
    }
    if (aCommand >= KCmdBase && aCommand < KCmdBase + 0x1000) PushEvent(EEvCommand, aCommand - KCmdBase, iContainer->Current());
  }
private:
  CGsContainer* iContainer;
  CGsPump* iPump;
  CGsWorkerWatch* iWatch;
  HBufC* iMenu;
  TBool iExitAsked;
};

void CGsPump::RunL() {
  Arm();   // first, so that a call queued while this one runs signals again
  for (;;) {
    gUiLock.Wait();
    TInt pick = -1;
    for (TInt i = 0; i < KMaxCalls; i++)
      if (gCall[i].iState == 1 && (pick < 0 || gCallOrder[i] - gCallOrder[pick] < 0)) pick = i;
    TUiCall c;
    if (pick >= 0) { gCall[pick].iState = 2; c = gCall[pick]; }
    gUiLock.Signal();
    if (pick < 0) break;
    TInt r = KErrNone;
    TRAPD(err, r = iUi->RunCallL(c));
    gUiLock.Wait();
    gCall[pick].iResult = err != KErrNone ? err : r;
    gCall[pick].iState = 3;
    gUiLock.Signal();
  }
  iUi->ExitIfAsked();
}

void CGsWorkerWatch::RunL() {
  TExitCategoryName cat = iThread.ExitCategory();
  iUi->WorkerEnded(iThread.ExitType(), iThread.ExitReason(), cat);
}

class CGsDocument : public CAknDocument {
public:
  CGsDocument(CEikApplication& aApp) : CAknDocument(aApp) {}
  CEikAppUi* CreateAppUiL() { return new (ELeave) CGsAppUi; }
};
class CGsApplication : public CAknApplication {
public:
  TUid AppDllUid() const { return TUid::Uid(GOSYM_UID3); }
  CApaDocument* CreateDocumentL() { return new (ELeave) CGsDocument(*this); }
};
static CApaApplication* NewApplication() { return new CGsApplication; }

extern "C" {

// Queue a call; returns a call id for gs_ui_poll. Go keeps p alive until the call is done.
int gs_ui_call(int op, int a, const void* p, int len) {
  gUiLock.Wait();
  TInt id = 0;
  while (id < KMaxCalls && gCall[id].iState != 0) id++;
  if (id == KMaxCalls) { gUiLock.Signal(); return KErrOverflow; }
  TUiCall& c = gCall[id];
  c.iState = 1; c.iOp = op; c.iA = a; c.iP = (const TUint8*)p; c.iLen = len; c.iResult = 0;
  gCallOrder[id] = (TInt)gCallSeq++;
  TRequestStatus* s = gPumpStatus;
  gPumpStatus = NULL;
  if (s) {
    if (!gMainOpened) gMainOpened = gMainForWorker.Open(gMainId) == KErrNone;
    if (gMainOpened) gMainForWorker.RequestComplete(s, KErrNone);
  }
  gUiLock.Signal();
  return id;
}
int gs_ui_poll(int id) {
  if (id < 0 || id >= KMaxCalls) return KErrBadHandle;
  gUiLock.Wait();
  TInt r = gCall[id].iState == 3 ? gCall[id].iResult : gCall[id].iState == 0 ? KErrBadHandle : GS_UI_PENDING;
  gUiLock.Signal();
  return r;
}
void gs_ui_release(int id) {
  if (id < 0 || id >= KMaxCalls) return;
  gUiLock.Wait();
  if (gCall[id].iState == 3) gCall[id].iState = 0;
  gUiLock.Signal();
}
// Next UI event: returns 1 with kind, id (menu command) and index (row), 0 when none is queued.
int gs_ui_next(int* kind, int* id, int* index) {
  gUiLock.Wait();
  if (gEvCount == 0) { gUiLock.Signal(); return 0; }
  TUiEvent e = gEv[gEvHead];
  gEvHead = (gEvHead + 1) % KMaxEvents; gEvCount--;
  gUiLock.Signal();
  *kind = e.iKind; *id = e.iId; *index = e.iIndex;
  return 1;
}

}  // extern "C"

GLDEF_C TInt E32Main() {
  // symdev gives a 1 MB heap; Avkon gets 8 MB at most (as navi5800). Go has its own heap in the worker.
  RHeap* heap = UserHeap::ChunkHeap(NULL, 0x10000, 0x800000);
  if (heap) User::SwitchHeap(heap);
  TInt r = gUiLock.CreateLocal();
  if (r != KErrNone) return r;
  gMainId = RThread().Id();
  return EikStart::RunApplication(NewApplication);
}

#endif  // GOSYM_UI
