// gotop shows the gosym programs that run on the phone: process, CPU use of the Go thread, threads, code and data
// size, and the numbers each one publishes with gosym/symbian/metrics (heap, goroutines, own counters).
//
//	gotop               refresh every 2 s until the program is closed
//	gotop -once         one snapshot, then exit (for gosym run)
//	gotop -every 5      refresh interval in seconds
//	gotop -all          all metrics of each program (default: the runtime's main ones and the program's own)
package main

import (
	"flag"
	"fmt"
	"strings"
	"time"

	"gosym/symbian/metrics"
	"gosym/symbian/proc"
)

// Runtime metrics that the short view leaves out (the -all view shows them).
var hidden = map[string]bool{"heap_sys": true, "total_alloc": true, "mallocs": true, "frees": true}

func main() {
	once := flag.Bool("once", false, "one snapshot, then exit")
	every := flag.Int("every", 2, "refresh interval in seconds")
	all := flag.Bool("all", false, "show all metrics")
	flag.Parse()
	if *every < 1 {
		*every = 1
	}

	prev := map[uint32]time.Duration{} // CPU time per PID at the last refresh
	last := time.Now()
	for {
		now := time.Now()
		ps, err := proc.List()
		var b strings.Builder
		if !*once {
			b.WriteByte('\f')
		}
		fmt.Fprintf(&b, "gotop %s  %d Go program(s)\n", now.Format("15:04:05"), len(ps))
		if err != nil {
			fmt.Fprintf(&b, "error: %v\n", err)
		}
		wall := now.Sub(last)
		b.WriteString("  PID NAME          CPU%  CPU s THR\n")
		seen := map[uint32]time.Duration{}
		for _, p := range ps {
			cpu := "    -"
			secs := "     -"
			if p.CPU >= 0 {
				seen[p.PID] = p.CPU
				secs = fmt.Sprintf("%6.1f", p.CPU.Seconds())
				if old, ok := prev[p.PID]; ok && wall > 0 {
					cpu = fmt.Sprintf("%4.0f%%", 100*float64(p.CPU-old)/float64(wall))
				}
			}
			mark := ' '
			if p.Self {
				mark = '*'
			}
			fmt.Fprintf(&b, "%5d%c%-12s %s %s %3d\n", p.PID, mark, trim(p.Name, 12), cpu, secs, p.Threads)
		}
		for _, p := range ps {
			fmt.Fprintf(&b, "\n%s pid %d uid %08x\n", p.Name, p.PID, p.SID)
			fmt.Fprintf(&b, " code %s data %s prio %d/%d\n", size(int64(p.Code)), size(int64(p.Data)),
				p.Priority, p.ThreadPriority)
			vals, err := metrics.Read(p.SID)
			if err == metrics.ErrNone {
				b.WriteString(" no metrics (add gosym/symbian/metrics/auto)\n")
				continue
			} else if err != nil {
				fmt.Fprintf(&b, " metrics: %v\n", err)
				continue
			}
			for _, v := range vals {
				if !*all && hidden[v.Name] {
					continue
				}
				fmt.Fprintf(&b, " %-14s %s\n", trim(v.Name, 14), value(v))
			}
		}
		fmt.Print(b.String())
		if *once {
			return
		}
		prev, last = seen, now
		time.Sleep(time.Duration(*every) * time.Second)
	}
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// value formats byte counts (heap_*, total_alloc) as sizes, uptime as a duration, the rest as numbers.
func value(v metrics.Value) string {
	switch {
	case strings.HasPrefix(v.Name, "heap_") || v.Name == "total_alloc":
		return size(v.Value)
	case v.Name == "uptime_s":
		return (time.Duration(v.Value) * time.Second).String()
	}
	return fmt.Sprint(v.Value)
}

func size(n int64) string {
	switch {
	case n >= 10<<20:
		return fmt.Sprintf("%dM", n>>20)
	case n >= 1<<20:
		return fmt.Sprintf("%.1fM", float64(n)/(1<<20))
	case n >= 10<<10:
		return fmt.Sprintf("%dK", n>>10)
	case n >= 1<<10:
		return fmt.Sprintf("%.1fK", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}
