// Package sound plays tones and sound files through the phone's multimedia framework (MMF). One sound at a time per
// process: starting a sound stops the one before. No capability.
//
// Whether a sound plays in the Silent profile is the phone's audio policy's decision, from the priority and the
// preference; Options lets a program choose both.
package sound

import (
	"time"

	"gosym/symbian/internal/sys"
)

// MMF priorities and preferences (TMdaPriority, TMdaPriorityPreference).
const (
	PriorityMin    = -100
	PriorityNormal = 0
	PriorityMax    = 100

	PreferenceNone           = 0
	PreferenceTime           = 1 // play now, mixing or muting allowed
	PreferenceQuality        = 2 // wait for the device
	PreferenceTimeAndQuality = 3 // play now at full quality, or fail
)

// Options of a sound.
type Options struct {
	Volume     int           // 0..100 % of the device's maximum
	Priority   int           // PriorityMin..PriorityMax
	Preference int           // a Preference value, or a phone's own audio preference
	Repeats    int           // played 1 + Repeats times (-2: until Stop, as MMF's KMdaRepeatForever)
	Silence    time.Duration // between repeats
}

// Default is full volume at the highest priority, played at once.
var Default = Options{Volume: 100, Priority: PriorityMax, Preference: PreferenceTimeAndQuality}

// Forever as Options.Repeats repeats until Stop.
const Forever = -2

func start(o *Options, play func(repeats, silenceUs int) int, op string) error {
	if o == nil {
		o = &Default
	}
	if err := sys.Err(op, sys.SndSettings(o.Volume, o.Priority, o.Preference)); err != nil {
		return err
	}
	return sys.Err(op, play(o.Repeats, int(o.Silence/time.Microsecond)))
}

// Tone starts a tone of freq Hz for d; with freq2 > 0 both frequencies sound at once (a dual tone). o nil: Default.
func Tone(freq, freq2 int, d time.Duration, o *Options) error {
	us := int(d / time.Microsecond)
	return start(o, func(r, s int) int { return sys.SndTone(freq, freq2, us, r, s) }, "sound tone")
}

// File starts a sound file in a format the phone plays (WAV, AMR, MP3, ...); path like `C:\Data\Sounds\x.wav`
// (ASCII). o nil: Default.
func File(path string, o *Options) error {
	return start(o, func(r, s int) int { return sys.SndFile(path, r, s) }, "sound file")
}

// Data starts a sound held in memory: the bytes of a file in a format the phone plays (for example WAV from
// PCM16WAV). The data is copied. o nil: Default.
func Data(b []byte, o *Options) error {
	return start(o, func(r, s int) int { return sys.SndData(b, r, s) }, "sound data")
}

// PCM16WAV wraps mono 16-bit samples at rate Hz in a WAV file.
func PCM16WAV(rate int, samples []int16) []byte {
	n := len(samples) * 2
	b := make([]byte, 0, 44+n)
	le32 := func(v int) { b = append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24)) }
	le16 := func(v int) { b = append(b, byte(v), byte(v>>8)) }
	b = append(b, "RIFF"...)
	le32(36 + n)
	b = append(b, "WAVEfmt "...)
	le32(16)
	le16(1) // PCM
	le16(1) // mono
	le32(rate)
	le32(rate * 2)
	le16(2)
	le16(16)
	b = append(b, "data"...)
	le32(n)
	for _, s := range samples {
		le16(int(uint16(s)))
	}
	return b
}

// Playing reports whether a sound is being prepared or played.
func Playing() bool {
	s, _ := sys.SndState()
	return s == 1
}

// Wait waits until the sound ends (or deadline; zero: no deadline) and returns its result: nil when it played to
// the end, KErrCancel (-3) after Stop, or the error that ended it.
func Wait(deadline time.Time) error {
	_, err := sys.AwaitPoll(func() int {
		s, r := sys.SndState()
		if s == 1 {
			return sys.Pending
		}
		return r
	}, deadline)
	if err != nil {
		return err
	}
	_, r := sys.SndState()
	return sys.Err("sound", r)
}

// Stop stops the sound.
func Stop() { sys.SndStop() }
