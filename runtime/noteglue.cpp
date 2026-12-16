// gosym: global notes and global message queries (CAknGlobalNote, CAknGlobalMsgQuery; aknnotify.lib) for
// gosym/symbian/globalnote. Native backend.
//
// Global notes are shown by the Avkon notifier server, above any application, so any process can show them: a
// console program, a server, or an app without its window (ui.BackgroundProcess). No capability.
// A note returns at once. A message query waits for the user: its TRequestStatus is a request of symrt.cpp's table
// (GsReqStart) and completes with the softkey's command id. The query object lives in a slot until Go frees it.
#include <e32base.h>
#include <aknglobalnote.h>
#include <aknglobalmsgquery.h>
#include <avkon.hrh>
#include <avkon.rsg>
#include <utf.h>

TInt GsReqStart(TRequestStatus*& aStatus);   // symrt.cpp
extern "C" void gs_req_release(int id);       // symrt.cpp

namespace {

HBufC* Utf16(const char* aP, int aLen) {
  HBufC* b = HBufC::New(aLen + 1);
  if (!b) return NULL;
  TPtr p = b->Des();
  if (CnvUtfConverter::ConvertToUnicodeFromUtf8(p, TPtrC8((const TUint8*)aP, aLen)) < 0)
    p.Copy(TPtrC8((const TUint8*)aP, aLen));
  return b;
}

// Softkey sets; the same numbers in go/symbian/globalnote/globalnote.go.
TInt SoftkeyRes(int aSet) {
  switch (aSet) {
    case 1: return R_AVKON_SOFTKEYS_OK_CANCEL;
    case 2: return R_AVKON_SOFTKEYS_CLOSE;
    case 3: return R_AVKON_SOFTKEYS_OPEN_CLOSE;
    case 4: return R_AVKON_SOFTKEYS_SHOW_CANCEL;
    case 5: return R_AVKON_SOFTKEYS_SHOW_EXIT;
    default: return R_AVKON_SOFTKEYS_OK_EMPTY;
  }
}

const TInt KMaxQueries = 8;
struct TQuery { CAknGlobalMsgQuery* iQuery; TInt iReq; };
TQuery gQuery[KMaxQueries];
TBool gInit = EFalse;

void Init() {
  if (gInit) return;
  for (TInt i = 0; i < KMaxQueries; i++) { gQuery[i].iQuery = NULL; gQuery[i].iReq = -1; }
  gInit = ETrue;
}

}  // namespace

extern "C" {

// Show a global note of type (TAknGlobalNoteType) with tone (0: the type's own, else an EAvkonSID* id). Returns
// the note id (for gs_gnote_cancel) or an error.
int gs_gnote_show(int type, int tone, const char* text, int len) {
  HBufC* t = Utf16(text, len);
  if (!t) return KErrNoMemory;
  TInt id = 0;
  TRAPD(err, {
    CAknGlobalNote* n = CAknGlobalNote::NewLC();
    if (tone) n->SetTone(tone);
    id = n->ShowNoteL((TAknGlobalNoteType)type, *t);
    CleanupStack::PopAndDestroy(n);
  });
  delete t;
  return err != KErrNone ? err : id;
}

int gs_gnote_cancel(int id) {
  TRAPD(err, {
    CAknGlobalNote* n = CAknGlobalNote::NewLC();
    n->CancelNoteL(id);
    CleanupStack::PopAndDestroy(n);
  });
  return err;
}

// Start a message query: header, text, softkey set, tone (CAknQueryDialog::TTone). Returns the query handle (the
// slot); its request id comes from gs_gquery_req. The request completes with the softkey's command id.
int gs_gquery_start(const char* header, int hlen, const char* text, int tlen, int softkeys, int tone) {
  Init();
  TInt q = 0;
  while (q < KMaxQueries && gQuery[q].iQuery) q++;
  if (q == KMaxQueries) return KErrOverflow;
  HBufC* h = Utf16(header, hlen);
  HBufC* t = Utf16(text, tlen);
  if (!h || !t) { delete h; delete t; return KErrNoMemory; }
  TRequestStatus* st = NULL;
  TInt req = GsReqStart(st);
  if (req < 0) { delete h; delete t; return req; }
  CAknGlobalMsgQuery* mq = NULL;
  TRAPD(err, {
    mq = CAknGlobalMsgQuery::NewL();
    mq->ShowMsgQueryL(*st, *t, SoftkeyRes(softkeys), *h, KNullDesC, 0, -1, (CAknQueryDialog::TTone)tone);
  });
  delete h; delete t;
  if (err != KErrNone) {
    delete mq;
    // The request never started: complete it (to ourselves) and free it.
    *st = KRequestPending;
    User::RequestComplete(st, err);
    gs_req_release(req);
    return err;
  }
  gQuery[q].iQuery = mq;
  gQuery[q].iReq = req;
  return q;
}

// The request id of query q.
int gs_gquery_req(int q) {
  if (q < 0 || q >= KMaxQueries) return KErrBadHandle;
  return gQuery[q].iReq;
}

// Take the query off the screen (its request completes with EAknSoftkeyCancel... as the notifier decides).
void gs_gquery_cancel(int q) {
  if (q < 0 || q >= KMaxQueries || !gQuery[q].iQuery) return;
  gQuery[q].iQuery->CancelMsgQuery();
}

// Free query q after its request completed.
void gs_gquery_free(int q) {
  if (q < 0 || q >= KMaxQueries) return;
  delete gQuery[q].iQuery;
  gQuery[q].iQuery = NULL;
  gQuery[q].iReq = -1;
}

// A softkey command id -> the key number of go/symbian/globalnote (Key...); 0 for others.
int gs_gquery_key(int cmd) {
  switch (cmd) {
    case EAknSoftkeyOk: return 1;
    case EAknSoftkeyCancel: return 2;
    case EAknSoftkeyClose: return 3;
    case EAknSoftkeyOpen: return 4;
    case EAknSoftkeyShow: return 5;
    case EAknSoftkeyExit: return 6;
    default: return 0;
  }
}

}  // extern "C"
