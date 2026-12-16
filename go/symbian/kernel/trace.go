package kernel

// BTrace capture (kglue.cpp, "BTrace capture"): the kernel's trace records of chosen categories go into a ring of
// words; Go drains it (TraceRead) and parses the records (ParseTrace).

// BTrace categories (e32btrace.h BTrace::TCategory) used most.
const (
	TraceThreadIdentification = 3  // thread and process names (Prime gives the current ones at the start)
	TraceCpuUsage             = 4  // interrupts, IDFCs, thread switches
	TraceClientServer         = 6  // IPC
	TraceRequests             = 7  // request completion
	TraceFastMutex            = 17 // fast mutexes
	TraceKernelSync           = 23 // semaphores, mutexes
)

// Sub-categories of TraceThreadIdentification and TraceCpuUsage.
const (
	TraceNanoThreadCreate  = 0
	TraceNanoThreadDestroy = 1
	TraceThreadCreate      = 2
	TraceThreadDestroy     = 3
	TraceThreadName        = 4
	TraceProcessName       = 5
	TraceThreadID          = 6

	TraceIrqStart         = 0
	TraceIrqEnd           = 1
	TraceFiqStart         = 2
	TraceFiqEnd           = 3
	TraceIDFCStart        = 4
	TraceIDFCEnd          = 5
	TraceNewThreadContext = 6
)

// TraceStart starts a capture of the given categories into a ring of ringWords 32-bit words (a power of two, 1024 to
// 1048576); the ring comes from the kernel heap. Only one capture at a time.
func TraceStart(categories []int, ringWords int) error {
	var mask uint32
	for _, c := range categories {
		if c < 0 || c >= 32 {
			return Error(KErrArgument)
		}
		mask |= 1 << uint(c)
	}
	if r := traceStart(mask, ringWords); r != KErrNone {
		return Error(r)
	}
	return nil
}

// TraceRead moves whole records from the ring into buf: the number of words. Read often enough (records that do not
// fit the ring are dropped: TraceStatus).
func TraceRead(buf []uint32) int { return traceRead(buf) }

// TraceStop ends the capture (the records still in the ring can be read).
func TraceStop() { traceStop() }

// TraceStatus: records captured, records dropped (ring full), words waiting, fast counter frequency (Hz: the
// timestamp unit).
func TraceStatus() (records, dropped, queued, hz uint32) { return traceStatus() }

// TraceRecord is one BTrace record.
type TraceRecord struct {
	Category, Sub int
	Flags         uint32
	Time          uint32 // fast counter
	Context       uint32 // the NThread* (when Flags has the context bit)
	PC            uint32
	Data          []uint32 // the data words (the last one may be padding of a byte string)
	Size          int      // data bytes
}

// The record flags.
const (
	TraceHeader2Present   = 1 << 0
	TraceTimestampPresent = 1 << 1
	TraceContextPresent   = 1 << 3
	TracePCPresent        = 1 << 4
	TraceExtraPresent     = 1 << 5
	TraceTruncated        = 1 << 6
)

// ParseTrace calls f for each record in words (as TraceRead gives them).
func ParseTrace(words []uint32, f func(r *TraceRecord)) {
	var r TraceRecord
	for len(words) > 0 {
		h := words[0]
		n := int((h&0xff)+3) / 4
		if n == 0 || n > len(words) {
			return
		}
		rec := words[:n]
		words = words[n:]
		r = TraceRecord{Category: int(h >> 16 & 0xff), Sub: int(h >> 24), Flags: h >> 8 & 0xff}
		i := 1
		take := func() uint32 {
			if i >= len(rec) {
				return 0
			}
			v := rec[i]
			i++
			return v
		}
		if r.Flags&TraceHeader2Present != 0 {
			take()
		}
		if r.Flags&TraceTimestampPresent != 0 {
			r.Time = take()
		}
		if r.Flags&TraceContextPresent != 0 {
			r.Context = take()
		}
		if r.Flags&TracePCPresent != 0 {
			r.PC = take()
		}
		if r.Flags&TraceExtraPresent != 0 {
			take()
		}
		r.Size = int(h&0xff) - 4*i
		if i < len(rec) {
			r.Data = rec[i:]
		} else {
			r.Data = nil
		}
		f(&r)
	}
}

// String of a record's data from byte offset off (names in thread and process records).
func (r *TraceRecord) String(off int) string {
	var b []byte
	for i := off; i < r.Size; i++ {
		w := i / 4
		if w >= len(r.Data) {
			break
		}
		b = append(b, byte(r.Data[w]>>(8*uint(i%4))))
	}
	return string(b)
}
