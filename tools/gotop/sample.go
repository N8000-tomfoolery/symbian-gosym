package main

import (
	"sort"
	"strings"
	"time"

	"gosym/symbian/metrics"
	"gosym/symbian/proc"
)

// Runtime metrics that the short views leave out.
var hidden = map[string]bool{"heap_sys": true, "total_alloc": true, "mallocs": true, "frees": true}

// A program as one refresh sees it.
type program struct {
	proc.Info
	CPUPct  float64         // CPU use of the Go thread since the last refresh; -1 when unknown
	Metrics []metrics.Value // nil when the program publishes none
	MErr    error           // metrics.ErrNone or a read error
}

// metric returns a metric's value and whether the program has it.
func (p *program) metric(name string) (int64, bool) {
	for _, v := range p.Metrics {
		if v.Name == name {
			return v.Value, true
		}
	}
	return 0, false
}

// A sampler keeps the CPU times of the last refresh to compute CPU%.
type sampler struct {
	prev map[uint32]time.Duration
	last time.Time
}

func (s *sampler) sample() ([]program, error) {
	now := time.Now()
	ps, err := proc.List()
	seen := map[uint32]time.Duration{}
	wall := now.Sub(s.last)
	out := make([]program, 0, len(ps))
	for _, p := range ps {
		pr := program{Info: p, CPUPct: -1}
		if p.CPU >= 0 {
			seen[p.PID] = p.CPU
			if old, ok := s.prev[p.PID]; ok && wall > 0 {
				pr.CPUPct = 100 * float64(p.CPU-old) / float64(wall)
			}
		}
		pr.Metrics, pr.MErr = metrics.Read(p.SID)
		out = append(out, pr)
	}
	s.prev, s.last = seen, now
	return out, err
}

// Sort orders.
const (
	byName = iota
	byCPU
	byHeap
)

var sortNames = []string{"name", "CPU", "heap"}

func sortPrograms(ps []program, order int) {
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := &ps[i], &ps[j]
		switch order {
		case byCPU:
			if a.CPUPct != b.CPUPct {
				return a.CPUPct > b.CPUPct
			}
		case byHeap:
			ha, _ := a.metric("heap_alloc")
			hb, _ := b.metric("heap_alloc")
			if ha != hb {
				return ha > hb
			}
		}
		if a.Name != b.Name {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return a.PID < b.PID
	})
}
