// gotrace.ldd: BTrace capture and analysis in the kernel. Functions (little-endian words), for callers with
// ReadDeviceData:
//
//	0 start:  category mask, ring words -> starts a capture (the analysis runs while it captures)
//	1 stop:   ends it and takes the last records
//	2 report: -> the analysis as text
package main

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"time"

	"gosym/symbian/kernel"
)

type threadStat struct {
	cycles   uint64
	switches int
}

type analysis struct {
	running       bool
	start, last   time.Time
	hz            uint32
	threadName    map[uint32]string // NThread* -> thread name
	threadProc    map[uint32]uint32 // NThread* -> DProcess*
	procName      map[uint32]string // DProcess* -> name
	threads       map[uint32]*threadStat
	cur           uint32 // the running NThread*
	curSince      uint32 // fast counter
	haveCur       bool
	irqDepth      int
	irqSince      uint32
	irqCycles     uint64
	irqs          int
	idfcSince     uint32
	idfcCycles    uint64
	idfcs         int
	firstT, lastT uint32
	haveT         bool
	spanCycles    uint64
	records       int
	words         int
	batches       int
	maxBatch      int
}

var (
	a   *analysis
	buf = make([]uint32, 64*1024)
)

func main() {
	for fn := 0; fn < 3; fn++ {
		kernel.Require(fn, kernel.CapReadDeviceData)
	}
	kernel.Serve(handle)
}

func handle(r *kernel.Request) {
	le := binary.LittleEndian
	switch r.Func {
	case 0:
		if len(r.In) != 8 {
			r.Reply(kernel.KErrArgument, nil)
			return
		}
		if a != nil && a.running {
			r.Reply(kernel.KErrInUse, nil)
			return
		}
		mask, words := le.Uint32(r.In), int(le.Uint32(r.In[4:]))
		var cats []int
		for c := 0; c < 32; c++ {
			if mask&(1<<uint(c)) != 0 {
				cats = append(cats, c)
			}
		}
		a = &analysis{threadName: map[uint32]string{}, threadProc: map[uint32]uint32{}, procName: map[uint32]string{},
			threads: map[uint32]*threadStat{}, start: time.Now()}
		if err := kernel.TraceStart(cats, words); err != nil {
			r.Reply(int(err.(kernel.Error)), nil)
			return
		}
		_, _, _, a.hz = kernel.TraceStatus()
		a.running = true
		go collect(a)
		kernel.Log(fmt.Sprintf("trace started: categories %v, ring %d words, fast counter %d Hz", cats, words, a.hz))
		r.Reply(kernel.KErrNone, nil)
	case 1:
		if a == nil || !a.running {
			r.Reply(kernel.KErrNotReady, nil)
			return
		}
		kernel.TraceStop()
		a.running = false
		a.drain()
		a.last = time.Now()
		r.Reply(kernel.KErrNone, nil)
	case 2:
		if a == nil {
			r.Reply(kernel.KErrNotReady, nil)
			return
		}
		out := a.report()
		if len(out) > r.OutMax {
			out = out[:r.OutMax]
		}
		r.Reply(kernel.KErrNone, []byte(out))
	default:
		r.Reply(kernel.KErrNotSupported, nil)
	}
}

func collect(x *analysis) {
	for x.running {
		x.drain()
		time.Sleep(20 * time.Millisecond)
	}
}

// drain reads and parses everything in the ring now.
func (x *analysis) drain() {
	for {
		n := kernel.TraceRead(buf)
		if n == 0 {
			return
		}
		kernel.ParseTrace(buf[:n], x.record)
		x.batches++
		x.words += n
		if n > x.maxBatch {
			x.maxBatch = n
		}
	}
}

func (x *analysis) stat(t uint32) *threadStat {
	s := x.threads[t]
	if s == nil {
		s = &threadStat{}
		x.threads[t] = s
	}
	return s
}

