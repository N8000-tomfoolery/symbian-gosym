// goprof.ldd: a sampling profiler in the kernel. Functions (little-endian words), for callers with ReadDeviceData:
//
//	0 start:  period (nanokernel ticks) -> starts sampling and the BTrace capture of names and code segments
//	1 stop:   stops both, takes the last samples and makes the profile text
//	2 read:   offset -> the profile text from that offset (as much as fits); empty at the end
package main

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"time"

	"gosym/symbian/kernel"
)

type key struct{ pc, thread uint32 }

type seg struct {
	name       string
	text, size uint32
}

type profile struct {
	running    bool
	start      time.Time
	secs       float64
	period     int
	tickUs     uint32
	counts     map[key]uint32
	modes      map[uint32]uint32 // cpsr mode -> samples
	threads    map[uint32]string // NThread* -> thread name
	threadProc map[uint32]uint32 // NThread* -> DProcess*
	procs      map[uint32]string // DProcess* -> name
	segs       map[uint32]*seg   // DCodeSeg* -> segment
	samples    uint32
	text       []byte
}

var (
	p    *profile
	sbuf = make([]uint32, 3*4096)
	tbuf = make([]uint32, 16*1024)
	le   = binary.LittleEndian
)

func main() {
	for fn := 0; fn < 3; fn++ {
		kernel.Require(fn, kernel.CapReadDeviceData)
	}
	kernel.Serve(handle)
}

func handle(r *kernel.Request) {
	switch r.Func {
	case 0:
		if len(r.In) != 4 {
			r.Reply(kernel.KErrArgument, nil)
			return
		}
		if p != nil && p.running {
			r.Reply(kernel.KErrInUse, nil)
			return
		}
		p = &profile{period: int(le.Uint32(r.In)), counts: map[key]uint32{}, modes: map[uint32]uint32{},
			threads: map[uint32]string{}, threadProc: map[uint32]uint32{}, procs: map[uint32]string{},
			segs: map[uint32]*seg{}, start: time.Now()}
		if err := kernel.TraceStart([]int{kernel.TraceThreadIdentification, kernel.TraceCodeSegs}, 64*1024); err != nil {
			r.Reply(int(err.(kernel.Error)), nil)
			return
		}
		if err := kernel.ProfileStart(p.period, 16*1024); err != nil {
			kernel.TraceStop()
			r.Reply(int(err.(kernel.Error)), nil)
			return
		}
		_, _, p.tickUs = kernel.ProfileStatus()
		p.running = true
		go collect(p)
		kernel.Log(fmt.Sprintf("profile started: every %d tick(s) of %d us", p.period, p.tickUs))
		r.Reply(kernel.KErrNone, nil)
	case 1:
		if p == nil || !p.running {
			r.Reply(kernel.KErrNotReady, nil)
			return
		}
		kernel.ProfileStop()
		kernel.TraceStop()
		p.running = false
		p.drain()
		p.secs = time.Since(p.start).Seconds()
		p.text = p.render()
		r.Reply(kernel.KErrNone, nil)
	case 2:
		if p == nil || p.running || len(r.In) != 4 {
			r.Reply(kernel.KErrNotReady, nil)
			return
		}
		off := int(le.Uint32(r.In))
		if off > len(p.text) {
			off = len(p.text)
		}
		end := off + r.OutMax
		if end > len(p.text) {
			end = len(p.text)
		}
		r.Reply(kernel.KErrNone, p.text[off:end])
	default:
		r.Reply(kernel.KErrNotSupported, nil)
	}
}

func collect(x *profile) {
	for x.running {
		x.drain()
		time.Sleep(20 * time.Millisecond)
	}
}

func (x *profile) drain() {
	for {
		n := kernel.ProfileRead(sbuf)
		kernel.ParseSamples(sbuf[:n], func(s kernel.Sample) {
			x.counts[key{s.PC, s.Thread}]++
			x.modes[s.CPSR&0x1f]++
			x.samples++
		})
		m := kernel.TraceRead(tbuf)
		kernel.ParseTrace(tbuf[:m], x.record)
		if n == 0 && m == 0 {
			return
		}
	}
}

func (x *profile) segment(id uint32) *seg {
	s := x.segs[id]
	if s == nil {
		s = &seg{}
		x.segs[id] = s
	}
	return s
}

func (x *profile) record(r *kernel.TraceRecord) {
	switch r.Category {
	case kernel.TraceThreadIdentification:
		if len(r.Data) < 2 {
			return
		}
		switch r.Sub {
		case kernel.TraceThreadCreate, kernel.TraceThreadName:
			x.threads[r.Data[0]] = r.String(8)
			x.threadProc[r.Data[0]] = r.Data[1]
		case kernel.TraceProcessName:
			x.procs[r.Data[1]] = r.String(8)
			if r.Data[0] != 0 {
				x.threadProc[r.Data[0]] = r.Data[1]
			}
		}
	case kernel.TraceCodeSegs:
		if len(r.Data) < 1 {
			return
		}
		switch r.Sub {
		case kernel.TraceCodeSegCreated:
			x.segment(r.Data[0]).name = r.String(4)
		case kernel.TraceCodeSegInfo:
			if len(r.Data) >= 4 {
				s := x.segment(r.Data[0])
				s.text, s.size = r.Data[2], r.Data[3]
			}
		}
	}
}

func (x *profile) threadName(t uint32) string {
	n := x.threads[t]
	if pn := x.procs[x.threadProc[t]]; pn != "" {
		n = pn + "::" + n
	}
	if n == "" || n == "::" {
		return "?"
	}
	return n
}

// render writes the profile text (README.md of goprof: the format).
func (x *profile) render() []byte {
	var b strings.Builder
	taken, dropped, _ := kernel.ProfileStatus()
	fmt.Fprintf(&b, "goprof 1\nperiod %d %d\nseconds %.2f\nsamples %d taken %d dropped %d\n", x.period, x.tickUs,
		x.secs, x.samples, taken, dropped)
	var modes []string
	for m, n := range x.modes {
		modes = append(modes, fmt.Sprintf("%x=%d", m, n))
	}
	sort.Strings(modes)
	fmt.Fprintf(&b, "modes %s\n", strings.Join(modes, " "))
	var ids []uint32
	for id, s := range x.segs {
		if s.size != 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return x.segs[ids[i]].text < x.segs[ids[j]].text })
	for _, id := range ids {
		s := x.segs[id]
		fmt.Fprintf(&b, "seg %08x %x %s\n", s.text, s.size, s.name)
	}
	seen := map[uint32]bool{}
	for k := range x.counts {
		if !seen[k.thread] {
			seen[k.thread] = true
			fmt.Fprintf(&b, "thread %08x %s\n", k.thread, x.threadName(k.thread))
		}
	}
	for k, n := range x.counts {
		fmt.Fprintf(&b, "s %08x %08x %d\n", k.pc, k.thread, n)
	}
	return []byte(b.String())
}
