// gosym: tones and sound files through MMF (native backend; Go side: gosym/symbian/sound). One sound at a time per
// process: a new one stops the old one. The MMF callbacks are active objects of the Go thread's scheduler; they run
// while Go waits (symrt.cpp's event wait), and Go polls the state (gs_snd_state). mediaclientaudio.lib is on every S60
// phone, so every native program links it.
#include <e32base.h>
#include <mdaaudiotoneplayer.h>
#include <mdaaudiosampleplayer.h>

namespace {

const TInt KStateIdle = 0, KStateBusy = 1;

class CGsSound : public CBase, public MMdaAudioToneObserver, public MMdaAudioPlayerCallback {
public:
  ~CGsSound() { Stop(); delete iData; }

  TInt StartTone(TInt aF1, TInt aF2, TInt aUs, TInt aRepeats, TInt aSilenceUs) {
    Stop();
    if (!iTone) {
      TRAPD(r, iTone = CMdaAudioToneUtility::NewL(*this));
      if (r != KErrNone) return r;
    }
    iRepeats = aRepeats; iSilence = aSilenceUs;
    iTone->SetPriority(iPriority, (TMdaPriorityPreference)iPref);
    iState = KStateBusy; iResult = KErrNone;
    if (aF2 > 0) iTone->PrepareToPlayDualTone(aF1, aF2, TTimeIntervalMicroSeconds(aUs));
    else iTone->PrepareToPlayTone(aF1, TTimeIntervalMicroSeconds(aUs));
    return KErrNone;
  }

  TInt StartFile(const TDesC& aName, TInt aRepeats, TInt aSilenceUs) {
    Stop();
    iRepeats = aRepeats; iSilence = aSilenceUs;
    iState = KStateBusy; iResult = KErrNone;
    TRAPD(r, iPlayer = CMdaAudioPlayerUtility::NewFilePlayerL(aName, *this, iPriority,
                                                              (TMdaPriorityPreference)iPref));
    if (r != KErrNone) { iState = KStateIdle; iResult = r; }
    return r;
  }

  TInt StartData(const TUint8* aData, TInt aLen, TInt aRepeats, TInt aSilenceUs) {
    Stop();
    delete iData; iData = HBufC8::New(aLen);
    if (!iData) return KErrNoMemory;
    iData->Des().Copy(aData, aLen);
    iRepeats = aRepeats; iSilence = aSilenceUs;
    iState = KStateBusy; iResult = KErrNone;
    TRAPD(r, iPlayer = CMdaAudioPlayerUtility::NewDesPlayerReadOnlyL(*iData, *this, iPriority,
                                                                     (TMdaPriorityPreference)iPref));
    if (r != KErrNone) { iState = KStateIdle; iResult = r; }
    return r;
  }

  void Stop() {
    if (iTone && iTone->State() != EMdaAudioToneUtilityNotReady) iTone->CancelPlay();
    if (iPlayer) { iPlayer->Stop(); delete iPlayer; iPlayer = NULL; }
    if (iState == KStateBusy) { iState = KStateIdle; iResult = KErrCancel; }
  }

  // MMdaAudioToneObserver
  void MatoPrepareComplete(TInt aError) {
    if (aError != KErrNone) { Done(aError); return; }
    iTone->SetVolume(Volume(iTone->MaxVolume()));
    iTone->SetRepeats(iRepeats, TTimeIntervalMicroSeconds(iSilence));
    iTone->Play();
  }
  void MatoPlayComplete(TInt aError) { Done(aError); }

  // MMdaAudioPlayerCallback
  void MapcInitComplete(TInt aError, const TTimeIntervalMicroSeconds&) {
    if (aError != KErrNone) { Done(aError); return; }
    iPlayer->SetVolume(Volume(iPlayer->MaxVolume()));
    iPlayer->SetRepeats(iRepeats, TTimeIntervalMicroSeconds(iSilence));
    iPlayer->Play();
  }
  void MapcPlayComplete(TInt aError) { Done(aError); }

  TInt Volume(TInt aMax) const { return aMax * iVolume / 100; }
  void Done(TInt aError) { if (iState == KStateBusy) { iState = KStateIdle; iResult = aError; } }

  CMdaAudioToneUtility* iTone;
  CMdaAudioPlayerUtility* iPlayer;
  HBufC8* iData;         // the sound of StartData (the player reads it while it plays)
  TInt iState, iResult, iRepeats, iSilence;
  TInt iVolume, iPriority, iPref;
};

CGsSound* gSound = NULL;

TInt Sound() {
  if (gSound) return KErrNone;
  gSound = new CGsSound;
  if (!gSound) return KErrNoMemory;
  gSound->iVolume = 100;
  gSound->iPriority = EMdaPriorityMax;
  gSound->iPref = EMdaPriorityPreferenceTimeAndQuality;
  return KErrNone;
}

}  // namespace

extern "C" {

// Settings for the next sound: volume 0..100 % of the device maximum; priority -100..100 and preference (an MMF
// TMdaPriorityPreference, or a phone's own audio preference value).
int gs_snd_settings(int volume, int priority, int pref) {
  TInt r = Sound();
  if (r != KErrNone) return r;
  gSound->iVolume = Max(0, Min(100, volume));
  gSound->iPriority = priority;
  gSound->iPref = pref;
  return KErrNone;
}

// A tone of f1 Hz (and f2 Hz at the same time when f2 > 0) for us microseconds, played 1 + repeats times with
// silenceUs between.
int gs_snd_tone(int f1, int f2, int us, int repeats, int silenceUs) {
  TInt r = Sound();
  return r != KErrNone ? r : gSound->StartTone(f1, f2, us, repeats, silenceUs);
}

// A sound file (a format the phone plays: WAV, AMR, MP3, ...).
int gs_snd_file(const char* path, int len, int repeats, int silenceUs) {
  TInt r = Sound();
  if (r != KErrNone) return r;
  TFileName n; n.Copy(TPtrC8((const TUint8*)path, Min(len, n.MaxLength())));
  return gSound->StartFile(n, repeats, silenceUs);
}

// A sound from memory (the bytes of a file: WAV, AMR, ...); copied.
int gs_snd_data(const void* data, int len, int repeats, int silenceUs) {
  TInt r = Sound();
  return r != KErrNone ? r : gSound->StartData((const TUint8*)data, len, repeats, silenceUs);
}

// 1 while a sound is being prepared or played; 0 when it ended, with *result its result (0, or a Symbian error).
int gs_snd_state(int* result) {
  if (!gSound) { *result = KErrNone; return KStateIdle; }
  *result = gSound->iResult;
  return gSound->iState;
}

void gs_snd_stop(void) { if (gSound) gSound->Stop(); }

}  // extern "C"
