package main

import (
	"fmt"
	"strings"
	"time"

	"gosym/symbian/metrics"
)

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

func cpuText(p *program) string {
	if p.CPUPct < 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", p.CPUPct)
}