func (x *analysis) record(r *kernel.TraceRecord) {
	x.records++
	if r.Flags&kernel.TraceTimestampPresent != 0 {
		if !x.haveT {
			x.firstT, x.haveT = r.Time, true
		} else {
			x.spanCycles += uint64(r.Time - x.lastT) // 32-bit wrap: differences stay right
		}
		x.lastT = r.Time
	}
	switch r.Category {
	case kernel.TraceThreadIdentification:
		if len(r.Data) < 2 {
			return
		}
		switch r.Sub {
		case kernel.TraceThreadCreate, kernel.TraceThreadName:
			x.threadName[r.Data[0]] = r.String(8)
			x.threadProc[r.Data[0]] = r.Data[1]
		case kernel.TraceProcessName:
			x.procName[r.Data[1]] = r.String(8)
			if r.Data[0] != 0 {
				x.threadProc[r.Data[0]] = r.Data[1]
			}
		}
	case kernel.TraceCpuUsage:
		switch r.Sub {
		case kernel.TraceNewThreadContext:
			if x.haveCur {
				x.stat(x.cur).cycles += uint64(r.Time - x.curSince)
			}
			x.cur, x.curSince, x.haveCur = r.Context, r.Time, true
			x.stat(r.Context).switches++
		case kernel.TraceIrqStart:
			if x.irqDepth == 0 {
				x.irqSince = r.Time
			}
			x.irqDepth++
			x.irqs++
		case kernel.TraceIrqEnd:
			if x.irqDepth > 0 {
				x.irqDepth--
				if x.irqDepth == 0 {
					x.irqCycles += uint64(r.Time - x.irqSince)
				}
			}
		case kernel.TraceIDFCStart:
			x.idfcSince = r.Time
			x.idfcs++
		case kernel.TraceIDFCEnd:
			x.idfcCycles += uint64(r.Time - x.idfcSince)
		}
	}
}

func (x *analysis) name(t uint32) string {
	n := x.threadName[t]
	if p := x.procName[x.threadProc[t]]; p != "" {
		n = p + "::" + n
	}
	if n == "" || n == "::" {
		return fmt.Sprintf("thread %#x", t)
	}
	return n
}

func (x *analysis) report() string {
	end := x.last
	if x.running {
		end = time.Now()
	}
	recs, dropped, _, _ := kernel.TraceStatus()
	var b strings.Builder
	secs := end.Sub(x.start).Seconds()
	fmt.Fprintf(&b, "capture %.1f s: %d records (%.0f/s), %d dropped, %d words in %d batches (largest %d)\n",
		secs, recs, float64(recs)/secs, dropped, x.words, x.batches, x.maxBatch)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Fprintf(&b, "Go in the kernel: %d records parsed; heap %d KB, %d mallocs\n", x.records, m.HeapAlloc/1024, m.Mallocs)
	noTime := x.spanCycles == 0 || x.hz == 0
	span := float64(x.spanCycles)
	if noTime {
		// The fast counter did not move (seen with Nokia's kernel in qembian; the cause is not known yet): switch
		// counts only.
		span = 1
		b.WriteString("no timestamps (the fast counter stands still): switch counts only\n")
	}
	if !noTime {
		fmt.Fprintf(&b, "traced span %.2f s; interrupts %d (%.1f%%), IDFCs %d (%.1f%%); %d threads named, %d ran\n",
			span/float64(x.hz), x.irqs, 100*float64(x.irqCycles)/span, x.idfcs, 100*float64(x.idfcCycles)/span,
			len(x.threadName), len(x.threads))
	} else {
		fmt.Fprintf(&b, "interrupts %d, IDFCs %d; %d threads named, %d ran\n", x.irqs, x.idfcs, len(x.threadName), len(x.threads))
	}
	type row struct {
		t uint32
		s *threadStat
	}
	var rows []row
	for t, s := range x.threads {
		rows = append(rows, row{t, s})
	}
	sort.Slice(rows, func(i, j int) bool {
		if noTime {
			return rows[i].s.switches > rows[j].s.switches
		}
		return rows[i].s.cycles > rows[j].s.cycles
	})
	// This driver's own Go thread, measured by the trace itself (time.Now has only the kernel tick's resolution).
	for _, r := range rows {
		if strings.HasSuffix(x.name(r.t), "::gotrace-go") {
			ms := 1000 * float64(r.s.cycles) / float64(x.hz)
			fmt.Fprintf(&b, "Go thread: %.0f ms of CPU for %d records (%.2f us per record)\n", ms, x.records,
				1000*ms/float64(max(1, x.records)))
		}
	}
	for i, r := range rows {
		if i == 20 {
			break
		}
		if noTime {
			fmt.Fprintf(&b, "%6d switches  %s\n", r.s.switches, x.name(r.t))
			continue
		}
		fmt.Fprintf(&b, "%6.2f%% %6d switches  %s\n", 100*float64(r.s.cycles)/span, r.s.switches, x.name(r.t))
	}
	return b.String()
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
