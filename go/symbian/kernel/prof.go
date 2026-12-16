package kernel

// Sampling profiler (kglue.cpp, "sampling profiler"): a nanokernel timer interrupts every period and records the
// interrupted pc, cpsr and thread; Go drains the samples (ProfileRead). Names of threads and code segments come from
// BTrace (TraceStart with TraceThreadIdentification and TraceCodeSegs): tools/goprof does both.

// TraceCodeSegs is the BTrace category of code segments (created with file name, info with addresses).
const TraceCodeSegs = 9

// Sub-categories of TraceCodeSegs.
const (
	TraceCodeSegCreated   = 0 // id (DCodeSeg*), file name
	TraceCodeSegInfo      = 1 // id, attributes, text address, text size, ...
	TraceCodeSegDestroyed = 2
)

// Sample is one profiler sample.
type Sample struct {
	PC     uint32 // the interrupted pc
	CPSR   uint32 // the interrupted cpsr: mode in bits 0-4 (0x10 user), Thumb in bit 5
	Thread uint32 // NThread* of the interrupted thread (as in BTrace's context ids)
}

// User reports whether the sample was taken in user mode.
func (s Sample) User() bool { return s.CPSR&0x1f == 0x10 }

// ProfileStart starts sampling every period nanokernel ticks (ProfileStatus: the tick length) into a ring of
// ringSamples (a power of two, 256 to 262144). Only one profile at a time.
func ProfileStart(period, ringSamples int) error {
	if r := profStart(period, ringSamples); r != KErrNone {
		return Error(r)
	}
	return nil
}

// ProfileRead moves samples from the ring into buf (3 words each: pc, cpsr, thread): the number of words. Read
// often enough (samples that do not fit the ring are dropped).
func ProfileRead(buf []uint32) int { return profRead(buf) }

// ProfileStop stops sampling; the samples still in the ring can be read.
func ProfileStop() { profStop() }

// ProfileStatus: samples taken, samples dropped (ring full), the nanokernel tick in microseconds.
func ProfileStatus() (taken, dropped, tickUs uint32) { return profStatus() }

// ParseSamples calls f for each sample in words (as ProfileRead gives them).
func ParseSamples(words []uint32, f func(Sample)) {
	for i := 0; i+3 <= len(words); i += 3 {
		f(Sample{PC: words[i], CPSR: words[i+1], Thread: words[i+2]})
	}
}
